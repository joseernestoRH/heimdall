// Package devfixtures seeds clearly labeled synthetic data for local UI
// development, Playwright runs and screenshots. It is enabled only through
// HEIMDALL_DEV_FIXTURES in the isolated local profile enforced by
// config.ValidateDevFixtures (loopback dev auth, memory store, scheduler off).
//
// Monitors use reserved .invalid hostnames and are never probed. Check
// outcomes are synthetic; incidents are not written directly but derived by
// running the real incident evaluator over the seeded checks.
package devfixtures

import (
	"context"
	"fmt"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

const (
	// PrimaryOwner matches the frontend's default development identity.
	PrimaryOwner = "dev-owner"
	// SecondaryOwner exists to demonstrate owner isolation.
	SecondaryOwner = "dev-owner-b"

	maxEvaluateRuns = 100
)

// Minimum in-memory check store capacity for the mixed scenario; smaller
// caps evict fixture history.
const (
	MinChecksPerMonitor = 5_000
	MinChecksTotal      = 50_000
)

// Deps are the ports the seeder writes through.
type Deps struct {
	Monitors  ports.MonitorRepository
	Checks    ports.CheckRepository
	Evaluate  *usecases.EvaluateIncident
	Retention time.Duration
}

// Result summarizes what was seeded.
type Result struct {
	Monitors int
	Checks   int
}

// pattern returns the outcome of the i-th check counted back from now
// (i=0 is the newest).
type pattern func(i int, at time.Time, rng *lcg) check.Result

type fixture struct {
	id, owner, name, path string
	interval              time.Duration
	enabled               bool
	createdAgo            time.Duration
	historyFrom           time.Duration // newest check this long ago
	count                 int
	outcome               pattern
}

// Seed writes the scenario. "empty" seeds nothing (an owner with no
// monitors); "mixed" covers healthy, unhealthy, unknown, pending, paused and
// truncated monitors plus open and resolved incidents.
func Seed(ctx context.Context, scenario string, deps Deps, now time.Time) (Result, error) {
	switch scenario {
	case "empty":
		return Result{}, nil
	case "mixed":
	default:
		return Result{}, fmt.Errorf("unknown dev fixture scenario %q", scenario)
	}
	now = now.UTC().Truncate(time.Second)
	if deps.Retention <= 0 {
		deps.Retention = 7 * 24 * time.Hour
	}
	var res Result
	for _, f := range mixed() {
		if err := seedMonitor(ctx, deps, f, now, &res); err != nil {
			return res, fmt.Errorf("fixture %s: %w", f.id, err)
		}
	}
	return res, nil
}

func seedMonitor(ctx context.Context, deps Deps, f fixture, now time.Time, res *Result) error {
	created := now.Add(-f.createdAgo)
	in := monitor.NewMonitorInput{
		ID: f.id, OwnerID: f.owner, Name: "Fixture: " + f.name,
		URL:      "https://" + f.path + ".fixture.invalid/health",
		Interval: f.interval, Timeout: 5 * time.Second, Enabled: f.enabled,
		CreatedAt: created, UpdatedAt: created, Version: 1,
	}
	if f.enabled {
		in.NextCheckAt = now.Add(f.interval)
	}
	m, err := monitor.NewMonitor(in)
	if err != nil {
		return err
	}
	if err := deps.Monitors.Create(ctx, m); err != nil {
		return err
	}
	res.Monitors++

	rng := &lcg{state: uint64(len(f.id)) * 2654435761}
	newest := now.Add(-f.historyFrom)
	for i := f.count - 1; i >= 0; i-- {
		at := newest.Add(-time.Duration(i) * f.interval)
		r, err := check.NewRecord(f.id, at, f.outcome(i, at, rng), deps.Retention)
		if err != nil {
			return err
		}
		if err := deps.Checks.Put(ctx, r); err != nil {
			return err
		}
		res.Checks++
	}
	if f.count == 0 || deps.Evaluate == nil {
		return nil
	}
	for run := 0; run < maxEvaluateRuns; run++ {
		ev, err := deps.Evaluate.Evaluate(ctx, f.id)
		if err != nil {
			return fmt.Errorf("evaluate incidents: %w", err)
		}
		if ev.Complete {
			return nil
		}
	}
	return fmt.Errorf("incident evaluation did not complete in %d runs", maxEvaluateRuns)
}

func mixed() []fixture {
	day := 24 * time.Hour
	return []fixture{
		{
			// Steady service with one past outage (resolved incident ~6h ago).
			id: "fx-payments", owner: PrimaryOwner, name: "Payments API", path: "payments",
			interval: time.Minute, enabled: true, createdAgo: 3 * day, historyFrom: 20 * time.Second, count: 1440,
			outcome: func(i int, at time.Time, rng *lcg) check.Result {
				if i >= 355 && i < 362 {
					code := 503
					return check.Unhealthy(check.ReasonHTTP5xx, &code, rng.between(40, 90), at)
				}
				return check.Healthy(200, latency(rng, 85, 60, i%180 == 0), at)
			},
		},
		{
			// Failing now: 5xx for the last ~25 minutes (open incident).
			id: "fx-reporting", owner: PrimaryOwner, name: "Reporting API", path: "reporting",
			interval: time.Minute, enabled: true, createdAgo: 5 * day, historyFrom: 35 * time.Second, count: 1440,
			outcome: func(i int, at time.Time, rng *lcg) check.Result {
				if i < 25 {
					code := 502
					return check.Unhealthy(check.ReasonHTTP5xx, &code, rng.between(30, 120), at)
				}
				return check.Healthy(200, latency(rng, 220, 140, i%97 == 0), at)
			},
		},
		{
			// Intermittent timeouts: single failures plus one short incident.
			id: "fx-edge", owner: PrimaryOwner, name: "Edge gateway", path: "edge",
			interval: time.Minute, enabled: true, createdAgo: 10 * day, historyFrom: 50 * time.Second, count: 1440,
			outcome: func(i int, at time.Time, rng *lcg) check.Result {
				if i%41 == 7 || (i >= 180 && i < 184) {
					return check.Unhealthy(check.ReasonTimeout, nil, 5*time.Second, at)
				}
				return check.Healthy(200, latency(rng, 45, 30, i%60 == 0), at)
			},
		},
		{
			// Unknown: the newest checks were all canceled (probe process
			// shutting down), exceeding the bounded status search.
			id: "fx-notifications", owner: PrimaryOwner, name: "Notification API", path: "notifications",
			interval: 30 * time.Second, enabled: true, createdAgo: 4 * day, historyFrom: 10 * time.Second, count: 2600,
			outcome: func(i int, at time.Time, rng *lcg) check.Result {
				if i < 2100 {
					return check.Unhealthy(check.ReasonCanceled, nil, 0, at)
				}
				return check.Healthy(200, latency(rng, 120, 50, false), at)
			},
		},
		{
			// Truncated: 30s interval over 24h exceeds the overview sample budget.
			id: "fx-telemetry", owner: PrimaryOwner, name: "Telemetry ingest", path: "telemetry",
			interval: 30 * time.Second, enabled: true, createdAgo: 2 * day, historyFrom: 5 * time.Second, count: 2880,
			outcome: func(i int, at time.Time, rng *lcg) check.Result {
				if i%113 == 50 {
					code := 429
					return check.Unhealthy(check.ReasonHTTP4xx, &code, rng.between(20, 60), at)
				}
				return check.Healthy(204, latency(rng, 30, 25, i%240 == 0), at)
			},
		},
		{
			// Pending: just created, no checks yet.
			id: "fx-search", owner: PrimaryOwner, name: "Search API", path: "search",
			interval: time.Minute, enabled: true, createdAgo: 2 * time.Minute,
			outcome: nil,
		},
		{
			// Paused with older history.
			id: "fx-billing", owner: PrimaryOwner, name: "Legacy billing", path: "billing",
			interval: 5 * time.Minute, enabled: false, createdAgo: 30 * day, historyFrom: 26 * time.Hour, count: 120,
			outcome: func(i int, at time.Time, rng *lcg) check.Result {
				return check.Healthy(200, latency(rng, 310, 120, false), at)
			},
		},
		{
			// Another owner's failing monitor: must never be visible to PrimaryOwner.
			id: "fx-tenant-b", owner: SecondaryOwner, name: "Other tenant API", path: "tenant-b",
			interval: time.Minute, enabled: true, createdAgo: day, historyFrom: 15 * time.Second, count: 120,
			outcome: func(i int, at time.Time, rng *lcg) check.Result {
				if i < 10 {
					return check.Unhealthy(check.ReasonConnect, nil, 0, at)
				}
				return check.Healthy(200, latency(rng, 60, 20, false), at)
			},
		},
	}
}

// latency returns base + jitter ms, with an occasional spike.
func latency(rng *lcg, baseMs, jitterMs int, spike bool) time.Duration {
	d := rng.between(baseMs, baseMs+jitterMs)
	if spike {
		d += time.Duration(4*baseMs) * time.Millisecond
	}
	return d
}

// lcg is a tiny deterministic generator so fixtures are reproducible.
type lcg struct{ state uint64 }

func (l *lcg) next() uint64 {
	l.state = l.state*6364136223846793005 + 1442695040888963407
	return l.state >> 33
}

func (l *lcg) between(loMs, hiMs int) time.Duration {
	if hiMs <= loMs {
		return time.Duration(loMs) * time.Millisecond
	}
	return time.Duration(loMs+int(l.next()%uint64(hiMs-loMs))) * time.Millisecond
}
