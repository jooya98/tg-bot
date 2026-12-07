package jobs

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jooya98/tg-bot/backend/services"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/process"
	"go.laravel.com/queue"
)

type ProcessDownload struct {
	ID int64
}

func (ProcessDownload) JobOptions() queue.Options {
	return queue.Options{
		Queue:   "media",
		Tries:   2,
		Backoff: []time.Duration{30 * time.Second, 2 * time.Minute},
		Timeout: 70 * time.Minute,
	}
}

type resultCapture struct {
	buffer bytes.Buffer
}

func (w *resultCapture) Write(p []byte) (int, error) {
	const maxCapture = 256 * 1024
	remaining := maxCapture - w.buffer.Len()
	if remaining > 0 {
		if len(p) > remaining {
			_, _ = w.buffer.Write(p[:remaining])
		} else {
			_, _ = w.buffer.Write(p)
		}
	}
	return len(p), nil
}

func (j ProcessDownload) Handle(ctx context.Context) error {
	if j.ID <= 0 {
		return errors.New("invalid download job identifier")
	}

	cfg := services.From(ctx)
	var encryptedURL, sourceHost, format, status string
	var chatID, userID int64
	if err := db.From(ctx).QueryRowContext(ctx,
		"SELECT source_url_ciphertext, source_host, requester_chat_id, requester_user_id, requested_format, status FROM download_jobs WHERE id = ? LIMIT 1",
		j.ID,
	).Scan(&encryptedURL, &sourceHost, &chatID, &userID, &format, &status); err != nil {
		return errors.New("could not load download job")
	}
	if status == "staged" {
		_, err := queue.Delay(cfg.StagingTTL).Dispatch(ctx, ExpireStaging{JobID: j.ID})
		return err
	}
	if status == "completed" || status == "expired" || status == "failed" {
		return nil
	}

	sourceURL, err := crypt.DecryptString(ctx, encryptedURL)
	if err != nil {
		_ = markFailed(ctx, j.ID, "source_decryption_failed")
		return nil
	}

	var stagedBefore int64
	if err := db.From(ctx).QueryRowContext(ctx,
		"SELECT COALESCE(SUM(file_size), 0) FROM media_representations WHERE status = 'staged'",
	).Scan(&stagedBefore); err != nil {
		return errors.New("could not reserve staging capacity")
	}
	if !stagingCapacityAvailable(stagedBefore, cfg.MaxDownloadBytes, cfg.MaxStagingBytes) {
		_ = markFailed(ctx, j.ID, "staging_capacity_exceeded")
		_ = sendRequesterMessage(ctx, cfg, chatID,
			"فضای موقت دریافت فایل‌ها برای دانلود جدید کافی نیست. کمی بعد دوباره تلاش کنید.")
		return nil
	}

	root, err := filepath.Abs(cfg.StagingRoot)
	if err != nil {
		return errors.New("could not resolve staging directory")
	}
	jobDir := filepath.Join(root, fmt.Sprintf("%d", j.ID))
	if err := os.MkdirAll(jobDir, 0o755); err != nil {
		return errors.New("could not create staging directory")
	}
	now := time.Now().UTC()
	_, _ = db.From(ctx).ExecContext(ctx,
		"UPDATE download_jobs SET status = 'downloading', attempts = attempts + 1, started_at_unix = ?, updated_at = ? WHERE id = ?",
		now.Unix(), now, j.ID,
	)

	requestJSON, err := json.Marshal(map[string]string{"url": sourceURL})
	if err != nil {
		return errors.New("could not encode processing request")
	}
	capture := &resultCapture{}
	runner := process.WithoutInheritingEnv().
		Dir(cfg.PythonWorkdir).
		Timeout(cfg.ProcessTimeout).
		Env("PATH", cfg.ProcessPath).
		Env("PYTHONPATH", cfg.PythonWorkdir).
		Env("PYTHON_DOTENV_DISABLED", "1").
		Env("TG_BOT_WORKER_MODE", "true").
		Env("TEMP_DIR", jobDir).
		Env("LOG_LEVEL", "WARNING").
		Env("ENABLE_PLUGINS", "false").
		Env("ENABLE_BROWSER_FALLBACK", "false").
		Env("USE_BROWSER_COOKIES", "false").
		Env("CONCURRENT_FRAGMENTS", fmt.Sprint(cfg.ConcurrentFragments)).
		Input(string(requestJSON)).
		Quietly().
		Stdout(capture).
		Stderr(io.Discard)

	processResult, processErr := runner.Run(
		ctx,
		cfg.PythonBinary,
		"-m", "processing.python_media",
		"download",
		"--request-stdin",
		"--output-dir", jobDir,
		"--format", format,
	)
	if processErr != nil || processResult == nil || processResult.ExitCode != 0 {
		return errors.New("media processing process failed")
	}

	result, err := parseResult(capture.buffer.String())
	if err != nil {
		return errors.New("media processing returned an invalid result")
	}
	var succeeded bool
	_ = json.Unmarshal(result["ok"], &succeeded)
	if !succeeded {
		var code string
		_ = json.Unmarshal(result["error_code"], &code)
		_ = markFailed(ctx, j.ID, safeErrorCode(code))
		_ = sendRequesterMessage(ctx, cfg, chatID,
			"متأسفانه دریافت این رسانه موفق نشد. لطفاً لینک دیگری امتحان کنید.")
		return nil
	}

	var candidate, title, platform string
	var size int64
	_ = json.Unmarshal(result["path"], &candidate)
	_ = json.Unmarshal(result["title"], &title)
	_ = json.Unmarshal(result["platform"], &platform)
	_ = json.Unmarshal(result["file_size"], &size)

	filePath, stagingKey, actualSize, checksum, err := validateOutput(root, candidate, cfg.MaxDownloadBytes)
	if err != nil || size != actualSize {
		_ = markFailed(ctx, j.ID, "invalid_processing_output")
		return nil
	}

	var currentlyStaged int64
	if err := db.From(ctx).QueryRowContext(ctx,
		"SELECT COALESCE(SUM(file_size), 0) FROM media_representations WHERE status = 'staged'",
	).Scan(&currentlyStaged); err != nil {
		_ = os.RemoveAll(jobDir)
		return errors.New("could not check staging capacity")
	}
	if cfg.MaxStagingBytes > 0 && currentlyStaged+actualSize > cfg.MaxStagingBytes {
		_ = os.RemoveAll(jobDir)
		_ = markFailed(ctx, j.ID, "staging_capacity_exceeded")
		_ = sendRequesterMessage(ctx, cfg, chatID,
			"فضای موقت دریافت فایل‌ها پر است. لطفاً بعداً دوباره تلاش کنید.")
		return nil
	}

	mediaKind := mediaKindForPath(filePath)
	representationID, err := persistRepresentation(
		ctx, j.ID, encryptedURL, sourceHost, title, mediaKind,
		filePath, stagingKey, actualSize, checksum, platform,
	)
	if err != nil {
		return errors.New("could not persist acquired media")
	}

	token, err := newHandoffToken()
	if err != nil {
		return errors.New("could not create handoff token")
	}
	expires := time.Now().Add(cfg.HandoffTTL)
	now = time.Now().UTC()
	_, err = db.From(ctx).ExecContext(ctx,
		"INSERT INTO handoffs (download_job_id, token_hash, requested_by_user_id, status, expires_at_unix, created_at, updated_at) VALUES (?, ?, ?, 'pending', ?, ?, ?)",
		j.ID, hashToken(token), userID, expires.Unix(), now, now,
	)
	if err != nil {
		return errors.New("could not create file handoff")
	}
	_, _ = db.From(ctx).ExecContext(ctx,
		"UPDATE download_jobs SET status = 'staged', media_representation_id = ?, completed_at_unix = ?, updated_at = ? WHERE id = ?",
		representationID, time.Now().Unix(), time.Now().UTC(), j.ID,
	)
	if _, err := queue.Delay(cfg.StagingTTL).Dispatch(ctx, ExpireStaging{JobID: j.ID}); err != nil {
		return err
	}

	link := "https://t.me/" + cfg.DeliveryBotUsername + "?start=" + token
	if err := sendHandoffLink(ctx, cfg, chatID, link); err != nil {
		// The file and one-time handoff remain staged. Do not retry acquisition
		// or create duplicate files merely because a notification failed.
		return nil
	}
	return nil
}

