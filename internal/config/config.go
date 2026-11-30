package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/javidrasouli/cloud-capacity-api/internal/logger"
)

type Config struct {
	HTTPAddr           string
	DatabaseURL        string
	Seed               bool
	SweepInterval      time.Duration
	SweepLimit         int
	IdempotencyTTL     time.Duration
	HoldTTLOverride    time.Duration
	RequestTimeout     time.Duration
	SweepTimeout       time.Duration
	ShutdownTimeout    time.Duration
	ServiceName        string
	ServiceVersion     string
	Environment        string
	OTLPEndpoint       string
	Log                logger.Config
	WalletServiceURL   string
	ResourceServiceURL string
	RedisURL           string
	DependencyTimeout  time.Duration
	DependencyAttempts int
	DependencyBackoff  time.Duration

	ProvisionInterval      time.Duration
	ProvisionBatchSize     int
	ProvisionTimeout       time.Duration
	ProvisionLeaseDuration time.Duration
	ProvisionRetryInitial  time.Duration
	ProvisionRetryMax      time.Duration

	ReconciliationEnabled   bool
	ReconciliationDailyTime string
	ReconciliationInterval  time.Duration
	ReconciliationBatchSize int
	ReconciliationTimeout   time.Duration
}

func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:                env("HTTP_ADDR", ":8080"),
		DatabaseURL:             os.Getenv("DATABASE_URL"),
		Seed:                    true,
		ServiceName:             env("SERVICE_NAME", "cloud-capacity-api"),
		ServiceVersion:          env("SERVICE_VERSION", "dev"),
		Environment:             env("DEPLOYMENT_ENVIRONMENT", "development"),
		OTLPEndpoint:            strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")),
		WalletServiceURL:        strings.TrimSpace(os.Getenv("WALLET_SERVICE_URL")),
		ResourceServiceURL:      strings.TrimSpace(os.Getenv("RESOURCE_SERVICE_URL")),
		RedisURL:                strings.TrimSpace(os.Getenv("REDIS_URL")),
		ReconciliationEnabled:   true,
		ReconciliationDailyTime: env("RECONCILIATION_DAILY_TIME", "00:00"),
	}
	var err error
	if cfg.Seed, err = boolean("SEED", true); err != nil {
		return Config{}, err
	}
	if cfg.ReconciliationEnabled, err = boolean("RECONCILIATION_ENABLED", true); err != nil {
		return Config{}, err
	}
	if cfg.SweepInterval, err = duration("SWEEP_INTERVAL", time.Second, true); err != nil {
		return Config{}, err
	}
	if cfg.SweepLimit, err = positiveInt("SWEEP_LIMIT", 100, 1000); err != nil {
		return Config{}, err
	}
	if cfg.IdempotencyTTL, err = duration("IDEMPOTENCY_TTL", 24*time.Hour, true); err != nil {
		return Config{}, err
	}
	if cfg.HoldTTLOverride, err = duration("HOLD_TTL_OVERRIDE", 0, false); err != nil {
		return Config{}, err
	}
	if cfg.RequestTimeout, err = duration("HTTP_REQUEST_TIMEOUT", 10*time.Second, true); err != nil {
		return Config{}, err
	}
	if cfg.SweepTimeout, err = duration("SWEEP_REQUEST_TIMEOUT", 30*time.Second, true); err != nil {
		return Config{}, err
	}
	if cfg.ShutdownTimeout, err = duration("SHUTDOWN_TIMEOUT", 10*time.Second, true); err != nil {
		return Config{}, err
	}
	if cfg.DependencyTimeout, err = duration("DEPENDENCY_TIMEOUT", 2*time.Second, true); err != nil {
		return Config{}, err
	}
	if cfg.DependencyBackoff, err = duration("DEPENDENCY_RETRY_BACKOFF", 50*time.Millisecond, true); err != nil {
		return Config{}, err
	}
	if cfg.DependencyAttempts, err = positiveInt("DEPENDENCY_RETRY_ATTEMPTS", 3, 10); err != nil {
		return Config{}, err
	}
	if cfg.ProvisionInterval, err = duration("PROVISION_INTERVAL", time.Second, true); err != nil {
		return Config{}, err
	}
	if cfg.ProvisionTimeout, err = duration("PROVISION_TIMEOUT", 15*time.Second, true); err != nil {
		return Config{}, err
	}
	if cfg.ProvisionLeaseDuration, err = duration("PROVISION_LEASE_DURATION", 60*time.Second, true); err != nil {
		return Config{}, err
	}
	if cfg.ProvisionRetryInitial, err = duration("PROVISION_RETRY_INITIAL_BACKOFF", 5*time.Second, true); err != nil {
		return Config{}, err
	}
	if cfg.ProvisionRetryMax, err = duration("PROVISION_RETRY_MAX_BACKOFF", 5*time.Minute, true); err != nil {
		return Config{}, err
	}
	if cfg.ProvisionBatchSize, err = positiveInt("PROVISION_BATCH_SIZE", 20, 500); err != nil {
		return Config{}, err
	}
	if cfg.ReconciliationInterval, err = nonNegativeDuration("RECONCILIATION_INTERVAL", 0); err != nil {
		return Config{}, err
	}
	if cfg.ReconciliationTimeout, err = duration("RECONCILIATION_TIMEOUT", 5*time.Second, true); err != nil {
		return Config{}, err
	}
	if cfg.ReconciliationBatchSize, err = positiveInt("RECONCILIATION_BATCH_SIZE", 100, 1000); err != nil {
		return Config{}, err
	}
	if err := validateDailyTime(cfg.ReconciliationDailyTime); err != nil {
		return Config{}, err
	}
	if cfg.ProvisionLeaseDuration <= cfg.ProvisionTimeout {
		return Config{}, errors.New("PROVISION_LEASE_DURATION must be greater than PROVISION_TIMEOUT")
	}
	if cfg.ProvisionRetryMax < cfg.ProvisionRetryInitial {
		return Config{}, errors.New("PROVISION_RETRY_MAX_BACKOFF must be >= PROVISION_RETRY_INITIAL_BACKOFF")
	}
	for key, rawURL := range map[string]string{"WALLET_SERVICE_URL": cfg.WalletServiceURL, "RESOURCE_SERVICE_URL": cfg.ResourceServiceURL} {
		if rawURL == "" {
			continue
		}
		parsed, parseErr := url.Parse(rawURL)
		if parseErr != nil || parsed.Scheme == "" || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return Config{}, fmt.Errorf("%s must be an HTTP or HTTPS URL", key)
		}
	}
	if cfg.RedisURL != "" {
		parsed, parseErr := url.Parse(cfg.RedisURL)
		if parseErr != nil || parsed.Host == "" || (parsed.Scheme != "redis" && parsed.Scheme != "rediss") {
			return Config{}, errors.New("REDIS_URL must be a redis or rediss URL")
		}
	}
	level := strings.ToUpper(env("LOG_LEVEL", "INFO"))
	switch level {
	case "DEBUG", "INFO", "WARN", "ERROR":
	default:
		return Config{}, fmt.Errorf("LOG_LEVEL: unknown level %s", level)
	}
	format := strings.ToLower(env("LOG_FORMAT", "json"))
	if format != "json" && format != "console" {
		return Config{}, errors.New("LOG_FORMAT must be json or console")
	}
	cfg.Log = logger.Config{
		LogLevel:   level,
		LogFormat:  format,
		LogFile:    os.Getenv("LOG_FILE"),
		MaxSize:    100,
		MaxBackups: 5,
		MaxAge:     30,
		Compress:   true,
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	return cfg, nil
}

