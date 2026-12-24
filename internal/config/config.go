package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Port         string
	DatabaseURL  string
	DBMaxConns   int32
	RedisAddr    string
	KafkaBrokers []string
	KafkaTopic   string
}

func Load() (Config, error) {
	maxConns, err := strconv.ParseInt(env("DB_MAX_CONNS", "25"), 10, 32)
	if err != nil || maxConns < 1 {
		return Config{}, errors.New("DB_MAX_CONNS must be a positive integer")
	}
	c := Config{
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
