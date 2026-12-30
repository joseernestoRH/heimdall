# Data model: T017

T017 reuses `heimdall.telemetry_records`. It adds two columns with defaults. No column is dropped and no historical row is rewritten.

## Stored log

| Field | Source | Use |
|---|---|---|
| owner | ingest credential | every write and read |
| timestamp | OTLP `timeUnixNano` | window and order |
| service namespace, name, environment | resource | filters |
| severity text, severity number | OTLP log record | filter and display |
| body | OTLP body after redaction and the 8 KiB bound | text search and display |
| attributes | merged resource and record attributes after redaction | text search and display |
| trace id, span id | OTLP log record | correlation |
| batch id | ingest | T013 duplicate-batch rule |

Historical rows keep empty severity. Search treats empty severity as `unknown`.

## Additive columns

```text
severity_text LowCardinality(String) DEFAULT ''
severity_number Int32 DEFAULT 0
```

The same fields exist on `ports.Record`. Memory storage keeps them on the in-process record.

## Identity

A stored log has no OTLP unique id. Search identity is the SHA-256 digest of length-prefixed owner, timestamp, namespace, service, environment, redacted body, sorted redacted attributes, trace id and span id. Two stored rows with the same identity collapse to one search row. Arrival order does not change the kept row.

## Order and cursor

Search returns newest timestamp first, then identity. The cursor carries owner, window, filters, last timestamp and last identity. A cursor of another owner, window or filter set is refused.

## Correlation

A log links to a trace only when `trace_id` is stored for the same owner. A span link also needs `span_id`. An incident link needs a stored incident identifier. The current incident record has `ownerId` and `monitorId` only, so a shared service name creates no incident correlation.

## Retention

T013 retention still expires telemetry older than the configured window. Expired logs are not returned.
