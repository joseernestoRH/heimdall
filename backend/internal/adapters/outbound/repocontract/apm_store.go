package repocontract

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
)

// APMBackend is a telemetry store that also serves APM queries.
type APMBackend interface {
	ports.TelemetryStore
	ports.APMStore
}

const durationName = "http.server.request.duration"

// RunAPMStore exercises owner isolation, ordering, filters and failure behavior
// shared by APM store adapters.
func RunAPMStore(t *testing.T, store APMBackend) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	// A persistent store keeps the rows of earlier runs, so owners are per run.
	run := strconv.FormatInt(time.Now().UnixNano(), 36)
	owner, other := uniqueID(t, "apm-a-"+run), uniqueID(t, "apm-b-"+run)

	// Names with quoting characters must be treated as data.
	odd := apm.Service{Namespace: `sh'op`, Name: `check\out),('x`, Environment: "dev"}
	plain := apm.Service{Name: "billing"}
	last := apm.Service{Namespace: "zeta", Name: "cart", Environment: "prod"}

	point := func(who string, svc apm.Service, series string, start, at time.Time, count uint64) ports.Record {
		return ports.Record{
			OwnerID: who, Signal: "metric", ServiceName: svc.Name, ServiceNamespace: svc.Namespace, Environment: svc.Environment,
			Timestamp: at, Body: durationName, MetricValue: 1.5, HasMetricValue: true,
			Attributes: map[string]string{"http.route": "/a"},
			Metric: &ports.MetricData{
				SeriesID: series, SourceID: "source-" + series, Type: apm.TypeHistogram, Temporality: apm.Cumulative,
				Unit: "s", StartTime: start, Count: count, Sum: 1.5, HasSum: true,
				Bounds: []float64{0.1, 1}, Counts: []uint64{count, 0, 0}, State: apm.PointOK,
			},
		}
	}
	start := now.Add(-time.Hour)
	sumMetric := point(owner, odd, "sum-series", start, now, 1)
	sumMetric.Metric.Type = apm.TypeSum
	exponential := point(owner, odd, "exp-series", start, now, 1)
	exponential.Metric.Type = apm.TypeExponentialHistogram
	noStart := point(owner, odd, "s2", time.Time{}, now.Add(-30*time.Second), 3)
	legacy := ports.Record{OwnerID: owner, Signal: "metric", ServiceName: "legacy", Timestamp: now, Body: durationName, MetricValue: 2, HasMetricValue: true}
	span := ports.Record{OwnerID: owner, Signal: "span", ServiceName: last.Name, ServiceNamespace: last.Namespace, Environment: last.Environment,
		Timestamp: now, TraceID: "trace-" + owner, SpanID: "01", Body: "GET /a"}

	if err := store.WriteBatch(ctx, []ports.Record{
		point(owner, odd, "s2", start, now, 9), point(owner, odd, "s1", start, now, 7),
		point(owner, odd, "s1", start, now.Add(-time.Minute), 4), noStart, sumMetric, exponential,
		point(owner, plain, "s3", start, now, 2), legacy, span,
		point(owner, plain, "old", start, now.Add(-2*time.Hour), 1),
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteBatch(ctx, []ports.Record{point(other, odd, "s1", start, now, 100)}); err != nil {
		t.Fatal(err)
	}

	from, to := now.Add(-10*time.Minute), now
	t.Run("unidentified records", func(t *testing.T) {
		who, otherWho := owner+"-anon", other+"-anon"
		long := strings.Repeat("n", 256)
		records := []ports.Record{
			{OwnerID: who, Signal: "span", Timestamp: now, TraceID: "anon-span", SpanID: "01", Body: "GET /a"},
			{OwnerID: who, Signal: "log", Timestamp: now, Body: "ready"},
			point(who, apm.Service{}, "anon-metric", start, now, 3),
			point(who, plain, "named", start, now, 4),
			point(who, apm.Service{Name: long}, "long", start, now, 5),
			{OwnerID: who, Signal: "span", Timestamp: now.Add(-2 * time.Hour), TraceID: "old-anon", SpanID: "02", Body: "GET /old"},
			{OwnerID: otherWho, Signal: "span", Timestamp: now, TraceID: "other-anon", SpanID: "03", Body: "GET /b"},
		}
		if err := store.WriteBatch(ctx, records); err != nil {
			t.Fatal(err)
		}
		got, err := store.CountUnidentified(ctx, who, from, to)
		if err != nil || got != 3 {
			t.Fatalf("unidentified=%d err=%v", got, err)
		}
		listed, err := store.ListServices(ctx, who, from, to, apm.Service{}, 10)
		if err != nil || !reflect.DeepEqual(listed, []apm.Service{plain}) {
			t.Fatalf("listed=%#v err=%v", listed, err)
		}
		foreign, err := store.CountUnidentified(ctx, otherWho, from, to)
		if err != nil || foreign != 1 {
			t.Fatalf("foreign=%d err=%v", foreign, err)
		}
		none, err := store.CountUnidentified(ctx, who, now.Add(-24*time.Hour), now.Add(-3*time.Hour))
		if err != nil || none != 0 {
			t.Fatalf("outside=%d err=%v", none, err)
		}
	})

	t.Run("list services", func(t *testing.T) {
		got, err := store.ListServices(ctx, owner, from, to, apm.Service{}, 10)
		want := []apm.Service{plain, {Name: "legacy"}, odd, last}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("services=%#v err=%v want %#v", got, err, want)
		}
		page, err := store.ListServices(ctx, owner, from, to, plain, 2)
		if err != nil || !reflect.DeepEqual(page, want[1:3]) {
			t.Fatalf("page=%#v err=%v", page, err)
		}
		foreign, err := store.ListServices(ctx, other, from, to, apm.Service{}, 10)
		if err != nil || !reflect.DeepEqual(foreign, []apm.Service{odd}) {
			t.Fatalf("other=%#v err=%v", foreign, err)
		}
		old, err := store.ListServices(ctx, owner, now.Add(-24*time.Hour), now.Add(-time.Hour), apm.Service{}, 10)
		if err != nil || !reflect.DeepEqual(old, []apm.Service{plain}) {
			t.Fatalf("old window=%#v err=%v", old, err)
		}
	})

	t.Run("spans", func(t *testing.T) {
		who, intruder := owner+"-spans", other+"-spans"
		svc := apm.Service{Namespace: `sh'op`, Name: `pay\),('x`, Environment: "dev"}
		at := now.Add(-time.Minute)
		span := func(who, trace, id, kind, name string, start time.Time, length time.Duration) ports.Record {
			data := &ports.SpanData{Kind: kind, Status: apm.SpanError, ParentID: "p1"}
			if length > 0 {
				data.End = start.Add(length)
			}
			return ports.Record{
				OwnerID: who, Signal: "span", ServiceName: svc.Name, ServiceNamespace: svc.Namespace, Environment: svc.Environment,
				Timestamp: start, TraceID: trace, SpanID: id, Body: name, Sanitized: true, Span: data,
				Attributes: map[string]string{"http.route": "/pay", "http.request.method": "GET", "db.query.text": "secret"},
			}
		}
		legacy := span(who, `t'1`, "s3", "", "legacy", at.Add(2*time.Second), 0)
		legacy.Span, legacy.Sanitized = nil, false
		if err := store.WriteBatch(ctx, []ports.Record{
			span(who, `t'1`, "s2", apm.KindClient, "child", at.Add(time.Second), time.Millisecond),
			span(who, `t'1`, "s1", apm.KindServer, "root", at, time.Second),
			span(who, `t'1`, "s1", apm.KindServer, "root", at, time.Second),
			legacy,
			span(who, "t2", "s9", apm.KindServer, "outside", now.Add(-time.Hour), time.Second),
		}); err != nil {
			t.Fatal(err)
		}
		if err := store.WriteBatch(ctx, []ports.Record{span(intruder, `t'1`, "s1", apm.KindServer, "foreign", at, time.Second)}); err != nil {
			t.Fatal(err)
		}

		got, err := store.TraceSpans(ctx, who, `t'1`, 10)
		if err != nil || len(got) != 3 {
			t.Fatalf("spans=%#v err=%v", got, err)
		}
		want := apm.Span{TraceID: `t'1`, SpanID: "s1", ParentID: "p1", Service: svc, Name: "root", Kind: apm.KindServer,
			Status: apm.SpanError, Start: at, End: at.Add(time.Second), Sanitized: true}
		if !reflect.DeepEqual(got[0], want) || got[1].SpanID != "s2" || got[2].SpanID != "s3" || !got[2].End.IsZero() ||
			got[2].Status != apm.SpanUnset || got[2].Sanitized {
			t.Fatalf("spans=%#v", got)
		}
		if limited, err := store.TraceSpans(ctx, who, `t'1`, 2); err != nil || len(limited) != 2 || limited[1].SpanID != "s2" {
			t.Fatalf("limited=%#v err=%v", limited, err)
		}

		filter := ports.SpanFilter{Service: svc, From: now.Add(-10 * time.Minute), To: now}
		var servers []apm.Span
		if err := store.ScanServerSpans(ctx, who, filter, func(s apm.Span) error { servers = append(servers, s); return nil }); err != nil {
			t.Fatal(err)
		}
		if len(servers) < 1 {
			t.Fatal("no server span")
		}
		for _, s := range servers {
			if s.SpanID != "s1" || s.Name != "root" || !reflect.DeepEqual(s.Attributes, map[string]string{"http.route": "/pay", "http.request.method": "GET"}) {
				t.Fatalf("server span=%#v", s)
			}
		}

		stop := errors.New("stop")
		if err := store.ScanServerSpans(ctx, who, filter, func(apm.Span) error { return stop }); !errors.Is(err, stop) {
			t.Fatalf("visit error=%v", err)
		}
		if _, err := store.TraceSpans(ctx, "", `t'1`, 10); err == nil {
			t.Fatal("trace without owner succeeded")
		}
		if err := store.ScanServerSpans(ctx, "", filter, func(apm.Span) error { return nil }); err == nil {
			t.Fatal("span scan without owner succeeded")
		}
		if got, err := store.TraceSpans(ctx, owner+"-nobody", `t'1`, 10); err != nil || len(got) != 0 {
			t.Fatalf("foreign trace=%#v err=%v", got, err)
		}
	})

	t.Run("views", func(t *testing.T) {
		who := owner + "-views"
		svc := apm.Service{Namespace: "shop", Name: "views", Environment: "dev"}
		at := now.Add(-time.Minute)
		span := func(id, kind string, sanitized bool, attrs map[string]string, exceptions []apm.Exception) ports.Record {
			return ports.Record{
				OwnerID: who, Signal: "span", ServiceName: svc.Name, ServiceNamespace: svc.Namespace, Environment: svc.Environment,
				Timestamp: at, TraceID: "trace-" + id, SpanID: id, Body: "SELECT orders", Sanitized: sanitized, Attributes: attrs,
				Span: &ports.SpanData{Kind: kind, Status: apm.SpanError, End: at.Add(time.Second), Exceptions: exceptions},
			}
		}
		raised := []apm.Exception{{Type: "E", Message: `it's "quoted" \ and ?`, Stack: "E\n\tat a.B.c(B.java:1)\n"}, {Type: "F"}}
		database := map[string]string{"db.system.name": "postgresql", "db.query.text": "SELECT ?", "db.namespace": "private"}
		gauge := func(name, state string, offset time.Duration, value float64) ports.Record {
			return ports.Record{
				OwnerID: who, Signal: "metric", ServiceName: svc.Name, ServiceNamespace: svc.Namespace, Environment: svc.Environment,
				Timestamp: at.Add(offset), Body: name, MetricValue: value, HasMetricValue: true,
				Attributes: map[string]string{"jvm.memory.type": "heap", "pool": "eden", "service.instance.id": "i-1", "host.name": "private"},
				Metric:     &ports.MetricData{SeriesID: name, SourceID: "src", Type: apm.TypeGauge, Unit: "By", State: apm.PointState(state)},
			}
		}
		if err := store.WriteBatch(ctx, []ports.Record{
			span("server", apm.KindServer, true, nil, raised),
			func() ports.Record { // older, so it is scanned last
				older := span("older", apm.KindServer, true, nil, []apm.Exception{{Type: "O"}})
				older.Timestamp = at.Add(-time.Minute)
				return older
			}(),
			span("db", apm.KindClient, true, database, nil),
			span("legacy-db", apm.KindClient, false, database, nil),
			span("plain", apm.KindClient, true, map[string]string{"http.route": "/a"}, nil),
			gauge("jvm.memory.used", "ok", 0, 7),
			gauge("jvm.memory.used", "no_recorded_value", time.Second, 0),
			gauge("queue.depth", "ok", 0, 9),
		}); err != nil {
			t.Fatal(err)
		}

		filter := ports.SpanFilter{Service: svc, From: now.Add(-10 * time.Minute), To: now}
		runtime := ports.RuntimeFilter{Service: svc, Prefixes: apm.RuntimePrefixes(), From: filter.From, To: now}
		var exceptions, calls []apm.Span
		var points []apm.RuntimePoint
		collect := func(who string) {
			t.Helper()
			exceptions, calls, points = nil, nil, nil
			if err := store.ScanExceptionSpans(ctx, who, filter, func(s apm.Span) error { exceptions = append(exceptions, s); return nil }); err != nil {
				t.Fatal(err)
			}
			if err := store.ScanDatabaseSpans(ctx, who, filter, func(s apm.Span) error { calls = append(calls, s); return nil }); err != nil {
				t.Fatal(err)
			}
			if err := store.ScanRuntimePoints(ctx, who, runtime, func(p apm.RuntimePoint) error { points = append(points, p); return nil }); err != nil {
				t.Fatal(err)
			}
		}
		collect(who)
		if len(exceptions) != 2 || exceptions[1].SpanID != "older" || exceptions[0].SpanID != "server" || !reflect.DeepEqual(exceptions[0].Exceptions, raised) {
			t.Fatalf("exceptions=%#v", exceptions)
		}
		if len(calls) != 1 || calls[0].SpanID != "db" || calls[0].Name != "SELECT orders" || !calls[0].Sanitized ||
			!reflect.DeepEqual(calls[0].Attributes, map[string]string{"db.system.name": "postgresql", "db.query.text": "SELECT ?"}) {
			t.Fatalf("database=%#v", calls)
		}
		if len(points) != 1 || points[0].Name != "jvm.memory.used" || points[0].Value != 7 || points[0].Unit != "By" ||
			points[0].Attributes["jvm.memory.type"] != "heap" || points[0].Attributes["pool"] != "eden" || points[0].Attributes["service.instance.id"] != "i-1" || !points[0].Time.Equal(at) {
			t.Fatalf("points=%#v", points)
		}
		collect(owner + "-nobody")
		if len(exceptions)+len(calls)+len(points) != 0 {
			t.Fatalf("foreign data: %d %d %d", len(exceptions), len(calls), len(points))
		}
		if err := store.ScanExceptionSpans(ctx, "", filter, func(apm.Span) error { return nil }); err == nil {
			t.Fatal("exception scan without owner succeeded")
		}
		if err := store.ScanDatabaseSpans(ctx, "", filter, func(apm.Span) error { return nil }); err == nil {
			t.Fatal("database scan without owner succeeded")
		}
		if err := store.ScanRuntimePoints(ctx, "", runtime, func(apm.RuntimePoint) error { return nil }); err == nil {
			t.Fatal("runtime scan without owner succeeded")
		}
	})

	t.Run("long identities", func(t *testing.T) {
		long := strings.Repeat("\\'", apm.MaxIdentityBytes/2)
		services := make([]apm.Service, 100)
		records := make([]ports.Record, 0, len(services)+1)
		who := owner + "-long"
		for i := range services {
			name := fmt.Sprintf("%03d", i) + long[:apm.MaxIdentityBytes-3]
			services[i] = apm.Service{Namespace: long, Name: name, Environment: long}
			records = append(records, point(who, services[i], fmt.Sprintf("long-%03d", i), start, now, 1))
		}
		tooLong := apm.Service{Name: strings.Repeat("z", apm.MaxIdentityBytes+1)}
		records = append(records, point(who, tooLong, "too-long", start, now, 1))
		if err := store.WriteBatch(ctx, records); err != nil {
			t.Fatal(err)
		}
		listed, err := store.ListServices(ctx, who, now.Add(-time.Minute), now, apm.Service{}, 200)
		if err != nil || !reflect.DeepEqual(listed, services) {
			t.Fatalf("listed=%d err=%v", len(listed), err)
		}
		got, err := store.MetricSeries(ctx, who, ports.APMFilter{Services: services, Metrics: []string{durationName}, From: now.Add(-time.Minute), To: now}, 200)
		if err != nil || len(got) != len(services) {
			t.Fatalf("series=%d err=%v", len(got), err)
		}
	})

	t.Run("service exists only for its owner", func(t *testing.T) {
		for _, tc := range []struct {
			owner   string
			service apm.Service
			want    bool
		}{
			{owner, odd, true}, {owner, last, true}, {other, last, false}, {owner, apm.Service{Name: "nope"}, false},
			{owner, apm.Service{Name: odd.Name}, false},
		} {
			got, err := store.ServiceExists(ctx, tc.owner, tc.service)
			if err != nil || got != tc.want {
				t.Fatalf("exists(%+v)=%t err=%v want %t", tc.service, got, err, tc.want)
			}
		}
	})

	filter := ports.APMFilter{Services: []apm.Service{odd}, Metrics: []string{durationName}, From: from, To: to}
	t.Run("metric series", func(t *testing.T) {
		got, err := store.MetricSeries(ctx, owner, filter, 10)
		if err != nil {
			t.Fatal(err)
		}
		counts := map[string]int{}
		for _, s := range got {
			counts[s.ID] = s.Points
			if s.Service != odd || s.Metric != durationName || s.Unit != "s" || s.Attributes["http.route"] != "/a" || s.SourceID != "source-"+s.ID ||
				!s.Latest.Equal(now) {
				t.Fatalf("series=%#v", s)
			}
		}
		if !reflect.DeepEqual(counts, map[string]int{"s1": 2, "s2": 2, "exp-series": 1}) {
			t.Fatalf("counts=%v", counts)
		}
		limited, err := store.MetricSeries(ctx, owner, filter, 2)
		if err != nil || len(limited) != 2 {
			t.Fatalf("limited=%d err=%v", len(limited), err)
		}
		byService, err := store.SeriesCounts(ctx, owner, filter)
		if err != nil || byService[odd] != 3 {
			t.Fatalf("counts=%v err=%v", byService, err)
		}
		foreign, err := store.SeriesCounts(ctx, other, filter)
		if err != nil || foreign[odd] != 1 {
			t.Fatalf("foreign counts=%v err=%v", foreign, err)
		}
	})

	t.Run("scan order and values", func(t *testing.T) {
		var got []apm.Point
		err := store.ScanPoints(ctx, owner, filter, func(p apm.Point) error { got = append(got, p); return nil })
		if err != nil {
			t.Fatal(err)
		}
		order := make([]string, 0, len(got))
		for _, p := range got {
			order = append(order, p.SeriesID)
		}
		if !reflect.DeepEqual(order, []string{"s1", "s1", "s2", "s2"}) {
			t.Fatalf("order=%v", order)
		}
		first := apm.Point{SeriesID: "s1", Start: start, Time: now.Add(-time.Minute), Temporality: apm.Cumulative,
			Count: 4, Bounds: []float64{0.1, 1}, Counts: []uint64{4, 0, 0}, State: apm.PointOK}
		if !reflect.DeepEqual(got[0], first) {
			t.Fatalf("point=%#v want %#v", got[0], first)
		}
		if !got[2].Start.IsZero() || got[2].Count != 3 {
			t.Fatalf("a missing start sorts first and stays zero: %#v", got[2])
		}
	})

	// Two producers can share a series: each stream must arrive whole.
	t.Run("scan keeps the points of one start together", func(t *testing.T) {
		who := owner + "-streams"
		early, late := start, start.Add(time.Minute)
		if err := store.WriteBatch(ctx, []ports.Record{
			point(who, odd, "x", late, now.Add(-3*time.Minute), 1), point(who, odd, "x", early, now.Add(-2*time.Minute), 2),
			point(who, odd, "x", late, now.Add(-time.Minute), 3), point(who, odd, "x", early, now, 4),
		}); err != nil {
			t.Fatal(err)
		}
		var counts []uint64
		if err := store.ScanPoints(ctx, who, filter, func(p apm.Point) error { counts = append(counts, p.Count); return nil }); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(counts, []uint64{2, 4, 1, 3}) {
			t.Fatalf("counts=%v", counts)
		}
	})

	t.Run("failures", func(t *testing.T) {
		stop := errors.New("stop")
		visits := 0
		err := store.ScanPoints(ctx, owner, filter, func(apm.Point) error { visits++; return stop })
		if !errors.Is(err, stop) || visits != 1 {
			t.Fatalf("visit error=%v visits=%d", err, visits)
		}
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if err := store.ScanPoints(cancelled, owner, filter, func(apm.Point) error { return nil }); err == nil {
			t.Fatal("cancelled scan succeeded")
		}
		if _, err := store.MetricSeries(cancelled, owner, filter, 10); err == nil {
			t.Fatal("cancelled series query succeeded")
		}
		if _, err := store.ListServices(ctx, "", from, to, apm.Service{}, 10); err == nil {
			t.Fatal("list without owner succeeded")
		}
		if _, err := store.CountUnidentified(ctx, "", from, to); err == nil {
			t.Fatal("unidentified count without owner succeeded")
		}
		if _, err := store.ServiceExists(ctx, "", odd); err == nil {
			t.Fatal("exists without owner succeeded")
		}
		if _, err := store.MetricSeries(ctx, "", filter, 10); err == nil {
			t.Fatal("series without owner succeeded")
		}
		if _, err := store.SeriesCounts(ctx, "", filter); err == nil {
			t.Fatal("series counts without owner succeeded")
		}
		if _, err := store.SeriesCounts(cancelled, owner, filter); err == nil {
			t.Fatal("cancelled series counts succeeded")
		}
		if err := store.ScanPoints(ctx, "", filter, func(apm.Point) error { return nil }); err == nil {
			t.Fatal("scan without owner succeeded")
		}
	})

	t.Run("trace rows stay inside the owner", func(t *testing.T) {
		who := owner + "-trace"
		traceID := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		at := now.Add(-time.Minute)
		write := func(ownerID, spanID, parent, service string) {
			t.Helper()
			if err := store.Write(ctx, ports.Record{
				OwnerID: ownerID, Signal: "span", ServiceName: service, TraceID: traceID, SpanID: spanID,
				Timestamp: at, Body: spanID, Sanitized: true,
				Attributes: map[string]string{"peer.service": "payments", "db.query.text": "SELECT 1"},
				Span:       &ports.SpanData{ParentID: parent, Kind: apm.KindServer, Status: apm.SpanOK, End: at.Add(time.Millisecond)},
			}); err != nil {
				t.Fatal(err)
			}
		}
		write(who, "01", "", "checkout")
		write(who, "02", "01", "payments")
		write(who+"-other", "01", "", "checkout")
		rows, err := store.TraceRows(ctx, who, traceID, 10)
		if err != nil || len(rows) != 2 || rows[1].ParentID != "01" || rows[0].Attributes["peer.service"] != "payments" || rows[0].Attributes["db.query.text"] != "" {
			t.Fatalf("rows=%+v err=%v", rows, err)
		}
		var scanned int
		if err := store.ScanTraceSpans(ctx, who, ports.TraceScanFilter{From: at.Add(-time.Second), To: at.Add(time.Second), AnyService: true}, func(apm.Span) error {
			scanned++
			return nil
		}); err != nil || scanned != 2 {
			t.Fatalf("scanned=%d err=%v", scanned, err)
		}
		if _, err := store.TraceRows(ctx, "", traceID, 10); err == nil {
			t.Fatal("trace rows without owner succeeded")
		}
	})

	t.Run("no services selected", func(t *testing.T) {
		empty := filter
		empty.Services = nil
		got, err := store.MetricSeries(ctx, owner, empty, 10)
		if err != nil || len(got) != 0 {
			t.Fatalf("series=%v err=%v", got, err)
		}
	})
}
