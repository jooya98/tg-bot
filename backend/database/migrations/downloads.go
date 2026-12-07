package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createDownloadAndHandoffTables(ctx context.Context) error {
	if err := schema.Create(ctx, "download_jobs", func(table *schema.Blueprint) {
		table.ID()
		table.BigInteger("requester_user_id")
		table.BigInteger("requester_chat_id")
		table.BigInteger("requester_message_id").Nullable()
		table.String("status").Length(24).Default("queued")
		table.LongText("source_url_ciphertext")
		table.String("source_host").Length(255)
		table.String("requested_format").Length(24).Default("auto")
		table.Integer("max_height").Nullable()
		table.ForeignID("media_representation_id").Nullable().Constrained().NullOnDelete()
		table.String("error_code").Length(80).Nullable()
		table.Integer("attempts").Unsigned().Default(0)
		table.BigInteger("created_at_unix").Unsigned().Index()
		table.BigInteger("started_at_unix").Unsigned().Nullable()
		table.BigInteger("completed_at_unix").Unsigned().Nullable()
		table.Timestamps()
		table.Index("status", "created_at_unix")
		table.Index("requester_user_id", "status")
	}); err != nil {
		return err
	}

	return schema.Create(ctx, "handoffs", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("download_job_id").Constrained().CascadeOnDelete()
		table.String("token_hash").Length(64).Unique()
		table.BigInteger("requested_by_user_id")
		table.BigInteger("redeemed_by_user_id").Nullable()
		table.String("status").Length(24).Default("pending")
		table.BigInteger("expires_at_unix").Unsigned().Index()
		table.BigInteger("redeemed_at_unix").Unsigned().Nullable()
		table.Timestamps()
		table.Index("download_job_id", "status")
	})
}
