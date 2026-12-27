# T013 security notes

- Tenant is the existing `ownerId`. Never derive tenant from OTLP resource attributes or client-supplied owner headers.
- Ingest credentials are secrets: 32 random bytes, SHA-256 at rest, show plaintext once, revoke immediately, never log.
- Query authorization uses existing membership. Ingest credentials cannot read telemetry.
- Redact sensitive attributes before persistence. Do not log payloads, tokens or raw personal data.
- Bind local ingest ports to loopback. Do not publish unauthenticated telemetry ports, including AC-06 comparison ingest.
- Authenticate HTTP ingest before decode.
- Keep gRPC transport receive-size limits, then authenticate the ingest credential before application limits or rejection accounting. Unauthenticated gRPC ingest must not persist telemetry or change a tenant quota.
- After authentication, accept HTTP gzip and bound the decompressed body to the payload budget. Reject unsupported content encodings.
- Bound payload, decode, rate, in-flight work, queues, retries, cardinality and retention.
- Persist one ingest request atomically. Do not truncate query reads at the ingest payload size.
- Overload fails with explicit reject/drop accounting.
- DynamoDB remains control-plane only. Existing tables are not migrated. Telemetry reads and writes always include `ownerId`.
- No customer telemetry, no AWS provisioning, no production exposure in this feature.
