# ADR-0018: Centralized log management

**Status:** Proposed for T017, 2026-12-30. [Issue](https://github.com/joseernestoRH/heimdall/issues/30)

## Context

T013 already stores OTLP logs with body, attributes, trace id and span id. Severity was not copied, and log bodies were not scanned for secret fixtures. Operators need a bounded owner search, not a second store or a query language.

## Decision

- **Reuse the T013 ingest path and the existing telemetry table.** Additive columns store severity text, severity number and body truncation. Historical rows stay readable with empty severity, which search lists as `unknown`. No column is dropped and no historical row is rewritten.
- **Redact before persistence.** Attribute keys keep the existing drop policy. Log bodies and remaining attribute values replace `Bearer` tokens and the approved assignment patterns with `[redacted]`. The stored body is bounded to 8 KiB and marked when truncated. Detection is best effort.
- **Add `GET /api/v1/logs`.** The route requires the owner session and the read action. Ingest credentials are refused. Filters are time, service, namespace, environment, severity, trace id, span id and a 255-character substring. The text filter is not a query language.
- **Identity and paging.** A stored log has no OTLP unique id. Search identity is the SHA-256 digest of the length-prefixed owner, timestamp, service identity, redacted body, sorted attributes, trace id, span id, severity text and severity number. Logs that share a timestamp and body but differ in severity stay distinct. Duplicates collapse. Order is newest timestamp, then identity, independent of arrival order. The cursor is bound to owner, window and filters.
- **Correlation stays evidence-based.** A log links to a trace only from a stored trace id of the same owner. A missing or foreign trace id returns the same 404. Incidents still have only `ownerId` and `monitorId`, so a shared service name creates no incident correlation.
- **Bounded queries** reuse the APM envelope: 1 minute to 24 h, 50 logs per page, 500,000 scanned log rows, 5 s, and 4 queries in flight per owner shared with APM. Coverage stays `unknown`.
- **Retention** stays the T013 configurable window.

## Measurement

On 2026-12-30, local ClickHouse on loopback port 18199 stored 500,000 log rows for one owner. Search of that 1 h window returned 50 logs in 1.47 s, under the 5 s deadline. The proposed limits stay in place.

## Consequences

A secret that does not match the body policy can still be stored. Newest-first paging plus a late arrival can change a later search; a page already issued does not rewrite its earlier items. Rollback is the previous binary. Additive columns may remain unread.
