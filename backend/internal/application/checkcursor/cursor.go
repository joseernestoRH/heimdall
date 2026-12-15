// Package checkcursor is the shared, versioned codec for check-history page
// cursors. Both check repository adapters and the history use cases use it so
// cursors behave identically across memory and DynamoDB.
//
// A cursor binds the monitor ID, the original From/To boundaries and the last
// consumed sort key. It is base64url-encoded JSON: opaque to clients but NOT
// tamper-proof — there is no cryptographic integrity. Authorization never
// relies on cursor contents; callers must check monitor ownership separately,
// and every decoded field is validated structurally.
package checkcursor

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

const (
	// Version is the only cursor format currently accepted.
	Version = 1
	// MaxEncodedLen bounds accepted cursor strings.
	MaxEncodedLen = 1024
	// TimeLayout is the fixed-width UTC layout shared with persisted sort keys.
	TimeLayout = "2006-01-02T15:04:05.000000000Z"

	maxMonitorIDLen = 256
)

// ErrInvalid is returned for any malformed, unsupported or out-of-range cursor.
var ErrInvalid = errors.New("invalid check cursor")

// Cursor is a decoded page position bound to one query.
type Cursor struct {
	MonitorID string
	From      time.Time
	To        time.Time
	SortKey   string // last consumed sort key: "{scheduledAt}#{checkId}"
	Ascending bool   // page direction; a cursor only resumes the direction it was issued for
}

type wire struct {
	V int    `json:"v"`
	M string `json:"m"`
	F string `json:"f"`
	T string `json:"t"`
	K string `json:"k"`
	A bool   `json:"a,omitempty"`
}

// SortKey returns the persisted sort key for a check.
func SortKey(scheduledAt time.Time, checkID string) string {
	return scheduledAt.UTC().Format(TimeLayout) + "#" + checkID
}

// RangeBounds returns inclusive sort-key bounds for ScheduledAt in [from, to].
// "~" sorts after every character used in check IDs.
func RangeBounds(from, to time.Time) (lo, hi string) {
	return from.UTC().Format(TimeLayout), to.UTC().Format(TimeLayout) + "#~"
}

// SortKeyTime parses the ScheduledAt prefix of a sort key.
func SortKeyTime(sk string) (time.Time, error) {
	at, _, ok := strings.Cut(sk, "#")
	if !ok {
		return time.Time{}, ErrInvalid
	}
	t, err := time.Parse(TimeLayout, at)
	if err != nil {
		return time.Time{}, ErrInvalid
	}
	return t, nil
}

// Encode serializes c. Fields are formatted with TimeLayout (UTC).
func Encode(c Cursor) string {
	raw, _ := json.Marshal(wire{
		V: Version,
		M: c.MonitorID,
		F: c.From.UTC().Format(TimeLayout),
		T: c.To.UTC().Format(TimeLayout),
		K: c.SortKey,
		A: c.Ascending,
	})
	return base64.RawURLEncoding.EncodeToString(raw)
}

// Decode parses and structurally validates a cursor: size, encoding, version,
// timestamps, range ordering, and that the sort key is a stable check ID for
// the bound monitor lying within the bound range.
func Decode(raw string) (Cursor, error) {
	if raw == "" || len(raw) > MaxEncodedLen {
		return Cursor{}, ErrInvalid
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return Cursor{}, ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var w wire
	if err := dec.Decode(&w); err != nil || dec.More() {
		return Cursor{}, ErrInvalid
	}
	if w.V != Version {
		return Cursor{}, ErrInvalid
	}
	if w.M == "" || len(w.M) > maxMonitorIDLen || strings.TrimSpace(w.M) != w.M {
		return Cursor{}, ErrInvalid
	}
	from, err := time.Parse(TimeLayout, w.F)
	if err != nil {
		return Cursor{}, ErrInvalid
	}
	to, err := time.Parse(TimeLayout, w.T)
	if err != nil || from.After(to) {
		return Cursor{}, ErrInvalid
	}
	skTime, err := SortKeyTime(w.K)
	if err != nil {
		return Cursor{}, ErrInvalid
	}
	if w.K != SortKey(skTime, check.StableID(w.M, skTime)) {
		return Cursor{}, ErrInvalid
	}
	lo, hi := RangeBounds(from, to)
	if w.K < lo || w.K > hi {
		return Cursor{}, ErrInvalid
	}
	return Cursor{MonitorID: w.M, From: from, To: to, SortKey: w.K, Ascending: w.A}, nil
}

// Matches reports whether c was issued for this monitor, exact range and direction.
func (c Cursor) Matches(monitorID string, from, to time.Time, ascending bool) bool {
	return c.MonitorID == monitorID &&
		c.From.Equal(truncate(from)) &&
		c.To.Equal(truncate(to)) &&
		c.Ascending == ascending
}

// truncate normalizes t to the precision representable in TimeLayout.
func truncate(t time.Time) time.Time {
	parsed, _ := time.Parse(TimeLayout, t.UTC().Format(TimeLayout))
	return parsed
}
