package check

import (
	"fmt"
	"strings"
	"time"
)

const timeLayout = "2006-01-02T15:04:05.000000000Z"

// Record is a persisted probe outcome for one scheduled attempt.
type Record struct {
	ID            string
	MonitorID     string
	LocationID    string
	ScheduledAt   time.Time
	Outcome       Outcome
	StatusCode    *int
	Duration      time.Duration
	FailureReason FailureReason
	CheckedAt     time.Time
	ExpiresAt     time.Time
}

// StableID returns an idempotent check ID for a monitor + scheduled due instant
// at the legacy public location (backward compatible).
func StableID(monitorID string, scheduledAt time.Time) string {
	return StableIDAt(monitorID, "public", scheduledAt)
}

// StableIDAt includes location. Public keeps the legacy monitor:time form.
func StableIDAt(monitorID, locationID string, scheduledAt time.Time) string {
	monitorID = strings.TrimSpace(monitorID)
	locationID = strings.TrimSpace(locationID)
	if locationID == "" {
		locationID = "public"
	}
	ts := scheduledAt.UTC().Format(timeLayout)
	if locationID == "public" {
		return monitorID + ":" + ts
	}
	return monitorID + ":" + locationID + ":" + ts
}

// NewRecord builds a validated persisted check from a probe Result (public location).
func NewRecord(monitorID string, scheduledAt time.Time, res Result, retention time.Duration) (Record, error) {
	return NewRecordAt(monitorID, "public", scheduledAt, res, retention)
}

// NewRecordAt builds a check for an explicit location identity.
func NewRecordAt(monitorID, locationID string, scheduledAt time.Time, res Result, retention time.Duration) (Record, error) {
	monitorID = strings.TrimSpace(monitorID)
	locationID = strings.TrimSpace(locationID)
	if locationID == "" {
		locationID = "public"
	}
	if monitorID == "" {
		return Record{}, fmt.Errorf("monitor id must not be empty")
	}
	if scheduledAt.IsZero() {
		return Record{}, fmt.Errorf("scheduledAt must be set")
	}
	if retention <= 0 {
		return Record{}, fmt.Errorf("retention must be positive")
	}
	checkedAt := res.CheckedAt.UTC()
	if checkedAt.IsZero() {
		checkedAt = time.Now().UTC()
	}
	return Record{
		ID:            StableIDAt(monitorID, locationID, scheduledAt),
		MonitorID:     monitorID,
		LocationID:    locationID,
		ScheduledAt:   scheduledAt.UTC(),
		Outcome:       res.Outcome,
		StatusCode:    res.StatusCode,
		Duration:      res.Duration,
		FailureReason: res.FailureReason,
		CheckedAt:     checkedAt,
		ExpiresAt:     checkedAt.Add(retention),
	}, nil
}
