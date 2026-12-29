# Infrastructure metric contract

Source names, units and types were read from opentelemetry-collector-contrib v0.167.0 and kube-state-metrics v2.21.0.

## Constants

| Name | Value |
|---|---|
| Window | `(from, to]` |
| Freshness horizon `F` | 5 minutes. Also the longest counter interval and the lookback before `from` |
| Reference time `T` | `min(to, now)` |
| Presence horizon `P` | 2 minutes |
| Full coverage | covered time ≥ 90 % of the evaluated span |
| Nominal collection interval | 30 s |

## Identity

Taken from resource attributes only. The resource id is the hex SHA-256 of the length-prefixed owner id, kind and key parts.

| Kind | Key | Instance |
|---|---|---|
| host | `deployment.environment.name` (optional), `host.id` or else `host.name` | start time of its counters |
| node | `k8s.cluster.name`, `k8s.node.name` | start time of its counters |
| workload | `k8s.cluster.name`, `k8s.namespace.name`, kind, name | none |
| pod | `k8s.cluster.name`, `k8s.namespace.name`, `k8s.pod.name` | `k8s.pod.uid` (required) |
| container | pod key, `k8s.container.name` | `k8s.pod.uid` |

The host key records whether it came from `host.id` or `host.name`. `container.id`, image tags and the node of a pod are never part of a key. Values are 1 to 253 bytes of valid UTF-8 without control characters.

The metric name fixes the kind. The owner of a pod instance is read from `k8s.deployment.name`, `k8s.statefulset.name`, `k8s.daemonset.name` or `k8s.replicaset.name`, in that order, on any record of that instance in the scanned range. The latest record wins.

| Event | Identity | History |
|---|---|---|
| Container restart or host reboot (new start time) | unchanged | continuous, `restart` event |
| Pod recreated with the same name (new uid) | unchanged | continuous, `instance_changed` event |
| Pod replaced under another name | new pod | the workload stays continuous |

## Catalog

`counter` means a monotonic sum. `level` means a gauge or a non-monotonic cumulative sum.

| Source | Kind | Type | Unit | Dimensions |
|---|---|---|---|---|
| `system.cpu.time` | host | counter | `s` | `state` ∈ user, nice, system, interrupt, softirq, idle, wait, steal; optional `cpu` |
| `system.cpu.logical.count` | host | level | `{cpu}` | |
| `system.cpu.load_average.{1m,5m,15m}` | host | level | `{thread}` | |
| `system.memory.usage` | host | level | `By` | `state` ∈ used, free, buffered, cached, inactive, slab_reclaimable, slab_unreclaimable |
| `system.memory.limit` | host | level | `By` | |
| `system.filesystem.usage` | host | level | `By` | `mountpoint`, `state` ∈ used, free, reserved |
| `system.disk.io` | host | counter | `By` | `device`, `direction` ∈ read, write |
| `system.disk.io_time` | host | counter | `s` | `device` |
| `system.network.io` | host | counter | `By` | `device`, `direction` ∈ receive, transmit |
| `system.network.errors` | host | counter | `{errors}` | same |
| `system.network.dropped` | host | counter | `{packets}` | same |
| `{container,k8s.pod,k8s.node}.cpu.time` | by prefix | counter | `s` | |
| `{container,k8s.pod,k8s.node}.memory.working_set` | by prefix | level | `By` | |
| `{container,k8s.pod,k8s.node}.filesystem.{usage,capacity}` | by prefix | level | `By` | |
| `{k8s.pod,k8s.node}.network.io` | by prefix | counter | `By` | `interface`, `direction` |
| `{k8s.pod,k8s.node}.network.errors` | by prefix | counter | `1` | `interface`, `direction` |
| `k8s.container.cpu_{request,limit}` | container | level | `{cpu}` | |
| `k8s.container.memory_{request,limit}` | container | level | `By` | |
| `k8s.container.restarts` | container | level | `{restart}` | |
| `k8s.container.ready` | container | level | empty | |
| `k8s.pod.phase` | pod | level | empty | |
| `heimdall.pod.info` | pod | level | empty | carries owner and node attributes; value 1 |
| `k8s.{deployment,replicaset}.{desired,available}` | workload | level | `{pod}` | |
| `k8s.statefulset.{desired_pods,ready_pods}` | workload | level | `{pod}` | |
| `k8s.daemonset.{desired_scheduled_nodes,ready_nodes}` | workload | level | `{node}` | |
| `k8s.node.allocatable_cpu` | node | level | `{cpu}` | |
| `k8s.node.allocatable_memory` | node | level | `By` | |
| `k8s.node.condition_ready` | node | level | empty | |

