package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createTelegramCoreTables(ctx context.Context) error {
	if err := schema.Create(ctx, "telegram_bots", func(table *schema.Blueprint) {
		table.ID()
		table.String("bot_key").Length(32).Unique()
		table.String("role").Length(24)
		table.String("username").Nullable()
		table.Boolean("is_active").Default(true)
		table.BigInteger("last_update_id").Unsigned().Default(0)
		table.Timestamps()
	}); err != nil {
		return err
	}

	return schema.Create(ctx, "telegram_updates", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("bot_id").Constrained().CascadeOnDelete()
		table.BigInteger("update_id").Unsigned()
		table.Timestamp("received_at")
		table.Unique("bot_id", "update_id")
		table.Index("received_at")
	})
}
