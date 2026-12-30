"""Launcher of the unified local Demo Lab (issue #43). Run it through lab.sh.

Generated credentials live only in this process and in the environment of the
containers that use them. They are never printed or passed as arguments.
"""
import datetime
import fcntl
import json
import os
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
PROJECT = "heimdall"
API = "http://127.0.0.1:8080/api/v1"
TOKEN_URL = "http://127.0.0.1:8081/realms/heimdall/protocol/openid-connect/token"
CONSOLE = "http://localhost:3000"
PORTS = (3000, 8000, 8080, 8081, 18123, 19000, 19090, 19091)

BASE = ["dynamodb-local", "keycloak", "demo-fixtures", "webhook-receiver", "telemetry-clickhouse",
        "lab-private-fixture", "heimdall-api-demo", "heimdall-web-demo", "demo-seed"]
PRODUCERS = ["lab-apm-java", "lab-apm-go", "lab-traffic", "lab-infra-fixture", "lab-infra-collector"]
VOLUMES = ["demo-dynamodb-data", "telemetry-clickhouse-data", "lab-keys", "lab-trust", "lab-agent-identity"]

# Fixture users of keycloak/realm-heimdall.json. Local only.
USERS = {"alice": "owner-a", "bob": "owner-b", "carol": "owner-a"}

AGENT = "lab-agent"
CREDENTIAL = "unified-lab"
FIXTURE = "http://demo-fixtures"
MONITOR = "Demo: Payment"
SYNTHETIC = "Lab: Synthetic inventory"
PRIVATE = "Lab: Private service"
FAILING = "Lab: Failing service"
SERVICES = ("apm-go", "apm-java")
HOST, WORKLOAD = "demo-host", "web"
CA_LIFETIME = 29 * 86400  # heimdall-lab-ca issues 30 days
RECENT = datetime.timedelta(minutes=3)  # telemetry older than this no longer proves a live producer

USAGE = "usage: lab.sh start | status | stop | reset --yes"


class LabError(Exception):
    pass


def say(text):
    print("lab: " + text, flush=True)


# Docker

def run(args, env=None, timeout=300, check=True, stdin=None, show=False):
    full = dict(os.environ)
    for k in ("HEIMDALL_LAB_INGEST_TOKEN", "HEIMDALL_LAB_ENROLLMENT_TOKEN", "COMPOSE_PROFILES", "COMPOSE_FILE"):
        full.pop(k, None)
    full.update(env or {})
    try:
        r = subprocess.run(args, cwd=ROOT, env=full, timeout=timeout, text=True, input=stdin,
                           stdin=subprocess.DEVNULL if stdin is None else None,
                           stdout=None if show else subprocess.PIPE, stderr=None if show else subprocess.PIPE)
    except subprocess.TimeoutExpired:
        raise LabError("timed out after %ds: %s" % (timeout, " ".join(args[:2] + args[-2:])))
    if check and r.returncode != 0:
        detail = "" if show else ": " + (r.stderr or "").strip()[-800:]
        raise LabError("command failed (%s)%s" % (" ".join(args[-3:]), detail))
    return r


def compose(*args, **kw):
    base = ["docker", "compose", "-p", PROJECT, "-f", "docker-compose.yml", "-f", "docker-compose.unified.yml"]
    for p in ("demo", "unified", "unified-tools", "unified-agent", "unified-producers"):
        base += ["--profile", p]
    return run(base + list(args), **kw)


def helper(script, *args, stdin=None):
    """Runs a fixed shell snippet against the lab volumes."""
    return compose("run", "--rm", "-T", "--no-deps", "lab-init", "sh", "-c", script, "sh", *args, stdin=stdin).stdout


def containers():
    """Containers of the project by service name."""
    out = compose("ps", "-a", "--format", "json").stdout.strip()
    if not out:
        return {}
    rows = json.loads(out) if out.startswith("[") else [json.loads(line) for line in out.splitlines()]
    return {r["Service"]: r for r in rows}


def running(state, service):
    return state.get(service, {}).get("State") == "running"


