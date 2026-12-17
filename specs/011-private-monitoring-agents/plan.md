# T011 — Implementation plan

[Issue #24](https://github.com/joseernestoRH/heimdall/issues/24) · [spec](spec.md) · [ADR-0011](../../docs/adr/0011-private-monitoring-agents.md) · [budgets](../../docs/operations/t011-learning-modules.md)

## Goal

Secure outbound private HTTP monitoring via a fixed agent per monitor, opaque local aliases, single-use enrollment, short-lived mTLS certificates, bounded gRPC streams, leases/fencing, and at-most-one durable result per scheduled slot.

## Scope

In: control-plane registration/revocation, Demo Lab issuer, agent binary, local destination policy, scheduler private dispatch, REST Agents API, console Agents UI, isolated lab evidence.

Out: T012+, generic proxy/shell, customer networks, distributed scheduler, AWS/OpenShift live deploy, production PKI, paid CA services.

## Architecture

- Control plane: existing modular monolith + gRPC Agents service + REST `/api/v1/agents*`.
- Data plane: `heimdall-agent` (outbound only). No DynamoDB/AWS credentials on the agent.
- Ports: `AgentRepository`, enrollment consume, `CertificateIssuer`, remote job lease/commit, in-process session registry.
- Monitor `execution`: absent/`public_http` (legacy) or `private_agent` (`agentId` + `alias`, no URL).

## Acceptance mapping

| AC | Implementation | Evidence |
| --- | --- | --- |
| AC-01 | Owner-bound principal, revoke, deny foreign jobs | Negative two-owner tests |
| AC-02 | Opaque alias + local policy before dial | Counting dialer, zero dials |
| AC-03 | Lease/fence, idempotent commit, `OutcomeUnknown` | Replay/expiry/disconnect |
| AC-04 | Renew overlap, same agent ID | Rotation mid-job |
| AC-05 | Demo Lab fixtures, bounds, Playwright | Commands + measurements |

## Increments

1. Spec/ADR/threat/budgets/tutorials
2. Domain + ports + memory/DynamoDB agent/job stores
3. Proto/gRPC/enrollment/PKI
4. Agent runtime (identity, policy, probe, stream)
5. Scheduler private path + missing observations + incidents
6. Review hardening (PR #36): TransactWrite commit/expire, pending+leased expiry, AgentID binding, Demo Lab overlay without mandatory PKI, engineering handbook
6. REST + console
7. Docker/K8s manifests + Demo Lab
8. Tests, CI, AC matrix, runbooks

## Rollback

Stop private dispatch → drain/revoke → archive private monitors via quota-aware delete → never start a pre-T011 scheduler against private rows.
