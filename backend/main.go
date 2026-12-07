package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"os"

	laravel "go.laravel.com"

	"github.com/jooya98/tg-bot/backend/bootstrap"
	"github.com/jooya98/tg-bot/backend/internal/poller"
	"github.com/jooya98/tg-bot/backend/services"
)

func main() {
	if os.Getenv("APP_MODE") != "api" {
		laravel.Run(bootstrap.Options())
		return
	}

	app, err := laravel.New(bootstrap.Options())
	if err != nil {
		log.Fatal("could not build tgBot API application")
	}
	defer app.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	poller.Start(ctx, services.From(app.Context(ctx)))
	cfg := app.Config()
	address := net.JoinHostPort(cfg.Server.Host, fmt.Sprint(cfg.Server.Port))
	if err := app.Serve(ctx, address); err != nil {
		log.Fatal("tgBot API server stopped with an error")
	}
}
