# OpenShift overlay

This directory is the OpenShift-only addition to `infrastructure/k8s/`. The base manifests are ordinary Kubernetes objects. The Route is the piece that needs `route.openshift.io/v1`.

No OpenShift cluster was contacted while these files were written. Admission, restricted SCC binding, router reachability and a running pod are **unverified**. Do not treat a client-side dry-run as a cluster smoke test.

## Restricted SCC and arbitrary UID

New OpenShift projects land on the **restricted** SCC (restricted-v2 on current releases). These manifests are written for that SCC:

- They do **not** set `runAsUser`, `runAsGroup` or `fsGroup`. OpenShift assigns an arbitrary UID from the project range and a supplemental group. A fixed UID, including the image `USER` `65532`, is rejected when it sits outside that range.
- Pod and container `securityContext` set `runAsNonRoot: true` only, plus `allowPrivilegeEscalation: false`, `capabilities.drop: ["ALL"]`, `seccompProfile.type: RuntimeDefault` and `readOnlyRootFilesystem: true`.
- There is no privileged SCC, no custom permissive SCC and no `anyuid` grant.
- The API image is a static binary. The console image is the Next.js standalone server. Writable paths are `emptyDir` volumes (`/tmp` on both, `/app/.next/cache` on the console) so a random UID can write without owning the image filesystem.
- The image `USER 65532` remains the non-root default for Docker and vanilla Kubernetes. OpenShift overrides the UID at runtime. Image files are world-readable; the process does not need that numeric UID.

`securityContext` cannot prove the SCC by itself. Confirmation requires an authorized cluster: `oc adm policy who-can use scc restricted -n heimdall` and a pod whose `openshift.io/scc` annotation is `restricted` (or `restricted-v2`).

## Route

`route.yaml` targets Service `heimdall-web` port name `http` (container port 3000). TLS is edge termination with cleartext redirected. The host is left empty so the default router generates one.

The base NetworkPolicy allows ingress to console pods only from namespaces labeled `network.openshift.io/policy-group: ingress`. OpenShift applies that label to `openshift-ingress`. If the router cannot reach the Service, check that label before opening the policy.

Apply the overlay separately, and only with approval to talk to that cluster:

```bash
kubectl apply --dry-run=client -f infrastructure/k8s/openshift/route.yaml
```

Client-side dry-run needs the Route CRD in the local discovery cache. Without it, kubectl reports that `route.openshift.io/v1` Route is unknown. That failure is expected off-cluster. It is not evidence the manifest is invalid on OpenShift.
