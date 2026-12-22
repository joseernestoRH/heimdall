# T012 security notes

- Treat all probe destinations (including multi-step and extracted URLs) as untrusted; apply existing SSRF / agent-local allowlist before every dial.
- Never disable TLS verification to inspect certificate expiry.
- Secret ciphertext stays in the sealed store; jobs/UI/logs/history carry IDs only.
- Prevent extracted variables from becoming destinations without re-validation.
- Denied destinations must show zero dials (counting dialer tests).
- Demo Lab envelope key is local-only and never committed.
- No customer network probes; synthetic fixtures only.
- Nested probe timeouts are untrusted input. Reject negative, overflow and over-budget values on create and PATCH. Execution fails closed or is capped to the monitor budget.
- Cancellation and deadlines must release scheduler workers; an unbounded nested timeout must not pin a worker.
- Current status, summary, overview and charts use only currently configured locations of the owner-scoped monitor. Retained checks from removed locations stay labeled history and must not change another location’s current result.
- Location filters never bypass owner checks or tenant isolation.
