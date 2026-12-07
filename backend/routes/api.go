package routes

import (
	"github.com/jooya98/tg-bot/backend/handlers/telegram"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

func API(route *routing.Router, _ *config.Config) {
	route.Get("/version", version)
	route.Post("/internal/telegram/{bot}", telegram.Receive)
	route.Get("/internal/telegram/{bot}/offset", telegram.Offset)
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{
		"application": "tgBot",
		"laravel":     laravel.Version,
	})
}
