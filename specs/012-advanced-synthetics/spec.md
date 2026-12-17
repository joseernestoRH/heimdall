# T012 — Advanced Synthetic Monitoring

[Issue](https://github.com/joseernestoRH/heimdall/issues/25) · [ADR-0012](../../docs/adr/0012-advanced-synthetics.md)

## Acceptance criteria

1. AC-01: Given valid/invalid protocol fixtures, classify each accurately (TCP/DNS/TLS/HTTP assert/multi-step).
2. AC-02: Given a multi-step check, enforce total deadline (60s) and step/body/extract limits.
3. AC-03: Given secrets, no raw values appear in logs/history/UI (opaque IDs only).
4. AC-04: Given multiple locations, display independent results without fabricated aggregation.
5. AC-05: Given denied destination, never dial (including every multi-step destination).

## T011 carryover gates (same PR)

1. Snapshot commit vs concurrent rebind/delete evidenced.
2. Atomic outstanding capacity (queued/busy) on agent delivery evidenced.
3. Enrolled private agent: check, reconnect, renew, revoke, restart evidenced in Demo Lab.

## Additional

- Existing HTTP monitors retain behavior when probe type is absent/`http`.
- Transport vs semantic vs unknown outcomes remain distinct.
- Expired/revoked agent cannot persist unauthorized results.
- Handbook and backlog/roadmap updated in the same PR.

## Exclusions

No browser automation, arbitrary scripts, public regional infrastructure, cloud deploy, or agent-side non-HTTP probes in T012.
