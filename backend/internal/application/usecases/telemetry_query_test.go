package usecases_test

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
)

func TestTelemetryQueryIsOwnerScoped(t *testing.T) {
	store := memory.NewTelemetryRepository()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	_ = store.Write(context.Background(), ports.Record{OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: "tr", SpanID: "s1", Timestamp: now})
	_ = store.Write(context.Background(), ports.Record{OwnerID: "owner-a", Signal: "log", ServiceName: "checkout", TraceID: "tr", SpanID: "s1", Timestamp: now, Body: "ok"})
	query := usecases.NewTelemetryQuery(store, 1000)
	got, err := query.GetTrace(context.Background(), "owner-a", "tr")
	if err != nil || len(got.Spans) != 1 {
		t.Fatalf("trace=%#v err=%v", got, err)
	}
	if _, err := query.GetTrace(context.Background(), "owner-b", "tr"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("foreign query err=%v", err)
	}
	signals, err := query.ListSignals(context.Background(), "owner-a", "tr")
	if err != nil || len(signals) != 1 {
		t.Fatalf("signals=%#v err=%v", signals, err)
	}
}

func TestTelemetryQueryCapsSpanRetrievalAtOneThousand(t *testing.T) {
	store := memory.NewTelemetryRepository()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 1001; i++ {
		_ = store.Write(context.Background(), ports.Record{
			OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: "wide",
			SpanID: "s" + strconv.Itoa(i), Timestamp: now.Add(time.Duration(i) * time.Millisecond),
		})
	}
	query := usecases.NewTelemetryQuery(store, 0)
	got, err := query.GetTrace(context.Background(), "owner-a", "wide")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Spans) != 1000 {
		t.Fatalf("spans=%d", len(got.Spans))
	}
}
