package telegram

import (
	"crypto/subtle"
	"net/http"

	tg "github.com/jooya98/tg-bot/backend/internal/telegram"
	"github.com/jooya98/tg-bot/backend/services"
	"go.laravel.com/web"
)

func Receive(r *web.Request) *web.Response {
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

	var update tg.Update
	if err := r.JSONInto(&update); err != nil || update.UpdateID <= 0 {
		return web.Abort(http.StatusBadRequest)
	}

	if err := tg.ProcessUpdate(r, botKey, update); err != nil {
		return web.JSON(map[string]string{"status": "retry"}).
			WithStatus(http.StatusInternalServerError)
	}

	return web.JSON(map[string]any{"ok": true, "update_id": update.UpdateID})
}
