// Package server wires routes and dependencies into an http.Handler.
package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/rohittiwari-dev/ocpp-ws-simulator/backend/internal/audit"
	"github.com/rohittiwari-dev/ocpp-ws-simulator/backend/internal/auth"
	"github.com/rohittiwari-dev/ocpp-ws-simulator/backend/internal/httpx"
)

type Deps struct {
	Auth  *auth.Service
	Audit *audit.Handler
	// Ping checks the database; nil when DB logging is disabled.
	Ping func(context.Context) error
	Log  *slog.Logger
}

func New(d Deps) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if d.Ping != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			defer cancel()
			if err := d.Ping(ctx); err != nil {
				httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"status": "database unavailable"})
				return
			}
		}
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "ready"})
	})

	mux.HandleFunc("POST /api/auth", d.Auth.Login)
	mux.HandleFunc("DELETE /api/auth", d.Auth.Logout)
	mux.HandleFunc("GET /api/auth/check", d.Auth.Check)
	mux.HandleFunc("POST /api/ocpp-audit-logs", d.Audit.Post)

	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusNotFound, map[string]string{"error": "Not found"})
	})

	return httpx.Chain(mux, d.Log)
}
