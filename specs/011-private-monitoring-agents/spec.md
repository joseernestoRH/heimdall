# T011 — Private Monitoring Agents

[Issue and approved budgets](https://github.com/joseernestoRH/heimdall/issues/24#issuecomment-7784529425) · [ADR-0011](../../docs/adr/0011-private-monitoring-agents.md)

1. AC-01: At registration, lease and commit, deny mismatched ownership and revoked or expired identities. Two synthetic owners must remain isolated.
2. AC-02: The server never supplies a URL. Reject destinations outside an agent's exact local policy before dialing, including ambiguous DNS. Never follow a redirect.
3. AC-03: At most one durable result per scheduled monitor slot. After handoff never repeat a request. A missing observation is not a service failure and does not reset incident streaks. Exercise expiry, disconnect and replay after commit.
4. AC-04: A renewed certificate reconnects as the same agent; retain authorization for pending work within its original deadline. Revocation takes precedence.
5. AC-05: Use real, isolated local HTTP fixtures, bounded queues, non-root containers, persistence checks and role-aware browser tests. Report measurements separately from targets.

REST: `GET/POST /api/v1/agents`, `GET /api/v1/agents/{agentId}`, `POST .../{agentId}/enrollments`, `POST .../{agentId}/revoke`. Monitor `execution` is `public_http` or `private_agent`; absent means public. Private fields are `agentId` and `alias`, with no URL. No conversion between modes by PATCH. Only admin may create/rebind private monitors. No T012 features.

Migration: provision agent storage before opting in. Old monitor rows need no rewrite. Keep both T010 migration gates. Before rollback stop dispatch, drain and revoke agents, archive private monitors and remove them through quota-aware deletion. Never start an older scheduler against private rows. No deployment authorized.
