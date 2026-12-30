# Data model: T016

No new table and no new column. T016 reads the span rows already written by T013 and T014.

## Stored span

| Field | Source | Use |
|---|---|---|
| owner | ingest credential | every read |
| trace id, span id, parent span id | OTLP span | hierarchy and edges |
| service namespace, name, environment | resource | node identity |
| kind, status, start, end | OTLP span | waterfall and pairing |
| sanitized name | span body after ingest policy | display |
| attributes | redacted map | optional enrichment only |

A missing end is stored as epoch zero and read as unknown.

## Duplicate rule

For one owner, trace id and span id, keep one row: earliest start, then latest end, then lowest name. A second row with a different parent, kind, status or service marks the trace partial. The result does not depend on arrival order.

## Hierarchy

A parent link resolves only when that parent span id is in the same owner and trace. Otherwise the span is an orphan. A span whose parent id equals its own id, or that reaches itself through parent links, is in a cycle. Roots are spans with an empty parent id or an unresolved parent. Several roots are allowed.

Duration is end minus start of that span. An end before the start is unknown. A child start earlier than its resolved parent start is clock skew; timestamps are not rewritten.

## Service edge

An edge exists only when a stored child names a stored parent, both belong to the same owner and trace, and their service identities differ. Direction is parent service to child service. When the parent is a client span and the child is a server span, that pair is one observation. Two copies of the same call do not add a second edge; they add to the observation count of that edge once per deduplicated pair.

`peer.service` and `server.address` do not create a node or an edge.

## Coverage

Coverage is `unknown` unless a stored sampling decision is present. Current ingest does not store one, so T016 reports `unknown`.
