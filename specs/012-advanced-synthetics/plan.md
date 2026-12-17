# T012 implementation plan

Branch: `feat/t012-synthetics` · Base: `main` @ T011 merge.

## Ordered work

1. T011 carryovers: snapshot semantics tests/docs; agent queued/busy capacity; enrolled-agent Demo Lab evidence.
2. ADR-0012 + this spec/security notes.
3. Domain probe specs + failure reasons; strategy registry port.
4. Public adapters: TCP, DNS, TLS expiry, HTTP assertions, multi-step orchestrator (SSRF on every dial).
5. Sealed secrets repository + worker resolver; redaction.
6. Monitor `locations[]` + check identity per location; scheduler fanout ≤5.
7. Next.js discriminated forms, step editor, per-location status.
8. Handbook modules; backlog/roadmap sync; AC evidence.

## Clarifications applied

- One PR; carryovers first.
- Snapshot job binding.
- Sealed control-plane secrets.
- Budgets per ADR-0012.
- New probes public-worker only.
- Explicit `locations[]`.