Other point attributes are ignored by infrastructure queries. Two raw series that collapse into one stream follow the duplicate rule.

## Output units

`cores`, `bytes`, `bytes_per_second`, `per_second`, `ratio`, `count`, `threads`, `state`. A ratio of 1 is 100 %.

## Formulas

`rate(x)` is defined under Counters. `a / b` with a missing or non-positive `b` is unknown.

### Host

| Output | Formula | Unit |
|---|---|---|
| cpu.usage | `rate(busy)`, busy = user + nice + system + interrupt + softirq | cores |
| cpu.capacity | `system.cpu.logical.count` | cores |
| cpu.utilization | `Δbusy / Δtotal`, total = busy + idle + wait + steal | ratio |
| cpu.iowait, cpu.steal | `Δwait / Δtotal`, `Δsteal / Δtotal` | ratio |
| load.{1m,5m,15m} | latest value | threads |
| load.per_core | `load.1m / cpu.capacity` | ratio |
| memory.usage | `used` | bytes |
| memory.capacity | `system.memory.limit`, else the sum of all reported states | bytes |
| memory.utilization | `memory.usage / memory.capacity` | ratio |
| filesystem.usage, .capacity, .utilization (per mount) | `used`, `used + free + reserved`, `used / capacity` | bytes, bytes, ratio |
| disk.read, disk.write (per device) | `rate(system.disk.io)` | bytes_per_second |
| disk.busy (per device) | `min(1, rate(system.disk.io_time))` | ratio |
| network.receive, .transmit (per device) | `rate(system.network.io)` | bytes_per_second |
| network.errors, .dropped (per device) | sum of both direction rates | per_second |

CPU ratios use only intervals in which every state stream of that host is valid and `idle` is present. An absent `reserved` state counts as 0; `used` and `free` are required.

### Container, pod, node

| Output | Formula | Unit |
|---|---|---|
| cpu.usage | `rate(*.cpu.time)` | cores |
| memory.usage | `*.memory.working_set` | bytes |
| cpu.limit, memory.limit | container limit; for a node, allocatable | cores, bytes |
| cpu.request, memory.request | container request | cores, bytes |
| *.utilization | `usage / limit`, not clamped | ratio |
| *.request_ratio | `usage / request`, not clamped | ratio |
| filesystem.usage, .capacity, .utilization | `usage`, `capacity`, `usage / capacity` | bytes, bytes, ratio |
| network.receive, .transmit, .errors | sum over interfaces of the rates (pod and node) | bytes_per_second, per_second |
| restarts.total | `k8s.container.restarts` | count |
| restarts.increase | sum of positive differences between consecutive points of one instance in the window | count |
| ready | 1 ready, 0 not ready; node -1 is unknown | state |
| phase | 1 pending, 2 running, 3 succeeded, 4 failed, 5 unknown | state |

### Workload

| Output | Formula | Unit |
|---|---|---|
| replicas.desired | desired, desired_pods or desired_scheduled_nodes | count |
| replicas.available | available, ready_pods or ready_nodes | count |
| replicas.missing | `max(0, desired - available)` | count |

## Aggregation

