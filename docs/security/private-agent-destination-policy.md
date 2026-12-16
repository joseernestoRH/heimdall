# Private agent destination policy

**Status:** T011 AC-02 local agent controls. Does not change public SSRF policy.  
**Related:** [ADR-0011](../adr/0011-private-monitoring-agents.md) · [threat model](private-agent-threat-model.md) · [T002 public SSRF](ssrf-threat-model.md)

## Separation of duties

| Layer | Authority | Rule |
| --- | --- | --- |
| Control plane | Opaque `alias` only | Never supplies a private URL, IP, DNS answer or redirect target |
| Local agent policy | Operator-approved file | Exact alias → URL → permitted IP set |
| Local HTTP executor | Agent runtime | Resolve, pin, dial and classify without following redirects |

Public probe controls remain deny-by-default for private, loopback, link-local and metadata destinations. A private agent does not create a server-side exception for those destinations.

## Policy file

JSON array, at most 100 objects:

```json
[
  {
    "alias": "health-a",
    "url": "http://fixture:8080/health",
    "ips": ["172.29.90.10"]
  }
]
```

Constraints enforced at load time:

- Alias: `^[A-Za-z0-9_-]{1,64}$`, unique, exact match at runtime
- URL: absolute `http`/`https`, no userinfo, query, fragment or percent-encoding
- HTTP ports: `80` or `8080`; HTTPS port: `443`
- Path: simple absolute path without `.` or `..` segments
- `ips`: non-empty, unique, exact private destinations only
- Reject loopback, link-local, CGNAT, public, multicast, unspecified, IPv4-mapped and cloud metadata addresses
- IPv6 private destinations limited to local ULA outside known metadata prefixes
- Hostnames must not be localhost/metadata labels or pure numeric forms
- Literal URL hosts must equal the single permitted IP
- Fail closed on duplicate or unknown JSON keys, oversized files or malformed input
- Load errors never include the path contents, URLs or addresses

## Connection-time enforcement

For each `Check(ctx, alias, timeout)`:

1. Reject unknown aliases and timeouts outside 1–60 seconds as `policy_denied`
2. Look up the local destination; never accept a server-provided URL
3. Resolve hostnames with a strict resolver, or use the literal host IP
4. Require every answer to match the approved set; reject mixed DNS before dial
5. Dial only the first approved, unmapped address with TLS name verification retained for HTTPS
6. Do not configure a proxy, do not reuse connections across checks and do not follow redirects
7. Read at most 256 KiB; classify `response_too_large` when the body exceeds the budget
8. Return existing `check.Result` reasons only — never raw dial, DNS or TLS error strings

Non-observation outcomes for the parent control plane:

- `policy_denied`
- `redirect_denied`

These are not evidence of service failure. Existing transport and HTTP classifications remain for authorized observations.

## Test obligations

Use isolated synthetic fixtures and counting dialers. Denied cases must show zero dials. Redirect cases must show exactly one request. Do not probe customer networks or weaken public controls.