def producers_since(state):
    """Start of the current producer run, or None when a producer is down or detached.

    Producers keep running in the old namespace when the API container restarts.
    """
    names = ["heimdall-api-demo"] + PRODUCERS
    if not all(running(state, n) for n in names):
        return None
    out = run(["docker", "inspect", "-f", "{{.State.StartedAt}}"] + [state[n]["ID"] for n in names]).stdout.split()
    started = []
    for t in out:
        # Docker drops trailing zeros of the fraction.
        whole, _, frac = t.rstrip("Z").partition(".")
        started.append((whole, frac.ljust(9, "0")))
    if len(started) != len(names) or not all(t > started[0] for t in started[1:]):
        return None
    whole, frac = max(started[1:])
    # Exact, because a cumulative counter that began before the window has no baseline.
    return parse_time(whole).replace(microsecond=int(frac[:6]))


def port_busy(port):
    with socket.socket() as s:
        s.settimeout(0.5)
        return s.connect_ex(("127.0.0.1", port)) == 0


def wait(what, probe, timeout=180, every=3):
    end = time.monotonic() + timeout
    last = ""
    while True:
        try:
            got = probe()
            if got:
                return got
        except (LabError, KeyError, ValueError) as e:
            last = " (%s)" % e
        if time.monotonic() > end:
            raise LabError("timed out after %ds waiting for %s%s" % (timeout, what, last))
        time.sleep(every)


# API

_http = urllib.request.build_opener(urllib.request.ProxyHandler({}))


def http(method, url, headers=None, data=None):
    req = urllib.request.Request(url, data=data, headers=headers or {}, method=method)
    try:
        with _http.open(req, timeout=20) as r:
            return r.status, r.read()
    except urllib.error.HTTPError as e:
        return e.code, e.read()
    except OSError as e:
        raise LabError("%s is unreachable: %s" % (url.split("?")[0], e))


class Client:
    def __init__(self, user="alice"):
        self.user, self.owner, self.token, self.at = user, USERS[user], "", 0

    def _login(self):
        form = urllib.parse.urlencode({"grant_type": "password", "client_id": "heimdall-seed",
                                       "username": self.user, "password": self.user + "-demo-pass"}).encode()
        status, body = http("POST", TOKEN_URL, {"Content-Type": "application/x-www-form-urlencoded"}, form)
        if status != 200:
            raise LabError("Keycloak refused the sign-in of %s (%d)" % (self.user, status))
        self.token, self.at = json.loads(body)["access_token"], time.monotonic()

    def call(self, method, path, body=None, headers=None):
        if not self.token or time.monotonic() - self.at > 120:
            self._login()
        h = {"Authorization": "Bearer " + self.token, "X-Heimdall-Owner-Id": self.owner, "Accept": "application/json"}
        h.update(headers or {})
        data = None
        if body is not None:
            h["Content-Type"] = "application/json"
            data = json.dumps(body).encode()
        status, raw = http(method, API + path, h, data)
        try:
            return status, json.loads(raw) if raw else {}
        except ValueError:
            return status, {}

    def ok(self, method, path, body=None, headers=None):
        status, out = self.call(method, path, body, headers)
        if status >= 300:
            raise LabError("%s %s returned %d: %s" % (method, path.split("?")[0], status, json.dumps(out)[:300]))
        return out

    def get(self, path):
        return self.ok("GET", path)

    def post(self, path, body=None):
        return self.ok("POST", path, {} if body is None else body)


def now():
    return datetime.datetime.now(datetime.timezone.utc)


def stamp(t):
    return t.strftime("%Y-%m-%dT%H:%M:%SZ")


def parse_time(s):
    # Python 3.9 accepts neither "Z" nor nanoseconds.
    return datetime.datetime.strptime(s[:19], "%Y-%m-%dT%H:%M:%S").replace(tzinfo=datetime.timezone.utc)


def window(minutes=15):
    t = now()
    return "from=%s&to=%s" % (stamp(t - datetime.timedelta(minutes=minutes)), stamp(t + datetime.timedelta(seconds=1)))


