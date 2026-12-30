# Trace query API

All routes are `GET`, need the existing owner identity and the read action, and take no owner parameter. Ingest credentials are refused. A foreign trace and a missing trace return the same 404.

## Unchanged routes

- `GET /api/v1/apm/traces` remains the service sample list: at most 20 traces, failed and slowest first.
- `GET /api/v1/telemetry/traces/{traceId}` remains the T013 trace read.

## Search

`GET /api/v1/apm/trace-search`

Required: `from`, `to` (RFC 3339, 1 minute to 24 hours).
Optional: `service`, `namespace`, `environment`, `status` (`ok`, `error`, `unset`), `minDuration` (seconds, non-negative), `traceId`, `cursor`.

Returns at most 50 traces ordered by newest start, then trace id. Each item has `traceId`, `startedAt`, `duration`, `status`, `spanCount`, `serviceCount` and `incomplete`. `nextCursor` is present only when more traces remain. `coverage` is `unknown`.

## Detail

`GET /api/v1/apm/traces/{traceId}`

Existing fields stay: `traceId`, `spans`, `truncated`. Each span keeps `spanId`, `parentSpanId`, `service`, `name`, `kind`, `status`, `startedAt` and `duration`.

Additive span fields: `namespace`, `environment`, `parentStatus` (`root`, `resolved`, `missing`, `cycle`), `depth`, `clockSkew`.
Additive trace fields: `roots`, `incomplete`, `reasons`, `coverage`, `nextCursor`.

Without `cursor`, the first page is the same first 1,000 spans an existing client already receives, plus the new fields. With `cursor`, the next page follows the same order: start time, then span id.

`incomplete` is true when any returned span is an orphan, a duplicate conflict, a cycle member, clock-skewed, or the page is truncated.

Optional enrichment, only when stored: `peerService`, `serverAddress`. These fields do not change the hierarchy.

## Errors

400 `validation_failed`, 401, 403, 404 `not_found`, 422 `query_too_broad`, 429 `rate_limited`, 503 when the store fails or the 5 s deadline passes.
