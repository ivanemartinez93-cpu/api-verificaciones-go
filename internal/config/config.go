package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	Port          string
	DatabaseURL   string
	PoolSize      int32
	LookupTimeout time.Duration
}

func Load() (Config, error) {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, fmt.Errorf("load .env: %w", err)
	}
	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if databaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	port := value("PORT", "8080")
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return Config{}, errors.New("PORT must be between 1 and 65535")
	}
	count, err := strconv.Atoi(value("POOL_SIZE", "8"))
	if err != nil || count < 2 || count > 32 {
		return Config{}, errors.New("POOL_SIZE must be between 2 and 32")
	}
	timeout, err := time.ParseDuration(value("LOOKUP_TIMEOUT", "250ms"))
	if err != nil || timeout < 50*time.Millisecond || timeout > 5*time.Second {
		return Config{}, errors.New("LOOKUP_TIMEOUT must be between 50ms and 5s")
	}
	return Config{Port: port, DatabaseURL: databaseURL, PoolSize: int32(count), LookupTimeout: timeout}, nil
}

func value(name, fallback string) string {
	if text := os.Getenv(name); text != "" {
		return text
	}
	return fallback
}
