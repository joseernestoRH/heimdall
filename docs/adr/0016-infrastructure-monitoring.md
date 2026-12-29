# ADR-0016: Infrastructure monitoring

**Status:** Proposed for T015, 2026-12-29. [Issue](https://github.com/joseernestoRH/heimdall/issues/28)

## Context

Operators need usage, limits and state of hosts and workloads. Heimdall already ingests OTLP and stores it in ClickHouse or memory. Kubernetes and OpenShift are monitored environments and must not become a requirement of Heimdall.

## Decision

- **External collectors do all collection.** Heimdall has no cluster client and makes no outbound call for this feature.
- **A fixed catalog** of source metrics decides what is infrastructure and which kind of resource it describes. Identity comes only from resource attributes; dimensions only from point attributes. A point that cannot be classified is stored as ordinary telemetry.
- **Additive columns** (`infra_*`) and one skip index on the existing telemetry table. The existing columns keep their content. There is no inventory table: a resource exists while it has points in the queried window.
- **Stable identity.** A pod is identified by cluster, namespace and name. Its uid is an instance, so a recreated pod keeps one history and the change is an event. A container restart or host reboot is a new counter start time.
- **Arithmetic in `domain/infra`**, over points streamed by `ports.InfraStore`. Counter increases are attributed to chart steps in proportion to overlap, so the result does not depend on the scrape interval.
- **Every measurement has a unit and a status** (`ok`, `partial`, `stale`, `unknown`). Data older than 5 minutes is stale. Missing data is never 0.
- **Budgets inside the existing series budget:** at most 5,000 infrastructure series and at most half of the owner's budget (one when that budget is 1), 1,000 resources, 32 values per dimension (256 CPUs). Both budgets are reserved or neither is.
- **APM ignores classified records** in its service list, unidentified count and service lookup.
- **Bounded queries** under `/api/v1/infra`: 1 minute to 24 h, at most 120 steps, 500,000 points, 20,000 series, 5 s, 4 in flight per owner.

The full rules are in the [metric contract](../../specs/015-t015-infrastructure-monitoring/contracts/metrics.md) and the [API contract](../../specs/015-t015-infrastructure-monitoring/contracts/infra-api.md).

## Choices a reader may not expect

- The owner of a pod instance is the latest one reported in the scanned range.
- Only resources with points of their own are listed. A parent link is returned only when the parent has points in the window.
- A lower cumulative value with the same start time is an unknown interval (`counter_reset`).
- Workload usage falls back to container usage per pod instance and per metric, only when that instance has no pod stream in the scanned range. The stale rate of such a pod sums the last rates of the containers that reported within the presence horizon of its newest interval.
- Duplicates at one time with different temporality make that interval unknown (`ambiguous_series`), whatever their order. After any change of temporality no interval reaches back across it.
- Evaluation indexes containers by pod instance and stops when the query deadline passes.
- A present member whose CPU coverage lags its group by more than 2 minutes makes group usage partial (`missing_members`) and leaves the ratio unknown. A normal pod replacement stays `ok`.
- A pod that contributes usage without container records makes the group utilization unknown (`limit_not_set`) and the request ratio unknown (`missing_members`).
- `restarts.increase` sums every instance in the window; `restarts.total` is that of the newest instance.
- A stale derived value carries the time of its oldest stale operand. `cpu.iowait` and `cpu.steal` are unknown when the host does not report that state.
- A stale inventory item reports every summary value as stale. An item that does not fit the scan limit is unknown with `query_too_broad`.
- Children use the shape of inventory items. The detail also carries `freshness`.
- Scanned points carry only the labels that distinguish streams.

## Collection

- Cluster state comes from kube-state-metrics, normalized in the collector to canonical `k8s.*` names. `heimdall.pod.info` carries the owner and node of a pod. The `k8s_cluster` receiver was rejected because it watches a fixed, wider set of kinds and reports no owner.
- The default manifests read the workloads of one namespace. Cluster-wide and per-node collection are opt-in. No manifest grants secret or write access or privileged execution.
- Profiles fix HTTPS and certificate verification. Go policy tests check profiles and manifests in the existing CI.

## Rejected alternatives

- **Pod uid as identity:** splits the history of a recreated StatefulSet pod.
- **Reusing the APM accumulator:** different semantics, and T014 code stays unchanged.
- **SQL aggregation or a new table:** two implementations, or a write that is no longer atomic.
- **One shared series pool:** pod churn could starve APM.

## Consequences

- Query cost grows with the points in the window. One local measurement read 500,000 points from ClickHouse in about 2.6 s, before evaluation.
- Budgets are held per process.
- Any ingest credential of an owner can report any resource of that owner.

## Rollback

Run the T014 binary. It ignores the new columns. Infrastructure records then count as unidentified APM records until retention removes them.
