# T012 — Advanced Synthetic Monitoring

**Feature**: 012-advanced-synthetics
**Created**: 2026-12-17
**Updated**: 2026-12-22
**Status**: AMENDING rejected-review proof and presentation gaps; not technically accepted.
**Input**: Issue #25, PR #37, remaining P1 review finding on head `84c7195`, and the rejected Sindri review of this feature. Reuse this feature. Do not create a new specification number.

[Issue](https://github.com/joseernestoRH/heimdall/issues/25) · [ADR-0012](../../docs/adr/0012-advanced-synthetics.md) · [PR #37](https://github.com/joseernestoRH/heimdall/pull/37)

## Scope

**In scope**: Typed public-worker probes (TCP, DNS, TLS expiry, HTTP assertions, bounded multi-step), opaque secrets, location-aware scheduling and independent per-location results, T011 carryover gates, previously corrected bounded timeouts and check-summary isolation, the remaining P1 correction: incident attribution in read models, and the rejected-review corrections that prove original AC-01, AC-02 and AC-05 and close remaining incident-attribution presentation and evidence gaps.

**Out of scope**: Browser automation, arbitrary scripts, public regional infrastructure, cloud deploy, merge, T013, agent-side non-HTTP probes, redesigning the timeout or check-summary corrections, and any new numbered feature. Missing regression tests for those already-corrected bounds may still be added.

**Modules**: backend, frontend.

## Original acceptance criteria

1. AC-01: Given valid/invalid protocol fixtures, classify each accurately (TCP/DNS/TLS/HTTP assert/multi-step).
2. AC-02: Given a multi-step check, enforce total deadline (60s) and step/body/extract limits.
3. AC-03: Given secrets, no raw values appear in logs/history/UI (opaque IDs only).
4. AC-04: Given multiple locations, display independent results without fabricated aggregation.
5. AC-05: Given denied destination, never dial (including every multi-step destination).

## T011 carryover gates (same PR)

1. Snapshot commit vs concurrent rebind/delete evidenced.
2. Atomic outstanding capacity (queued/busy) on agent delivery evidenced.
3. Enrolled private agent: check, reconnect, renew, revoke, restart evidenced in Demo Lab.

## Additional original constraints

- Existing HTTP monitors retain behavior when probe type is absent/`http`.
- Transport vs semantic vs unknown outcomes remain distinct.
- Expired/revoked agent cannot persist unauthorized results.
- Handbook and backlog/roadmap updated in the same PR.

## User Scenarios & Testing

### User Story 1 - Bound every typed probe timeout (Priority: P1)

An operator configures a typed probe. Nested timeouts stay inside the monitor budget so a worker cannot be reserved beyond that budget or the check interval.

**Why this priority**: Previously remaining P1. Already corrected; keep as regression.

**Independent test**: Create and PATCH typed probes with valid, omitted, overflowing, negative and over-budget nested timeouts; execute with cancellation; confirm the worker is released.

**Acceptance scenarios**:

1. **Given** a monitor whose timeout is 10 seconds, **When** a typed probe is created or patched with a nested timeout of 11 seconds or more, **Then** the request is rejected and the stored monitor is unchanged.
2. **Given** a typed probe that omits nested timeouts, **When** it is created, **Then** each nested timeout inherits the monitor timeout and stays at least 1 second and at most the monitor timeout and 60 seconds.
3. **Given** a nested timeout that is negative or too large to convert safely, **When** create or PATCH is submitted, **Then** the request is rejected before the value is converted.
4. **Given** a stored typed probe whose nested timeout is missing, non-positive or larger than the monitor budget, **When** the check runs, **Then** execution fails closed or is capped to the monitor budget and does not run unbounded.
5. **Given** a running typed probe, **When** the parent work is canceled or the deadline expires, **Then** the probe stops and the scheduler worker is released.
6. **Given** a multi-step check, **When** it runs, **Then** the total deadline is the lesser of 60 seconds and the monitor timeout, and each step is limited by the remaining budget.

### User Story 2 - Keep location results isolated after removal or reassignment (Priority: P1)

An operator removes or reassigns a location. Current status, summaries, overview and charts use only the locations that are configured now. Retained history from a removed location stays labeled and does not change the remaining location’s current result.

**Why this priority**: Previously remaining P1. Check-summary isolation is already corrected; incident attribution is covered by User Story 4.

**Independent test**: Record checks at two locations, rebind or remove one location, then read status, summary, overview, chart series and history.

**Acceptance scenarios**:

1. **Given** retained checks from two locations, **When** the monitor is reduced or rebound to one remaining location, **Then** current status, uptime, percentiles and latest check use only that remaining location.
2. **Given** a selected statistics window, **When** current status is resolved, **Then** status uses the newest eligible observation of each currently configured location and does not depend on which window is selected.
3. **Given** checks from more than one location in the same window, **When** latency or outcome charts are shown, **Then** samples from different locations are never joined into one series.
4. **Given** retained checks from a removed location, **When** history is listed, **Then** those rows remain available and labeled, and they do not change the current summary of remaining locations.
5. **Given** a currently missing observation for a configured location, **When** status is shown, **Then** that location is unknown or pending rather than inheriting another location’s older result.
6. **Given** overview rows and bounded summary reads, **When** locations are reduced or rebound, **Then** the same isolation holds and read budgets remain in force.

### User Story 3 - Preserve original T012 synthetic behavior (Priority: P1)

Operators continue to use typed probes, secrets and independent locations as originally accepted, including T011 carryover gates.

**Why this priority**: T012 is implemented but not technically accepted. Corrections must not regress AC-01 through AC-05.

**Independent test**: Re-run protocol fixtures, secret redaction, denied-destination and multi-location cases, plus recorded carryover evidence.

**Acceptance scenarios**:

1. **Given** valid and invalid protocol fixtures, **When** each typed probe runs, **Then** the outcome is classified accurately.
2. **Given** secrets, **When** results are logged, stored or shown, **Then** only opaque identifiers appear.
3. **Given** a denied destination, **When** any typed probe or multi-step destination is evaluated, **Then** no dial occurs.
4. **Given** multiple currently configured locations, **When** results are displayed, **Then** each location is independent and no fabricated aggregate is shown.
5. **Given** a legacy HTTP monitor with no probe type, **When** it is read or executed, **Then** previous HTTP behavior is retained.
6. **Given** valid and invalid TLS-expiry fixtures, **When** the TLS probe runs, **Then** a currently valid certificate is healthy and an expired or soon-to-expire certificate is classified as TLS expiry.
7. **Given** an HTTP assertion fixture that returns HTTP 200 with a mismatched status, header or JSON value, **When** the assertion probe runs, **Then** the outcome is a semantic failure rather than a transport failure.
8. **Given** a multi-step check whose first or later destination is denied, **When** the check runs, **Then** no dial occurs for the denied destination.

### User Story 4 - Attribute incidents to the location that opened them (Priority: P1)

An operator inspects a multi-location monitor. Each location chart shows only that location’s incidents. Overview reports an open incident only from currently configured locations. Retained incidents from a removed location stay labeled history.

**Why this priority**: Remaining P1. Correct check metrics can still mislead operators if incident markers and overview open-incident reads ignore location.

**Independent test**: Open an agent incident while the public location stays healthy; remove a location that still has an open incident; read a legacy single public monitor.

**Acceptance scenarios**:

1. **Given** a public location that is healthy and an agent location with an open incident, **When** overview and location charts are shown, **Then** overview reports that open incident, the agent chart marks it, and the public chart does not.
2. **Given** an open incident on a location that is later removed, **When** overview is shown for the remaining configured locations, **Then** that removed-location incident is not reported as the monitor’s current open incident.
3. **Given** a legacy single public monitor, **When** incidents are read, **Then** an empty or omitted location is treated as public and existing monitor-wide incident behavior is retained.
4. **Given** incident history that includes a removed location, **When** the history is listed, **Then** those incidents remain visible and labeled with their location.
5. **Given** an incomplete open-incident read for any currently configured location, **When** overview is shown, **Then** the monitor is not reported as having no open incident.
6. **Given** more than one currently configured location with an open incident, **When** overview is shown, **Then** the existing single open-incident field returns the oldest of those current incidents.
7. **Given** an incomplete open-incident read for a monitor, **When** the overview health matrix is shown, **Then** that row shows an explicit unknown incident state rather than looking like a monitor with no open incident.
8. **Given** retained incidents in monitor-window history or incident detail, **When** those incidents are listed or opened, **Then** each incident is labeled with its identity and location, including a legacy empty location treated as public.

### Edge Cases

- Nested timeout omitted, zero, negative, equal to the monitor timeout, one second above it, above 60 seconds, or large enough to overflow conversion.
- PATCH that lowers monitor timeout below a stored nested timeout.
- Persisted typed probe data that bypassed earlier validation.
- Multi-step step timeout larger than remaining total budget.
- Cancellation during DNS, TCP, TLS, HTTP assert or multi-step execution.
- Reduce from two locations to one; rebind an agent location to another agent; remove the location that produced the newest check.
- Missing observation at the remaining location while a removed location still has a recent healthy check.
- History window that contains mixed locations; chart must not connect those samples.
- Bounded summary or history reads that hit page, sample or time limits.
- Legacy incident with empty location; public and agent incidents overlapping the same window; removed-location incident still open after rebind.
- Overview deadline or storage error during one of at most five current-location open-incident reads.
- Two currently configured locations both open; overview must not invent a combined incident identity.
- TLS certificate still valid, already expired, or inside the warning window.
- HTTP assertion with HTTP 200 and a wrong JSON field, missing header, or unexpected status.
- Multi-step total runtime limited by 60 seconds or by a shorter monitor timeout.
- Overview matrix row whose incident lookup is incomplete and whose open-incident field is empty.

## Requirements

### Functional Requirements

- **FR-001**: The system MUST classify TCP, DNS, TLS expiry, HTTP assertion and multi-step fixtures accurately, keeping transport, semantic and unknown outcomes distinct.
- **FR-002**: The system MUST enforce a multi-step total deadline equal to the lesser of 60 seconds and the monitor timeout, plus the existing step, body and extract limits.
- **FR-003**: The system MUST keep secret values out of logs, history and UI, exposing opaque identifiers only.
- **FR-004**: The system MUST report each currently configured location independently and MUST NOT fabricate an aggregate across locations.
- **FR-005**: The system MUST NOT dial a denied destination, including every multi-step destination.
- **FR-006**: The system MUST retain existing HTTP monitor behavior when probe type is absent or `http`.
- **FR-007**: The system MUST keep the T011 carryover gates evidenced on this same feature: snapshot rebind/delete, atomic outstanding capacity, and enrolled-agent lifecycle.
- **FR-008**: The system MUST reject create and PATCH nested probe timeouts that are negative, overflow conversion, less than 1 second, or greater than the monitor timeout or 60 seconds.
- **FR-009**: The system MUST apply the monitor timeout as the default when a nested timeout is omitted, and MUST keep every typed probe within that budget at execution time.
- **FR-010**: The system MUST fail closed or cap execution when stored typed-probe timeout data is invalid, and MUST stop the probe on cancellation or deadline so the scheduler worker is released.
- **FR-011**: The published monitor contract MUST declare nested timeout minimum 1 and maximum 60, with the additional rule that a nested timeout MUST NOT exceed the monitor timeout.
- **FR-012**: Current status, uptime, percentiles, latest check and overview MUST use only currently configured locations, including after a location is removed or reassigned.
- **FR-013**: Current status MUST be independent of the selected statistics window and MUST remain scoped to currently configured locations.
- **FR-014**: Charts and timelines MUST NOT join samples from different locations, including retained samples from removed or rebound locations.
- **FR-015**: Retained checks from a removed location MUST remain stored and labeled in history and MUST NOT change the current summary of remaining locations.
- **FR-016**: Summary, overview and history reads MUST keep the existing owner check and bounded page, sample and time budgets.
- **FR-017**: OpenAPI, this specification, acceptance evidence and the canonical engineering handbook MUST be updated for the timeout and location-isolation corrections.
- **FR-018**: Incident list, detail and monitor-window reads MUST include the stored location identity. An empty or omitted location MUST be treated as public.
- **FR-019**: Each location chart MUST overlay only incidents that belong to that chart’s location.
- **FR-020**: Retained incidents from a removed or rebound location MUST remain stored and labeled in history and MUST NOT be treated as a current incident of a remaining location.
- **FR-021**: Overview MUST look up open incidents only for currently configured locations, with at most one bounded read per configured location and at most five such reads per monitor.
- **FR-022**: If any current-location open-incident read does not finish, overview MUST mark the incident lookup incomplete and MUST NOT report that the monitor has no open incident.
- **FR-023**: When more than one currently configured location has an open incident, overview MUST keep the existing single open-incident field and MUST return the oldest of those current incidents.
- **FR-024**: The published incident contract MUST add location identity without removing existing incident fields, and this specification, acceptance evidence and the canonical engineering handbook MUST be updated for incident attribution.

### Non-Functional Requirements

- **NFR-001**: The system MUST preserve hexagonal boundaries: domain and application logic stay independent of HTTP, storage SDKs and cloud providers.
- **NFR-002**: The system MUST enforce authentication, object ownership and tenant isolation on every monitor, check, summary, overview and incident read or write.
- **NFR-003**: The system MUST keep existing SSRF, secret-redaction and fail-closed authorization policies.
- **NFR-004**: Timeout conversion MUST reject values that cannot be represented safely before duration arithmetic.
- **NFR-005**: Existing clients that ignore unknown incident fields MUST continue to read incident lists, details and overview rows.

### Key Entities

- **Monitor**: owner-scoped check definition with interval, timeout, typed probe and 1–5 locations.
- **Probe specification**: versioned typed configuration, including nested timeouts.
- **Check record**: one observation for one monitor at one location and schedule time.
- **Location**: public worker or enrolled agent identity used in check identity, history and status.
- **Incident**: one open or resolved outage for one monitor at one location. Legacy empty location means public.

## Testing Strategy

Hybrid. Unit tests prove timeout validation, fail-closed execution, cancellation, location-scoped status and location-scoped open-incident lookup. Adapter tests prove TLS-expiry classification, invalid HTTP assertions, the multi-step total deadline and zero dials on every denied multi-step destination. HTTP tests prove create/PATCH rejection, incident `locationId` on list, detail and monitor-window reads, OpenAPI compatibility and owner isolation. Frontend tests prove per-location incident markers, labeled retained incident history, independent location charts, unknown incident state on the overview matrix, and location labels on incident detail. Existing T012 integration, race and Demo Lab checks remain regression gates. A regression test for each remaining P1 is written before the corresponding production change. Evidence records only tests and commands that were actually run.

## Success Criteria

- **SC-001**: Every nested timeout accepted by create or PATCH is between 1 second and the monitor timeout, and never above 60 seconds.
- **SC-002**: A canceled or expired typed probe stops and frees its scheduler worker without waiting for an unbounded nested timeout.
- **SC-003**: After a location is removed or reassigned, current status and statistics of each remaining location ignore retained observations from locations that are no longer configured.
- **SC-004**: Charts show one series per currently configured location and do not connect unrelated location samples.
- **SC-005**: Original AC-01 through AC-05 and the T011 carryover gates remain evidenced after the corrections.
- **SC-006**: A healthy public location and an open agent incident produce an overview open incident and an agent-chart marker, and the public chart stays unmarked.
- **SC-007**: After a location is removed, its retained incidents stay labeled in history and do not appear as the remaining location’s current open incident.
- **SC-008**: A legacy single public monitor keeps previous incident reads, treating an empty location as public.
- **SC-009**: An incomplete current-location incident read is never shown as “no open incident”, including on the overview health matrix.
- **SC-010**: Valid and invalid TLS-expiry and HTTP-assertion fixtures are classified accurately, and AC-01 evidence cites those fixtures.
- **SC-011**: A multi-step check stops at `min(60s, monitor timeout)`, and a denied multi-step destination produces zero dials.

## Assumptions

- Nested timeout default is the monitor timeout. The previous implicit 5-second or 10-second runner fallbacks apply only when no monitor timeout is available, and are still capped by the monitor budget at execution.
- Monitor timeout remains 1–60 seconds and MUST NOT exceed interval, as already required.
- A nested timeout equal to the monitor timeout is allowed.
- PATCH that lowers the monitor timeout rejects stored or submitted nested timeouts that would then exceed the new budget.
- Multi-step total deadline is `min(60s, monitor timeout)`.
- Checks from removed locations stay in retained history with their original location label.
- Current charts use currently configured locations only. The history table may still list labeled rows from removed locations.
- Empty location on a legacy check or incident is treated as the public location.
- No stored-check or stored-incident migration is required; isolation and attribution are applied at read and presentation time.
- Incident list reads remain monitor-wide and bounded; location charts filter markers from that list using the returned location identity.
- Overview keeps one `openIncident` field for API compatibility. When several current locations are open, the oldest incident is returned.
- Existing T012 issue, branch and `specs/012-advanced-synthetics` remain the only feature artifacts.
- No merge, deploy or T013 work is authorized by this correction.
- Timeout and check-summary corrections already on this branch are not redesigned. Missing regression tests for those bounds may still be added.
- Rejected-review corrections stay on this feature and branch. They do not authorize merge, deploy or T013.

## Clarifications

### 2026-12-22

- Q: What bound applies to nested timeouts? → A: `1s .. min(monitor timeout, 60s)`; omitted nested timeouts inherit the monitor timeout.
- Q: What happens to history from a removed location? → A: Keep labeled retained rows; exclude them from current status, summary, overview and charts of remaining locations.
- Q: Does reducing to one location restore mixed unfiltered summaries? → A: No. Remaining current results stay filtered to currently configured locations.
- Q: May this work create a new feature number, merge, deploy or start T013? → A: No.
- Q: When more than one currently configured location has an open incident, what should overview’s single `openIncident` field return? → A: Keep one field for API compatibility and return the oldest current open incident. If any current-location read is incomplete, `IncidentKnown` stays false and a missing incident must not be read as none.
- Q: Does the rejected review require new requirement numbers? → A: No. Existing FR-001, FR-002, FR-005, FR-018, FR-020, FR-022 and SC-005/SC-009 already require the missing proof and presentation. New work adds tests, the overview-matrix unknown state, incident identity labels and truthful evidence.
- Q: May timeout or check-summary production behavior be redesigned while adding the missing deadline test? → A: No. Add the regression test. Change production timeout code only if that test fails.
