package usecases_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/repocontract"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/telemetry"
)

var infraAt = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

func infraIngest(t *testing.T, store ports.TelemetryStore, maxSeries int) (*usecases.TelemetryIngest, string) {
	t.Helper()
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), &mutableClock{now: infraAt}, &credIDs{})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "collector"})
	if err != nil {
		t.Fatal(err)
	}
	return usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{MaxSeries: maxSeries, Retries: 1}), issued.Token
}

func hostRec(name string) ports.Record {
	// Bound to another owner on purpose: ingest must rebind it.
	return repocontract.InfraRecord("someone-else", "system.memory.limit", map[string]string{"host.name": name}, nil, time.Time{}, infraAt, 1)
}

func appRec(name string) ports.Record {
	r := hostRec(name)
	r.Infra, r.Body, r.ServiceName = nil, "app."+name, "api"
	return r
}

func storedInfra(t *testing.T, s ports.InfraStore) []ports.InfraEntry {
	t.Helper()
	got, err := s.InfraResources(context.Background(), "owner-a", ports.InfraFilter{From: infraAt.Add(-time.Hour), To: infraAt, Limit: 2000})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestInfraIngestBindsOwner(t *testing.T) {
	store := memory.NewTelemetryRepository()
	uc, tok := infraIngest(t, store, 100)
	if err := uc.Ingest(context.Background(), tok, "", []ports.Record{hostRec("h1")}); err != nil {
		t.Fatal(err)
	}
	want := repocontract.InfraRecord("owner-a", "system.memory.limit", map[string]string{"host.name": "h1"}, nil, time.Time{}, infraAt, 1)
	if got := storedInfra(t, store); len(got) != 1 || got[0].Resource.ID != want.Infra.Resource.ID {
		t.Fatalf("%#v", got)
	}
}

func TestInfraIngestBudgets(t *testing.T) {
	ctx := context.Background()
	many := func(n int, f func(i int) ports.Record) []ports.Record {
		out := make([]ports.Record, n)
		for i := range out {
			out[i] = f(i)
		}
		return out
	}
	hosts := func(i int) ports.Record { return hostRec(fmt.Sprint("h", i)) }
	disks := func(i int) ports.Record {
		return repocontract.InfraRecord("x", "system.disk.io_time", map[string]string{"host.name": "h"}, map[string]string{"device": fmt.Sprint("d", i)}, infraAt.Add(-time.Hour), infraAt, 1)
	}
	for name, c := range map[string]struct {
		total, limit int
		f            func(int) ports.Record
	}{"series": {4, 2, hosts}, "resources": {10000, 1000, hosts}, "dimensions": {1000, 32, disks}} {
		t.Run(name, func(t *testing.T) {
			store := memory.NewTelemetryRepository()
			uc, tok := infraIngest(t, store, c.total)
			if err := uc.Ingest(ctx, tok, "", many(c.limit, c.f)); err != nil {
				t.Fatal(err)
			}
			before := len(storedInfra(t, store))
			if err := uc.Ingest(ctx, tok, "", []ports.Record{appRec("mixed"), c.f(c.limit)}); !errors.Is(err, telemetry.ErrDenied) {
				t.Fatalf("err=%v", err)
			}
			if len(storedInfra(t, store)) != before || uc.Snapshot().Accepted != uint64(c.limit) {
				t.Fatal("denied batch stored")
			}
			if err := uc.Ingest(ctx, tok, "", []ports.Record{appRec("ok")}); err != nil {
				t.Fatalf("application series refused: %v", err)
			}
		})
	}
}

func TestInfraIngestReleasesBudgetsOnFailure(t *testing.T) {
	ctx := context.Background()
	store := &failAfterWriteStore{inner: memory.NewTelemetryRepository(), failAt: 1}
	uc, tok := infraIngest(t, store, 4)
	if err := uc.Ingest(ctx, tok, "", []ports.Record{hostRec("a"), hostRec("b")}); err == nil {
		t.Fatal("write should fail")
	}
	store.failAt = 0
	// The total budget refuses this batch after the infrastructure claim.
	if err := uc.Ingest(ctx, tok, "", []ports.Record{hostRec("c"), hostRec("d"), appRec("1"), appRec("2"), appRec("3")}); !errors.Is(err, telemetry.ErrDenied) {
		t.Fatalf("err=%v", err)
	}
	if err := uc.Ingest(ctx, tok, "", []ports.Record{hostRec("e"), hostRec("f"), appRec("1"), appRec("2")}); err != nil {
		t.Fatalf("budget leaked: %v", err)
	}
}
