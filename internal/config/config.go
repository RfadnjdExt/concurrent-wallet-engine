package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port         string
	DatabaseURL  string
	DBMaxConns   int32
	RedisAddr    string
	KafkaBrokers []string
	KafkaTopic   string
	DevAuth      bool
	IdemTTL      time.Duration
}

func Load() (Config, error) {
	maxConns, err := strconv.ParseInt(env("DB_MAX_CONNS", "25"), 10, 32)
	if err != nil || maxConns < 1 {
		return Config{}, errors.New("DB_MAX_CONNS must be a positive integer")
	}
	ttl, err := time.ParseDuration(env("IDEMPOTENCY_TTL", "24h"))
	if err != nil || ttl < time.Minute {
		return Config{}, errors.New("IDEMPOTENCY_TTL must be a duration of at least 1m")
	}
	c := Config{
		DevAuth:      os.Getenv("ENABLE_DEV_AUTH") == "true",
		IdemTTL:      ttl,
		Port:         env("APP_PORT", "8080"),
		DatabaseURL:  os.Getenv("DATABASE_URL"),
		DBMaxConns:   int32(maxConns),
		RedisAddr:    env("REDIS_ADDR", "localhost:6379"),
		KafkaBrokers: strings.Split(env("KAFKA_BROKERS", "localhost:19092"), ","),
		KafkaTopic:   env("KAFKA_TOPIC", "ledger.transactions.v1"),
	}
	if c.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	return c, nil
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
