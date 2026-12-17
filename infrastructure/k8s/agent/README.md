# Private monitoring agent packaging (T011)

Kubernetes packaging for the outbound Heimdall agent. These files are packaging only. They do not deploy Heimdall, create cloud resources, or authorize a cluster apply. The current Demo Lab under `infrastructure/local/` stays untouched.

| File | What it declares |
| --- | --- |
| `namespace.yaml` | Namespace `heimdall-agent` (isolated from the control-plane namespace) |
| `configmap.yaml` | Non-secret server address and local destination policy (`[]` by default) |
| `pvc.yaml` | Private writable state volume for identity continuity |
| `deployment.yaml` | One non-root agent pod, no inbound ports, no ServiceAccount mount |
| `networkpolicy.yaml` | Default-deny ingress and egress; DNS plus placeholder control-plane egress |
| `secrets.example.yaml` | Out-of-band CA and one-time token placeholders (do not apply) |
| `validate-offline.rb` | Offline shape checks without a cluster |

## Image

Build context is `backend/`. Default target is the production agent (no lab signer):

```bash
docker build -f backend/Dockerfile.agent -t heimdall-agent:local backend
```

Optional Demo Lab CA signer only (never the production agent image):

```bash
docker build -f backend/Dockerfile.agent --target lab-ca -t heimdall-lab-ca:local backend
```

That optional target builds `./cmd/heimdall-lab-ca` with `-tags demolab` and entrypoint `/heimdall-lab-ca`. The default agent image does not contain that binary.

Replace `image:` with an immutable digest before any cluster pull. The `:local` tag exists so a developer can `docker load` an offline build into a local cluster. `imagePullPolicy: IfNotPresent` matches that workflow.

## Configuration

| Env | Mount / source | Purpose |
| --- | --- | --- |
| `HEIMDALL_AGENT_SERVER` | ConfigMap `server` | Control-plane host:port for outbound gRPC over TLS |
| `HEIMDALL_AGENT_CA_FILE` | Secret `heimdall-agent-ca` → `/etc/heimdall/tls/ca.crt` | Trust bundle for the server |
| `HEIMDALL_AGENT_POLICY_FILE` | ConfigMap `policy.json` → `/etc/heimdall/config/policy.json` | JSON array of `{alias,url,ips}` exact private endpoints approved by the local operator. Default `[]` authorizes no private dials |
| `HEIMDALL_AGENT_STATE_DIR` | PVC `heimdall-agent-state` → `/var/lib/heimdall-agent` | Writable persistent private volume for identity and local state |
| `HEIMDALL_AGENT_TOKEN_FILE` | Optional Secret `heimdall-agent-enrollment` → `/etc/heimdall/enrollment/token` | One-time enrollment token when no local identity exists; omit after enrollment |

Create Secrets out of band. Do not commit real CA material or tokens:

```bash
# Plan-only examples. Do not run against a live cluster without José's approval.
kubectl -n heimdall-agent create secret generic heimdall-agent-ca \
  --from-file=ca.crt=/path/to/operator-ca.pem

kubectl -n heimdall-agent create secret generic heimdall-agent-enrollment \
  --from-literal=token='REPLACE_ME'
```

After enrollment succeeds, remove the enrollment Secret mount (or the Secret) so the token is not left available. Certificate renewal uses material under `HEIMDALL_AGENT_STATE_DIR` and does not require the one-time token.

## Restricted UID and filesystem

These manifests are written for OpenShift restricted SCC and ordinary Kubernetes non-root admission:

- They do **not** set `runAsUser`, `runAsGroup` or `fsGroup`. Restricted admission assigns an arbitrary UID from the project range. A fixed UID, including the image `USER 65532`, is rejected when it sits outside that range.
- Pod and container `securityContext` set `runAsNonRoot: true` only, plus `allowPrivilegeEscalation: false`, `capabilities.drop: ["ALL"]`, `seccompProfile.type: RuntimeDefault` and `readOnlyRootFilesystem: true`.
- `automountServiceAccountToken: false` and no `serviceAccountName`. The agent does not talk to the Kubernetes API.
- No container ports, Service, Ingress, Route or health HTTP listener. The agent initiates outbound TLS only.
- Writable path is the private PVC at `/var/lib/heimdall-agent`. Everything else is read-only.

### Prerequisites before first start

1. Bind `heimdall-agent-state` (or set an explicit `storageClassName`) so the volume is writable by the arbitrary non-root UID the cluster assigns. On OpenShift, prefer the platform default that applies the supplemental group for the project; do not chmod the image filesystem.
2. Mount an operator trust bundle at `HEIMDALL_AGENT_CA_FILE`. Production never uses the Demo Lab CA signer image.
3. Leave `policy.json` as `[]` until an operator approves exact private endpoints. After approval, update the ConfigMap **and** add matching NetworkPolicy egress for those destinations only.
4. Mount `HEIMDALL_AGENT_TOKEN_FILE` only when the state volume has no enrolled identity yet.
5. Align NetworkPolicy control-plane selectors and port with `HEIMDALL_AGENT_SERVER`. The placeholder peer is not a live endpoint.

## Certificate continuity

Identity and renewal material live only under `HEIMDALL_AGENT_STATE_DIR` on the PVC. Keep `replicas: 1` and `strategy: Recreate` so two writers never share that volume. Deleting or replacing the PVC forces re-enrollment. Certificate rotation reconnects as the same agent while the volume retains the prior key material; revocation on the control plane still wins. Do not copy Demo Lab signer keys into this volume.

## NetworkPolicy

Ingress stays empty. Egress allows DNS toward `kube-system` or `openshift-dns`, plus a placeholder labeled control-plane peer on TCP 443. Private fixture or customer destinations are intentionally omitted. Add exact egress after local policy approval. Application destination policy still rejects anything outside `{alias,url,ips}` before dialing. See comments in `networkpolicy.yaml`.

## Budgets (packaging)

From the approved T011 budgets: requests `50m` CPU / `64Mi` memory, limits `250m` / `128Mi`, shutdown drain `terminationGracePeriodSeconds: 30`. No inbound probes are declared because the agent exposes no listener.

## Offline validation

`kubectl apply --dry-run=client` still talks to a cluster OpenAPI endpoint. Use the offline checker instead:

```bash
ruby infrastructure/k8s/agent/validate-offline.rb
```

Optional kubeconform when the tool is installed locally (full `x.y.z` version required):

```bash
kubeconform -summary -kubernetes-version 1.31.0 \
  infrastructure/k8s/agent/namespace.yaml \
  infrastructure/k8s/agent/configmap.yaml \
  infrastructure/k8s/agent/pvc.yaml \
  infrastructure/k8s/agent/deployment.yaml \
  infrastructure/k8s/agent/networkpolicy.yaml
```

`secrets.example.yaml` is excluded from kubeconform because it is documentation, not a deployable artifact.

## Boundaries

- No `terraform apply`, no cluster apply, no paid resources, no customer probes.
- No Demo Lab Compose edits in this package.
- Production agent image must stay free of the lab CA signer; use `--target lab-ca` only for isolated demo tooling owned elsewhere.
- Publishing images and any AWS or OpenShift apply stay unauthorized until José approves that step separately.
