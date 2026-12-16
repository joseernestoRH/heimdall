# ADR-0010: Demo Lab isolation and fixture SSRF exceptions

- **Status:** Accepted (T010)
- **Date:** 2026-12-15

## Context
AC-20–23 require a reproducible Compose demo with real probes against fixture HTTP services. Production SSRF policy denies private/loopback destinations, so a controlled exception is required without weakening production artifacts.

## Decision
1. Isolate Demo Lab on a dedicated Compose network with **fixed IPv4 addresses**.
2. Allow exceptions only as an **exact IP:port allowlist** (`HEIMDALL_DEMO_FIXTURE_ALLOWLIST`), never CIDR or user-controlled entries.
3. Compile allowlist constructors behind the **`demolab` build tag**. Production Docker builds omit the tag; stubs fail closed.
4. Reject `HEIMDALL_DEMO_LAB=true` when `HEIMDALL_HOSTED=true`.
5. Keep fault-injection and webhook control planes published only on host loopback.
6. Seed monitors through the real API; never fabricate check rows.

## Alternatives
| Option | Trade-off |
| --- | --- |
| Global SSRF disable flag | Unsafe; rejected |
| Hostname allowlist | DNS rebinding risk; rejected |
| Synthetic dashboard fixtures (`HEIMDALL_DEV_FIXTURES`) | Useful for UI, but not real probes |

## Consequences
Demo Lab exercises the same scheduler, persistence, incident state machine and outbox as production. Production images cannot activate fixture exceptions even if env vars are set incorrectly without a demolab binary + non-hosted profile.
