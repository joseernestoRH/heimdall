# T011 — Security controls

[Threat model](../../docs/security/private-agent-threat-model.md) · [Destination policy](../../docs/security/private-agent-destination-policy.md) · [Public SSRF](../../docs/security/ssrf-threat-model.md)

## Trust boundaries

| Boundary | Rule |
| --- | --- |
| Console → API | Verified membership; admin-only agent create/enroll/revoke and private binding |
| Agent → control plane | Server-auth enrollment; mTLS thereafter; ownership from certificate, never from frames |
| Control plane → agent | Opaque alias + budgets only; never private URLs, IPs, DNS or redirects |
| Agent → target | Exact local policy, pin DNS, no redirects, no proxy, 256 KiB cap |
| Persistence | Typed outcomes only; no bodies, headers, private URLs, raw errors or keys |

## Identity

- One-use hashed enrollment grant (10 min).
- Leaf TTL 24 h; renew ~66%; ≤5 min previous-fingerprint overlap.
- Revocation closes live sessions and rejects leases/commits immediately.
- Demo Lab CA is isolated; ordinary builds fail closed without an authorized issuer.

## Authorization

- Jobs and results require matching owner, agent, fence, deadline and non-revoked identity.
- Cross-owner presentation is denied without disclosing existence.
- Operators may pause/resume/timing on private monitors; only admins rebind.

## Residual risks

Compromised agent can lie about assigned checks; partitioned agents may finish one in-flight request after revoke. Bound work, reject subsequent commits, and rely on operator egress controls. Production key custody is out of T011 scope.
