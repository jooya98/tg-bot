package telegram

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/jooya98/tg-bot/backend/jobs"
	"github.com/jooya98/tg-bot/backend/services"
	"go.laravel.com/db"
	"go.laravel.com/queue"
)

type handoffRecord struct {
	ID               int64
	DownloadJobID    int64
	Status           string
	RepresentationID sql.NullInt64
	StagingKey       sql.NullString
	MediaKind        sql.NullString
	Format           sql.NullString
	Title            sql.NullString
}

func handleDeliveryMessage(ctx context.Context, botID int64, update Update) error {
	msg := update.Message
	if msg.From == nil || msg.From.ID == 0 || msg.Chat.ID == 0 {
		return nil
	}
	fields := strings.Fields(strings.TrimSpace(msg.Text))
	if len(fields) == 0 {
		return nil
	}
	command := strings.SplitN(fields[0], "@", 2)[0]
	if command != "/start" {
		_ = sendMessage(ctx, "delivery", msg.Chat.ID,
			"برای دریافت فایل، لینک دریافت را در ربات اصلی درخواست کنید و سپس روی Start بزنید.")
		return nil
	}
	if len(fields) < 2 {
		_ = sendMessage(ctx, "delivery", msg.Chat.ID,
			"برای دریافت فایل، از لینک اختصاصی ارسال‌شده توسط ربات درخواست‌کننده وارد شوید.")
		return nil
	}

	token := fields[1]
	if len(token) != 43 || strings.ContainsAny(token, "/?&#=+") {
		_ = sendMessage(ctx, "delivery", msg.Chat.ID, "این لینک معتبر نیست یا منقضی شده است.")
		return nil
	}
	return redeemHandoff(ctx, botID, msg.Chat.ID, msg.From.ID, token)
}

