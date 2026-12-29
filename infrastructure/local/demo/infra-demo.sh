#!/bin/sh
# Runs the local infrastructure demo and checks what Heimdall shows (T015 US3).
# Needs Docker with cgroup v2 and python3. Nothing is published except
# 127.0.0.1:18090 (query API for the console).
#
#   ./demo/infra-demo.sh         build, collect, check, leave running
#   ./demo/infra-demo.sh down    stop and remove the demo
set -eu

cd "$(dirname "$0")/.."
compose() { docker compose -f docker-compose.infra.yml --profile producers --profile console "$@"; }

if [ "${1:-}" = down ]; then
  compose down
  exit 0
fi

OWNER=dev-owner
API=http://127.0.0.1:8080/api/v1
inside() { compose exec -T infra-api "$@"; }
wait_for() {
  i=0
  until inside wget -qO /dev/null "$1" 2>/dev/null; do
    i=$((i + 1))
    [ "$i" -lt 90 ] || { echo "timed out waiting for $1" >&2; exit 1; }
    sleep 1
  done
}

# Every run starts from an empty store and the beginning of the scenario.
compose down
compose up -d --build infra-api
wait_for http://127.0.0.1:8080/health/live

# The token lives only in this process and the collector container.
HEIMDALL_DEMO_TOKEN=$(inside wget -qO- --header "X-Heimdall-Owner-Id: $OWNER" \
  --header 'Content-Type: application/json' --post-data '{"name":"infra-demo"}' "$API/telemetry/credentials" |
  python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])')
export HEIMDALL_DEMO_TOKEN
compose up -d --build infra-fixture infra-collector infra-console-forward

echo "collecting for about 60 s"
sleep 60

HEIMDALL_INFRA_OWNER=$OWNER python3 - <<'PY' || { compose logs --tail 30 infra-collector >&2; exit 1; }
import datetime, json, os, subprocess, sys

def get(path, owner=os.environ["HEIMDALL_INFRA_OWNER"]):
    run = subprocess.run(["docker", "compose", "-f", "docker-compose.infra.yml", "exec", "-T", "infra-api", "wget", "-qSO-",
                          "--header", "X-Heimdall-Owner-Id: " + owner, "http://127.0.0.1:8080/api/v1/infra" + path],
                         capture_output=True, text=True)
    if run.returncode != 0:
        return None, run.stderr
    return json.loads(run.stdout), ""

now = datetime.datetime.now(datetime.timezone.utc)
fmt = lambda t: t.strftime("%Y-%m-%dT%H:%M:%SZ")
window = f"from={fmt(now - datetime.timedelta(minutes=15))}&to={fmt(now + datetime.timedelta(seconds=1))}"
failed = []

def check(ok, what):
    print(("ok   " if ok else "FAIL ") + what)
    if not ok:
        failed.append(what)

page, err = get(f"/resources?{window}")
if page is None:
    sys.exit("FAIL listing resources: " + err)
items = {(i["kind"], i["name"]): i for i in page["items"]}
kinds = sorted({k for k, _ in items})
check(kinds == ["container", "host", "node", "pod", "workload"], f"kinds: {kinds}")

def detail(kind, name):
    item = items.get((kind, name))
    if item is None:
        print(f"FAIL {kind} {name} is missing")
        sys.exit(1)
    d, err = get(f"/resources/{item['id']}?{window}")
    if d is None:
        sys.exit(f"FAIL {kind} {name}: {err}")
    return d

def val(d, m):
    return d["current"].get(m, {}).get("value")

def show(d, *ms):
    print("     " + d["resource"]["name"] + " " + " ".join(f"{m}={val(d, m)}" for m in ms))

def events(d):
    return {e["type"] for e in d["events"]}

host = detail("host", "demo-host")
show(host, "cpu.usage", "cpu.capacity", "memory.usage")
check(val(host, "cpu.usage") is not None and (val(host, "memory.usage") or 0) > 0, "host metrics from the real collector")

node = detail("node", "demo-node")
check(val(node, "cpu.limit") == 4 and abs((val(node, "cpu.usage") or 0) - 1.6) < 0.2, "node usage and allocatable")

web = detail("workload", "web")
show(web, "cpu.usage", "cpu.limit", "replicas.desired", "replicas.available")
check(val(web, "replicas.desired") == 3 and val(web, "replicas.available") == 2, "workload replicas")
check(abs((val(web, "cpu.usage") or 0) - 0.5) < 0.15, "workload usage across a replaced pod")
pods = {c["name"] for c in web["children"]}
check({"web-7d9f8c6b5-bbbbb", "web-7d9f8c6b5-ccccc"} <= pods, "old and new pod belong to the workload")

db = detail("pod", "db-0")
check("restart" in events(db) and val(db, "restarts.increase") == 1, "container restart is marked")

cache = detail("pod", "cache-5c6d7f8g9-ddddd")
check("instance_changed" in events(cache), "new instance keeps one history")
limit = cache["current"]["cpu.limit"]
check(limit["status"] == "unknown" and limit["reason"] == "limit_not_set" and val(cache, "cpu.usage") is not None, "missing limit is unknown")

legacy = detail("pod", "legacy-6f7g8h9j2-eeeee")
mem = legacy["current"]["memory.usage"]
check(legacy["freshness"] == "stale" and mem["status"] == "stale" and mem["value"] is None and mem["lastValue"], "stopped source is stale")

burner = detail("pod", "burner-8h9j2k4m5-fffff")
show(burner, "cpu.usage", "cpu.limit", "cpu.utilization", "memory.usage", "memory.utilization")
check(val(burner, "cpu.limit") == 0.5 and val(burner, "memory.limit") == 128 * 2**20, "limits read from the cgroup")
check((val(burner, "cpu.utilization") or 0) > 0.7, "constrained workload is saturated")

other, err = get(f"/resources/{web['resource']['id']}?{window}", owner="dev-owner-b")
check(other is None and "404" in err, "resource is not found for another owner")

sys.exit(1 if failed else 0)
PY

cat <<'TXT'

The demo is still running and uses half a CPU. To browse it:
  cd frontend && HEIMDALL_API_PROXY=http://127.0.0.1:18090 npm run dev
Stop it with:
  ./infrastructure/local/demo/infra-demo.sh down
TXT