func parseResult(stdout string) (map[string]json.RawMessage, error) {
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "TG_BOT_RESULT=") {
			continue
		}
		raw := strings.TrimPrefix(line, "TG_BOT_RESULT=")
		if len(raw) > 64*1024 {
			return nil, errors.New("processing result exceeded size limit")
		}
		var result map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &result); err != nil {
			return nil, err
		}
		return result, nil
	}
	return nil, errors.New("processing result marker was not found")
}

func stagingCapacityAvailable(stagedBytes, reservationBytes, maxBytes int64) bool {
	if stagedBytes < 0 || reservationBytes < 0 {
		return false
	}
	if maxBytes <= 0 {
		return true
	}
	return stagedBytes <= maxBytes && reservationBytes <= maxBytes-stagedBytes
}

func validateOutput(root, candidate string, maxBytes int64) (string, string, int64, string, error) {
	if candidate == "" || maxBytes <= 0 {
		return "", "", 0, "", errors.New("empty output path")
	}
	absolute, err := filepath.Abs(candidate)
	if err != nil {
		return "", "", 0, "", err
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", 0, "", err
	}
	realFile, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", "", 0, "", err
	}
	relative, err := filepath.Rel(realRoot, realFile)
	if err != nil || relative == "." || relative == ".." ||
		strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", "", 0, "", errors.New("output path escaped staging root")
	}
	info, err := os.Stat(realFile)
	if err != nil || !info.Mode().IsRegular() {
		return "", "", 0, "", errors.New("output is not a regular file")
	}
	if info.Size() <= 0 || info.Size() > maxBytes {
		return "", "", 0, "", errors.New("output size is outside configured limits")
	}
	file, err := os.Open(realFile)
	if err != nil {
		return "", "", 0, "", err
	}
	defer file.Close()

	hash := sha256.New()
	if _, err := io.Copy(hash, io.LimitReader(file, maxBytes+1)); err != nil {
		return "", "", 0, "", err
	}
	return realFile, filepath.ToSlash(relative), info.Size(), hex.EncodeToString(hash.Sum(nil)), nil
}

