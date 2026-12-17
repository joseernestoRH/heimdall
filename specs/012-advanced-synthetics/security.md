# T012 security notes

- Treat all probe destinations (including multi-step and extracted URLs) as untrusted; apply existing SSRF / agent-local allowlist before every dial.
- Never disable TLS verification to inspect certificate expiry.
- Secret ciphertext stays in the sealed store; jobs/UI/logs/history carry IDs only.
- Prevent extracted variables from becoming destinations without re-validation.
- Denied destinations must show zero dials (counting dialer tests).
- Demo Lab envelope key is local-only and never committed.
- No customer network probes; synthetic fixtures only.
