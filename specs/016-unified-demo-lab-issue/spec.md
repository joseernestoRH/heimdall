# Feature Specification: Unified Demo Lab

**Feature**: 016-unified-demo-lab-issue
**Created**: 2026-12-29
**Status**: DRAFT
**Issue**: [#43](https://github.com/joseernestoRH/heimdall/issues/43)
**Input**: Unified local Demo Lab on the T015 baseline (issue #43). The folder number 016 is a specification sequence and is not T016.

## Scope

**In scope**:

- One local environment that extends the existing Demo Lab with a single console, a single backend, shared sign-in and shared stores.
- One command to start, inspect, stop and explicitly reset that environment.
- Representative examples for monitors, incidents, private agents, synthetic checks, APM and infrastructure, built from the existing fixtures, producers and collectors.
- Integration, browser and tenant isolation tests, a separate CI job, documentation and the T015 acceptance status.

**Out of scope**: T016 to T021 features, cloud or paid resources, live clusters, customer data, changes to production authentication, authorization, API contracts, storage semantics or the ingest network boundary, new SSRF exceptions, and changes to the focused APM and infrastructure demos.

**Modules**: backend, frontend

## User Scenarios & Testing

### User Story 1 - One environment for every delivered module (Priority: P1)

A developer starts the lab with one command, signs in once and inspects monitors, incidents, agents, synthetic checks, APM and infrastructure with real data.

**Why this priority**: This is the purpose of the issue.

**Independent test**: Start the lab from empty stores and query every module through the same API.

**Acceptance scenarios**:

1. **Given** a clean checkout with the documented prerequisites, **When** the developer runs the start command, **Then** one console and one backend serve every delivered module and the command reports the console address.
2. **Given** a started lab, **When** owner-a queries the API, **Then** it returns monitors with recorded checks, an open incident, a healthy private check from an online agent and a healthy synthetic check.
3. **Given** a started lab, **When** owner-a queries telemetry, **Then** the Java and Go services show requests and errors, and a host and a workload show measurements.
4. **Given** a started lab, **When** a user signs in once in the browser and navigates to monitors, APM and infrastructure, **Then** each page shows the lab data of that owner without another sign-in.
5. **Given** a required port in use or a service that does not become ready, **When** the developer starts the lab, **Then** the command fails with a message that names the problem.

### User Story 2 - Isolation and local safety (Priority: P1)

The shared environment keeps the existing separation between owners and roles and exposes nothing beyond the developer machine.

**Why this priority**: Combining modules must not weaken their protections.

**Independent test**: Query as the second owner and as a viewer, revoke a credential and inspect the environment definition.

**Acceptance scenarios**:

1. **Given** lab data of owner-a, **When** owner-b queries monitors, incidents, agents, APM and infrastructure, **Then** none of owner-a's data is returned.
2. **Given** a viewer of owner-a, **When** the viewer reads lab data and then tries to create a monitor or an ingest credential, **Then** reads succeed and writes are refused.
3. **Given** an ingest credential, **When** it is revoked and used again, **Then** ingest refuses it.
4. **Given** the lab definition, **When** it is inspected, **Then** every published port is on loopback, no ingest port is published, no container is privileged, the probe allowlist is unchanged and generated credentials come only from the start command.

### User Story 3 - Repeatable lifecycle (Priority: P2)

The developer can restart and stop the lab without losing data, remove that data on purpose, and keep using the focused demos.

**Why this priority**: The lab is meant for repeated daily use.

**Independent test**: Run start twice, stop, start again and reset.

**Acceptance scenarios**:

1. **Given** a running lab, **When** the developer starts it again, **Then** no monitor, agent or active lab credential is duplicated.
2. **Given** a running lab, **When** the developer stops it, **Then** producers stop, ports are released, the lab credential is revoked and the stored data remains for the next start.
3. **Given** an enrolled agent whose identity is no longer usable, **When** the developer starts the lab, **Then** the lab enrolls an agent again and the private check recovers.
4. **Given** stored lab data, **When** the developer runs reset with explicit confirmation, **Then** only the lab's data is removed; without confirmation nothing is removed.
5. **Given** this change, **When** the focused APM and infrastructure demos and the existing Demo Lab run, **Then** they behave as before.

### User Story 4 - Documentation (Priority: P3)

A newcomer finds how to run the lab, what its data means and how later modules join it.

**Why this priority**: Required by the issue and useful once the lab works.

**Independent test**: Follow the documented commands and check the listed topics.

**Acceptance scenarios**:

1. **Given** the README and the lab guide, **When** a reader opens them, **Then** they give the commands, address, fixture users, prerequisites, the origin of each kind of data and how later modules attach.
2. **Given** governance documents that call T015 unaccepted, **When** this change is delivered, **Then** they record its acceptance and keep every T-number.

### Edge Cases

- The lab was stopped for longer than the 24 hour agent certificate lifetime.
- The local certificate authority expired after 30 days.
- A start was interrupted halfway.
- The API is unreachable when the lab is stopped, so the credential cannot be revoked then.

## Requirements

### Functional Requirements

- **FR-001**: The lab MUST start one console, one backend, one identity provider and the shared control-plane and telemetry stores with a single command (AC-01).
- **FR-002**: The lab MUST provide, for owner-a, monitor history, one open incident, one private check through an enrolled agent and one synthetic check, all created through the API and executed by the real scheduler (AC-02).
- **FR-003**: The lab MUST provide APM traffic, error and latency data for the Java and Go services and infrastructure measurements for a host and a workload through authenticated ingest (AC-02).
- **FR-004**: A repeated start MUST reuse existing monitors and agents and leave exactly one active lab ingest credential (AC-04).
- **FR-005**: Stopping MUST end all producers, release every published port, revoke the lab credential when the API is reachable and keep stored data (AC-04).
- **FR-006**: Only a separate, confirmed reset MUST delete lab data (AC-04).
- **FR-007**: The lab MUST replace an unusable agent identity or expired local certificate authority on start (AC-04).
- **FR-008**: The focused demos and the existing Demo Lab entry points MUST keep working unchanged (AC-04).
- **FR-009**: Documentation MUST cover commands, address, fixture users, prerequisites, simulated and measured data, limitations and the extension path for T016 and later, and MUST record T015 acceptance (AC-02, AC-06).

### Non-Functional Requirements

- **NFR-001**: Data of owner-a MUST stay invisible to owner-b, viewers MUST stay read-only and revoked credentials MUST be refused (AC-03).
- **NFR-002**: All published ports MUST bind to loopback, ingest MUST stay unpublished, no container may be privileged and the probe allowlist MUST keep its two existing entries (AC-03).
- **NFR-003**: Generated credentials MUST NOT be committed, printed or sent to the browser (AC-03).
- **NFR-004**: Generated APM traffic MUST NOT exceed 3 requests per second in total, and every wait during start MUST have a time limit.
- **NFR-005**: The existing mandatory CI MUST stay green and the lab tests MUST run in CI (AC-05).

## Testing Strategy

Hybrid. The static policy test for the environment definition is written first and runs with the backend suite. Runtime behavior is proven by integration checks against a running lab and by a browser journey, because the feature is the composition of existing services.

## Success Criteria

- **SC-001**: One command and one sign-in are enough to see data in all six areas: monitors, incidents, agents, synthetic checks, APM and infrastructure.
- **SC-002**: A second owner sees zero records of the first owner.
- **SC-003**: Restarting the lab creates zero duplicate examples and loses zero stored records.

## Assumptions

- Producers run at a bounded rate for as long as the lab is up, so measurements stay current. The constrained workload keeps using half a CPU meanwhile.
- The incident example is a dedicated monitor whose target on the existing fixture always fails.
- owner-b keeps only its existing monitor, which makes isolation easy to see.
- The lab reuses the ports and stores of the existing Demo Lab, so the two do not run at the same time and reset also clears data created by the existing Demo Lab.
- The lab tests run in their own CI job on pull requests and on pushes to `main`.

## Clarifications

### 2026-12-29

- Q: Should the lab tests run in a new CI workflow? → A: Yes, approved with the scope of WF-005.
