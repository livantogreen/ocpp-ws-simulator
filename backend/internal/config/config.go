// Package config loads the backend configuration from environment variables.
package config

import (
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr            string
	LogLevel        slog.Level
	ShutdownTimeout time.Duration

	// Auth
	AuthEnabled    bool
	MasterUsername string
	MasterPassword string
	SessionSecret  string // empty => generated at startup
	SessionTTL     time.Duration
	CookieSecure   string // "auto" | "true" | "false"

	// Database (audit log)
	DBEnabled   bool
	DatabaseURL string
	DBMaxConns  int32
}

func Load() (*Config, error) {
	c := &Config{
		Addr:            env("ADDR", ":"+env("API_PORT", "8080")),
		ShutdownTimeout: 20 * time.Second,
		AuthEnabled:     os.Getenv("ALLOW_AUTH") == "true",
		MasterUsername:  os.Getenv("MASTER_USERNAME"),
		MasterPassword:  os.Getenv("MASTER_PASSWORD"),
		SessionSecret:   os.Getenv("SESSION_SECRET"),
		SessionTTL:      10 * 24 * time.Hour,
		CookieSecure:    strings.ToLower(env("COOKIE_SECURE", "auto")),
	}

	if err := c.LogLevel.UnmarshalText([]byte(env("LOG_LEVEL", "info"))); err != nil {
		return nil, fmt.Errorf("invalid LOG_LEVEL: %w", err)
	}
	if c.CookieSecure != "auto" && c.CookieSecure != "true" && c.CookieSecure != "false" {
		return nil, fmt.Errorf("COOKIE_SECURE must be auto, true or false")
	}

	n, err := strconv.Atoi(env("DB_MAX_CONNS", "10"))
	if err != nil || n < 1 {
		return nil, fmt.Errorf("DB_MAX_CONNS must be a positive integer")
	}
	c.DBMaxConns = int32(n)

	host := os.Getenv("POSTGRES_HOST")
	c.DBEnabled = host != "" && os.Getenv("DB_LOGGING") != "false"
	if c.DBEnabled {
		port := env("POSTGRES_PORT", "5432")
		if _, err := strconv.Atoi(port); err != nil {
			return nil, fmt.Errorf("invalid POSTGRES_PORT %q", port)
		}
		u := url.URL{
			Scheme: "postgres",
			User:   url.UserPassword(os.Getenv("POSTGRES_USER"), os.Getenv("POSTGRES_PASSWORD")),
			Host:   host + ":" + port,
			Path:   "/" + os.Getenv("POSTGRES_DB"),
		}
		q := url.Values{}
		q.Set("sslmode", env("POSTGRES_SSLMODE", "disable"))
		q.Set("connect_timeout", "5")
		u.RawQuery = q.Encode()
		c.DatabaseURL = u.String()
	}
	return c, nil
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