def current_window(since):
    """Recent time that belongs only to the producer run begun at `since`."""
    t = now()
    begin = max(since, t - RECENT)
    # The API refuses windows shorter than a minute.
    end = max(t + datetime.timedelta(seconds=1), begin + datetime.timedelta(seconds=61))
    exact = "%Y-%m-%dT%H:%M:%S.%fZ"
    return "from=%s&to=%s" % (begin.strftime(exact), end.strftime(exact))


def monitors(c):
    return {m["name"]: m for m in c.get("/monitors?limit=100")["items"] or []}


def checks(c, monitor, since=None):
    q = "/monitors/%s/checks?limit=20" % monitor["id"]
    if since:
        q += "&from=" + stamp(since)
    return c.get(q)["items"] or []


def incidents(c):
    return c.get("/incidents?status=open&limit=100")["items"] or []


def services(c, span=None):
    return {s["name"]: s for s in c.get("/apm/services?" + (span or window()))["items"] or []}


def resources(c, span=None):
    return {(r["kind"], r["name"]): r for r in c.get("/infra/resources?" + (span or window()))["items"] or []}


def value(measures, name):
    return (measures.get(name) or {}).get("value")


def red_ready(s):
    m = s["summary"]
    return (value(m, "requests") or 0) > 0 and (value(m, "errorRatio") or 0) > 0 and value(m, "p95") is not None


def infra_ready(found):
    host, work = found.get(("host", HOST)), found.get(("workload", WORKLOAD))
    return bool(host and work and host["freshness"] == "fresh" and work["freshness"] == "fresh"
                and value(host["summary"], "cpu.usage") is not None and value(work["summary"], "cpu.usage") is not None)


def apm_current(c, since):
    if since is None:
        return False
    found = services(c, current_window(since))
    return all(n in found and red_ready(found[n]) for n in SERVICES)


def cross_service_trace(c, span=None):
    """Trace id of one stored Java-to-Go parent-child path, or None."""
    span = span or window()
    page = c.get("/apm/trace-search?" + span + "&service=apm-java")
    for hit in page.get("items") or []:
        if (hit.get("serviceCount") or 0) < 2:
            continue
        detail = c.get("/apm/traces/%s?%s" % (hit["traceId"], span))
        spans = detail.get("spans") or []
        by_id = {s.get("spanId"): s for s in spans}
        for child in spans:
            parent = by_id.get(child.get("parentSpanId"))
            if not parent:
                continue
            if {parent.get("service"), child.get("service")} == {"apm-java", "apm-go"}:
                return hit["traceId"]
    return None


def java_to_go_edge(c, span=None):
    graph = c.get("/apm/service-map?" + (span or window()))
    return any(edge.get("from", {}).get("name") == "apm-java" and edge.get("to", {}).get("name") == "apm-go"
               for edge in graph.get("edges") or [])


def trace_current(c, since):
    if since is None:
        return False
    span = current_window(since)
    return bool(cross_service_trace(c, span) and java_to_go_edge(c, span))


def run_window(since):
    """Time that belongs to the producer run begun at `since`."""
    t = now()
    begin = since
    end = max(t + datetime.timedelta(seconds=1), begin + datetime.timedelta(seconds=61))
    exact = "%Y-%m-%dT%H:%M:%S.%fZ"
    return "from=%s&to=%s" % (begin.strftime(exact), end.strftime(exact))


def correlated_logs(c, span=None, run=None):
    """Java and Go log bodies that share the Java-to-Go trace, plus one uncorrelated log."""
    span = span or window()
    # Uncorrelated logs are emitted once when each producer starts, so they can
    # fall outside the 3-minute current window while correlated logs keep arriving.
    run = run or window(60)
    trace = cross_service_trace(c, span)
    if not trace:
        return None
    java = c.get("/logs?" + span + "&traceId=" + trace + "&q=java%20pay%20completed")
    go = c.get("/logs?" + span + "&traceId=" + trace + "&q=go%20ok%20served")
    if not any(item.get("service") == "apm-java" and item.get("body") == "java pay completed" for item in java.get("items") or []):
        return None
    if not any(item.get("service") == "apm-go" and item.get("body") == "go ok served" for item in go.get("items") or []):
        return None
    plain = c.get("/logs?" + run + "&q=uncorrelated")
    if not any(not item.get("traceId") for item in plain.get("items") or []):
        return None
    return trace


