package telegram

import (
	"crypto/subtle"
	"net/http"

	tg "github.com/jooya98/tg-bot/backend/internal/telegram"
	"github.com/jooya98/tg-bot/backend/services"
	"go.laravel.com/web"
)

func Offset(r *web.Request) *web.Response {
	cfg := services.From(r)
	if cfg.InternalToken == "" {
		return web.Abort(http.StatusServiceUnavailable)
	}
	provided := r.Header.Get("X-TgBot-Internal-Token")
	if len(provided) != len(cfg.InternalToken) ||
		subtle.ConstantTimeCompare([]byte(provided), []byte(cfg.InternalToken)) != 1 {
		return web.Abort(http.StatusUnauthorized)
	}
	botKey := r.PathValue("bot")
	if botKey != "requester" && botKey != "delivery" {
		return web.Abort(http.StatusNotFound)
	}
	offset, err := tg.NextOffset(r, botKey)
	if err != nil {
		return web.Abort(http.StatusInternalServerError)
	}
	return web.JSON(map[string]int64{"next_offset": offset})
}
