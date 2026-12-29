# Data model: T014 APM

Additive to the T013 telemetry record. Existing columns keep their meaning; `metric_value` of a histogram stays its sum.

## Metric fields (WU-001)

| Field | Rule |
|---|---|
| `series_id` | hash of service identity, metric, resource attributes and point attributes, encoded separately |
| `service_namespace`, `environment` | from resource attributes only |
| `metric_type` | gauge, sum, histogram, exponential_histogram, summary; empty means legacy |
| `temporality` | delta, cumulative or empty |
| `is_monotonic` | sums only |
| `unit` | as received, at most 63 characters |
| `start_ts` | epoch 0 when absent |
| `point_count`, `point_sum` | histogram count and optional sum |
| `explicit_bounds`, `bucket_counts` | finite, increasing, at most 160 bounds; counts are bounds + 1 and add up to the count |
| `point_state` | ok, no_recorded_value or invalid |

## Sanitizing marker (WU-001)

`sanitized` is set on records written by the new policy. APM views read statements only from those records.

## Span fields (WU-002)

`end_ts`, `span_kind`, `status_code`, `parent_span_id`. Duration is unknown when end is before start or absent.

## Exception records (WU-003)

Columns of the span row, at most 16 events: type, sanitized message (1 KiB), stack trace (8 KiB). The T013 binary does not select them.

## Derived, not stored

- Service: `ownerId`, namespace, name, environment.
- Unidentified record count: stored span, metric and log records of one owner in the inventory window `[from, to]` whose `service.name` is empty. Not stored as its own row.
- Series: service, metric and all labels including instance.
- Endpoint: method and route, or RPC service and method. A missing route is `(unmatched)`.
