# APM query API

All routes are `GET`, need the existing owner identity and the read action, and never take an owner parameter. Ingest credentials are refused.

## Common parameters

`from`, `to` (RFC 3339, 1 minute to 24 hours; the console opens on 1 hour). Service selection: `service` (required), `namespace`, `environment`.

## Routes

| Route under `/api/v1/apm` | Returns | Work Unit |
|---|---|---|
| `/services` | services with RED summary; `unidentifiedRecords`; `cursor`, 100 per page | WU-001, WU-004 |
| `/endpoints` | up to 100 endpoints by request count, `truncated` flag | WU-001 |
| `/red` | summary and series; `step` of at least 15 s, at most 120 points; optional `method`, `route` | WU-001 |
| `/traces` | up to 20 sample traces with duration and status | WU-002 |
| `/traces/{traceId}` | spans with name, duration, status, kind and parent; no attributes | WU-002 |
| `/runtime` | runtime metric series by name | WU-003 |
| `/exceptions` | exception groups with sample trace | WU-003 |
| `/database` | sanitized statements with count and duration | WU-003 |

## Value shape

```json
{"status": "ok", "value": 5, "reason": "", "atLeast": false}
```

`status` is `ok`, `partial` or `unknown`. `value` is null when unknown. Reasons: `no_data`, `no_requests`, `missing_baseline`, `incompatible_buckets`, `unsupported_type`, `unsupported_unit`, `invalid_points`, `missing_status`, `ambiguous_series`, `query_too_broad`.

## RED response

```json
{
  "from": "", "to": "", "lastSampleAt": "",
  "service": {"namespace": "", "name": "checkout", "environment": "dev"},
  "summary": {"requests": {}, "errors": {}, "rate": {}, "errorRatio": {}, "p50": {}, "p95": {}, "p99": {}},
  "series": [{"at": "", "rate": {}, "errorRatio": {}, "p95": {}}]
}
```

Latency is in seconds.

## Services response

`/services` returns the existing fields and `unidentifiedRecords`, an integer. The value is the number of stored telemetry records of the authenticated owner in `[from, to]` whose `service.name` is empty. It is `0` when there are none. It is the same on every page of that window. It is not a service and it does not change any service summary. Another owner does not receive this owner's count.

## Errors

400 `validation_failed`, 401, 403, 404 `not_found` (same body for foreign and missing), 422 `query_too_broad`, 429 `rate_limited`, 503 `internal` (store failure or deadline).
