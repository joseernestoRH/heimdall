# ADR-0011: Private HTTP monitoring via fixed outbound agents

**Status:** T011 implementation proposal approved for local development, 2026-12-16. [Issue](https://github.com/joseernestoRH/heimdall/issues/24) · [threat model](../security/private-agent-threat-model.md)

Keep one scheduler and one control-plane process. A separate non-root agent initiates outbound TLS, enrolls once with a locally generated key, and uses a bidirectional gRPC v1 stream over mutual TLS. The local demo issuer is not production PKI. No enrollment or renewal without an authorized issuer. People continue using OIDC and owner membership, not client certificates.

The monitor has either a public URL (legacy default) or exactly one same-owner agent and an opaque local alias. An admin binds or manually reassigns; an operator may adjust timing and pause/resume but cannot change the private binding. No fallback to another agent, the public worker pool or a server-provided URL. No redirects. No automatic discovery or inbound listener on the agent.

Remote dispatch atomically advances the schedule and records durable work. A bounded session delivers work only after a conditional lease. A lost delivery may cost one observation: **do not dispatch a leased job twice**. The authenticated agent may resubmit a result, including after certificate rotation. Check the generation, deadline, monitor version, assignment and revocation. The job transition and conditional history write share a transaction before ACK. No exactly-once HTTP claim. Missing evidence never implies service failure; eligibility and incident streaks span observation gaps. Retain the existing local check path.

**PR #36 review hardening:** `Commit` and `Expire` use DynamoDB `TransactWriteItems` (check + job terminal + open/leased counters). Pending jobs share the deadline index with leased jobs. Domain jobs carry `AgentID`; lease/commit/replay bind `ownerId`+`agentId`. Durable MaxJobs quotas and terminal TTL apply. Demo Lab base profile does not require agent PKI; agents use an optional compose overlay.

**Second review:** Never complete a job without the observation in the same transaction (no check-less fallback). ACK only after verifying terminal state **and** check existence. Pass `Principal` into Lease/Commit with fingerprint/revoke/deadline/version conditions. Expire CAS on exact status+fence; protect counters from underflow. Agent runtime reserves pending capacity before accepting work and advertises free slots accounting for queued/running/occupancy.

**T012 carryover — snapshot binding:** Commit authorizes against the job’s snapshotted `monitorVersion` / agent assignment, not a live ConditionCheck on the current monitor row. Concurrent admin rebind/delete does not invalidate an in-flight leased result; see ADR-0012 and `TestCommitSucceedsAfterMonitorRebindSnapshot`.

Polling would be simpler but add latency. Groups would require separate local authorizations and failover semantics. A generic proxy would move private destination control outside the approved network. No broker or distributed scheduling is introduced. See [budgets and exercises](../operations/t011-learning-modules.md).
