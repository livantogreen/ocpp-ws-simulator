package audit

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// A row is identified by station + message id + action + the CALL's time:
// message ids can repeat (1.6 counters restart), the CALL time can't.
// The NOT EXISTS makes a retried batch harmless.
const insertCall = `
INSERT INTO ocpp_audit_logs
  (station_id, ocpp_version, direction, message_type_id, message_id,
   action_name, sub_action_or_state, evse_id, connector_id,
   request_payload, created_at, updated_at)
SELECT $1::varchar, $2::varchar, $3::varchar, 2, $4::varchar, $5::varchar,
       $6::varchar, $7::smallint, $8::smallint, $9::jsonb,
       $10::timestamptz, $10::timestamptz
WHERE NOT EXISTS (
  SELECT 1 FROM ocpp_audit_logs
  WHERE station_id = $1 AND message_id = $4 AND action_name = $5
    AND created_at = $10::timestamptz)`

// Update the CALL's row with the reply; if the CALL event was lost (queue
// overflow, signed out) insert the reply as its own row instead.
const applyReply = `
WITH upd AS (
  UPDATE ocpp_audit_logs
  SET message_type_id = $4::smallint, response_status = $5::varchar,
      response_payload = $6::jsonb, updated_at = $7::timestamptz
  WHERE id = (
    SELECT id FROM ocpp_audit_logs
    WHERE station_id = $1 AND message_id = $2 AND action_name = $3
      AND created_at = $8::timestamptz
    ORDER BY id DESC LIMIT 1)
  RETURNING id)
INSERT INTO ocpp_audit_logs
  (station_id, ocpp_version, direction, message_type_id, message_id,
   action_name, sub_action_or_state, evse_id, connector_id,
   response_status, response_payload, created_at, updated_at)
SELECT $1::varchar, $9::varchar, $10::varchar, $4::smallint, $2::varchar, $3::varchar,
       $11::varchar, $12::smallint, $13::smallint,
       $5::varchar, $6::jsonb, $8::timestamptz, $7::timestamptz
WHERE NOT EXISTS (SELECT 1 FROM upd)`

type Store struct {
	pool *pgxpool.Pool
}

func NewStore(ctx context.Context, url string, maxConns int32) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse database config: %w", err)
	}
	cfg.MaxConns = maxConns
	cfg.MaxConnLifetime = time.Hour
	cfg.MaxConnIdleTime = 10 * time.Minute
	cfg.HealthCheckPeriod = time.Minute
	pool, err := pgxpool.NewWithConfig(ctx, cfg) // lazy: does not connect yet
	if err != nil {
		return nil, err
	}
	return &Store{pool: pool}, nil
}

func (s *Store) Close() { s.pool.Close() }

func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// Write stores a batch atomically and in order.
func (s *Store) Write(ctx context.Context, events []Event) error {
	b := &pgx.Batch{}
	for i := range events {
		e := &events[i]
		if e.Kind == "call" {
			b.Queue(insertCall, e.StationID, e.OCPPVersion, e.Direction, e.MessageID,
				e.ActionName, e.SubActionState, e.EvseID, e.ConnectorID,
				payloadJSON(e.RequestPayload), e.created)
		} else {
			b.Queue(applyReply, e.StationID, e.MessageID, e.ActionName,
				int16(e.MessageTypeID), e.ResponseStatus, payloadJSON(e.ResponsePayload),
				e.updated, e.created, e.OCPPVersion, e.Direction,
				e.SubActionState, e.EvseID, e.ConnectorID)
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	br := tx.SendBatch(ctx, b)
	for range events {
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return err
		}
	}
	if err := br.Close(); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// IsTransient reports errors worth retrying: the DB is unreachable or
// shutting down. Anything else (bad data, missing table) would fail the same
// way on every retry.
func IsTransient(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) {
		return true
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		c := pe.Code
		return strings.HasPrefix(c, "08") || strings.HasPrefix(c, "57P") || c == "53300"
	}
	// Connection failures surfaced by pgconn (dial, closed pool, ...).
	var ce *pgconn.ConnectError
	if errors.As(err, &ce) {
		return true
	}
	return pgconn.SafeToRetry(err) || strings.Contains(strings.ToLower(err.Error()), "closed")
}