func redeemHandoff(ctx context.Context, botID, chatID, redeemerID int64, token string) error {
	cfg := services.From(ctx)
	now := time.Now().Unix()
	hash := tokenHash(token)
	conn := db.From(ctx)

	var handoff handoffRecord
	query := "SELECT h.id, h.download_job_id, h.status, j.media_representation_id, " +
		"r.staging_key, r.media_kind, r.format, m.title " +
		"FROM handoffs h JOIN download_jobs j ON j.id = h.download_job_id " +
		"LEFT JOIN media_representations r ON r.id = j.media_representation_id " +
		"LEFT JOIN media_items m ON m.id = r.media_item_id " +
		"WHERE h.token_hash = ? LIMIT 1"
	err := conn.QueryRowContext(ctx, query, hash).Scan(
		&handoff.ID, &handoff.DownloadJobID, &handoff.Status,
		&handoff.RepresentationID, &handoff.StagingKey,
		&handoff.MediaKind, &handoff.Format, &handoff.Title,
	)
	if errors.Is(err, sql.ErrNoRows) {
		_ = sendMessage(ctx, "delivery", chatID, "این لینک معتبر نیست یا منقضی شده است.")
		return nil
	}
	if err != nil {
		return errors.New("could not load handoff")
	}
	if handoff.Status == "delivered" {
		_ = sendMessage(ctx, "delivery", chatID, "این لینک قبلاً استفاده شده است.")
		return nil
	}
	if handoff.Status == "expired" || handoff.Status == "revoked" {
		_ = sendMessage(ctx, "delivery", chatID, "این لینک دیگر قابل استفاده نیست.")
		return nil
	}

	result, err := conn.ExecContext(ctx,
		"UPDATE handoffs SET status = 'redeeming', redeemed_by_user_id = ?, redeeming_at_unix = ?, updated_at = ? "+
			"WHERE id = ? AND status = 'pending' AND expires_at_unix > ?",
		redeemerID, now, time.Now().UTC(), handoff.ID, now,
	)
	if err != nil {
		return errors.New("could not claim handoff")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return errors.New("could not confirm handoff claim")
	}
	if affected == 0 {
		if handoff.Status == "redeeming" {
			_ = sendMessage(ctx, "delivery", chatID, "درخواست دریافت شما در حال پردازش یا بررسی نتیجه‌ی ارسال است. لطفاً همان لینک را دوباره باز نکنید.")
		} else {
			_ = sendMessage(ctx, "delivery", chatID, "این لینک منقضی شده یا قبلاً استفاده شده است.")
		}
		return nil
	}

	var cachedID, cachedKind string
	var cachedUnique sql.NullString
	cacheErr := conn.QueryRowContext(ctx,
		"SELECT file_id, file_kind, file_unique_id FROM telegram_file_cache WHERE bot_id = ? AND representation_id = ? LIMIT 1",
		botID, handoff.RepresentationID.Int64,
	).Scan(&cachedID, &cachedKind, &cachedUnique)

	fileKind := handoff.MediaKind.String
	fileFormat := strings.ToLower(handoff.Format.String)
	fileReference := ""
	if cacheErr == nil {
		fileReference = cachedID
		if cachedKind != "" {
			fileKind = cachedKind
		}
	} else if !errors.Is(cacheErr, sql.ErrNoRows) {
		resetHandoff(ctx, handoff.ID)
		return errors.New("could not check delivery cache")
	} else {
		if !handoff.StagingKey.Valid || !safeStagingKey(handoff.StagingKey.String) {
			resetHandoff(ctx, handoff.ID)
			return errors.New("invalid staged file reference")
		}
		stagingPath := path.Join(cfg.StagingContainerPath, handoff.StagingKey.String)
		fileReference = (&url.URL{Scheme: "file", Path: stagingPath}).String()
	}

	method, field := deliveryMethod(fileKind, fileFormat)
	payload := map[string]any{
		"chat_id": chatID,
		field:     fileReference,
	}
	if handoff.Title.Valid && handoff.Title.String != "" {
		payload["caption"] = handoff.Title.String
	}
	var sent messageResult
	if err := callAPI(ctx, "delivery", method, payload, &sent); err != nil {
		var apiErr *TelegramAPIError
		if errors.As(err, &apiErr) && apiErr.Definitive {
			resetHandoff(ctx, handoff.ID)
			_ = sendMessage(ctx, "delivery", chatID,
				"تلگرام ارسال این فایل را نپذیرفت. همین لینک را می‌توانید دوباره امتحان کنید.")
		} else {
			// A timeout or connection loss does not prove that Telegram did not
			// deliver the file. Keep the claim locked to avoid duplicate sends.
			_ = sendMessage(ctx, "delivery", chatID,
				"وضعیت ارسال فایل هنوز قطعی نیست. برای جلوگیری از ارسال تکراری، این لینک موقتاً قفل شده است.")
		}
		return err
	}

	fileID, uniqueID := deliveredFileIDs(sent)
	if cacheErr != nil && fileID != "" {
		nowTime := time.Now().UTC()
		_, err = conn.ExecContext(ctx,
			"INSERT INTO telegram_file_cache (bot_id, representation_id, file_kind, file_id, file_unique_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
			botID, handoff.RepresentationID.Int64, fileKind, fileID, nullableString(uniqueID), nowTime, nowTime,
		)
		if err != nil {
			_, _ = conn.ExecContext(ctx,
				"UPDATE handoffs SET status = 'delivered', redeemed_at_unix = ?, updated_at = ? WHERE id = ?",
				time.Now().Unix(), time.Now().UTC(), handoff.ID,
			)
			return errors.New("file was delivered but cache persistence failed")
		}
	}

	nowTime := time.Now().UTC()
	if _, err := conn.ExecContext(ctx,
		"UPDATE handoffs SET status = 'delivered', redeemed_at_unix = ?, updated_at = ? WHERE id = ?",
		nowTime.Unix(), nowTime, handoff.ID,
	); err != nil {
		return errors.New("file was delivered but handoff finalization failed")
	}
	_, _ = conn.ExecContext(ctx,
		"UPDATE download_jobs SET status = 'completed', updated_at = ? WHERE id = ?",
		nowTime, handoff.DownloadJobID,
	)
	// Telegram now has the file. The durable per-bot file_id cache remains;
	// remove the local staging bytes immediately rather than waiting for TTL.
	_, _ = queue.Dispatch(ctx, jobs.ExpireStaging{JobID: handoff.DownloadJobID})
	return nil
}

func resetHandoff(ctx context.Context, handoffID int64) {
	now := time.Now().UTC()
	_, _ = db.From(ctx).ExecContext(ctx,
		"UPDATE handoffs SET status = 'pending', redeemed_by_user_id = NULL, redeeming_at_unix = NULL, updated_at = ? WHERE id = ? AND status = 'redeeming'",
		now, handoffID,
	)
}

func safeStagingKey(key string) bool {
	clean := path.Clean(key)
	return key != "" && clean == key && !path.IsAbs(clean) &&
		clean != "." && clean != ".." && !strings.HasPrefix(clean, "../")
}

func deliveryMethod(kind, format string) (string, string) {
	switch {
	case kind == "audio" || strings.Contains("|mp3|m4a|wav|flac|ogg|aac|opus|", "|"+format+"|"):
		return "sendAudio", "audio"
	case kind == "video" || strings.Contains("|mp4|m4v|mov|webm|", "|"+format+"|"):
		return "sendVideo", "video"
	default:
		return "sendDocument", "document"
	}
}

func deliveredFileIDs(result messageResult) (string, string) {
	if result.Audio != nil {
		return result.Audio.FileID, result.Audio.FileUniqueID
	}
	if result.Video != nil {
		return result.Video.FileID, result.Video.FileUniqueID
	}
	if result.Document != nil {
		return result.Document.FileID, result.Document.FileUniqueID
	}
	return "", ""
}
