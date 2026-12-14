package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 10 * time.Second
	writeTimeout      = 10 * time.Second
	idleTimeout       = 60 * time.Second // keep-alive между запросами

	shutdownTimeout  = 10 * time.Second
	dbConnectTimeout = 10 * time.Second
)

// Типы хранилища.
const (
	storageMemory   = "memory"
	storagePostgres = "postgres"
)

// Ошибки конфигурации.
var (
	errInvalidPort         = errors.New("invalid PORT: must be a number from 1 to 65535")
	errDatabaseURLRequired = errors.New("DATABASE_URL is required when STORAGE=postgres")
	errInvalidStorage      = errors.New("invalid STORAGE: must be memory or postgres")
)

type config struct {
	Port        string
	Storage     string
	DatabaseURL string
}

func loadConfig() (config, error) {
	cfg := config{
		Port:        envOr("PORT", "8080"),
		Storage:     envOr("STORAGE", storageMemory),
		DatabaseURL: os.Getenv("DATABASE_URL"),
	}

	if p, err := strconv.Atoi(cfg.Port); err != nil || p < 1 || p > 65535 {
		return config{}, fmt.Errorf("%w: got %q", errInvalidPort, cfg.Port)
	}

	switch cfg.Storage {
	case storageMemory:
	case storagePostgres:
		if cfg.DatabaseURL == "" {
			return config{}, errDatabaseURLRequired
		}
	default:
		return config{}, fmt.Errorf("%w: got %q", errInvalidStorage, cfg.Storage)
	}
	return cfg, nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
