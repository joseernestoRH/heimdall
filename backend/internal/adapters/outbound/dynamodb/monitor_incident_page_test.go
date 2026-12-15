package dynamodb

import (
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

func TestAssembleMonitorIncidentPage_LEKShortOfLimitIsNotComplete(t *testing.T) {
	t.Parallel()
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	// Fewer than limit+1 records (here: 2 of limit 10) with a non-empty
	// LastEvaluatedKey must not be treated as a complete window.
	page := []incident.Incident{
		{ID: "a", MonitorID: "m1", OpenedAt: to.Add(-2 * time.Hour), State: incident.StateOpen},
		{ID: "b", MonitorID: "m1", OpenedAt: to.Add(-3 * time.Hour), State: incident.StateOpen},
	}
	got := assembleMonitorIncidentPage("m1", from, to, 10, nil, page, true)
	if got.WindowExhausted {
		t.Fatal("expected window not exhausted")
	}
	if got.FilledLimit {
		t.Fatal("expected limit not filled")
	}
	if !got.NeedsMorePages {
		t.Fatal("expected NeedsMorePages when LastEvaluatedKey is set under the caller limit")
	}
	if len(got.Items) != 2 {
		t.Fatalf("items=%d want 2", len(got.Items))
	}
}

func TestAssembleMonitorIncidentPage_FilledLimitUsesLastConsumedKey(t *testing.T) {
	t.Parallel()
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	page := []incident.Incident{
		{ID: "a", MonitorID: "m1", OpenedAt: to.Add(-1 * time.Hour), State: incident.StateOpen},
		{ID: "b", MonitorID: "m1", OpenedAt: to.Add(-2 * time.Hour), State: incident.StateOpen},
		{ID: "c", MonitorID: "m1", OpenedAt: to.Add(-3 * time.Hour), State: incident.StateOpen},
	}
	got := assembleMonitorIncidentPage("m1", from, to, 2, nil, page, true)
	if !got.FilledLimit {
		t.Fatal("expected FilledLimit")
	}
	if got.NextCursor == "" {
		t.Fatal("expected resumable cursor on last consumed key")
	}
	if len(got.Items) != 2 || got.Items[1].ID != "b" {
		t.Fatalf("unexpected items %#v", got.Items)
	}
	wantSK := incident.SortKey(page[1].OpenedAt, page[1].ID)
	decoded, err := decodeMonitorIncidentCursor(got.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.SK != wantSK {
		t.Fatalf("cursor SK=%q want %q", decoded.SK, wantSK)
	}
}

func TestAssembleMonitorIncidentPage_EmptyLEKIsComplete(t *testing.T) {
	t.Parallel()
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	page := []incident.Incident{
		{ID: "a", MonitorID: "m1", OpenedAt: to.Add(-1 * time.Hour), State: incident.StateOpen},
	}
	got := assembleMonitorIncidentPage("m1", from, to, 10, nil, page, false)
	if got.NeedsMorePages || got.FilledLimit || got.WindowExhausted {
		t.Fatalf("unexpected flags %#v", got)
	}
	if len(got.Items) != 1 {
		t.Fatalf("items=%d", len(got.Items))
	}
}

func TestAssembleMonitorIncidentPage_ResolvedBeforeFromIsSkippedNotExhausted(t *testing.T) {
	t.Parallel()
	from := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	to := from.Add(12 * time.Hour)
	resolved := from.Add(-time.Hour)
	page := []incident.Incident{
		{ID: "open", MonitorID: "m1", OpenedAt: from.Add(time.Hour), State: incident.StateOpen},
		{ID: "old", MonitorID: "m1", OpenedAt: from.Add(-2 * time.Hour), ResolvedAt: &resolved, State: incident.StateResolved},
	}
	got := assembleMonitorIncidentPage("m1", from, to, 10, nil, page, true)
	if got.WindowExhausted {
		t.Fatal("resolved-before-from must not claim window exhaustion when overlaps are possible")
	}
	if !got.NeedsMorePages {
		t.Fatal("expected NeedsMorePages when LastEvaluatedKey remains")
	}
	if len(got.Items) != 1 || got.Items[0].ID != "open" {
		t.Fatalf("items=%#v", got.Items)
	}
}
