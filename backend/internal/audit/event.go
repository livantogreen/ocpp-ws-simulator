// Package audit validates OCPP audit events from the browser and stores them
// in the ocpp_audit_logs table.
package audit

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MaxEvents       = 200
	MaxPayloadChars = 256 * 1024
	maxStr          = 64
)

// Event is one audit event: a CALL ("call") or the reply to one ("reply").
type Event struct {
	Kind            string          `json:"kind"`
	StationID       string          `json:"stationId"`
	OCPPVersion     string          `json:"ocppVersion"`
	Direction       string          `json:"direction"`
	MessageID       string          `json:"messageId"`
	ActionName      string          `json:"actionName"`
	SubActionState  *string         `json:"subActionOrState"`
	EvseID          *int            `json:"evseId"`
	ConnectorID     *int            `json:"connectorId"`
	CreatedAt       string          `json:"createdAt"`
	RequestPayload  json.RawMessage `json:"requestPayload"`
	MessageTypeID   int             `json:"messageTypeId"`
	ResponseStatus  *string         `json:"responseStatus"`
	UpdatedAt       string          `json:"updatedAt"`
	ResponsePayload json.RawMessage `json:"responsePayload"`

	created time.Time
	updated time.Time
}

func validStr(s string) bool {
	n := utf8.RuneCountInString(s)
	return n > 0 && n <= maxStr
}

func validOptStr(s *string) bool { return s == nil || validStr(*s) }

func validSmallint(v *int) bool { return v == nil || (*v >= 0 && *v <= 32767) }

func parseTime(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, s)
	return t, err == nil
}

// Validate mirrors the table's CHECK constraints and parses timestamps.
func (e *Event) Validate() error {
	var ok bool
	if !validStr(e.StationID) {
		return errors.New("stationId")
	}
	switch e.OCPPVersion {
	case "1.6-J", "2.0.1", "2.1":
	default:
		return errors.New("ocppVersion")
	}
	if e.Direction != "CS -> CSMS" && e.Direction != "CSMS -> CS" {
		return errors.New("direction")
	}
	if !validStr(e.MessageID) {
		return errors.New("messageId")
	}
	if !validStr(e.ActionName) {
		return errors.New("actionName")
	}
	if !validOptStr(e.SubActionState) || !validSmallint(e.EvseID) || !validSmallint(e.ConnectorID) {
		return errors.New("optional fields")
	}
	if e.created, ok = parseTime(e.CreatedAt); !ok {
		return errors.New("createdAt")
	}
	switch e.Kind {
	case "call":
		return nil
	case "reply":
		if e.MessageTypeID != 2 && e.MessageTypeID != 3 && e.MessageTypeID != 4 {
			return errors.New("messageTypeId")
		}
		if !validOptStr(e.ResponseStatus) {
			return errors.New("responseStatus")
		}
		if e.updated, ok = parseTime(e.UpdatedAt); !ok {
			return errors.New("updatedAt")
		}
		return nil
	}
	return errors.New("kind")
}

// payloadJSON returns a value safe to store as jsonb, or "{}" when the
// payload is absent, too large, or contains a NUL (which jsonb rejects).
func payloadJSON(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return "{}"
	}
	if utf8.RuneCount(raw) > MaxPayloadChars || strings.Contains(string(raw), `\u0000`) {
		return "{}"
	}
	return string(raw)
}
