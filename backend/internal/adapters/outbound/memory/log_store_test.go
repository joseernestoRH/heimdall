package memory

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/repocontract"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

func TestLogStoreContract(t *testing.T) {
	repocontract.RunLogStore(t, NewTelemetryRepository())
}

func TestMemoryScanLogsStopsWhenCancelled(t *testing.T) {
	store := NewTelemetryRepository()
	now := time.Now().UTC()
	if err := store.Write(context.Background(), ports.Record{
		OwnerID: "owner-a", Signal: "log", ServiceName: "checkout", Timestamp: now, Body: strings.Repeat("a", 8<<10),
	}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := store.ScanLogs(ctx, "owner-a", now.Add(-time.Minute), now.Add(time.Minute), func(ports.Record) error {
		t.Fatal("cancelled scan visited a log")
		return nil
	}); err == nil {
		t.Fatal("cancelled scan succeeded")
	}
}
