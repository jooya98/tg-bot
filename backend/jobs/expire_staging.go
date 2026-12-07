package jobs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jooya98/tg-bot/backend/services"
	"go.laravel.com/db"
	"go.laravel.com/queue"
)

type ExpireStaging struct {
	JobID int64
}

func (ExpireStaging) JobOptions() queue.Options {
	return queue.Options{
		Queue:   "media",
		Tries:   3,
		Backoff: []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute},
		Timeout: 2 * time.Minute,
	}
}

func (j ExpireStaging) Handle(ctx context.Context) error {
	if j.JobID <= 0 {
		return errors.New("invalid staging cleanup identifier")
	}
	cfg := services.From(ctx)
	var stagingKey string
	err := db.From(ctx).QueryRowContext(ctx,
		"SELECT r.staging_key FROM download_jobs j JOIN media_representations r ON r.id = j.media_representation_id WHERE j.id = ? LIMIT 1",
		j.JobID,
	).Scan(&stagingKey)
	if err != nil {
		return nil
	}
	if stagingKey == "" || filepath.IsAbs(stagingKey) ||
		filepath.Clean(stagingKey) != stagingKey ||
		stagingKey == "." || stagingKey == ".." ||
		strings.HasPrefix(stagingKey, ".."+string(filepath.Separator)) {
		return errors.New("refusing unsafe staging cleanup path")
	}

	root, err := filepath.Abs(cfg.StagingRoot)
	if err != nil {
		return errors.New("could not resolve staging root for cleanup")
	}
	jobDir := filepath.Join(root, filepath.Dir(filepath.FromSlash(stagingKey)))
	relative, err := filepath.Rel(root, jobDir)
	if err != nil || relative == "." || relative == ".." ||
		strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return errors.New("refusing staging cleanup outside root")
	}
	if err := os.RemoveAll(jobDir); err != nil {
		return errors.New("could not remove expired staging directory")
	}

	now := time.Now().UTC()
	_, _ = db.From(ctx).ExecContext(ctx,
		"UPDATE handoffs SET status = 'expired', updated_at = ? WHERE download_job_id = ? AND status = 'pending'",
		now, j.JobID,
	)
	_, err = db.From(ctx).ExecContext(ctx,
		"UPDATE media_representations SET staging_key = NULL, status = CASE WHEN EXISTS (SELECT 1 FROM telegram_file_cache WHERE representation_id = media_representations.id) THEN 'cached' ELSE 'expired' END, updated_at = ? WHERE id = (SELECT media_representation_id FROM download_jobs WHERE id = ?)",
		now, j.JobID,
	)
	if err != nil {
		return errors.New("could not update expired media staging state")
	}
	_, _ = db.From(ctx).ExecContext(ctx,
		"UPDATE download_jobs SET status = CASE WHEN status = 'staged' THEN 'expired' ELSE status END, updated_at = ? WHERE id = ?",
		now, j.JobID,
	)
	return nil
}
