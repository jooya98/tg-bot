package services

import (
	"context"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type Services struct {
	InternalToken        string
	RequesterBotToken    string
	DeliveryBotToken     string
	DeliveryBotUsername  string
	TelegramAPIBaseURL   string
	TelegramForwardURL   string
	StagingRoot          string
	StagingContainerPath string
	PythonBinary         string
	PythonWorkdir        string
	ProcessPath          string
	ConcurrentFragments  int
	DownloadTimeout      time.Duration
	ProcessTimeout       time.Duration
	TelegramSendTimeout  time.Duration
	MaxDownloadBytes     int64
	HandoffTTL           time.Duration
	StagingTTL           time.Duration
	MaxPendingPerUser    int
	MaxPerHourPerUser    int
	MaxGlobalPendingJobs int
	MaxStagingBytes      int64
	PollTimeout          time.Duration
	PollRetry            time.Duration
	HTTPClient           *http.Client
}

func New(env *config.Env, app *laravel.App) Services {
	seconds := func(key string, fallback int) time.Duration {
		return time.Duration(env.Int(key, fallback)) * time.Second
	}
	parseInt64 := func(raw string) (int64, error) {
		return strconv.ParseInt(raw, 10, 64)
	}
	pythonWorkdir := env.String("PYTHON_WORKDIR", "")
	if pythonWorkdir == "" && app != nil {
		pythonWorkdir = filepath.Dir(app.Config().App.BasePath)
	}
	deliveryUsername := strings.TrimPrefix(env.String("DELIVERY_BOT_USERNAME", "YasDL_Robot"), "@")
	if deliveryUsername == "" {
		deliveryUsername = "YasDL_Robot"
	}
	return Services{
		InternalToken:        env.String("INTERNAL_API_TOKEN", ""),
		RequesterBotToken:    env.String("REQUESTER_BOT_TOKEN", ""),
		DeliveryBotToken:     env.String("DELIVERY_BOT_TOKEN", ""),
		DeliveryBotUsername:  strings.TrimPrefix(env.String("DELIVERY_BOT_USERNAME", "YasDL_Robot"), "@"),
		TelegramAPIBaseURL:   strings.TrimRight(env.String("TELEGRAM_API_BASE_URL", "http://telegram-bot-api:8081"), "/"),
		TelegramForwardURL:   strings.TrimRight(env.String("TELEGRAM_UPDATE_FORWARD_URL", "http://127.0.0.1:8080/api/internal/telegram"), "/"),
		StagingRoot:          env.String("STAGING_ROOT", "storage/staging"),
		StagingContainerPath: env.String("STAGING_CONTAINER_PATH", "/data/staging"),
		PythonBinary:         env.String("PYTHON_BINARY", "python3"),
		PythonWorkdir:        pythonWorkdir,
		ProcessPath:          env.String("PROCESS_PATH", "/usr/local/bin:/usr/bin:/bin"),
		ConcurrentFragments:  env.Int("CONCURRENT_FRAGMENTS", 4),
		DownloadTimeout:      seconds("DOWNLOAD_TIMEOUT", 3600),
		ProcessTimeout:       seconds("PROCESS_TIMEOUT_SECONDS", 3900),
		MaxDownloadBytes:     env.Value("MAX_DOWNLOAD_SIZE_BYTES", int64(1_990_000_000), parseInt64),
		HandoffTTL:           time.Duration(env.Int("HANDOFF_TTL_MINUTES", 30)) * time.Minute,
		StagingTTL:           time.Duration(env.Int("STAGING_TTL_MINUTES", 60)) * time.Minute,
		MaxPendingPerUser:    env.Int("MAX_PENDING_JOBS_PER_USER", 2),
		MaxPerHourPerUser:    env.Int("MAX_DOWNLOADS_PER_USER_PER_HOUR", 10),
		MaxGlobalPendingJobs: env.Int("MAX_GLOBAL_PENDING_JOBS", 4),
		MaxStagingBytes:      env.Value("MAX_STAGING_BYTES", int64(3_000_000_000), parseInt64),
		PollTimeout:          seconds("BOT_POLL_TIMEOUT_SECONDS", 25),
		PollRetry:            seconds("BOT_POLL_RETRY_SECONDS", 3),
		HTTPClient:           &http.Client{Timeout: 45 * time.Second},
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