- Pod usage comes from `k8s.pod.*`. Only when the pod has no such stream in the scanned range is it the sum of its containers. The two are never added.
- Pod and workload requests and limits are sums over member containers. Workload usage is the sum over member pods.
- **Present members** at time `t`: let `n` be the newest sample of the group at or before `t`. A member is present when its latest sample is in `[n - P, n]` and its pod is not succeeded or failed.
- **Level** of a group = sum of the latest values of present members.
- **Rate** of a group over a span = `Σ member increases / U`, where `U` is the union of the members' covered intervals.
- **Limit** of a group requires a limit on every present member container, otherwise unknown `limit_not_set`.
- **Request** of a group sums the reported requests; a member without one adds 0. With none reported it is unknown `request_not_set`.
- A group ratio is computed only when usage and limit cover the same members.
- A member that has state but no usage, or a departed member while fewer pods than desired are present, makes the group usage partial `missing_members`.
- For a recreated pod, the current value is that of its newest instance.

## Counters

A stream is one resource, instance, metric and dimension set. Points are ordered by time. Duplicates at one time count once; if values differ the higher wins and the result is partial `conflicting_points`.

For consecutive cumulative points `p` and `q`:

| Case | Result |
|---|---|
| `q.t - p.t > F` | gap, nothing counted |
| same start, `q.v ≥ p.v` | increase `q.v - p.v` over `(p.t, q.t]` |
| same start, `q.v < p.v` | unknown interval `counter_reset`; `q` is the next baseline |
| `p.t ≤ q.start < q.t` | restart: increase `q.v` over `(q.start, q.t]`; `(p.t, q.start]` is uncovered |
| any other change of start | unknown interval `ambiguous_series` |

The first point of a stream counts `q.v` over `(q.start, q.t]` when `q.start` is known, after `from` and at most `F` before `q.t`. Otherwise it is only a baseline (`missing_baseline`).

A delta point counts its value over `(start, t]` when `0 < t - start ≤ F`. A delta point overlapping the previous one is dropped and the result is partial `overlapping_points`.

**Attribution.** An interval contributes to a span in proportion to their overlap. `rate = Σ attributed increase / covered time`. The same function serves the current value and every chart step.

## Evaluation

- **Current level** at `T`: the latest sample. Older than `F` → `stale`.
- **Current rate** at `T`: over `(T - F, T]`. If the stream has samples but its latest valid interval ended before `T - F` → `stale`. Coverage is measured from the later of `T - F` and the stream's first point up to its latest point.
- **Chart step** `(a, b]`: levels use the arithmetic mean of samples in the step; groups use the group value at `b`, provided the group has a sample in `(b - F, b]`. Rates use the attribution above. A step without data is unknown `no_data` and is never interpolated.
- Ratios in a step combine operands of that same step.

| Status | `value` | Meaning |
|---|---|---|
| ok | number | complete |
| partial | number | usable but incomplete; has `reason` |
| stale | null | last observation older than `F`; `lastValue` and `observedAt` are set. For a rate, `lastValue` is the rate of the last valid interval. List summaries may omit `lastValue` |
| unknown | null | cannot be computed; has `reason` |

Coverage below 90 % gives partial `low_coverage`. Zero coverage gives unknown.

Reasons: `no_data`, `stale`, `missing_baseline`, `counter_reset`, `ambiguous_series`, `conflicting_points`, `overlapping_points`, `low_coverage`, `invalid_points`, `unsupported_type`, `unsupported_unit`, `limit_not_set`, `request_not_set`, `missing_members`, `no_members`, `query_too_broad`.

Invalid points: negative, non-finite or above 2^53 values (except node readiness -1), fractional counts, enum values outside their range, unknown enum dimensions. Points flagged as having no recorded value are skipped.

## Invariants

1. Every non-null value is finite and ≥ 0.
2. `value` is null exactly when status is stale or unknown. `reason` is empty exactly when status is ok.
3. The result does not depend on arrival order or on repeated identical points.
4. No counter difference is taken across instances or start times.
5. For one stream, the increases attributed to consecutive steps add up to the increase attributed to their union.
6. Host `cpu.utilization`, `cpu.iowait`, `cpu.steal`, `filesystem.utilization` and `disk.busy` lie in [0, 1].
7. A group level lies between the largest member value and the sum of all members, and does not depend on member order.
8. Covered time never exceeds the span.
9. The same key in the same owner always gives the same id; different owners or kinds never share one.
