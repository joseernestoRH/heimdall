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
	ScheduledAt   time.Time
	Outcome       Outcome
	StatusCode    *int
	Duration      time.Duration
	FailureReason FailureReason
	CheckedAt     time.Time
	ExpiresAt     time.Time
}

// StableID returns an idempotent check ID for a monitor + scheduled due instant.
func StableID(monitorID string, scheduledAt time.Time) string {
	return strings.TrimSpace(monitorID) + ":" + scheduledAt.UTC().Format(timeLayout)
}

// NewRecord builds a validated persisted check from a probe Result.
func NewRecord(monitorID string, scheduledAt time.Time, res Result, retention time.Duration) (Record, error) {
	monitorID = strings.TrimSpace(monitorID)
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
		ID:            StableID(monitorID, scheduledAt),
		MonitorID:     monitorID,
		ScheduledAt:   scheduledAt.UTC(),
		Outcome:       res.Outcome,
		StatusCode:    res.StatusCode,
		Duration:      res.Duration,
		FailureReason: res.FailureReason,
		CheckedAt:     checkedAt,
		ExpiresAt:     checkedAt.Add(retention),
	}, nil
}
