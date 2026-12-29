# OpenShift variant

Use `../namespace/rbac.yaml` and `../namespace/deployment.yaml` together with the two files here. Everything is a standard Kubernetes object. No SCC is requested and no user id is fixed, so the pods are written for `restricted-v2`. Admission on a real cluster is unverified.

- `configmap.yaml` carries the same profile, so resources get the same identity as on Kubernetes.
- `networkpolicy.yaml` allows DNS to `openshift-dns` on ports 53 and 5353. The API server is usually reached on port 6443; adjust the placeholder rule.
- The optional node collector needs the kubelet serving CA, published in the `kubelet-serving-ca` ConfigMap of `openshift-config-managed`. Copy that bundle and set `ca_file` in `kubelet_stats`.
- Pods of legacy DeploymentConfigs are owned by ReplicationControllers and appear without a workload.
