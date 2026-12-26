# T012 security notes

- Treat all probe destinations (including multi-step and extracted URLs) as untrusted; apply existing SSRF / agent-local allowlist before every dial.
- Never disable TLS verification to inspect certificate expiry.
- Secret ciphertext stays in the sealed store; jobs/UI/logs/history carry IDs only.
- Prevent extracted variables from becoming destinations without re-validation.
- Denied destinations must show zero dials (counting dialer tests), including every multi-step destination.
- TLS-expiry fixtures must keep certificate verification enabled.
- Demo Lab envelope key is local-only and never committed.
- No customer network probes; synthetic fixtures only.
- Nested probe timeouts are untrusted input. Reject negative, overflow and over-budget values on create and PATCH. Execution fails closed or is capped to the monitor budget.
- Cancellation and deadlines must release scheduler workers; an unbounded nested timeout must not pin a worker.
- Current status, summary, overview and charts use only currently configured locations of the owner-scoped monitor. Retained checks from removed locations stay labeled history and must not change another location’s current result.
- Location filters never bypass owner checks or tenant isolation.
- Incident reads remain owner-scoped. Location identity on an incident is attribution data and never grants access to another owner's monitor.
- Overview open-incident reads cover currently configured locations only. An incomplete read stays unknown and must not be reported as no incident, including on the overview health matrix.
- Retained incidents from removed locations stay labeled history and must not change another location’s current incident state.