def logs_current(c, since):
    if since is None:
        return False
    return bool(correlated_logs(c, current_window(since), run_window(since)))


def infra_current(c, since):
    if since is None:
        return False
    found = resources(c, current_window(since))
    # Summaries can include samples from before the window.
    return infra_ready(found) and all(parse_time(found[k]["lastSampleAt"]) >= max(since, now() - RECENT).replace(microsecond=0)
                                      for k in (("host", HOST), ("workload", WORKLOAD)))


def lab_credentials(c):
    return [k for k in c.get("/telemetry/credentials")["items"] or [] if k["name"] == CREDENTIAL and not k.get("revokedAt")]


def revoke_credentials(c):
    for k in lab_credentials(c):
        c.post("/telemetry/credentials/%s/revoke" % k["id"])


# Preparation

def preflight():
    if not shutil.which("docker"):
        raise LabError("docker is not installed")
    if run(["docker", "info"], check=False, timeout=60).returncode != 0:
        raise LabError("the Docker daemon is not running")
    if run(["docker", "info", "--format", "{{.CgroupVersion}}"]).stdout.strip() != "2":
        raise LabError("Docker must use cgroup v2 for the infrastructure fixture")
    state = containers()
    ours = set()
    foreign = sorted(n for n in state if running(state, n) and n not in BASE + ["lab-agent", "lab-init", "lab-ca"] + PRODUCERS)
    if foreign:
        raise LabError("other services of this Compose project are running: %s. Stop them with "
                       "`docker compose -f %s --profile '*' down`" % (", ".join(foreign), os.path.join(ROOT, "docker-compose.yml")))
    for row in state.values():
        if row.get("State") == "running":
            ours.update(p.get("PublishedPort") for p in row.get("Publishers") or [])
    busy = [str(p) for p in PORTS if p not in ours and port_busy(p)]
    if busy:
        raise LabError("ports already in use by another process: " + ", ".join(busy))


def keys_made():
    return helper("test -s /keys/pki/server.key && test -s /trust/ca.crt && cat /keys/created 2>/dev/null || true").strip()


def keys_valid(made):
    return made.isdigit() and time.time() - int(made) < CA_LIFETIME


def prepare_keys():
    """Creates the lab CA once and replaces it before it expires."""
    compose("run", "--rm", "-T", "lab-init")
    made = keys_made()
    if keys_valid(made):
        return
    if made:
        say("replacing the expired lab certificate authority")
        compose("rm", "-s", "-f", "lab-agent")
        compose("stop", "heimdall-api-demo")
    helper("rm -rf /keys/pki /keys/created /trust/ca.crt /identity/*")
    compose("run", "--rm", "-T", "lab-ca")
    helper('cp /keys/pki/ca.crt /trust/ca.crt && chown 65532:65532 /trust/ca.crt && echo "$1" > /keys/created', str(int(time.time())))


def wait_base():
    def ready():
        state = containers()
        for s in ("heimdall-api-demo", "heimdall-web-demo"):
            if state.get(s, {}).get("Health") != "healthy":
                raise LabError(s + " is not healthy")
        seed = state.get("demo-seed", {})
        if seed.get("State") == "exited" and seed.get("ExitCode") != 0:
            return "failed"
        return "ok" if seed.get("State") == "exited" else ""
    if wait("the API, console and seed", ready, timeout=420, every=5) == "failed":
        raise LabError("the monitor seed failed; see `docker logs heimdall-demo-seed`")


# Agent and monitors

def find_agent(c):
    for a in c.get("/agents?limit=100")["items"] or []:
        if a["name"] == AGENT and a["status"] != "revoked":
            return a
    return None


def agent_online(c, agent_id, since):
    def probe():
        if not running(containers(), "lab-agent"):
            return "exited"
        a = c.get("/agents/" + agent_id)
        beat = a.get("lastHeartbeatAt")
        return "online" if a["status"] == "online" and beat and parse_time(beat) >= since else ""
    return wait("the agent to come online", probe, timeout=90) == "online"


