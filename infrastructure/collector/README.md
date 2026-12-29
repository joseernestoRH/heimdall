# Infrastructure collector profiles

Profiles for OpenTelemetry Collector contrib 0.167.0. Collectors push OTLP to Heimdall; Heimdall never connects to a host or cluster. Decisions are in [ADR-0016](../../docs/adr/0016-infrastructure-monitoring.md).

| Profile | Source | Environment |
|---|---|---|
| `host.yaml` | Host CPU, load, memory, disk, filesystem and network | `HEIMDALL_HOST_ID`, `HEIMDALL_HOST_NAME`, `HEIMDALL_ENVIRONMENT` |
| `cluster.yaml` | kube-state-metrics v2.21.0 on `127.0.0.1:8080` | `HEIMDALL_CLUSTER_NAME` |
| `node.yaml` | Kubelet `/stats/summary` on port 10250 | `HEIMDALL_CLUSTER_NAME`, `K8S_NODE_IP`, `HEIMDALL_NAMESPACES` |

All profiles also need `HEIMDALL_OTLP_HOST` (`host:port`, without a scheme; HTTPS is fixed) and `HEIMDALL_INGEST_TOKEN`. Keep the token out of files in this repository.

Heimdall's OTLP listener is loopback-only today, so a remote collector needs an operator-provided HTTPS path to it. That path is not part of this project.

## Behavior

- Collection every 30 s. Memory limit 200 MiB, batches of at most 2,000 points, a queue of 100 batches and retries for at most 60 s. Data beyond those limits is dropped.
- Only catalogued metrics and attributes leave the collector. `service.name`, IP addresses and other labels are removed.
- The host profile skips loop and ram disks, virtual filesystems, loopback and common virtual interfaces. It reports CPU aggregated over all cores. A host with more than 32 disks, mounts or interfaces exceeds the per-dimension budget and its batches are refused; extend the exclusions.
- A ReplicaSet owner named `<name>-<hash>` is attributed to Deployment `<name>`. An unusual standalone ReplicaSet name can be misattributed.
- `HEIMDALL_NAMESPACES` is a regular expression such as `shop|billing`. It limits what is exported, not what the collector may read.
- For a private CA, add `ca_file` to the exporter `tls` block or to `kubelet_stats`. Never disable verification.

## Validate

```bash
infrastructure/collector/validate.sh            # needs Docker, openssl and python3
infrastructure/collector/validate.sh --record   # after changing a profile
```

The script validates the profiles and manifests offline, then runs temporary copies of the profiles against `fixtures/` and compares the output with `backend/internal/infraprofile/testdata/`. The copies change only addresses, intervals, the exporter, kubelet authentication and, because a container has no real filesystem, the filesystem selection. `go test ./internal/infraprofile` in `backend/` checks the policy and the recordings without Docker.
