# Research: T015

Checked on 2026-12-29 against upstream sources at the pinned tags and local runs of `otel/opentelemetry-collector-contrib:0.167.0`.

## Findings

- Component names in 0.167.0 are `host_metrics`, `kubelet_stats`, `k8s_cluster`, `k8s_attributes` and `otlp_http`.
- `system.cpu.time` is aggregated across CPUs by default; `cpu` is opt-in. `system.memory.limit` is off by default. Memory states are documented to add up to the limit. Counters start at boot time.
- Inside a container the filesystem scraper emitted nothing until virtual filesystems were included for explicit mount points.
- `kubelet_stats` needs only `get nodes/stats`. Its `{request,limit}_utilization` metrics and `extra_metadata_labels` also need `nodes/pods`. `kubeConfig` auth goes through the API server proxy. Several upstream examples set `insecure_skip_verify: true`.
- `kubelet_stats` read a static `/stats/summary` fixture and used the kubelet start time of each object. Its pod and container resources carry no node or owner.
- `k8s_cluster` 0.167.0 watches a fixed list of kinds, including services, quotas and autoscalers, and puts no owner on pod metrics.
- The standard kube-state-metrics ClusterRole can list secrets. `--resources` and `--metric-allowlist` restrict what it watches and exports. The image `registry.k8s.io/kube-state-metrics/kube-state-metrics:v2.21.0` exists.
- `filter`, `transform` and `groupbyattrs` turned kube-state-metrics labels into resource attributes and the restart counter into a gauge.
- Collector `validate` accepts in-cluster profiles off-cluster when given a dummy service-account directory.

## Choice of cluster-state source

kube-state-metrics, because issue #28 names it, its watched resources can be narrowed to five kinds, and `kube_pod_info` carries ownership without a second API watcher. `k8s_cluster` was rejected for its fixed watch list. Canonical names follow its vocabulary.

## Not verified

Behavior on a real Kubernetes or OpenShift cluster, admission under restricted-v2, and whether managed kubelets present certificates valid for the node address. No cluster was contacted.
