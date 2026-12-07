package bootstrap

import (
	"github.com/jooya98/tg-bot/backend/database/migrations"
	"github.com/jooya98/tg-bot/backend/jobs"
	"github.com/jooya98/tg-bot/backend/routes"
	"github.com/jooya98/tg-bot/backend/services"
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/mysql"
	"go.laravel.com/db/sqlite"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			API:       routes.API,
			APIPrefix: "/api",
			Health:    "/up",
		},
		Drivers: []db.Driver{
			mysql.Driver,
			sqlite.Driver,
		},
		Migrations: migrations.All,
		Jobs:       jobs.All,
		Services:   laravel.BuildServices(services.New),
	}
}
