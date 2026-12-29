# ADR-0015: APM read model

**Status:** Accepted for T014 WU-001, extended for WU-003, 2026-12-28. [Issue](https://github.com/joseernestoRH/heimdall/issues/27)

## Context

T013 stores one scalar per metric point. Request rate, error ratio and latency percentiles need the histogram buckets, temporality and start time, and they must stay correct across instances, restarts, retries and mixed instrumentation versions.

## Decision

- **Typed, additive columns** on the existing ClickHouse telemetry table. No new table, no materialized view, no new dependency. The T013 column set still writes and reads.
- **RED comes from server duration histograms**, not from spans, because traces may be sampled.
- **Aggregation runs in the domain** over points streamed from the store, ordered by series, start time and time. ClickHouse filters by owner, service, metric and time. It does not compute percentiles.
- **Percentiles** are interpolated inside the combined bucket counts of compatible series. They are never derived from sums or averaged. Different boundaries give unknown latency. The overflow bucket is reported as "at least" the last boundary.
- **Every value carries a status** (`ok`, `partial`, `unknown`) and a reason. Missing data is never zero.
- **Series identity** hashes resource attributes and point attributes separately, with the metric type and unit, so a unit change starts another series. A second column, `source_id`, identifies the producer (the resource).
- **Database statements are sanitized before storage.** A statement that cannot be sanitized with confidence is discarded. Process command lines are dropped.
- **Bounded queries:** 24 h window, 120 steps, 500,000 points, 20,000 series, 5 s deadline, 4 queries in flight per owner.
- **Idle series expire** after 1 hour, only when the owner is at the series limit, and never while an ingest holds them.

## Diagnostics (WU-003)

- **Exception events are columns of the span row** (at most 16), sanitized before storage. T013 queries do not select them. Text is an allowlist for stacks and a redaction for messages; exception data is dropped, never a reason to refuse a batch.
- **Exception and database groups are built in the domain** from stored spans, newest first, with at most 1,000 groups tracked and 50 returned.
- **Runtime series are the reported gauges and sums**, at most 100. Latest, minimum and maximum cover every observation. A point of the series is the latest value of its step, or the total of its intervals for a delta sum. No rate is derived from cumulative totals.
- **The console queries only the open view**, to stay within 4 queries in flight per owner.

## Choices a reader may not expect

- A new start time is a restart. A lower cumulative count with the same start time is not a restart: that interval adds no requests and is unknown with `ambiguous_series`, the lower point becomes the baseline, and later increases of the same start time count from it. A drop that ends at or before the window start does not change the window. A lower bucket count with the same boundaries and a total that does not fall keeps the request increase and makes latency of that interval unknown. Two producers that share a series can still raise the later total after a drop; the result is then partial.
- `/services` returns `unidentifiedRecords`: stored records of the owner in `[from, to]` whose `service.name` is empty. Those records are not listed as a service and are not added to an identified service.
- The first cumulative point of a stream is only a baseline. A stream that started inside the window counts from zero, unless its start equals its time, which OTLP uses for an unknown start.
- A point without a time is stored and never counted, because a retry of it cannot be recognized.
- Array, map and byte attributes are stored as compact OTLP/JSON. The protobuf text form used before varies between builds.
- A service is listed and queried only if each part of its identity is at most 255 bytes.
- The ClickHouse adapter splits a long service list into several queries, to stay under the HTTP field limit. A baseline is searched at most 5 minutes before the window.
- A chart step is not shorter than the export interval. See "Chart steps" below.
- A delta that overlaps another delta of its series makes the result partial, also when the other one ended in the lookback. An overlap between two lookback points does not affect the window. Duplicates that differ only in state or temporality are also a conflict, so the result does not depend on their order.
- After an ambiguous interval, a zero increase of the same stream is unknown. Other series and later restarts are not affected.
- A duration without a unit has no latency. Series whose points are all in the baseline lookback are not part of the window.
- A service over the series limit is unknown in the inventory without hiding the other services. The limit applies to each service, not to the page as a whole.
- When a producer reports both the old and the stable duration name, only the stable one counts, decided per producer and protocol over the queried range. After an upgrade in the middle of a window, that producer's older points are left out.
- Percentiles need histograms with explicit boundaries. Exponential histograms and summaries give `unsupported_type`.
- ClickHouse queries are read-only, cancelled when the client disconnects, and any exception row or decode error fails the whole query. Partial rows never become figures.

## Chart steps

Revised on 2026-12-29 for F-029, with the developer's authorization. The API contract and NFR-001 only require a step of at least 15 s and at most 120 points, and the spec attributes an increase to the later point. Neither fixes how the export interval is estimated. The earlier rule read the time since a cumulative start as that interval. The Go SDK gives every attribute set the start of its instrument by default, so one late series could reduce a 1 h chart to a single point. Counting rules, the summary and the response shape are unchanged.

- **One interval per producer.** Series of the same service and `source_id` share it. Series of that producer left out by an endpoint filter, by the stable name or because they only appear in the lookback help measure it and are never counted.
- **Measured interval.** A delta with a start contributes its own duration. A delta without a start contributes the gap to the previous point of its series. A cumulative stream contributes the gaps between its points. Lookback points count for this. The interval is the median of at most 128 samples per producer, so one short flush or one outage does not decide it.
- **Fallback.** Only when a producer has no measured interval, the shortest time from a cumulative start to a first point counted from zero is used. That time is an upper bound of the export interval.
- **Across producers.** The longest interval among producers with a selected point inside the window applies. Steps are merged into a multiple of the requested step that covers it, and a last step shorter than the interval is joined to the one before.
- **Unknown interval.** A delta without a start whose producer has no measured interval has an unknown chart rate with `missing_baseline`. The summary still counts it. This is the only case in which the chart holds fewer requests than the summary.
- An interval that does not divide the step leaves neighbouring steps uneven.

## Attribute names

Checked against the semantic conventions shipped with OpenTelemetry Go v1.48.0.

- Current in v1.45.0: `http.server.request.duration`, `rpc.server.call.duration`, `rpc.status_code`, `rpc.method`.
- Older, still accepted: `rpc.response.status_code` (v1.39 to v1.44), `rpc.server.duration`, `rpc.service` and `rpc.grpc.status_code` (up to v1.38), `http.method` and `http.status_code`.
- Older and not present in that module: `http.server.duration`.

The gRPC status is read from `rpc.status_code`, then `rpc.response.status_code`, then `rpc.grpc.status_code`. The first non-empty key decides. Names and numbers 0 to 16 are accepted; any other value is `missing_status`.

## Rejected alternatives

- **Percentiles in ClickHouse SQL:** would move the reset, duplicate and compatibility rules into a second implementation that the memory adapter could not share.
- **Pre-aggregated rollups:** no measurement shows a need yet, and they would fix the aggregation rules into stored data.
- **RED from spans:** wrong under sampling.

## Consequences

- Query cost grows with the number of points in the window.
- ClickHouse latency near the 500,000 point limit has not been measured.
- Data stored before this change has no typed fields and shows as unknown.

## Rollback

Run the previous binary. It ignores the added columns and indexes. Sanitized data stays sanitized.

## Change in T015

Classified infrastructure records are excluded from the service list, `unidentifiedRecords` and the service lookup. See [ADR-0016](0016-infrastructure-monitoring.md).
