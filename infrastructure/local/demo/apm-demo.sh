#!/bin/sh
# Runs the local APM demo and checks what Heimdall shows for it (T014 US3).
# Needs Docker and python3. Synthetic data only; nothing is published except
# 127.0.0.1:18090 (query API for the console).
#
#   ./demo/apm-demo.sh         build, send traffic, check, leave running
#   ./demo/apm-demo.sh down    stop and remove the demo
set -eu

cd "$(dirname "$0")/.."
compose() { docker compose -f docker-compose.apm.yml --profile producers --profile console "$@"; }

if [ "${1:-}" = down ]; then
  compose down
  exit 0
fi

OWNER=dev-owner
API=http://127.0.0.1:8080/api/v1
inside() { compose exec -T apm-api "$@"; }
get() { inside wget -qO- --header "X-Heimdall-Owner-Id: ${2:-$OWNER}" "$API$1"; }
wait_for() {
  i=0
  until inside wget -qO /dev/null "$1" 2>/dev/null; do
    i=$((i + 1))
    [ "$i" -lt 90 ] || { echo "timed out waiting for $1" >&2; exit 1; }
    sleep 1
  done
}

compose up -d --build apm-api
wait_for http://127.0.0.1:8080/health/live

# The token lives only in this process and the producer containers.
HEIMDALL_DEMO_TOKEN=$(inside wget -qO- --header "X-Heimdall-Owner-Id: $OWNER" \
  --header 'Content-Type: application/json' --post-data '{"name":"apm-demo"}' "$API/telemetry/credentials" |
  python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])')
export HEIMDALL_DEMO_TOKEN
compose up -d --build apm-java apm-go apm-console-forward

wait_for http://127.0.0.1:8181/ok
wait_for http://127.0.0.1:8182/ok

echo "sending traffic for about 60 s"
end=$(($(date +%s) + 60))
while [ "$(date +%s)" -lt "$end" ]; do
  for port in 8181 8182; do
    inside wget -qO /dev/null "http://127.0.0.1:$port/ok"
    inside wget -qO /dev/null "http://127.0.0.1:$port/pay"
    inside wget -qO /dev/null "http://127.0.0.1:$port/fail" 2>/dev/null || true
  done
  sleep 2
done
# JVM metrics and the last batches leave on the next export.
sleep 15

HEIMDALL_APM_OWNER=$OWNER python3 - <<'PY'
import datetime, json, os, subprocess, sys

def get(path, owner=os.environ["HEIMDALL_APM_OWNER"]):
    run = subprocess.run(["docker", "compose", "-f", "docker-compose.apm.yml", "exec", "-T", "apm-api", "wget", "-qSO-",
                          "--header", "X-Heimdall-Owner-Id: " + owner, "http://127.0.0.1:8080/api/v1" + path],
                         capture_output=True, text=True)
    if run.returncode != 0:
        return None, run.stderr
    return json.loads(run.stdout), run.stdout

now = datetime.datetime.now(datetime.timezone.utc)
fmt = lambda t: t.strftime("%Y-%m-%dT%H:%M:%SZ")
window = f"from={fmt(now - datetime.timedelta(minutes=15))}&to={fmt(now + datetime.timedelta(seconds=1))}"
failed = []

def check(ok, what):
    print(("ok   " if ok else "FAIL ") + what)
    if not ok:
        failed.append(what)

services, _ = get(f"/apm/services?{window}")
names = sorted(s["name"] for s in services["items"])
check(names == ["apm-go", "apm-java"], f"services: {names}")

for name in ("apm-java", "apm-go"):
    q = f"{window}&service={name}&namespace=demo&environment=local"
    red, _ = get(f"/apm/red?{q}")
    s = red["summary"]
    print(f"     {name} requests={s['requests']['value']} errorRatio={s['errorRatio']['value']} p95={s['p95']['value']}")
    check((s["requests"]["value"] or 0) > 0 and (s["errorRatio"]["value"] or 0) > 0, f"{name} RED has requests and errors")

    runtime, _ = get(f"/apm/runtime?{q}")
    metrics = sorted({s["name"] for s in runtime["series"]})
    check(bool(metrics), f"{name} runtime: {len(runtime['series'])} series, {metrics[:6]}")

    exceptions, raw = get(f"/apm/exceptions?{q}")
    first = (exceptions["items"] or [{}])[0]
    print(f"     {name} exception type={first.get('type')!r} message={first.get('message')!r} "
          f"stackLines={len(first.get('stackTrace', '').splitlines())}")
    check(bool(first.get("stackTrace")) and bool(first.get("traceId")), f"{name} exception has a stack and a trace")
    check("4111" not in raw and "synthetic-customer" not in raw, f"{name} exceptions show no literal")

    database, raw = get(f"/apm/database?{q}")
    call = (database["items"] or [{}])[0]
    print(f"     {name} database system={call.get('system')!r} statement={call.get('statement')!r} "
          f"calls={call.get('count')} max={call.get('maxDuration', {}).get('value')}")
    check(bool(call.get("statement")) and (call.get("maxDuration", {}).get("value") or 0) >= 0.2, f"{name} slow statement")
    check("synthetic-customer" not in raw, f"{name} statements show no literal")

    trace, _ = get(f"/apm/traces/{call.get('traceId', 'none')}")
    check(trace is not None and len(trace["spans"]) >= 2, f"{name} slowest database trace resolves")

    other, error = get(f"/apm/runtime?{q}", owner="dev-owner-b")
    check(other is None and "404" in error, f"{name} is not found for another owner")

sys.exit(1 if failed else 0)
PY

cat <<'TXT'

The demo is still running. To browse it:
  cd frontend && HEIMDALL_API_PROXY=http://127.0.0.1:18090 npm run dev
Stop it with:
  ./infrastructure/local/demo/apm-demo.sh down
TXT
