package telegram

import (
	"context"
	"errors"

	"go.laravel.com/db"
)

func NextOffset(ctx context.Context, botKey string) (int64, error) {
	botID, err := ensureBot(ctx, botKey)
	if err != nil {
		return 0, err
	}
	var last int64
	if err := db.From(ctx).QueryRowContext(ctx,
		"SELECT last_update_id FROM telegram_bots WHERE id = ?", botID,
	).Scan(&last); err != nil {
		return 0, errors.New("could not load Telegram poll offset")
	}
	if last <= 0 {
		return 0, nil
	}
	return last + 1, nil
}
