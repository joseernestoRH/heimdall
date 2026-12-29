#!/usr/bin/env bash
# Validates the collector profiles and manifests offline and runs the real
# collector against local fixtures. It never contacts a cluster.
#   validate.sh            check against the recorded output
#   validate.sh --record   rewrite the recorded output
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../.." && pwd)"
recorded="$root/backend/internal/infraprofile/testdata"
manifests="$root/infrastructure/k8s/collector"
image="otel/opentelemetry-collector-contrib:0.167.0"
mode="${1:-check}"
case "$mode" in check|--record) ;; *) echo "usage: $0 [--record]" >&2; exit 2 ;; esac

work="$(mktemp -d)"
server=""
cleanup() {
  [ -n "$server" ] && docker rm -f "$server" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT
mkdir -p "$work/sa" "$work/out"
chmod 755 "$work" "$work/sa"
chmod 777 "$work/out"

# Throwaway service-account fixture, only so that validate can build clients.
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=fixture \
  -keyout "$work/key.pem" -out "$work/sa/ca.crt" 2>/dev/null
rm "$work/key.pem"
echo fixture > "$work/sa/namespace"
echo fixture > "$work/sa/token"
chmod 644 "$work/sa/"*

env_args=(-e HEIMDALL_OTLP_HOST=otlp.example.invalid:4318 -e HEIMDALL_INGEST_TOKEN=fixture
  -e HEIMDALL_HOST_ID=host-fixture-1 -e HEIMDALL_HOST_NAME=host-fixture -e HEIMDALL_ENVIRONMENT=lab
  -e HEIMDALL_CLUSTER_NAME=fixture -e K8S_NODE_IP=192.0.2.10 -e HEIMDALL_NAMESPACES=shop)

for p in host cluster node; do
  docker run --rm --network none "${env_args[@]}" \
    -e KUBERNETES_SERVICE_HOST=192.0.2.1 -e KUBERNETES_SERVICE_PORT=443 \
    -v "$work/sa:/var/run/secrets/kubernetes.io/serviceaccount:ro" \
    -v "$here/$p.yaml:/etc/profile.yaml:ro" "$image" validate --config /etc/profile.yaml
  echo "ok: $p.yaml"
done

kc=(-strict -summary -kubernetes-version 1.31.0)
if command -v kubeconform >/dev/null; then
  kubeconform "${kc[@]}" "$manifests"
else
  docker run --rm -v "$manifests:/m:ro" ghcr.io/yannh/kubeconform:v0.6.7 "${kc[@]}" /m
fi

# Derive a local variant of each profile. Only the source address, the
# intervals and the exporter change; the processors are the shipped ones.
python3 - "$here" "$work" <<'PY'
import re, sys
here, work = sys.argv[1:]
for p in ("host", "cluster", "node"):
    c = open(f"{here}/{p}.yaml").read()
    c = c.replace("collection_interval: 30s", "collection_interval: 2s").replace("scrape_interval: 30s", "scrape_interval: 2s")
    c = c.replace("scrape_timeout: 10s", "scrape_timeout: 2s").replace("timeout: 5s", "timeout: 1s")
    c = re.sub(r"exporters:\n.*?\nservice:", "exporters:\n  file:\n    path: /out/out.json\n    flush_interval: 1s\nservice:", c, flags=re.S)
    c = c.replace("exporters: [otlp_http]", "exporters: [file]")
    c = c.replace("auth_type: serviceAccount", "auth_type: none").replace("https://${env:K8S_NODE_IP}:10250", "http://127.0.0.1:8080")
    # A container has no real filesystem to report.
    c = re.sub(r"exclude_fs_types: .*", 'include_virtual_filesystems: true\n        include_mount_points: {mount_points: ["/"], match_type: strict}', c)
    open(f"{work}/{p}.yaml", "w").write(c)
PY
chmod 644 "$work"/*.yaml

server="$(docker run -d -v "$here/fixtures:/srv:ro" busybox:1.36 httpd -f -p 127.0.0.1:8080 -h /srv)"

run() {
  local p="$1" name="$2" id
  rm -f "$work/out/out.json"
  id="$(docker run -d --network "container:$server" "${env_args[@]}" \
    -v "$work/$p.yaml:/etc/profile.yaml:ro" -v "$work/out:/out" "$image" --config /etc/profile.yaml)"
  sleep 9
  docker stop -t 5 "$id" >/dev/null
  if [ ! -s "$work/out/out.json" ]; then docker logs "$id" >&2; docker rm "$id" >/dev/null; exit 1; fi
  docker rm "$id" >/dev/null
  python3 - "$work/out/out.json" "$recorded/$name.otlp.json" "$name" "$mode" <<'PY'
import json, sys
src, dst, name, mode = sys.argv[1:]

def attrs(a):
    return {x["key"]: next(iter(x["value"].values()), "") for x in a or []}

def walk(doc):
    for rm in doc.get("resourceMetrics", []):
        res = attrs(rm.get("resource", {}).get("attributes"))
        for sm in rm.get("scopeMetrics", []):
            for m in sm.get("metrics", []):
                kind = "sum" if "sum" in m else "gauge"
                for d in m[kind]["dataPoints"]:
                    yield res, m, kind, d

def shape(doc):
    out = set()
    for res, m, kind, d in walk(doc):
        body = m[kind]
        key = [m["name"], m.get("unit", ""), kind, body.get("aggregationTemporality", 0), body.get("isMonotonic", False), sorted(res.items())]
        pt = attrs(d.get("attributes"))
        if name == "host":
            key.append(sorted(pt))  # devices and values depend on the machine
        else:
            key += [sorted(pt.items()), float(d.get("asDouble", d.get("asInt", 0)))]
        out.add(json.dumps(key))
    return out

# Keep the last two samples of every stream, merged into one document.
batches = [json.loads(l) for l in open(src) if l.strip()]
whole = {"resourceMetrics": [rm for b in batches for rm in b["resourceMetrics"]]}
def stream(res, m, d):
    return json.dumps([m["name"], sorted(res.items()), sorted(attrs(d.get("attributes")).items())])
times = {}
for res, m, kind, d in walk(whole):
    times.setdefault(stream(res, m, d), set()).add(int(d["timeUnixNano"]))
doc = {"resourceMetrics": []}
for rm in whole["resourceMetrics"]:
    res = attrs(rm.get("resource", {}).get("attributes"))
    for sm in rm.get("scopeMetrics", []):
        kept = []
        for m in sm.get("metrics", []):
            body = m["sum" if "sum" in m else "gauge"]
            body["dataPoints"] = [d for d in body["dataPoints"] if int(d["timeUnixNano"]) in sorted(times[stream(res, m, d)])[-2:]]
            if body["dataPoints"]: kept.append(m)
        sm["metrics"] = kept
    rm["scopeMetrics"] = [sm for sm in rm.get("scopeMetrics", []) if sm["metrics"]]
    if rm["scopeMetrics"]: doc["resourceMetrics"].append(rm)
if mode == "--record":
    with open(dst, "w") as f:
        json.dump(doc, f, separators=(",", ":"))
        f.write("\n")
    print(f"recorded: {name}")
    sys.exit(0)
got, want = shape(doc), shape(json.load(open(dst)))
if got != want:
    for s in sorted(want - got): print("missing:", s, file=sys.stderr)
    for s in sorted(got - want): print("unexpected:", s, file=sys.stderr)
    sys.exit(1)
print(f"ok: {name} output matches the recording ({len(got)} distinct points)")
PY
}
run host host
run node kubelet
run cluster cluster
