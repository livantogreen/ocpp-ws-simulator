package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/rohittiwari-dev/ocpp-ws-simulator/backend/internal/audit"
	"github.com/rohittiwari-dev/ocpp-ws-simulator/backend/internal/auth"
	"github.com/rohittiwari-dev/ocpp-ws-simulator/backend/internal/config"
	"github.com/rohittiwari-dev/ocpp-ws-simulator/backend/internal/server"
)

func main() {
	// `server -healthcheck` probes the local /healthz (distroless has no curl).
	if len(os.Args) > 1 && os.Args[1] == "-healthcheck" {
		addr := os.Getenv("ADDR")
		if addr == "" {
			addr = ":8080"
		}
		c := http.Client{Timeout: 2 * time.Second}
		res, err := c.Get("http://127.0.0.1" + addr[strings.LastIndex(addr, ":"):] + "/healthz")
		if err != nil || res.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	authSvc, generated := auth.New(cfg.AuthEnabled, cfg.MasterUsername, cfg.MasterPassword,
		cfg.SessionSecret, cfg.SessionTTL, cfg.CookieSecure)
	if cfg.AuthEnabled {
		if generated {
			log.Warn("SESSION_SECRET not set: using a random one, sessions reset on restart")
		}
		if cfg.MasterUsername == "" || cfg.MasterPassword == "" {
			log.Warn("auth enabled but MASTER_USERNAME/MASTER_PASSWORD missing: nobody can sign in")
		}
	}

	ah := &audit.Handler{Authenticated: authSvc.Authenticated, Log: log}
	deps := server.Deps{Auth: authSvc, Audit: ah, Log: log}

	if cfg.DBEnabled {
		store, err := audit.NewStore(ctx, cfg.DatabaseURL, cfg.DBMaxConns)
		if err != nil {
			return err
		}
		defer store.Close()
		ah.Store = store
		deps.Ping = store.Ping
		log.Info("audit logging enabled")
	} else {
		log.Info("audit logging disabled")
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           server.New(deps),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 16,
	}

	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.Addr, "auth", cfg.AuthEnabled)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("shutting down")
		sctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		return srv.Shutdown(sctx)
	}
	return nil
}
