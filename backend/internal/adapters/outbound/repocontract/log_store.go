package repocontract

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

// LogBackend is a telemetry store that also serves log search.
type LogBackend interface {
	ports.TelemetryStore
	ports.LogStore
}

// RunLogStore exercises owner isolation, window scans and expiry for log stores.
func RunLogStore(t *testing.T, store LogBackend) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	run := strconv.FormatInt(time.Now().UnixNano(), 36)
	owner, other := uniqueID(t, "log-a-"+run), uniqueID(t, "log-b-"+run)
	from, to := now.Add(-10*time.Minute), now
	traceID := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	write := func(who, service, body, trace, span string, at time.Time, severity string) {
		t.Helper()
		if err := store.Write(ctx, ports.Record{
			OwnerID: who, Signal: "log", ServiceName: service, ServiceNamespace: "shop", Environment: "prod",
			TraceID: trace, SpanID: span, Timestamp: at, Body: body, SeverityText: severity, SeverityNumber: 9,
			Attributes: map[string]string{"note": body},
		}); err != nil {
			t.Fatal(err)
		}
	}
	write(owner, "checkout", "ok", traceID, "01", now.Add(-time.Minute), "INFO")
	write(owner, "checkout", "fail", traceID, "01", now.Add(-30*time.Second), "ERROR")
	write(owner, "billing", "ok", "", "", now.Add(-20*time.Second), "INFO")
	write(other, "checkout", "secret-of-other", traceID, "01", now.Add(-time.Minute), "ERROR")
	write(owner, "checkout", "old", "", "", now.Add(-2*time.Hour), "INFO")
	if err := store.Write(ctx, ports.Record{
		OwnerID: owner, Signal: "span", ServiceName: "checkout", TraceID: traceID, SpanID: "01",
		Timestamp: now.Add(-time.Minute), Body: "GET /checkout",
	}); err != nil {
		t.Fatal(err)
	}

	t.Run("scan stays inside the owner and window", func(t *testing.T) {
		count, err := store.CountLogs(ctx, owner, from, to)
		if err != nil || count != 3 {
			t.Fatalf("count=%d err=%v", count, err)
		}
		var bodies []string
		if err := store.ScanLogs(ctx, owner, from, to, func(rec ports.Record) error {
			if rec.OwnerID != owner || rec.Signal != "log" {
				t.Fatalf("scanned %#v", rec)
			}
			bodies = append(bodies, rec.Body)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if len(bodies) != 3 {
			t.Fatalf("bodies=%v", bodies)
		}
		for _, body := range bodies {
			if body == "secret-of-other" || body == "old" {
				t.Fatalf("leaked body %q in %v", body, bodies)
			}
		}
		if _, err := store.CountLogs(ctx, "", from, to); err == nil {
			t.Fatal("count without owner succeeded")
		}
	})

	t.Run("trace existence is owner scoped", func(t *testing.T) {
		ok, err := store.HasTrace(ctx, owner, traceID)
		if err != nil || !ok {
			t.Fatalf("owner trace ok=%v err=%v", ok, err)
		}
		ok, err = store.HasTrace(ctx, owner, "ffffffffffffffffffffffffffffffff")
		if err != nil || ok {
			t.Fatalf("missing trace ok=%v err=%v", ok, err)
		}
		ok, err = store.HasTrace(ctx, other+"-none", traceID)
		if err != nil || ok {
			t.Fatalf("foreign missing ok=%v err=%v", ok, err)
		}
	})

	t.Run("expiry hides logs outside the retention window", func(t *testing.T) {
		removed, err := store.Expire(ctx, owner, now.Add(-time.Hour))
		if err != nil || removed < 1 {
			t.Fatalf("expire removed=%d err=%v", removed, err)
		}
		count, err := store.CountLogs(ctx, owner, now.Add(-3*time.Hour), now)
		if err != nil || count != 3 {
			t.Fatalf("after expire count=%d err=%v", count, err)
		}
	})
}
