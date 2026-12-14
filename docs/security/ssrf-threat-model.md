# SSRF threat model — HTTP(S) monitors and webhooks

**Status:** Restored T002 policy (documentation). No probe engine is implemented here.  
**Issue:** [#4](https://github.com/joseernestoRH/heimdall/issues/4) (T002)  
**Consumers:** T004 (registration-time URL policy), T005 (connection-time enforcement), T008 (webhook targets)

This document defines trust boundaries, misuse cases, mitigations, negative tests, and deploy gates for outbound HTTP from Heimdall. It contains **no** customer hostnames, private URLs, or proprietary details.

## 1. Separation of duties

| Phase | When | Owner task | Responsibility |
| --- | --- | --- | --- |
| **Registration validation** | Create/update monitor or webhook config | **T004** (and later API surfaces) | Reject syntactically invalid or policy-forbidden URL *forms* before persistence (scheme, credentials-in-URL, literal blocked hosts/IPs when present in the string, interval/timeout invariants). |
| **Connection-time enforcement** | DNS resolve, dial, TLS, redirects, response read | **T005** (probe) / **T008** (webhooks) | Re-validate every resolved address and every redirect hop; bound timeouts/body size; classify failures. |

Registration checks are **necessary but not sufficient**. DNS rebinding and redirect-to-private must be stopped at connection time even if the registered URL looked public.

## 2. Operational modes

### 2.1 Local / development mode

- Outbound probes are **disabled by default** until T005 lands and an explicit, documented opt-in exists.
- Synthetic fixtures and loopback test servers may be used only in automated tests with controlled allowlists.
- DynamoDB Local and in-process fakes must not require probing customer networks.

### 2.2 Hosted mode (first production path: AWS)

- Treat every configured monitor URL and webhook URL as **untrusted**.
- Default egress policy: **deny** destinations that resolve to loopback, link-local, private RFC1918/ULA, and cloud metadata endpoints.
- Public Internet targets require product authorization and documented quotas; they remain subject to SSRF controls.
- No static long-lived cloud credentials in the application; prefer short-lived identities (e.g. OIDC → IAM role).

### 2.3 Customer private / non-public targets

If a customer service is not publicly reachable:

- Heimdall **must not** require opening firewalls or exposing private services to the Internet solely for monitoring.
- Supported designs (future tasks): authorized private network path, or a **probe agent** running inside the trusted environment that only reports results back to Heimdall.
- Until such a design is approved and implemented, registration of clearly private literal destinations is rejected; connection-time policy continues to deny private resolutions.

## 3. Assets and trust boundaries

| Asset | Trust |
| --- | --- |
| Domain / application use cases | Trusted code; no AWS SDK / raw dial |
| Monitor & webhook configuration (URLs) | **Untrusted** |
| DNS answers | **Untrusted** (may change between resolve and connect) |
| HTTP redirects / Location headers | **Untrusted** |
| Target origin responses | **Untrusted** (size, timing, content) |
| Persistence (DynamoDB) | Trusted store of untrusted config |
| Cloud metadata services | **Hostile if reachable**; must never be dialed |

```text
[Operator / API client]
        |  registration (T004)
        v
[Heimdall API / use cases] -----> [MonitorRepository]
        |
        |  schedule (later)
        v
[ProbeClient adapter T005] --DNS/TCP/TLS--> [Untrusted target]
        ^
        |  every hop re-validated
```

## 4. Attacker model

Assumptions:

- Attacker can create or modify monitor/webhook URLs (compromised account, malicious tenant, or misconfiguration).
- Attacker can control DNS for names they register, or race TTL (rebinding).
- Attacker can return redirects, slow responses, huge bodies, or invalid TLS.
- Attacker cannot rewrite Heimdall binaries or IAM policies without separate compromise.

Goals to prevent:

1. Use Heimdall as an open proxy into cloud metadata or internal VPC services.
2. Port-scan internal networks via timed probes.
3. Exfiltrate secrets from metadata or link-local services.
4. Exhaust Heimdall workers/memory via slowloris or unbounded bodies.
5. Force unsafe TLS (e.g. silent `InsecureSkipVerify`).

## 5. Misuse cases and mitigations

| ID | Misuse | Mitigation |
| --- | --- | --- |
| M1 | `http://169.254.169.254/` or metadata DNS aliases | Block link-local and known metadata ranges at registration (literals) and always at connect time |
| M2 | `http://127.0.0.1/` / `localhost` | Block loopback names and addresses |
| M3 | `http://10.0.0.1/` or RFC1918 / ULA | Block private ranges by default |
| M4 | Public name → private A/AAAA after TTL | Pin and re-check IPs at dial; deny if any address is blocked |
| M5 | `302` to `http://169.254.169.254/` | Re-run full policy on each redirect target; cap redirect count |
| M6 | `file://`, `gopher://`, `ftp://` | Allow only `http` / `https` |
| M7 | Userinfo in URL (`https://user:pass@host`) | Reject at registration |
| M8 | Non-default dangerous ports (e.g. 22, 25, 6379) | Allowlist ports (default 80/443; documented exceptions only) |
| M9 | IPv6 unique-local / link-local | Same class of blocks as IPv4 |
| M10 | Oversized body / hang | Max body bytes, hard deadlines, cancel via context |
| M11 | Disable TLS verify “for debugging” | Forbidden in hosted mode; any bypass must be explicit, gated, documented, off by default |
| M12 | Webhook to internal URL | Same SSRF policy as monitors |

## 6. Registration-time policy (T004 input validation)

Applied when accepting monitor (or later webhook) configuration. Does **not** replace connection-time checks.

**Accept only if all hold:**

1. Scheme is `http` or `https` (case-insensitive).
2. URL is absolute with a non-empty host.
3. No userinfo (username/password) component.
4. Host is not a forbidden literal name (`localhost`, `metadata`, etc. — see spec matrix).
5. If host is a literal IP, it is not in a blocked range (loopback, link-local, private, metadata, unspecified).
6. Port, if present, is in the allowlist (default: 80, 443).
7. Monitor interval/timeout obey domain invariants (already in `monitor.NewMonitor`).

**Explicitly deferred to connection time (T005):** DNS lookup results, CNAMEs, redirects, and “hostname looks public but resolves private.”

## 7. Connection-time policy (T005 / T008)

Before each dial and after each redirect:

1. Resolve name → address set (or use literal IP).
2. Every address must pass the blocklist; if **any** fails, deny before connect.
3. Prefer connecting only to an address that was just validated (avoid TOCTOU where practical).
4. On redirect: parse `Location`, apply registration rules + resolve + blocklist again; max redirects (recommended ≤ 3).
5. Enforce connect/TLS/total deadlines; max response body; discard excess.
6. TLS: verify certificates in hosted mode.
7. Do not forward arbitrary client headers that enable hop confusion; use a fixed Heimdall user-agent.

Failure categories (for check outcomes / logs): `dns`, `policy_denied`, `connect`, `tls`, `timeout`, `redirect_denied`, `response_too_large`, `http_4xx` / `http_5xx` (as applicable). Logs must not include secrets or full response bodies.

## 8. Default blocked destinations

Deny by default (IPv4 and IPv6 equivalents):

- Loopback (`127.0.0.0/8`, `::1`)
- Link-local (`169.254.0.0/16`, `fe80::/10`)
- Private (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `fc00::/7`)
- Unspecified / broadcast oddities (`0.0.0.0/8`, etc. as applicable)
- Cloud metadata well-known addresses and names (e.g. `169.254.169.254`, `metadata.google.internal`)
- Carrier-grade NAT `100.64.0.0/10` (recommended deny for hosted probes)

Exact tables and test vectors live in [`specs/002-probe-security/spec.md`](../../specs/002-probe-security/spec.md).

## 9. Bounds and quotas (policy defaults)

| Control | Default policy |
| --- | --- |
| Connect timeout | ≤ monitor timeout; hard upper bound 60s |
| Total probe deadline | ≤ monitor timeout |
| Max response body | ≤ 256 KiB read for status classification (do not buffer unbounded) |
| Max redirects | 3 |
| Concurrent probes | Globally bounded worker pool (T006) |
| Per-owner rate | Quotas required before multi-tenant public exposure (T010) |
| Webhook retries | Bounded backoff; at-least-once; SSRF on every attempt |

## 10. Deploy gates (before hosted probes)

1. T002 policy docs merged and reviewed (**this package**).
2. T005 implements connection-time enforcement with automated negative tests (no real customer targets).
3. TLS verification on by default; no silent insecure mode.
4. Egress reviewed (security groups / network policy); metadata path not reachable or still denied in-app.
5. Logging redaction reviewed.
6. Explicit authorization recorded for any non-default allowlist (ports, private ranges, agents).

## 11. Out of scope (T002)

- Implementing `ProbeClient` or dialing real networks.
- Customer penetration tests.
- Production auth/IdP (T004 may use a **dev-only** identity stub; public multi-user auth is later).

## 12. Related documents

- Spec + test matrix: [`specs/002-probe-security/spec.md`](../../specs/002-probe-security/spec.md)
- Product monitoring spec: [`specs/001-http-monitoring/spec.md`](../../specs/001-http-monitoring/spec.md)
- Architecture: [`docs/architecture/overview.md`](../architecture/overview.md)
- Workspace security rule: `.cursor/rules/30-security-and-cloud-portability.mdc`
