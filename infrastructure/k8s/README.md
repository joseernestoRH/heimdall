# Kubernetes and OpenShift manifests

Minimal manifests for the same OCI images Compose builds: `heimdall-api:local` and `heimdall-web:local` (`infrastructure/local/docker-compose.yml`). There is no Helm chart.

These files are packaging. They do not deploy Heimdall, create cloud resources or authorize a cluster apply.

| File | What it declares |
| --- | --- |
| `namespace.yaml` | Namespace `heimdall` |
| `configmap.yaml` | Non-secret API and console settings |
| `api-deployment.yaml` | One API pod, which is also the only scheduler |
| `api-service.yaml` | ClusterIP on port 8080 |
| `web-deployment.yaml` | Next.js console on port 3000 |
| `web-service.yaml` | ClusterIP on port 3000 |
| `networkpolicy.yaml` | Default-deny ingress, web → API, DNS and HTTPS egress |
| `openshift/route.yaml` | OpenShift Route in front of the console Service |

Replace `image:` with an immutable digest before a cluster pull. The `:local` tags exist so a developer can `docker load` the Compose images into a local cluster. `imagePullPolicy: IfNotPresent` matches that workflow.

## Scheduler and migration gate

The API Deployment is `replicas: 1` with `strategy: Recreate`. Kubernetes deletes the existing pod before creating the replacement, so two schedulers do not run together. Do not raise the API replica count. The console Deployment stays at one replica in this minimal set and still uses a rolling update with `maxSurge: 0` and `maxUnavailable: 1`; extra console replicas would not start another scheduler.

Hosted mode requires verified proofs from both `/heimdall-migrate-incident-owners` and `/heimdall-reconcile-monitor-quota`, regardless of `HEIMDALL_MIGRATION_REQUIRED`. Until then, `/health/ready` and protected operations return 503 and workers stay stopped. `/health/live` stays up. Use the same immutable image, separate offline job identities and [exclusive maintenance](../../docs/operations/runbooks.md). An incident dry-run alone is not completion:

```bash
# After images are loaded locally — plan-only; do not apply a live cluster Job without José's approval.
docker run --rm --entrypoint /heimdall-migrate-incident-owners \
  -e HEIMDALL_MONITOR_STORE=dynamodb \
  -e HEIMDALL_DYNAMODB_INCIDENTS_TABLE=placeholder-incidents \
  -e HEIMDALL_DYNAMODB_MONITORS_TABLE=placeholder-monitors \
  -e HEIMDALL_MIGRATE_CHECKPOINT_URI=placeholder-incidents \
  heimdall-api:local --dry-run
```

See `docs/operations/runbooks.md` and `docs/architecture/incident-owner-migration.md`.

The API container `preStop` hook runs `/bin/sleep 5` before SIGTERM. `terminationGracePeriodSeconds` is `35`, which covers that sleep plus `HEIMDALL_SHUTDOWN_TIMEOUT=30s`. The process drains in-flight work after SIGTERM; when the grace period ends, kubelet sends SIGKILL.

## Configuration and secrets

`envFrom` loads the ConfigMap. Credentials are `secretKeyRef` placeholders and are **not** committed:

- Secret `heimdall-api`: `HEIMDALL_WEBHOOK_URL`, `HEIMDALL_DYNAMODB_ACCESS_KEY_ID`, `HEIMDALL_DYNAMODB_SECRET_ACCESS_KEY` (all optional).
- Secret `heimdall-web`: `HEIMDALL_SESSION_SECRET`, `HEIMDALL_OIDC_CLIENT_SECRET` (optional).

Leave the DynamoDB keys unset to use the AWS default credential chain. This directory does not configure IRSA, and the pods do not mount a service-account token. Set both keys or neither; the process rejects a single static key. Table names in the ConfigMap are placeholders (`placeholder-monitors` and the matching checks, incidents and alert-events names). Point them at the tables from an approved Terraform plan. DynamoDB remains the production store. These manifests do not claim a self-hosted database.

`HEIMDALL_HOSTED=true` selects auth mode `oidc` and `HEIMDALL_MEMBERSHIP_STORE=dynamodb`. Issuer, audience and `HEIMDALL_OIDC_JWKS_URL` use `https://oidc.example.invalid`, which is not a live provider. `HEIMDALL_MEMBERSHIPS` is omitted. Grants live in the memberships table. The process refuses to start on an in-memory store, and an authenticated subject with no row is denied.

The Go server serves `GET /health/live` and `GET /health/ready` on 8080. The console probes `GET /api/health` on 3000 (auth-free). Do not probe `/` for readiness: an unauthenticated OIDC console may render a login gate or fail closed without a session secret.

## NetworkPolicy

Ingress is denied except console → API port 8080, and ingress-controller namespaces → console port 3000. Egress is DNS (UDP/TCP 53 toward `kube-system` or `openshift-dns`) plus TCP 443, and console → API port 8080. See the comments in `networkpolicy.yaml` for CNI, node-local DNS, non-443 probe ports and the missing destination allowlist. Application SSRF checks still apply.

## Validate locally

`kubectl apply -f` on a directory is not recursive, so the command below checks the base manifests and skips the Route:

```bash
kubectl apply --dry-run=client -f infrastructure/k8s/
```

That command still downloads OpenAPI from the current cluster. With no reachable API it exits before reading the objects (`failed to download openapi`). `kubeconform` checks the same files without a cluster. Use a full `x.y.z` version; `1.31` is rejected by kubeconform 0.6.7.

```bash
kubeconform -summary -kubernetes-version 1.31.0 infrastructure/k8s/*.yaml
```

The Route is not in the default Kubernetes schemas, and the public CRDs catalog does not publish `route.openshift.io/v1`. Check it with a client that has the OpenShift API, not with kubeconform:

```bash
kubectl apply --dry-run=client -f infrastructure/k8s/openshift/route.yaml
```

Client-side dry-run fails when the Route CRD is absent. That is expected off-cluster. See `openshift/README.md`.

## OpenShift

Restricted SCC, arbitrary UID and the Route overlay are described in `openshift/README.md`. Do not set `runAsUser`. Actual cluster smoke is unverified.

## AWS plan-only boundary

Nothing in this directory runs `terraform apply` or creates ECR, EKS, DynamoDB, load balancers or other paid resources. Table names and the OIDC issuer are placeholders. Publishing images, loading them into a cluster and any AWS or OpenShift apply stay unauthorized until José approves that step separately. A client dry-run is not a staging smoke test.

## Infrastructure collectors

Optional collectors that report cluster state to Heimdall are in [`collector/`](collector/README.md). They are separate from running Heimdall on Kubernetes.
