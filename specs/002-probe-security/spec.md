# Spec 002 — Probe and webhook SSRF security contract

**Status:** Restored T002 policy (documentation only)  
**Priority:** P0  
**Issue:** [#4](https://github.com/joseernestoRH/heimdall/issues/4)  
**Threat model:** [`docs/security/ssrf-threat-model.md`](../../docs/security/ssrf-threat-model.md)

## Purpose

Define enforceable rules and an executable-style **security test matrix** for outbound HTTP(S) from Heimdall. Implementation of the probe adapter is **T005**; monitor registration validation that applies the registration subset is **T004**.

No real customer systems, private hostnames, or proprietary endpoints appear in this document. Tests must use synthetic fixtures (e.g. `httptest`, local test DNS, fixed IP literals).

## Phases

### Registration-time (T004)

Validate URL **shape** and **literal** policy before persistence:

- Schemes, absolute URL, host present, no userinfo
- Forbidden hostnames when present as literals
- Literal IPs checked against blocklist
- Port allowlist
- Domain monitor invariants (interval/timeout)

Do **not** require live DNS at registration for public hostnames (avoid turning create API into a resolver oracle). Literal blocked IPs/hosts still fail fast.

### Connection-time (T005 / webhook delivery)

On every probe or webhook attempt:

- Resolve → validate **all** addresses → dial only validated destinations
- Re-validate on redirects
- Bound time, redirects, and body size
- Classify failures explicitly

---

## Policy details

### Allowed schemes

| Scheme | Registration | Connection |
| --- | --- | --- |
| `https` | Allow | Allow |
| `http` | Allow | Allow |
| other (`file`, `ftp`, `gopher`, `data`, …) | Deny | Deny |

### Ports

**Default allowlist:** `80`, `443`.  
Any other port: **deny** unless an approved, documented exception is configured for a specific deployment (T010 gate).

### Hostname denylist (non-exhaustive literals)

Deny at registration and connection (case-insensitive):

- `localhost`
- `localhost.localdomain`
- `metadata.google.internal`
- Empty host / missing host

### IP blocklist (apply to IPv4 and IPv6)

| Class | Examples | Action |
| --- | --- | --- |
| Loopback | `127.0.0.0/8`, `::1` | Deny |
| Link-local | `169.254.0.0/16`, `fe80::/10` | Deny |
| Private | `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `fc00::/7` | Deny |
| CGNAT | `100.64.0.0/10` | Deny (hosted default) |
| Unspecified | `0.0.0.0/8`, `::` | Deny |
| Multicast / documentation | `224.0.0.0/4`, `2001:db8::/32` | Deny |
| Metadata | `169.254.169.254`, IPv6 metadata equivalents used by clouds | Deny |

If **any** resolved address for a name is blocked, the attempt is denied (`policy_denied`) before connect.

### Redirects

- Follow at most **3** redirects.
- Each hop: scheme/port/userinfo rules + resolve + blocklist.
- Cross-scheme redirects allowed only among `http`/`https`.
- Redirect into blocked space → `redirect_denied`.

### DNS rebinding

- Addresses used for dialing must be the set validated immediately prior to connect.
- After redirect to a new host, perform a fresh resolve + validate cycle.
- Do not cache “hostname is safe” across TTL windows without revalidation at probe time.

### TLS

- Hosted mode: certificate verification **required**.
- Development-only insecure TLS, if ever added, must be explicit env flag, documented, default off, and refused when hosted profile is active.

### Size and time

| Bound | Policy default |
| --- | --- |
| Connect timeout | ≤ configured monitor timeout |
| Overall deadline | context deadline; cancel promptly |
| Response body | read at most **262144** bytes for classification; then discard/stop |
| Redirects | ≤ 3 |

### Webhooks

Same destination policy as monitors. Retries re-run full connection-time checks. Payloads must not log secrets.

### Private customer targets (AC-04)

If the service is not publicly reachable:

1. Do **not** open the firewall to the Internet as the default fix.
2. Require an approved design: private connectivity or in-environment probe agent (future task).
3. Until then, deny private literal destinations at registration and deny private resolutions at connection time.

---

## Failure categories (connection-time)

| Category | Meaning |
| --- | --- |
| `dns` | Resolution failed |
| `policy_denied` | Blocked address/name/port/scheme before connect |
| `redirect_denied` | Redirect hop failed policy or exceeded max |
| `connect` | TCP dial failed |
| `tls` | TLS handshake / verify failed |
| `timeout` | Deadline exceeded |
| `response_too_large` | Body exceeded cap |
| `http_4xx` / `http_5xx` | Completed HTTP with that class (optional granularity) |

---

## Security test matrix

Executable-style cases for T005 (and registration subset for T004). Use fixtures only.

### Registration-time cases (T004)

| ID | Given | When | Then |
| --- | --- | --- | --- |
| R-01 | `https://example.com/health` with valid interval/timeout | validate | Accept |
| R-02 | `ftp://example.com/` | validate | Reject 400 |
| R-03 | `https://user:pass@example.com/` | validate | Reject 400 |
| R-04 | `http://127.0.0.1/` | validate | Reject 400 |
| R-05 | `http://169.254.169.254/` | validate | Reject 400 |
| R-06 | `http://10.1.2.3/` | validate | Reject 400 |
| R-07 | `http://localhost/x` | validate | Reject 400 |
| R-08 | `https://example.com:22/` | validate | Reject 400 (port not allowlisted) |
| R-09 | `https://example.com:443/` | validate | Accept |
| R-10 | relative `/health` | validate | Reject 400 |
| R-11 | timeout > interval | validate | Reject 400 (domain rules) |

### Connection-time cases (T005) — AC-01…AC-03

| ID | Given | When | Then |
| --- | --- | --- | --- |
| C-01 | Name resolves only to `127.0.0.1` | probe | `policy_denied`; no connect |
| C-02 | Name resolves only to `10.0.0.5` | probe | `policy_denied`; no connect |
| C-03 | Name resolves only to `169.254.169.254` | probe | `policy_denied`; no connect |
| C-04 | Name resolves only to `fe80::1` | probe | `policy_denied`; no connect |
| C-05 | Name has public + private A records | probe | `policy_denied` (any blocked → deny) |
| C-06 | First resolve public; rebinding to private before dial (simulated) | probe | Deny; no successful private connect |
| C-07 | `302` to `http://127.0.0.1/` | follow redirects | `redirect_denied` |
| C-08 | `302` to `http://169.254.169.254/` | follow redirects | `redirect_denied` |
| C-09 | Chain of 4 redirects all public | probe | Fail at redirect cap; no 4th follow |
| C-10 | Slow TTFB beyond deadline | probe | `timeout`; context canceled |
| C-11 | Body larger than 256 KiB | probe | `response_too_large` or truncated classify; no OOM |
| C-12 | Invalid TLS cert (hosted profile) | probe | `tls` |
| C-13 | Valid public fixture HTTPS 200 | probe | Success path; bounded read |

### Operational / AC-04…AC-05

| ID | Given | When | Then |
| --- | --- | --- | --- |
| O-01 | Private-only customer service | design review | Spec requires agent/private path; not “open SG to world” |
| O-02 | Hosted deploy checklist | release gate | Threat model §10 gates checked before enabling probes |
| O-03 | Docs reviewed | T005 start | Product owner / José approves policy; no customer secrets in repo |

---

## Mapping to T002 acceptance criteria

| AC | Coverage |
| --- | --- |
| AC-01 | C-01…C-05; blocklist §; R-04…R-07 |
| AC-02 | C-06…C-08; DNS rebinding + redirect §§ |
| AC-03 | C-09…C-12; bounds § |
| AC-04 | Private targets §; O-01 |
| AC-05 | Threat model doc + this matrix; O-02…O-03 |

---

## Out of scope

- Probe implementation code (T005)
- Real network tests against customer or third-party production hosts
- Production identity provider

## Implementation notes for later tasks

- Keep SSRF validation in outbound adapters / shared security helpers consumed by adapters — **not** in `domain` packages that must stay free of network I/O.
- Domain may keep syntactic URL normalization (`http`/`https`); policy deny lists may live in `application` validation services or `platform/netpolicy` used by use cases (T004) and adapters (T005).
- Prefer table-driven Go tests with synthetic resolvers; never commit private customer URLs.
