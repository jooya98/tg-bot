package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createMediaCatalogTables(ctx context.Context) error {
	if err := schema.Create(ctx, "media_items", func(table *schema.Blueprint) {
		table.ID()
		table.String("canonical_key").Length(64).Unique()
		table.String("title").Nullable()
		table.String("media_kind").Length(24).Default("unknown")
		table.JSON("metadata").Nullable()
		table.Timestamps()
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "media_sources", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("media_item_id").Nullable().Constrained().CascadeOnDelete()
		table.Text("source_url_ciphertext")
		table.String("source_host").Length(255)
		table.String("platform").Length(64).Default("unknown")
		table.String("source_ref").Nullable()
		table.JSON("metadata").Nullable()
		table.Timestamps()
		table.Index("source_host", "platform")
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "media_representations", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("media_item_id").Constrained().CascadeOnDelete()
		table.String("media_kind").Length(24)
		table.String("format").Length(32)
		table.String("quality").Length(32).Nullable()
		table.BigInteger("file_size").Unsigned().Default(0)
		table.String("sha256").Length(64).Nullable().Index()
		table.String("staging_key").Length(512).Nullable()
		table.String("status").Length(24).Default("staged")
		table.JSON("metadata").Nullable()
		table.Timestamps()
		table.Index("media_item_id", "media_kind")
	}); err != nil {
		return err
	}

	return schema.Create(ctx, "telegram_file_cache", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("bot_id").Constrained().CascadeOnDelete()
		table.ForeignID("representation_id").Constrained().CascadeOnDelete()
		table.String("file_kind").Length(24)
		table.Text("file_id")
		table.String("file_unique_id").Length(255).Nullable()
		table.Timestamps()
		table.Unique("bot_id", "representation_id")
		table.Index("file_unique_id")
	})
}
