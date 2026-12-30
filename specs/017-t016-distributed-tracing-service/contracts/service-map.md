# Service map API

`GET /api/v1/apm/service-map`

Required: `from`, `to` (RFC 3339, 1 minute to 24 hours).
Optional: `namespace`, `environment`.

The owner comes only from authentication.

## Response

```json
{
  "from": "",
  "to": "",
  "coverage": "unknown",
  "nodes": [{"namespace": "", "name": "apm-java", "environment": "local"}],
  "edges": [{"from": {}, "to": {}, "observations": 1}],
  "truncated": false,
  "incomplete": false
}
```

A node is a service identity observed on a stored span in the window. An edge exists only when a stored child span names a stored parent span of another service in the same trace. `observations` counts each deduplicated parent-child pair once. A paired client and server span of the same call counts once.

`peer.service` and `server.address` do not appear as nodes or edges.

At most 200 nodes and 500 edges. Nodes are ordered by namespace, name and environment. Edges are ordered by the from identity, then the to identity. When either list is cut, `truncated` is true.

`coverage` is `unknown` for this feature. Observed counts are not request rates.

## Errors

The same errors as the trace query API.
