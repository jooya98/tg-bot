package telegram

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jooya98/tg-bot/backend/jobs"
	"github.com/jooya98/tg-bot/backend/services"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/queue"
)

var urlPattern = regexp.MustCompile("https?://[^\\\\s<>]+")

func ProcessUpdate(ctx context.Context, botKey string, update Update) error {
	botID, err := ensureBot(ctx, botKey)
	if err != nil {
		return err
	}

	var existing int64
	err = db.From(ctx).QueryRowContext(ctx,
		"SELECT id FROM telegram_updates WHERE bot_id = ? AND update_id = ? LIMIT 1",
		botID, update.UpdateID,
	).Scan(&existing)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return errors.New("could not check Telegram update idempotency")
	}

	if update.Message != nil {
		switch botKey {
		case "requester":
			if err := handleRequesterMessage(ctx, update); err != nil {
				return err
			}
		case "delivery":
			if err := handleDeliveryMessage(ctx, botID, update); err != nil {
				return err
			}
		default:
			return errors.New("unknown Telegram bot")
		}
	}
	return recordUpdate(ctx, botID, update.UpdateID)
}

func ensureBot(ctx context.Context, botKey string) (int64, error) {
	role := "requester"
	username := ""
	if botKey == "delivery" {
		role = "delivery"
		username = services.From(ctx).DeliveryBotUsername
	}
	conn := db.From(ctx)
	var id int64
	err := conn.QueryRowContext(ctx,
		"SELECT id FROM telegram_bots WHERE bot_key = ? LIMIT 1", botKey,
	).Scan(&id)
	if err == nil {
		_, _ = conn.ExecContext(ctx,
			"UPDATE telegram_bots SET username = ?, is_active = ?, updated_at = ? WHERE id = ?",
			nullableString(username), true, time.Now().UTC(), id,
		)
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, errors.New("could not look up Telegram bot identity")
	}

	now := time.Now().UTC()
	result, err := conn.ExecContext(ctx,
		"INSERT INTO telegram_bots (bot_key, role, username, is_active, last_update_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		botKey, role, nullableString(username), true, 0, now, now,
	)
	if err != nil {
		// Two pollers should never register the same key, but tolerate a
		// concurrent first update by reading the row after a unique conflict.
		err = conn.QueryRowContext(ctx,
			"SELECT id FROM telegram_bots WHERE bot_key = ? LIMIT 1", botKey,
		).Scan(&id)
		if err == nil {
			return id, nil
		}
		return 0, errors.New("could not register Telegram bot identity")
	}
	id, err = result.LastInsertId()
	if err != nil {
		return 0, errors.New("could not identify Telegram bot")
	}
	return id, nil
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func recordUpdate(ctx context.Context, botID, updateID int64) error {
	now := time.Now().UTC()
	_, err := db.From(ctx).ExecContext(ctx,
		"INSERT INTO telegram_updates (bot_id, update_id, received_at) VALUES (?, ?, ?)",
		botID, updateID, now,
	)
	if err != nil {
		// The unique index is the final idempotency guard.
		var existing int64
		if scanErr := db.From(ctx).QueryRowContext(ctx,
			"SELECT id FROM telegram_updates WHERE bot_id = ? AND update_id = ? LIMIT 1",
			botID, updateID,
		).Scan(&existing); scanErr == nil {
			return nil
		}
		return errors.New("could not persist Telegram update")
	}
	_, _ = db.From(ctx).ExecContext(ctx,
		"UPDATE telegram_bots SET last_update_id = CASE WHEN last_update_id < ? THEN ? ELSE last_update_id END, updated_at = ? WHERE id = ?",
		updateID, updateID, now, botID,
	)
	return nil
}

func handleRequesterMessage(ctx context.Context, update Update) error {
	msg := update.Message
	if msg.From == nil || msg.From.ID == 0 || msg.Chat.ID == 0 {
		return nil
	}
	cfg := services.From(ctx)
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		text = strings.TrimSpace(msg.Caption)
	}
	match := urlPattern.FindString(text)
	if match == "" {
		_ = sendMessage(ctx, "requester", msg.Chat.ID,
			"لینک ویدیو یا صوت را ارسال کنید تا فایل را آماده و لینک دریافت را برایتان بفرستم.")
		return nil
	}
	sourceURL := strings.TrimRight(match, ".,;!?)\\]}")

	parsed, err := url.Parse(sourceURL)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil ||
		(parsed.Scheme != "https" && parsed.Scheme != "http") {
		_ = sendMessage(ctx, "requester", msg.Chat.ID, "این لینک معتبر نیست.")
		return nil
	}
	if parsed.Port() != "" && parsed.Port() != "80" && parsed.Port() != "443" {
		_ = sendMessage(ctx, "requester", msg.Chat.ID, "این نشانی برای دانلود پذیرفته نمی‌شود.")
		return nil
	}
	if !isPublicHost(parsed.Hostname()) {
		_ = sendMessage(ctx, "requester", msg.Chat.ID, "این نشانی برای دانلود پذیرفته نمی‌شود.")
		return nil
	}

	var pending, recent int64
	now := time.Now().Unix()
	conn := db.From(ctx)
	if err := conn.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM download_jobs WHERE requester_user_id = ? AND status IN ('queued','downloading','processing','staged')",
		msg.From.ID,
	).Scan(&pending); err != nil {
		return errors.New("could not check user queue limits")
	}
	if err := conn.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM download_jobs WHERE requester_user_id = ? AND created_at_unix >= ?",
		msg.From.ID, now-3600,
	).Scan(&recent); err != nil {
		return errors.New("could not check user request rate")
	}
	if pending >= int64(cfg.MaxPendingPerUser) || recent >= int64(cfg.MaxPerHourPerUser) {
		_ = sendMessage(ctx, "requester", msg.Chat.ID,
			"تعداد درخواست‌های فعال یا ساعتی شما به سقف فعلی رسیده است. کمی بعد دوباره تلاش کنید.")
		return nil
	}
	var globalPending int64
	if err := conn.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM download_jobs WHERE status IN ('queued','downloading','processing','staged')",
	).Scan(&globalPending); err != nil {
		return errors.New("could not check global queue capacity")
	}
	if globalPending >= int64(cfg.MaxGlobalPendingJobs) {
		_ = sendMessage(ctx, "requester", msg.Chat.ID,
			"صف دانلود موقتاً پر است. پس از آزادشدن ظرفیت دوباره تلاش کنید.")
		return nil
	}

	encryptedURL, err := crypt.EncryptString(ctx, sourceURL)
	if err != nil {
		return errors.New("could not protect media source URL")
	}
	nowTime := time.Now().UTC()
	var jobID int64
	err = db.Transaction(ctx, func(tx context.Context) error {
		result, err := db.From(tx).ExecContext(tx,
			"INSERT INTO download_jobs (requester_user_id, requester_chat_id, requester_message_id, status, source_url_ciphertext, source_host, requested_format, attempts, created_at_unix, created_at, updated_at) VALUES (?, ?, ?, 'queued', ?, ?, 'auto', 0, ?, ?, ?)",
			msg.From.ID, msg.Chat.ID, nullableInt64(msg.MessageID), encryptedURL,
			parsed.Hostname(), now, nowTime, nowTime,
		)
		if err != nil {
			return errors.New("could not create download job")
		}
		jobID, err = result.LastInsertId()
		if err != nil {
			return errors.New("could not identify download job")
		}
		_, err = queue.Dispatch(tx, jobs.ProcessDownload{ID: jobID})
		if err != nil {
			return errors.New("could not queue download job")
		}
		return nil
	})
	if err != nil {
		return err
	}

	// A temporary Telegram send failure must not create another download when
	// Telegram retries this same update. The job and update are persisted first.
	if err := sendMessage(ctx, "requester", msg.Chat.ID,
		fmt.Sprintf("درخواست شما ثبت شد. شناسه: %d\\nپس از آماده‌شدن فایل، لینک دریافت از ربات YasDL برایتان ارسال می‌شود.", jobID)); err != nil {
		return nil
	}
	return nil
}

func nullableInt64(value int64) any {
	if value == 0 {
		return nil
	}
	return value
}

func isPublicHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return isPublicIP(ip)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return false
	}
	for _, entry := range ips {
		if !isPublicIP(entry.IP) {
			return false
		}
	}
	return true
}

func isPublicIP(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || !ip.IsGlobalUnicast() {
		return false
	}
	// Exclude carrier-grade NAT, protocol assignments, documentation and
	// benchmarking ranges that Go's IsGlobalUnicast alone may still accept.
	reserved := []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24",
		"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24",
		"240.0.0.0/4", "2001:db8::/32",
	}
	for _, block := range reserved {
		_, network, _ := net.ParseCIDR(block)
		if network.Contains(ip) {
			return false
		}
	}
	return true
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