def enroll(c, agent):
    compose("rm", "-s", "-f", "lab-agent")
    helper('rm -rf /identity/* && echo "$1" > /identity/lab-agent-id', agent["id"])
    token = c.post("/agents/%s/enrollments" % agent["id"])["token"]
    since = now().replace(microsecond=0)
    compose("up", "-d", "--no-deps", "--force-recreate", "lab-agent", env={"HEIMDALL_LAB_ENROLLMENT_TOKEN": token})
    if not agent_online(c, agent["id"], since):
        raise LabError("the agent stopped during enrollment")


def ensure_agent(c):
    """Returns the agent id and whether this call enrolled it."""
    agent = find_agent(c)
    if agent is None:
        status, agent = c.call("POST", "/agents", {"name": AGENT})
        if status == 429:
            raise LabError("owner-a has reached its agent quota; run `lab.sh reset --yes` to start over")
        if status >= 300:
            raise LabError("creating the agent returned %d" % status)
    held = helper("test -s /identity/agent.crt && cat /identity/lab-agent-id 2>/dev/null || true").strip()
    expires = agent.get("certificateExpiresAt")
    usable = held == agent["id"] and expires and parse_time(expires) > now() + datetime.timedelta(minutes=5)
    if usable:
        if running(containers(), "lab-agent"):
            since = now() - datetime.timedelta(seconds=45)
        else:
            since = now().replace(microsecond=0)
            compose("up", "-d", "--no-deps", "--force-recreate", "lab-agent")
        try:
            if agent_online(c, agent["id"], since):
                return agent["id"], False
        except LabError:
            pass
        say("the stored agent identity did not connect")
    say("enrolling the agent")
    enroll(c, agent)
    return agent["id"], True


def ensure_monitors(c, agent_id):
    have = monitors(c)
    timing = {"intervalSeconds": 30, "timeoutSeconds": 5}
    target = FIXTURE + "/inventory/health"
    wanted = [
        {"name": SYNTHETIC, "url": target, "probeType": "http_assert",
         "probe": {"type": "http_assert", "version": 1,
                   "assert": {"url": target, "expectStatus": 200, "jsonPath": "status", "jsonEquals": "ok"}}},
        {"name": PRIVATE, "execution": "private_agent", "agentId": agent_id, "alias": "private-health"},
        # The fixture has no such path, so real checks fail and open an incident.
        {"name": FAILING, "url": FIXTURE + "/lab-missing/health"},
    ]
    for m in wanted:
        old = have.get(m["name"])
        if old is None:
            say("creating " + m["name"])
            have[m["name"]] = c.post("/monitors", dict(m, **timing))
        elif m["name"] == PRIVATE and old.get("agentId") != agent_id:
            say("moving %s to the new agent" % PRIVATE)
            have[PRIVATE] = c.ok("PATCH", "/monitors/" + old["id"], {"agentId": agent_id, "alias": "private-health"},
                                 {"If-Match": str(old["version"])})
    return have


def healthy(c, monitor, since=None):
    return any(k["outcome"] == "healthy" for k in checks(c, monitor, since))


def private_healthy(c, monitor, agent_id, since=None):
    """Ignores checks that an earlier agent left in the history."""
    return any(k["outcome"] == "healthy" and k.get("locationId") == "agent:" + agent_id
               for k in checks(c, monitor, since))


# Commands

