# Feature Specification: T015 Infrastructure Monitoring

**Feature**: 015-t015-infrastructure-monitoring
**Created**: 2026-12-29
**Status**: DRAFT
**Issue**: [#28](https://github.com/joseernestoRH/heimdall/issues/28)
**Input**: T015 Infrastructure and Kubernetes Monitoring (issue #28): owner-scoped host and workload resource health over the existing telemetry platform.

## Scope

**In scope**:

- Increment 1: portable resource identity, classification of infrastructure metrics during ingest, and owner-scoped queries for CPU, memory, disk, network and workload state.
- Increment 2: collector profiles for hosts, Kubernetes and OpenShift, least-privilege manifests, local fixtures and their validation.
- Increment 3: infrastructure dashboard, local demo and end-to-end tests.

**Out of scope**: mandatory privileged DaemonSet, automatic remediation or any write to a monitored environment, live or customer clusters, cloud deployment, alerting and SLOs (T018), per-process metrics, logs (T017), correlation with APM services or traces, persistent volumes, autoscalers, quotas, Jobs and CronJobs as workload kinds, OpenShift-specific resources, GPUs, exposing OTLP ingest beyond loopback, and changes to DynamoDB control-plane tables.

**Modules**: backend, frontend

## User Scenarios & Testing

### User Story 1 - Resource usage and limits (Priority: P1)

An operator lists the hosts, nodes, workloads, pods and containers that report for their owner and reads usage, limits and state with units.

**Why this priority**: Every later view depends on correct identity and arithmetic.

**Independent test**: Send known metrics over authenticated ingest and compare query responses with hand-computed values.

**Acceptance scenarios**:

1. **Given** a container whose CPU counter grows 15 s in 60 s with a limit of 0.5 cores and whose working set is 256 MiB with a limit of 512 MiB, **When** the operator queries it, **Then** CPU usage is 0.25 cores with utilization 0.5 and memory usage is 268435456 bytes with utilization 0.5, each with its unit.
2. **Given** a host with 4 logical CPUs, 60 busy CPU seconds out of 240 in 60 s, known memory, filesystem, disk and network samples, **When** the operator queries it, **Then** usage, capacity, utilization and rates equal the hand-computed values of the metric contract.
3. **Given** a workload with 3 desired and 2 available replicas and two pods using 0.25 and 0.5 cores, **When** the operator queries it, **Then** replicas are 3 and 2, workload CPU usage is 0.75 cores and replica counts never enter usage.
4. **Given** a pod whose container restarts and resets its CPU counter with a new start time, **When** the operator queries the pod, **Then** the resource id is unchanged, history before and after the restart is present, the restart is marked and no rate is negative.
5. **Given** a pod recreated with the same name and a new instance id, and another pod replaced under a new name, **When** the operator queries them, **Then** the recreated pod keeps its id with two instance segments, the replacement is a new pod, and the workload keeps one continuous history.
6. **Given** a cumulative counter that falls without a new start time, **When** rates are computed, **Then** that interval is unknown with `counter_reset` and the next increase counts from the lower value.
7. **Given** a single cumulative point whose start time is before the window, or two points more than 5 minutes apart, **When** rates are computed, **Then** no rate is invented for that span and it is unknown with a reason.
8. **Given** the same points delivered twice or in another order, **When** they are queried, **Then** the result equals the result of one ordered delivery.
9. **Given** a counter scraped every 60 s, **When** it is charted with 15 s and with 120 s steps, **Then** the increase attributed to the steps equals the increase in the window and covered steps show the same constant rate.
10. **Given** a resource whose latest sample is 6 minutes before the end of the window, **When** it is queried, **Then** the value is stale, has no current value and reports the last observed value and its time.
11. **Given** a container with usage and no limit, or a limit of 0, **When** it is queried, **Then** usage is shown and limit and utilization are unknown with a reason, never 0.
12. **Given** a pod in which one of two containers has no limit, **When** the pod is queried, **Then** the pod limit and utilization are unknown with `limit_not_set`.
13. **Given** a catalogued metric whose identity appears only in point attributes, or that lacks a required identity attribute, **When** it is ingested, **Then** the batch is accepted as ordinary telemetry and no infrastructure resource is created.
14. **Given** a catalogued metric with an unsupported unit or type, a negative value or an unknown dimension value, **When** it is queried, **Then** the affected value is unknown or partial with a reason and the batch is not rejected.
15. **Given** two owners with resources of the same names, **When** one owner queries the other's resource id or uses its cursor, **Then** the response equals that of a missing resource and the cursor is refused.
16. **Given** an owner at the infrastructure series, resource or dimension budget, **When** a batch adds a new one, **Then** the batch is denied, nothing of it is stored and application series of that owner are still accepted.
17. **Given** classified infrastructure records with and without a service name, **When** APM services are listed, **Then** they add no service and no unidentified record, and unclassified records count as before.
18. **Given** records stored before this feature and the new schema, **When** the previous column set is written and read, **Then** both work and old records are not shown as infrastructure.
19. **Given** a query above the point or series limit, **When** it runs, **Then** it is refused as too broad and returns no truncated numbers.
20. **Given** 4 queries of one owner in flight, or a store that exceeds 5 s, **When** another query arrives or the deadline passes, **Then** the fifth is refused as rate limited, the slow one is cancelled and its slot is released.
21. **Given** the same fixture sent as JSON and protobuf over HTTP and as protobuf over gRPC, **When** it is queried, **Then** the three results are equal.

### User Story 2 - Safe collection from hosts and clusters (Priority: P2)

An operator takes a ready collector profile and, for a cluster, manifests that read only what the views need.

**Why this priority**: It connects real sources, and it is where excessive permissions would enter.

**Independent test**: Validate profiles and manifests offline and run the real collector against local fixtures.

**Acceptance scenarios**:

1. **Given** the host, cluster and node collector profiles, **When** they are checked, **Then** every exported metric and attribute is in the catalog, and memory, batch, queue and retry limits are set.
2. **Given** the default manifests, **When** their permissions are checked, **Then** they grant only list and watch on pods, deployments, replicasets, statefulsets and daemonsets of one namespace, and contain no DaemonSet.
3. **Given** any shipped manifest, **When** it is checked, **Then** it grants no access to secrets, configmaps, exec, attach, port-forward or nodes/proxy, no write verb and no wildcard.
4. **Given** any shipped pod specification, **When** it is checked, **Then** it runs as non-root without privilege escalation, capabilities, host namespaces, host paths or a fixed user id.
5. **Given** the cluster and node profiles, **When** their transport is checked, **Then** export uses HTTPS with verification, the kubelet connection is authenticated with verification, and credentials come only from the environment.
6. **Given** a manifest mutated to read secrets, run privileged or skip TLS verification, **When** the policy check runs, **Then** each mutation is rejected.
7. **Given** the OpenShift variant, **When** it is checked, **Then** it uses only standard Kubernetes objects, requests no SCC and produces the same resource identity as Kubernetes.
8. **Given** the backend module, **When** its dependencies are inspected, **Then** no Kubernetes or OpenShift library is present and the backend builds and serves without a cluster.
9. **Given** recorded output of the real collector for the host, kubelet and cluster-state fixtures, **When** it is classified and queried, **Then** every point is classified and the values match the fixtures.

### User Story 3 - Dashboard and local demo (Priority: P3)

An operator browses infrastructure in the console and tries the whole path on a local demo.

**Why this priority**: It makes the values usable once they are correct and safely collected.

**Independent test**: Browser tests with synthetic telemetry and a scripted run of the local demo.

**Acceptance scenarios**:

1. **Given** hosts, nodes, workloads and pods with telemetry, **When** the operator opens the infrastructure page, **Then** each is listed with its kind, state and CPU and memory usage with units.
2. **Given** a workload with usage, requests, limits and replicas, **When** the operator opens it, **Then** usage, request, limit and utilization appear with units, and replicas appear apart from usage.
3. **Given** a resource with stale, unknown and partial values and a gap in its chart, **When** the page renders, **Then** each state is labelled with its reason, stale values show their age and the gap is not drawn as 0.
4. **Given** a pod with a restart and two instances, **When** the operator opens it, **Then** one history is shown with the restart and the instance change marked.
5. **Given** a slow response for a previous owner, filter or window, **When** the selection has changed, **Then** the old data is not shown.
6. **Given** an empty list, a failed query or a 7 day window, **When** the page loads, **Then** it shows the matching empty, failure or unsupported state.
7. **Given** the local fixture, **When** time advances through its scenario, **Then** it serves kubelet and cluster-state data with a restart, a replaced pod, a missing limit and a stopped source.
8. **Given** the local demo definition, **When** it is inspected, **Then** ingest stays on loopback, no container is privileged or mounts the container runtime socket, and the constrained workload has CPU and memory limits.

### Edge Cases

- A counter that starts inside the window counts from its start time only when that span is at most 5 minutes.
- A new start time earlier than the previous point is treated as ambiguous.
- Duplicate points with different values: the higher value wins and the result is partial.
- Utilization above 1 is reported as computed. Ratios of a part to its own total stay within 0 to 1.
- Usage and limit come from different sources and may be sampled at different times.
- A pod without a known owner is listed on its own. A pod owned by an unsupported kind, such as a Job or ReplicationController, is treated the same way.
- Two owners reported for one pod instance: the latest wins.
- A replaced pod that stopped reporting leaves its workload total without making it partial when the remaining pods cover the desired replicas.
- Pods in phase Succeeded or Failed do not contribute to current totals.
- Points timestamped after the end of the window are ignored by that query.
- Host totals per disk, filesystem and interface are shown separately, because summing partitions and virtual interfaces double counts.

## Requirements

### Functional Requirements

- **FR-001**: The system MUST scope every resource to the owner taken from authentication and MUST answer a foreign resource exactly like a missing one.
- **FR-002**: The system MUST classify a metric as infrastructure only when its name is in the fixed catalog and its required identity is present in resource attributes. Any other metric MUST be ingested as before.
- **FR-003**: The system MUST give hosts, nodes, workloads, pods and containers an identity that survives restarts, keep instance changes and restarts visible in one history, and keep workload history across replaced pods.
- **FR-004**: The system MUST compute CPU, memory, disk and network usage, capacity, request, limit and utilization with the formulas and units of the metric contract, and MUST attach a unit to every value.
- **FR-005**: The system MUST derive rates from cumulative and delta counters deterministically across restarts, resets, duplicates, late points and gaps, MUST NOT report a negative rate, and MUST conserve the increase across chart steps.
- **FR-006**: The system MUST aggregate pods into workloads and containers into pods by the metric contract, and MUST keep desired and observed replicas separate from consumption.
- **FR-007**: The system MUST report every value as ok, partial, stale or unknown, with a reason when it is not ok, and MUST NOT present missing data as 0.
- **FR-008**: The system MUST bound infrastructure series, resources and dimensions per owner inside the existing series budget.
- **FR-009**: The system MUST exclude classified infrastructure records from the APM service list and unidentified count, and MUST otherwise keep existing telemetry contracts and stored records readable.
- **FR-010**: The system MUST offer owner-scoped queries to list resources and to read one resource with its current values, chart series, children and lifecycle events.
- **FR-011**: The project MUST provide collector profiles for hosts, cluster state and node usage that export only catalogued metrics and attributes within bounded buffers.
- **FR-012**: The project MUST provide Kubernetes manifests whose default grants read-only access to the workloads of one namespace. No manifest MAY grant secret access, write access or privileged execution, and per-node collection MUST be optional.
- **FR-013**: Shipped profiles MUST verify TLS, authenticate to the kubelet and take credentials from outside the repository, and the policy checks MUST reject violations.
- **FR-014**: The project MUST support OpenShift through the same resource model and restricted, non-privileged manifests.
- **FR-015**: The project MUST provide local fixtures and recorded collector output that prove the profiles produce classifiable data.
- **FR-016**: The console MUST show an infrastructure inventory and a resource detail with units, lifecycle events, and loading, empty, partial, stale, unknown and failure states.
- **FR-017**: The project MUST provide a local demo in which a real collector reads host metrics and cluster fixtures and a constrained workload shows saturation, without exposing ingest beyond loopback.

### Non-Functional Requirements

- **NFR-001**: A query window MUST be between 1 minute and 24 hours, with a step of at least 15 s and at most 120 points per series.
- **NFR-002**: A query MUST process at most 500,000 points and 20,000 series with memory bounded by series and steps, and MUST refuse a larger query.
- **NFR-003**: A query MUST stop after 5 s and an owner MUST have at most 4 infrastructure queries in flight.
- **NFR-004**: Responses MUST hold at most 50 resources per page, 100 children, 32 breakdown entries per metric and 100 lifecycle events.
- **NFR-005**: An owner MUST have at most 5,000 active infrastructure series and 1,000 active resources, and a resource at most 32 values of one dimension per metric (256 for per-CPU series). The series share MUST NOT exceed half of the owner's total budget. Identity and dimension values MUST be at most 253 bytes.
- **NFR-006**: The backend MUST NOT depend on Kubernetes or OpenShift libraries or need a cluster to run.
- **NFR-007**: Existing ingest budgets, atomic batch persistence and retry idempotency MUST NOT weaken.
- **NFR-008**: Rolling back to the T014 binary MUST keep ingest, telemetry and APM queries working.

### Key Entities

- **Resource**: an owner-scoped host, node, workload, pod or container with a stable identity.
- **Instance**: one incarnation of a pod, identified by its platform uid.
- **Stream**: the points of one metric and dimension set for one instance.
- **Measurement**: a value with unit, status, reason and observation time.
- **Lifecycle event**: a restart or an instance change.

## Testing Strategy

Hybrid. Identity, counter, formula and aggregation rules are written test-first, with property-based tests for their invariants, because wrong numbers look plausible. Regression tests pin the existing ingest and APM behavior. Storage adapters share one contract suite on memory and a real local ClickHouse. Profiles and manifests have policy tests with deliberately broken inputs. Changed pages get component and browser tests. Exact-head CI includes the existing mandatory DynamoDB, ClickHouse and Demo Lab checks.

## Success Criteria

- **SC-001**: For the known-load fixtures every value matches the hand-computed result within a relative 1e-9 and carries its unit.
- **SC-002**: No generated input produces a negative rate, a non-finite value or a 0 that stands for missing data.
- **SC-003**: No query returns another owner's data.
- **SC-004**: The shipped manifests contain 0 permissions on secrets and 0 privileged settings.
- **SC-005**: An operator reaches the usage and limit of a workload's container in three selections or fewer.

## Assumptions

- Issue #28 criteria map to US1.1 (AC-01), US1.4 and US1.5 (AC-02), US1.10 and US1.11 (AC-03), US2.2 to US2.4 (AC-04), US2.9 and US3.7 (AC-05).
- Collectors sample every 30 s. A value is stale after 5 minutes without a sample.
- The default cluster setup shows state, requests and limits. Usage needs the optional per-node collector.
- Budgets are proposed local limits, not measured production capacity. About 15 series per pod allows roughly 300 pods per owner.
- A host is identified by its configured id, or by its name when no id is sent. Operators keep cluster names unique per owner.
- Supported workload kinds are Deployment, ReplicaSet, StatefulSet and DaemonSet.
- Retention is the existing telemetry retention.
- The console opens on a 1 h window. The 7 d selection shows an unsupported state.
- Manifests are packaging. They are validated offline and never applied.

## Clarifications

<!-- /sindri.clarify records the answers here. -->

### 2026-12-29

- Q: How is the work split? → A: at most three Work Units: model, ingestion and queries; collection and security; dashboard, demo and end-to-end tests.
- Q: May Kubernetes or OpenShift become a requirement? → A: no, they are monitored environments only.
- Q: How are minor decisions settled? → A: proposed defaults in this plan, approved together with it.
