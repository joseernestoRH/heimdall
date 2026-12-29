# Collector manifests

Packaging for the [collector profiles](../../collector/README.md). These files have been validated offline only. They have not been applied to any cluster, and applying them needs separate approval.

| Set | Use | Permissions |
|---|---|---|
| `namespace/` | Default. State, requests and limits of one namespace | Role: list and watch pods, deployments, replicasets, statefulsets, daemonsets |
| `cluster-wide/` | Optional. The same for every namespace, plus nodes | ClusterRole: the above plus nodes |
| `node/` | Optional. CPU, memory, filesystem and network usage from each kubelet | ClusterRole: get `nodes/stats` |
| `openshift/` | Replacements for `namespace/` on OpenShift | Unchanged |

## Before use

1. Replace `placeholder-namespace`, `placeholder-cluster` and `otlp.example.invalid`.
2. Replace the documentation addresses in `networkpolicy.yaml`. Many clusters need the API server's endpoint address and port 6443 after service translation.
3. Create the Secret `heimdall-ingest` with key `token` in the collector's namespace. The service account cannot read Secrets.
4. Pin images by digest.

## What the permissions expose

- Listing pods reveals full pod specifications, including literal environment values and annotations.
- `nodes/stats` reveals usage of every pod on the node. `HEIMDALL_NAMESPACES` narrows export only.
- kube-state-metrics listens on the pod's loopback. Keep one replica; two would duplicate data.

## Kubelet certificates

The node collector verifies the kubelet certificate against the cluster CA and connects to the node IP. Kubelets with self-signed serving certificates fail. Enable CA-signed serving certificates or mount the right CA and set `ca_file`. For IPv6 node addresses, bracket the address in the endpoint.
