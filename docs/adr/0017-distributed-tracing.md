# ADR-0017: Distributed tracing and service maps

**Status:** Proposed for T016, 2026-12-29. [Issue](https://github.com/joseernestoRH/heimdall/issues/29)

## Context

T013 stores spans and T014 already returns sample traces. Operators need to search traces, see the parent-child waterfall, and see which services actually called each other. Names such as `peer.service` can be absent, stale or spoofed, so they cannot invent a dependency.

## Decision

- **No new table and no new column.** Search, hierarchy and the map read the span columns already written by T013 and T014.
- **Hierarchy is rebuilt in `domain/apm`.** Parents resolve only inside the same owner and trace. Missing parents, duplicate ids, cycles, several roots and clock skew are labelled. Duration stays the span's own end minus start.
- **New read routes.** `GET /apm/trace-search` lists traces. `GET /apm/traces/{traceId}` gains additive hierarchy fields and an optional cursor. `GET /apm/traces` and `GET /telemetry/traces/{traceId}` stay unchanged.
- **The service map uses observed parent-child spans only.** A node is a stored service identity. An edge exists only when a stored child names a stored parent of another service in the same trace. A paired client and server span of the same call counts once. `peer.service` and `server.address` may enrich a stored span and never create a node or an edge.
- **Coverage stays `unknown`.** Ingest does not store a producer sampling rate, so observed counts are not presented as total traffic.
- **Bounded queries** reuse the APM envelope: 1 minute to 24 h, 5 s, 4 queries in flight per owner, 500,000 scanned spans, 1,000 spans per trace page, 50 traces per search page, 200 nodes and 500 edges.
- **The console** searches traces, draws a waterfall, and renders the map with React Flow. Producer text is shown as text. An incidents link is labelled as navigation.

## Consequences

Sampled traces under-represent traffic. Rollback is the previous binary; no historical row is rewritten.
