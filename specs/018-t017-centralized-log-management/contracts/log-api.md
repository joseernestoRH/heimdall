# Log query API

All routes are `GET`, need the existing owner identity and the read action, and take no owner parameter. Ingest credentials are refused. A foreign trace and a missing trace return the same 404.

## Unchanged routes

- `GET /api/v1/telemetry/traces/{traceId}` remains the T013 trace read.
- `GET /api/v1/telemetry/traces/{traceId}/signals` remains the T013 correlated metric and log list.
- `GET /api/v1/apm/traces`, `GET /api/v1/apm/trace-search`, `GET /api/v1/apm/traces/{traceId}` and `GET /api/v1/apm/service-map` keep their current contracts.

## Search

`GET /api/v1/logs`

Required: `from`, `to` (RFC 3339, 1 minute to 24 hours).
Optional: `service`, `namespace`, `environment`, `severity`, `traceId`, `spanId`, `q`, `cursor`.

`q` is a case-insensitive substring of the redacted body or a redacted attribute value. It is not a query language.

Returns at most 50 logs ordered by newest timestamp, then identity. Each item has `id`, `timestamp`, `severity`, `severityNumber`, `service`, `namespace`, `environment`, `body`, `attributes`, `traceId`, `spanId` and `truncatedBody`. `nextCursor` is present only when more logs remain. `coverage` is `unknown`.

A scan of more than 500,000 log rows returns 422 `query_too_broad`. A cancelled or expired query returns no successful page.

## Errors

400 `validation_failed`, 401, 403, 404 `not_found`, 422 `query_too_broad`, 429 `rate_limited`, 503 when the store fails or the 5 s deadline passes.
