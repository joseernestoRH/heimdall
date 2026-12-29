# Data model: T015 infrastructure monitoring

Additive columns on `heimdall.telemetry_records`. Existing columns, including the merged `attributes` map, keep their content. The memory adapter stores the same fields on the record.

| Column | Type | Content |
|---|---|---|
| `infra_kind` | LowCardinality(String) | host, node, workload, pod, container; empty when unclassified |
| `infra_id` | String | resource id |
| `infra_pod_id` | String | id of the owning pod for pods and containers |
| `infra_scope` | String | cluster name, or environment for hosts |
| `infra_namespace` | String | namespace, empty for hosts and nodes |
| `infra_name` | String | display name |
| `infra_instance` | String | pod uid |
| `infra_labels` | Map(String, String) | allowlisted identity, owner and node attributes from the resource, and catalogued dimensions from the point |

A bloom filter skip index on `infra_id` is added. Retention and TTL are unchanged. Derived fields are not charged to the normalized batch budget.

## Classification

1. The decoder looks up the metric in the catalog and builds the candidate from resource and point attributes separately.
2. A missing or invalid required identity attribute leaves the record unclassified.
3. An invalid optional owner or node attribute is dropped.
4. An unsupported unit, type or dimension keeps the record classified and marks the point unusable, so the view can explain it.

## Budgets

Held in process memory per owner, with the existing reserve, commit, rollback and 1 hour idle expiry.

| Budget | Limit | Key |
|---|---|---|
| Infrastructure series | 5,000, or half of `HEIMDALL_TELEMETRY_MAX_SERIES` when that is lower | existing `series_id` |
| Resources | 1,000 | `infra_id` |
| Dimension values | 32 | resource, metric and `device`, `mountpoint` or `interface` |

The `cpu` dimension of `system.cpu.time` is capped at 256 values. Overflow denies the batch, as the existing budget does. Both budgets are reserved or neither is.

## Derived at query time

Resource inventory, pod ownership, children, measurements, chart series and lifecycle events. There is no separate inventory table, so a resource exists while it has retained points in the queried window.
