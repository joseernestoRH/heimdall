# Collection contract

OpenTelemetry Collector contrib 0.167.0 and kube-state-metrics v2.21.0. Heimdall never connects to a host or cluster; collectors push OTLP.

## Profiles in `infrastructure/collector/`

| Profile | Source | Identity |
|---|---|---|
| `host.yaml` | `host_metrics`: cpu, load, memory, disk, filesystem, network | `host.id` and `host.name` from the environment |
| `cluster.yaml` | `prometheus` scraping kube-state-metrics on loopback | `k8s.cluster.name` from the environment |
| `node.yaml` | `kubelet_stats` on `https://<node>:10250`, `auth_type: serviceAccount` | `k8s.cluster.name` from the environment |

Common pipeline: `memory_limiter` (200 MiB), `filter` allowlist, `transform` normalization, `resource`, `batch` (at most 2,000 points, 5 s), `otlp_http` with a bounded queue (100) and retries (at most 60 s). Collection every 30 s. The endpoint must be `https://`. The bearer token is read from `${env:HEIMDALL_INGEST_TOKEN}`. Profiles remove `service.name` and every attribute outside the catalog.

The host profile excludes loop and ram disks, the loopback interface and virtual interfaces, and keeps the per-CPU attribute off.

## kube-state-metrics mapping

| kube-state-metrics | Canonical |
|---|---|
| `kube_pod_info` | `heimdall.pod.info` with node and owner |
| `kube_pod_status_phase` (value 1) | `k8s.pod.phase` 1 to 5 |
| `kube_pod_container_resource_{requests,limits}` for cpu and memory | `k8s.container.{cpu,memory}_{request,limit}` |
| `kube_pod_container_status_restarts_total` | `k8s.container.restarts` as a gauge |
| `kube_pod_container_status_ready` | `k8s.container.ready` |
| `kube_deployment_spec_replicas`, `kube_deployment_status_replicas_available` | `k8s.deployment.{desired,available}` |
| `kube_replicaset_spec_replicas`, `kube_replicaset_status_ready_replicas` | `k8s.replicaset.{desired,available}` |
| `kube_statefulset_replicas`, `kube_statefulset_status_replicas_ready` | `k8s.statefulset.{desired_pods,ready_pods}` |
| `kube_daemonset_status_desired_number_scheduled`, `kube_daemonset_status_number_ready` | `k8s.daemonset.{desired_scheduled_nodes,ready_nodes}` |
| `kube_node_status_allocatable` for cpu and memory | `k8s.node.allocatable_{cpu,memory}` |
| `kube_node_status_condition{condition="Ready"}` (value 1) | `k8s.node.condition_ready` 1, 0, -1 |

Labels `namespace`, `pod`, `uid`, `container` and `node` become resource attributes. IP addresses and all other labels are dropped. A ReplicaSet owner named `<name>-<hash>`, where the hash uses the Kubernetes pod-template-hash alphabet, maps to Deployment `<name>`; this is the heuristic the upstream `k8s_attributes` processor applies by default.

## Manifests in `infrastructure/k8s/collector/`

| Set | Default | Workload | Permissions |
|---|---|---|---|
| `namespace/` | yes | one Deployment: collector plus kube-state-metrics bound to 127.0.0.1, `--namespaces`, `--resources`, `--metric-allowlist` | Role: list, watch on pods, deployments, replicasets, statefulsets, daemonsets |
| `cluster-wide/` | optional | same Deployment for all namespaces and nodes | ClusterRole: the above plus nodes |
| `node/` | optional | unprivileged DaemonSet | ClusterRole: get on `nodes/stats` |
| `openshift/` | optional | replacement NetworkPolicy and settings for `namespace/` | unchanged |

Every pod: `runAsNonRoot`, no privilege escalation, all capabilities dropped, `RuntimeDefault` seccomp, read-only root filesystem, no fixed uid, CPU and memory limits, no host namespaces or host paths. NetworkPolicy denies ingress and allows egress only to DNS, the API server or kubelet, and the placeholder OTLP endpoint. The ingest token is a `secretKeyRef` to a Secret the operator creates; the service account cannot read Secrets.

`nodes/stats` exposes usage of every pod on the node. The node set is therefore opt-in and can filter namespaces in the collector, which narrows export but not the permission.

OpenShift uses the same objects under restricted-v2. The OpenShift files set the OpenShift DNS selector and documents the kubelet serving CA. Pods of legacy DeploymentConfigs appear without a workload.

## Validation

- Go policy tests in `backend/internal/infraprofile` parse profiles and manifests and run in the existing Go CI.
- `infrastructure/collector/validate.sh` runs the collector's `validate` command with a throwaway service-account fixture and `kubeconform` 0.6.7 for Kubernetes 1.31.0. It never contacts a cluster.
- The same script runs the real collector against the fixtures and compares metric names, units, types and attributes with the recorded files.