def start():
    preflight()
    state = containers()
    # An expired authority needs a restarted API, so the lab takes the cold path.
    live = producers_since(state) is not None and keys_valid(keys_made())
    if not live:
        # Producers cannot outlive the API namespace they share.
        compose("rm", "-s", "-f", *PRODUCERS)
        say("building images")
        compose("build", "demo-fixtures", "webhook-receiver", "heimdall-api-demo", "heimdall-web-demo",
                "lab-ca", "lab-agent", "lab-apm-java", "lab-apm-go", "lab-infra-fixture", timeout=2400, show=True)
        prepare_keys()
        say("starting services")
        compose("up", "-d", "--no-build", *BASE, timeout=900, show=True)
    wait_base()
    c = Client()
    wait("sign-in through Keycloak", lambda: c.get("/monitors?limit=1") is not None, timeout=120)

    began = now().replace(microsecond=0)
    agent_id, enrolled = ensure_agent(c)
    have = ensure_monitors(c, agent_id)

    if not (live and len(lab_credentials(c)) == 1):
        compose("rm", "-s", "-f", *PRODUCERS)
        revoke_credentials(c)
        token = c.post("/telemetry/credentials", {"name": CREDENTIAL})["token"]
        say("starting telemetry producers")
        compose("up", "-d", "--no-deps", "--force-recreate", *PRODUCERS, env={"HEIMDALL_LAB_INGEST_TOKEN": token})

    say("waiting for data from every module")
    wait("a healthy synthetic check", lambda: healthy(c, have[SYNTHETIC]), timeout=240, every=5)
    wait("a healthy private check", lambda: private_healthy(c, have[PRIVATE], agent_id, None if live and not enrolled else began), timeout=240, every=5)
    wait("an open incident", lambda: any(i["monitorId"] == have[FAILING]["id"] for i in incidents(c)), timeout=300, every=5)
    since = producers_since(containers())
    for what, current in (("APM data", apm_current), ("cross-service trace", trace_current),
                          ("correlated logs", logs_current), ("infrastructure data", infra_current)):
        # A stopped producer ends the wait at once.
        wait(what, lambda: producers_since(containers()) != since or current(c, since), timeout=240, every=5)
        if since is None or producers_since(containers()) != since:
            raise LabError("a telemetry producer stopped while waiting for %s" % what)
    say("ready at %s (sign in as alice; see docs/operations/demo-lab.md)" % CONSOLE)


def status():
    state = containers()
    up = [s for s in BASE + ["lab-agent"] + PRODUCERS if running(state, s)]
    if not up:
        say("stopped")
        return 0
    for s in BASE + ["lab-agent"] + PRODUCERS:
        if s != "demo-seed":
            row = state.get(s, {})
            print("  %-22s %s %s" % (s, row.get("State", "absent"), row.get("Health", "")))
    c = Client()
    have, since = monitors(c), producers_since(state)
    agent = find_agent(c)
    rows = [("monitors", MONITOR in have and bool(checks(c, have[MONITOR]))),
            ("incident", any(i.get("monitorName") == FAILING for i in incidents(c))),
            ("agent", bool(agent) and agent["status"] == "online"),
            ("synthetic", SYNTHETIC in have and healthy(c, have[SYNTHETIC])),
            ("apm", apm_current(c, since)),
            ("trace", trace_current(c, since)),
            ("logs", logs_current(c, since)),
            ("infrastructure", infra_current(c, since))]
    for name, good in rows:
        print("  %-22s %s" % (name, "ok" if good else "missing"))
    return 0 if all(g for _, g in rows) else 1


def stop():
    compose("rm", "-s", "-f", *PRODUCERS)
    if running(containers(), "heimdall-api-demo"):
        try:
            revoke_credentials(Client())
        except LabError as e:
            say("warning: could not revoke the ingest credential (%s); the next start revokes it" % e)
    compose("down", timeout=300)
    say("stopped; stored data is kept")


def reset():
    compose("down", timeout=300)
    for v in VOLUMES:
        name = PROJECT + "_" + v
        if run(["docker", "volume", "inspect", name], check=False).returncode == 0:
            run(["docker", "volume", "rm", name])
    say("lab data deleted")


def main(argv):
    if argv == ["status"]:
        return status()
    actions = {("start",): start, ("stop",): stop, ("reset", "--yes"): reset}
    if argv == ["reset"]:
        raise LabError("reset deletes all stored lab data; confirm with `lab.sh reset --yes`")
    action = actions.get(tuple(argv))
    if action is None:
        raise LabError(USAGE)
    path = os.path.join(tempfile.gettempdir(), "heimdall-lab-%d.lock" % os.getuid())
    with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_NOFOLLOW, 0o600), "w") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except OSError:
            raise LabError("another lab command is running")
        action()
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main(sys.argv[1:]))
    except LabError as e:
        print("lab: error: %s" % e, file=sys.stderr)
        sys.exit(1)
    except KeyboardInterrupt:
        sys.exit(130)
