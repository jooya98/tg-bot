package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000001_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000002_create_jobs_table", Run: createJobsTable},
	{Name: "2026_12_07_000001_create_telegram_core_tables", Run: createTelegramCoreTables},
	{Name: "2026_12_07_000002_create_media_catalog_tables", Run: createMediaCatalogTables},
	{Name: "2026_12_07_000003_create_download_and_handoff_tables", Run: createDownloadAndHandoffTables},
}
