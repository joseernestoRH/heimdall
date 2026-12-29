# Infrastructure query API

`GET` routes under `/api/v1/infra`. They need the existing owner identity and read action, take no owner parameter and refuse ingest credentials.

| Route | Parameters | Returns |
|---|---|---|
| `/resources` | `from`, `to`, optional `kind`, `scope`, `namespace`, `cursor` | up to 50 resources ordered by kind, scope, namespace, name, id; `nextCursor` |
| `/resources/{id}` | `from`, `to`, optional `step` | identity, parent, current measurements, breakdowns, chart series, children, events |

`id` is 64 lowercase hex characters. Filters are at most 253 bytes.

## Measurement

```json
{"status": "ok", "value": 0.25, "unit": "cores", "reason": "", "observedAt": "2026-12-29T12:00:00Z", "lastValue": null}
```

State measurements carry the numeric code in `value` and its name in `label`.

## List item

`id`, `kind`, `workloadKind`, `scope`, `namespace`, `name`, `lastSampleAt`, `freshness` (`fresh` or `stale`) and a summary with `cpu.usage`, `cpu.utilization`, `memory.usage`, `memory.utilization`, plus `phase` or replicas where they apply. The summary reads only the 10 minutes before `T`. A stale item reports its summary values as `stale`; `lastValue` is null when the last sample is older than those 10 minutes. An item that does not fit the scan limit has unknown values with `query_too_broad`.

## Detail

```json
{
  "from": "", "to": "", "step": 60, "lastSampleAt": "",
  "resource": {"id": "", "kind": "workload", "workloadKind": "deployment", "scope": "demo", "namespace": "shop", "name": "web"},
  "parent": null,
  "current": {"cpu.usage": {}, "cpu.limit": {}, "cpu.utilization": {}, "replicas.desired": {}},
  "breakdowns": [{"dimension": "mountpoint", "name": "/", "current": {}}],
  "series": [{"metric": "cpu.usage", "unit": "cores", "points": [{"at": "", "status": "ok", "value": 0.5, "reason": ""}]}],
  "children": [], "childrenTruncated": false,
  "events": [{"at": "", "type": "restart", "resourceId": "", "instance": ""}], "eventsTruncated": false
}
```

Children are the pods of a workload or the containers of a pod. Events are ordered by time; when truncated the newest are kept. Chart series cover the headline metrics of the resource; breakdowns carry current values only.

## Change to APM

`/api/v1/apm/services` ignores classified infrastructure records in the list and in `unidentifiedRecords`. The shape is unchanged.

## Errors

400 `validation_failed`, 401, 403, 404 `not_found`, 422 `query_too_broad`, 429 `rate_limited`, 503 `internal`.
