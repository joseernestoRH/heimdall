// Package telemetrycompare builds the reproducible T013 AC-06 workload.
package telemetrycompare

import (
	"fmt"
	"time"
)

// Sample is one synthetic telemetry item used by both candidate stacks.
type Sample struct {
	OwnerID     string
	ServiceName string
	TraceID     string
	SpanID      string
	Signal      string
	Name        string
	Timestamp   time.Time
}

// Workload is a deterministic mixed-signal batch.
type Workload struct {
	Owners  []string
	Samples []Sample
}

// Build returns the same synthetic workload for every candidate.
func Build(now time.Time, tracesPerOwner int) Workload {
	if tracesPerOwner <= 0 {
		tracesPerOwner = 20
	}
	owners := []string{"owner-a", "owner-b"}
	samples := make([]Sample, 0, len(owners)*tracesPerOwner*3)
	for _, owner := range owners {
		for i := 0; i < tracesPerOwner; i++ {
			traceID := fmt.Sprintf("%032x", i+1)
			if owner == "owner-b" {
				traceID = fmt.Sprintf("%032x", i+1+1000)
			}
			spanID := fmt.Sprintf("%016x", i+1)
			ts := now.Add(time.Duration(i) * time.Millisecond)
			samples = append(samples,
				Sample{OwnerID: owner, ServiceName: "checkout", TraceID: traceID, SpanID: spanID, Signal: "span", Name: "GET /checkout", Timestamp: ts},
				Sample{OwnerID: owner, ServiceName: "checkout", TraceID: traceID, SpanID: spanID, Signal: "metric", Name: "http.server.duration", Timestamp: ts},
				Sample{OwnerID: owner, ServiceName: "checkout", TraceID: traceID, SpanID: spanID, Signal: "log", Name: "checkout completed", Timestamp: ts},
			)
		}
	}
	return Workload{Owners: owners, Samples: samples}
}
