package telemetry

import (
	"testing"
	"time"
)

func TestExpiredHonorsRetentionWindow(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	window := 7 * 24 * time.Hour
	if Expired(now.Add(-8*24*time.Hour), now, window) != true {
		t.Fatal("old record must expire")
	}
	if Expired(now.Add(-6*24*time.Hour), now, window) {
		t.Fatal("in-window record must remain")
	}
}

func TestExpiredHonorsShortFixtureWindow(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	window := 2 * time.Second
	if !Expired(now.Add(-3*time.Second), now, window) {
		t.Fatal("fixture-old record must expire")
	}
	if Expired(now.Add(-time.Second), now, window) {
		t.Fatal("in-window fixture record must remain")
	}
}

func TestNormalizeRetentionDays(t *testing.T) {
	days, err := NormalizeRetentionDays(0)
	if err != nil || days != DefaultRetentionDays {
		t.Fatalf("days=%d err=%v", days, err)
	}
	if _, err := NormalizeRetentionDays(31); err == nil {
		t.Fatal("expected max rejection")
	}
}
