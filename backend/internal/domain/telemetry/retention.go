package telemetry

import (
	"fmt"
	"time"
)

const (
	DefaultRetentionDays = 7
	MaxRetentionDays     = 30
)

// Expired reports whether ts is older than the retention window.
func Expired(ts, now time.Time, window time.Duration) bool {
	if window <= 0 {
		window = time.Duration(DefaultRetentionDays) * 24 * time.Hour
	}
	return ts.Before(now.Add(-window))
}

// NormalizeRetentionDays applies the local lab default and maximum.
func NormalizeRetentionDays(days int) (int, error) {
	if days == 0 {
		return DefaultRetentionDays, nil
	}
	if days < 0 || days > MaxRetentionDays {
		return 0, fmt.Errorf("retention days must be 1..%d", MaxRetentionDays)
	}
	return days, nil
}