func validateDailyTime(value string) error {
	if len(value) != 5 || value[2] != ':' {
		return errors.New("RECONCILIATION_DAILY_TIME must be HH:MM UTC")
	}
	hour, hourErr := strconv.Atoi(value[:2])
	minute, minuteErr := strconv.Atoi(value[3:])
	if hourErr != nil || minuteErr != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 ||
		value[0] < '0' || value[0] > '9' || value[1] < '0' || value[1] > '9' ||
		value[3] < '0' || value[3] > '9' || value[4] < '0' || value[4] > '9' {
		return errors.New("RECONCILIATION_DAILY_TIME must be HH:MM UTC")
	}
	return nil
}

func boolean(key string, fallback bool) (bool, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s must be a boolean: %w", key, err)
	}
	return value, nil
}

func nonNegativeDuration(key string, fallback time.Duration) (time.Duration, error) {
	value, err := duration(key, fallback, false)
	if err != nil {
		return 0, err
	}
	if value < 0 {
		return 0, fmt.Errorf("%s must be non-negative", key)
	}
	return value, nil
}

func positiveInt(key string, fallback, max int) (int, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 || value > max {
		return 0, fmt.Errorf("%s must be between 1 and %d", key, max)
	}
	return value, nil
}

func duration(key string, fallback time.Duration, positive bool) (time.Duration, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	value, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", key, err)
	}
	if positive && value <= 0 {
		return 0, fmt.Errorf("%s must be positive", key)
	}
	return value, nil
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