func persistRepresentation(ctx context.Context, jobID int64, encryptedURL, sourceHost, title, kind, filePath, stagingKey string, size int64, checksum, platform string) (int64, error) {
	conn := db.From(ctx)
	var mediaID int64
	err := conn.QueryRowContext(ctx,
		"SELECT id FROM media_items WHERE canonical_key = ? LIMIT 1", checksum,
	).Scan(&mediaID)
	if errors.Is(err, sql.ErrNoRows) {
		now := time.Now().UTC()
		result, createErr := conn.ExecContext(ctx,
			"INSERT INTO media_items (canonical_key, title, media_kind, created_at, updated_at) VALUES (?, ?, ?, ?, ?)",
			checksum, nullable(title), kind, now, now,
		)
		if createErr != nil {
			return 0, createErr
		}
		mediaID, err = result.LastInsertId()
		if err != nil {
			return 0, err
		}
	} else if err != nil {
		return 0, err
	}

	now := time.Now().UTC()
	if _, err := conn.ExecContext(ctx,
		"INSERT INTO media_sources (media_item_id, source_url_ciphertext, source_host, platform, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)",
		mediaID, encryptedURL, sourceHost, platform, now, now,
	); err != nil {
		return 0, err
	}

	format := strings.TrimPrefix(strings.ToLower(filepath.Ext(filePath)), ".")
	result, err := conn.ExecContext(ctx,
		"INSERT INTO media_representations (media_item_id, media_kind, format, file_size, sha256, staging_key, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, 'staged', ?, ?)",
		mediaID, kind, format, size, checksum, stagingKey, now, now,
	)
	if err != nil {
		return 0, err
	}
	representationID, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	return representationID, nil
}

func mediaKindForPath(filePath string) string {
	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".mp3", ".m4a", ".wav", ".flac", ".ogg", ".aac", ".opus":
		return "audio"
	case ".mp4", ".mkv", ".webm", ".avi", ".mov", ".m4v":
		return "video"
	default:
		return "document"
	}
}

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func newHandoffToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func safeErrorCode(code string) string {
	switch code {
	case "invalid_or_non_public_url", "download_failed", "cancelled":
		return code
	default:
		return "download_failed"
	}
}

func markFailed(ctx context.Context, id int64, code string) error {
	_, err := db.From(ctx).ExecContext(ctx,
		"UPDATE download_jobs SET status = 'failed', error_code = ?, completed_at_unix = ?, updated_at = ? WHERE id = ?",
		code, time.Now().Unix(), time.Now().UTC(), id,
	)
	return err
}

func sendRequesterMessage(ctx context.Context, cfg *services.Services, chatID int64, text string) error {
	if cfg.RequesterBotToken == "" || cfg.TelegramAPIBaseURL == "" {
		return errors.New("requester bot is not configured")
	}
	return sendTelegramMessage(ctx, cfg.HTTPClient, cfg.RequesterBotToken, cfg.TelegramAPIBaseURL, chatID, text, nil)
}

func sendTelegramMessage(ctx context.Context, client *http.Client, token, base string, chatID int64, text string, markup any) error {
	payload := map[string]any{"chat_id": chatID, "text": text}
	if markup != nil {
		payload["reply_markup"] = markup
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/bot"+token+"/sendMessage", bytes.NewReader(body))
	if err != nil {
		return errors.New("could not create Telegram notification")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("Telegram notification failed")
	}
	defer resp.Body.Close()
	var result map[string]json.RawMessage
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1024*1024)).Decode(&result); err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return errors.New("Telegram notification was rejected")
	}
	var ok bool
	_ = json.Unmarshal(result["ok"], &ok)
	if !ok {
		return errors.New("Telegram notification was rejected")
	}
	return nil
}

func sendHandoffLink(ctx context.Context, cfg *services.Services, chatID int64, link string) error {
	keyboard := map[string]any{
		"inline_keyboard": [][]map[string]string{
			{{"text": "دریافت فایل در YasDL", "url": link}},
		},
	}
	return sendTelegramMessage(ctx, cfg.HTTPClient, cfg.RequesterBotToken, cfg.TelegramAPIBaseURL,
		chatID, "فایل شما آماده است. برای دریافت، ربات YasDL را باز کنید و Start را بزنید.", keyboard)
}
