package audit

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/rohittiwari-dev/ocpp-ws-simulator/backend/internal/httpx"
)

// maxBody bounds a request: up to MaxEvents events with large payloads.
const maxBody = 64 << 20

type Writer interface {
	Write(ctx context.Context, events []Event) error
}

type Handler struct {
	Store         Writer // nil when DB logging is disabled
	Authenticated func(*http.Request) bool
	Log           *slog.Logger
}

// Post handles POST /api/ocpp-audit-logs.
func (h *Handler) Post(w http.ResponseWriter, r *http.Request) {
	if h.Store == nil {
		httpx.JSON(w, http.StatusOK, map[string]bool{"disabled": true})
		return
	}
	if !h.Authenticated(r) {
		httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized"})
		return
	}

	var body struct {
		Events []json.RawMessage `json:"events"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	if err := dec.Decode(&body); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			httpx.JSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "Request too large"})
			return
		}
		body.Events = nil // malformed JSON: nothing to store, like an empty batch
	}
	if len(body.Events) > MaxEvents {
		body.Events = body.Events[:MaxEvents]
	}

	events := make([]Event, 0, len(body.Events))
	for _, raw := range body.Events {
		var e Event
		if json.Unmarshal(raw, &e) == nil && e.Validate() == nil {
			events = append(events, e)
		}
	}
	if len(events) == 0 {
		httpx.JSON(w, http.StatusOK, map[string]int{"stored": 0})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := h.Store.Write(ctx, events); err != nil {
		transient := IsTransient(err)
		h.Log.Error("audit write failed", "request_id", httpx.RequestID(r.Context()),
			"transient", transient, "events", len(events), "error", err)
		// 503 → client keeps the batch and retries; 422 → client drops it.
		status := http.StatusUnprocessableEntity
		if transient {
			status = http.StatusServiceUnavailable
		}
		httpx.JSON(w, status, map[string]string{"error": "Database error"})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]int{"stored": len(events)})
}
