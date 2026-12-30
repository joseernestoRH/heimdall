"""Integration checks of the unified local Demo Lab (issue #43).

    python3 -B lab_check.py              data and isolation; the lab must be running
    python3 -B lab_check.py --lifecycle  also restarts the lab and replaces its agent
    python3 -B lab_check.py --reset      also deletes all lab data and leaves the lab stopped
"""
import contextlib
import datetime
import io
import json
import os
import socket
import subprocess
import sys
import unittest
from unittest import mock
import urllib.parse

import lab

LAUNCHER = os.path.join(os.path.dirname(os.path.abspath(__file__)), "lab.sh")
EXAMPLES = (lab.MONITOR, lab.SYNTHETIC, lab.PRIVATE, lab.FAILING)


def launcher(*args, ok=True):
    r = subprocess.run([LAUNCHER] + list(args), stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                       universal_newlines=True, timeout=3000)
    if ok and r.returncode != 0:
        raise AssertionError("lab.sh %s failed:\n%s" % (" ".join(args), r.stdout[-3000:]))
    if not ok and r.returncode == 0:
        raise AssertionError("lab.sh %s succeeded unexpectedly" % " ".join(args))
    return r.stdout


def inspect(service):
    return json.loads(lab.run(["docker", "inspect", lab.containers()[service]["ID"]]).stdout)[0]


def env_of(service):
    return dict(e.split("=", 1) for e in inspect(service)["Config"]["Env"])


def live_token():
    return env_of("lab-infra-collector")["HEIMDALL_INGEST_TOKEN"]


def ingest(token):
    """Sends an empty OTLP request from inside the API namespace."""
    script = ('read -r t; curl -s -o /dev/null -w "%{http_code}" -m 10 -X POST '
              '-H "Content-Type: application/x-protobuf" -H "Authorization: Bearer $t" '
              '--data-binary @/dev/null http://127.0.0.1:4318/v1/metrics')
    return int(lab.compose("exec", "-T", "lab-traffic", "sh", "-c", script, stdin=token + "\n").stdout)


def service_query(name="apm-go", window=None):
    return "%s&service=%s&namespace=demo&environment=local" % (window or lab.window(), name)


def detail_paths(c):
    """One path per module that addresses owner-a's data directly."""
    monitor = lab.monitors(c)[lab.FAILING]["id"]
    incident = next(i for i in lab.incidents(c) if i["monitorId"] == monitor)
    host = lab.resources(c)[("host", lab.HOST)]["id"]
    return ["/monitors/" + monitor, "/monitors/%s/checks" % monitor,
            "/incidents/" + urllib.parse.quote(incident["id"]), "/agents/" + lab.find_agent(c)["id"],
            "/infra/resources/%s?%s" % (host, lab.window()), "/apm/endpoints?" + service_query()]


def identity(c):
    """Identifiers of the examples, to compare before and after a restart."""
    have = lab.monitors(c)
    return {"monitors": {n: have[n]["id"] for n in EXAMPLES}, "agent": lab.find_agent(c)["id"],
            "incidents": sorted(i["id"] for i in lab.incidents(c) if i["monitorId"] == have[lab.FAILING]["id"])}


def volumes():
    return set(lab.run(["docker", "volume", "ls", "-q"]).stdout.split())


LAB_VOLUMES = {lab.PROJECT + "_" + v for v in lab.VOLUMES}


class Data(unittest.TestCase):
    def setUp(self):
        self.c = lab.Client()

    def test_one_console_one_backend_and_shared_stores(self):
        up = {s: r for s, r in lab.containers().items() if r["State"] == "running"}
        images = [r["Image"] for r in up.values()]
        self.assertEqual([i for i in images if i.startswith("heimdall-api:")], ["heimdall-api:demo"])
        self.assertEqual([i for i in images if i.startswith("heimdall-web:")], ["heimdall-web:demo"])
        self.assertEqual(set(up), set(lab.BASE + ["lab-agent"] + lab.PRODUCERS) - {"demo-seed"})
        self.assertEqual(lab.http("GET", lab.CONSOLE + "/login")[0], 200)
        self.assertEqual(env_of("heimdall-api-demo")["HEIMDALL_CLICKHOUSE_ENDPOINT"], "http://telemetry-clickhouse:8123")

    def test_ports_are_loopback_and_ingest_is_private(self):
        published = set()
        for row in lab.containers().values():
            for p in row.get("Publishers") or []:
                if p["PublishedPort"]:
                    self.assertEqual(p["URL"], "127.0.0.1", row["Service"])
                    self.assertNotIn(p["TargetPort"], (4317, 4318, 9443))
                    published.add(p["PublishedPort"])
        self.assertEqual(published, set(lab.PORTS))

    def test_monitors_incident_agent_and_synthetic(self):
        have = lab.monitors(self.c)
        self.assertTrue(lab.healthy(self.c, have[lab.MONITOR]))
        self.assertEqual(have[lab.SYNTHETIC]["probeType"], "http_assert")
        self.assertTrue(lab.healthy(self.c, have[lab.SYNTHETIC]))
        failing = have[lab.FAILING]
        self.assertIn("unhealthy", [k["outcome"] for k in lab.checks(self.c, failing)])
        self.assertIn(failing["id"], [i["monitorId"] for i in lab.incidents(self.c)])
        agent = lab.find_agent(self.c)
        self.assertEqual(agent["status"], "online")
        private = have[lab.PRIVATE]
        self.assertEqual((private["execution"], private["agentId"]), ("private_agent", agent["id"]))
        self.assertTrue(any(k["outcome"] == "healthy" and k["locationId"] == "agent:" + agent["id"]
                            for k in lab.checks(self.c, private)))

    def test_apm_and_infrastructure(self):
        found = lab.services(self.c)
        for name in lab.SERVICES:
            s = found[name]["summary"]
            self.assertGreater(lab.value(s, "requests"), 0)
            self.assertGreater(lab.value(s, "errors"), 0)
            self.assertIsNotNone(lab.value(s, "p95"))
            self.assertTrue(self.c.get("/apm/traces?" + service_query(name))["items"])
        trace = lab.cross_service_trace(self.c)
        self.assertTrue(trace, "no Java-to-Go trace with a shared parent link")
        detail = self.c.get("/apm/traces/%s?%s" % (trace, lab.window()))
        self.assertEqual({span["service"] for span in detail["spans"]} & {"apm-java", "apm-go"}, {"apm-java", "apm-go"})
        self.assertTrue(lab.java_to_go_edge(self.c), "the map has no Java-to-Go edge")
        self.assertTrue(lab.correlated_logs(self.c), "no Java and Go logs share the Java-to-Go trace")
        seen = lab.resources(self.c)
        for key in (("host", lab.HOST), ("workload", lab.WORKLOAD)):
            self.assertEqual(seen[key]["freshness"], "fresh")
            self.assertIsNotNone(lab.value(seen[key]["summary"], "cpu.usage"))
            self.assertIsNotNone(lab.value(seen[key]["summary"], "memory.usage"))

    def test_status_reports_every_module(self):
        out = launcher("status")
        for module in ("monitors", "incident", "agent", "synthetic", "apm", "trace", "logs", "infrastructure"):
            self.assertRegex(out, module + r"\s+ok")

    def test_service_that_stays_unhealthy_fails_the_start(self):
        real = lab.wait

        def no_patience(what, probe, timeout, every):
            self.assertGreater(timeout, 0)
            return real(what, probe, timeout=0)

        state = {"heimdall-api-demo": {"Health": "unhealthy"}}
        with mock.patch.object(lab, "containers", return_value=state), mock.patch.object(lab, "wait", no_patience):
            with self.assertRaisesRegex(lab.LabError, "heimdall-api-demo is not healthy"):
                lab.wait_base()
        self.c = lab.Client()

    def test_unknown_command_is_refused(self):
        self.assertIn("usage: lab.sh", launcher("start", "--force", ok=False))


class Isolation(unittest.TestCase):
    def setUp(self):
        self.c = lab.Client()

    def test_other_owner_sees_nothing(self):
        bob = lab.Client("bob")
        theirs = lab.monitors(bob)
        self.assertIn("Demo: Owner-B Only", theirs)
        self.assertFalse(set(theirs) & set(EXAMPLES))
        self.assertEqual({m["ownerId"] for m in theirs.values()}, {"owner-b"})
        self.assertEqual(lab.incidents(bob), [])
        self.assertFalse(bob.get("/agents")["items"])
        self.assertEqual(lab.services(bob), {})
        self.assertEqual(lab.resources(bob), {})
        for path in detail_paths(self.c):
            self.assertEqual(self.c.call("GET", path)[0], 200, path)
            self.assertEqual(bob.call("GET", path)[0], 404, path)
        trace = self.c.get("/apm/traces?" + service_query())["items"][0]["traceId"]
        self.assertEqual(bob.call("GET", "/apm/traces/%s?%s" % (trace, lab.window()))[0], 404)
        linked = lab.cross_service_trace(self.c)
        self.assertTrue(linked)
        self.assertEqual(bob.call("GET", "/apm/traces/%s?%s" % (linked, lab.window()))[0], 404)
        self.assertEqual(bob.call("GET", "/logs?%s&traceId=%s" % (lab.window(), linked))[0], 404)
        self.assertFalse(any(item.get("body") in ("java pay completed", "go ok served")
                             for item in (bob.get("/logs?" + lab.window()).get("items") or [])))
        self.assertFalse(lab.java_to_go_edge(bob))
        self.assertEqual(bob.get("/apm/service-map?" + lab.window()).get("edges") or [], [])
        for path in ("/monitors", "/apm/services?" + lab.window()):
            self.assertEqual(bob.call("GET", path, headers={"X-Heimdall-Owner-Id": "owner-a"})[0], 403)

    def test_viewer_reads_but_cannot_write(self):
        carol = lab.Client("carol")
        for path in detail_paths(self.c):
            self.assertEqual(carol.call("GET", path)[0], 200, path)
        monitor = {"name": "refused", "url": lab.FIXTURE + "/payment/health", "intervalSeconds": 60, "timeoutSeconds": 5}
        self.assertEqual(carol.call("POST", "/monitors", monitor)[0], 403)
        self.assertEqual(carol.call("POST", "/telemetry/credentials", {"name": "refused"})[0], 403)
        self.assertEqual(carol.call("POST", "/agents", {"name": "refused"})[0], 403)

    def test_requests_without_a_token_are_refused(self):
        self.assertEqual(lab.http("GET", lab.API + "/monitors", {"X-Heimdall-Owner-Id": "owner-a"})[0], 401)

    def test_revoked_credential_is_refused(self):
        issued = self.c.post("/telemetry/credentials", {"name": "lab-check"})
        try:
            self.assertEqual(ingest(issued["token"]), 200)
        finally:
            self.c.post("/telemetry/credentials/%s/revoke" % issued["id"])
        self.assertEqual(ingest(issued["token"]), 401)

    def test_credentials_stay_out_of_logs_and_the_console(self):
        secrets = [t for t in (live_token(), env_of("lab-agent")["HEIMDALL_AGENT_ENROLLMENT_TOKEN"]) if t]
        self.assertTrue(live_token())
        logs = lab.compose("logs", "--no-color").stdout + launcher("status") + json.dumps(env_of("heimdall-web-demo"))
        # assertFalse keeps the token out of the failure message.
        for t in secrets:
            self.assertFalse(t in logs, "a generated credential leaked")


class Lifecycle(unittest.TestCase):
    """Steps run in order on one lab, because each one restarts it."""

    def setUp(self):
        self.c = lab.Client()

    def start(self):
        out = launcher("start")
        self.c = lab.Client()  # a recreated Keycloak signs with new keys
        return out

    def assert_single(self):
        names = [m["name"] for m in self.c.get("/monitors?limit=100")["items"]]
        for n in EXAMPLES:
            self.assertEqual(names.count(n), 1, n)
        agents = [a for a in self.c.get("/agents?limit=100")["items"] if a["name"] == lab.AGENT and a["status"] != "revoked"]
        self.assertEqual(len(agents), 1)
        self.assertEqual(len(lab.lab_credentials(self.c)), 1)

    def assert_private_recovered(self, since):
        agent = lab.find_agent(self.c)
        private = lab.monitors(self.c)[lab.PRIVATE]
        self.assertEqual(private["agentId"], agent["id"])
        self.assertTrue(any(k["outcome"] == "healthy" and k["locationId"] == "agent:" + agent["id"]
                            for k in lab.checks(self.c, private, since)))

    def test_1_repeated_start_changes_nothing(self):
        before, credential = identity(self.c), lab.lab_credentials(self.c)
        out = self.start()
        self.assertIn("ready at " + lab.CONSOLE, out)
        self.assertFalse(live_token() in out, "a generated credential leaked")
        self.assertEqual(identity(self.c), before)
        self.assertEqual(lab.lab_credentials(self.c), credential)
        self.assert_single()

    def test_1b_start_reattaches_producers_after_an_api_restart(self):
        lab.run(["docker", "restart", lab.containers()["heimdall-api-demo"]["ID"]])
        lab.wait_base()
        self.start()
        self.assertEqual(ingest(live_token()), 200)
        self.assert_single()

    def test_1c_recovery_on_a_running_lab_waits_for_a_new_check(self):
        lab.compose("rm", "-s", "-f", "lab-agent")
        lab.helper("rm /identity/lab-agent-id")
        since = lab.now().replace(microsecond=0)
        self.assertIn("enrolling the agent", self.start())
        self.assert_private_recovered(since)

    def quiet_start(self, patience=None):
        """Runs start in this process, optionally with shorter waits for data."""
        real = lab.wait

        def shorter(what, probe, timeout=180, every=3):
            if patience is not None and what in ("APM data", "infrastructure data"):
                timeout, every = patience, 2
            return real(what, probe, timeout=timeout, every=every)

        compose = lab.compose

        def hidden(*args, **kw):
            kw["show"] = False
            return compose(*args, **kw)

        with mock.patch.object(lab, "wait", shorter), mock.patch.object(lab, "compose", hidden), \
                contextlib.redirect_stdout(io.StringIO()):
            lab.start()

    def status(self):
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code = lab.status()
        return code, out.getvalue()

    def test_1d_stopped_producer_fails_status(self):
        lab.compose("stop", "lab-traffic")
        try:
            code, out = self.status()
            self.assertEqual(code, 1, out)
            self.assertRegex(out, r"apm\s+missing")
        finally:
            lab.compose("start", "lab-traffic")

    def test_1e_start_ignores_telemetry_of_earlier_runs(self):
        lab.compose("stop", "lab-traffic")
        real = lab.compose

        def silent(*args, **kw):
            done = real(*args, **kw)
            if args[0] == "up" and "lab-traffic" in args:
                # The producers keep running, but ingest refuses their data.
                lab.revoke_credentials(self.c)
            return done

        try:
            with mock.patch.object(lab, "compose", silent):
                with self.assertRaisesRegex(lab.LabError, "waiting for APM data"):
                    self.quiet_start(patience=5)
            code, out = self.status()
            self.assertEqual(code, 1, out)
            self.assertRegex(out, r"apm\s+missing")
            self.assertRegex(out, r"infrastructure\s+missing")
        finally:
            self.start()

    def test_1f_status_ignores_telemetry_of_earlier_runs(self):
        lab.compose("stop", *lab.PRODUCERS)
        lab.revoke_credentials(self.c)
        try:
            lab.compose("start", *lab.PRODUCERS)
            code, out = self.status()
            self.assertEqual(code, 1, out)
            self.assertRegex(out, r"apm\s+missing")
            self.assertRegex(out, r"infrastructure\s+missing")
        finally:
            self.start()

    def test_1g_expired_authority_is_replaced_on_a_running_lab(self):
        authority = lab.helper("cat /trust/ca.crt")
        agent = lab.find_agent(self.c)
        made = lab.helper("cat /keys/created").strip()
        lab.helper("echo 1 > /keys/created")
        since = lab.now().replace(microsecond=0)
        try:
            out = self.start()
        finally:
            if lab.helper("cat /keys/created").strip() == "1":
                lab.helper('echo "$1" > /keys/created', made)
        self.assertIn("replacing the expired lab certificate authority", out)
        self.assertNotEqual(lab.helper("cat /trust/ca.crt"), authority)
        self.assertIn("enrolling the agent", out)
        now = lab.find_agent(self.c)
        self.assertEqual((now["id"], now["status"]), (agent["id"], "online"))
        self.assert_private_recovered(since)
        self.assertEqual(ingest(live_token()), 200)
        self.assert_single()

    def test_2_stop_keeps_data_and_revokes_the_credential(self):
        before, token = identity(self.c), live_token()
        credential = lab.lab_credentials(self.c)[0]["id"]
        monitor = lab.monitors(self.c)[lab.MONITOR]
        check = lab.checks(self.c, monitor)[0]
        at = lab.parse_time(check["scheduledAt"])
        span = "from=%s&to=%s" % (lab.stamp(at), lab.stamp(at + datetime.timedelta(seconds=1)))
        past = lab.window()
        trace = self.c.get("/apm/traces?" + service_query(window=past))["items"][0]["traceId"]

        launcher("stop")
        self.assertEqual(lab.containers(), {})
        self.assertEqual([p for p in lab.PORTS if lab.port_busy(p)], [])
        self.assertLessEqual(LAB_VOLUMES, volumes())
        self.assertIn("stopped", launcher("status"))

        with socket.socket() as s:
            s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
            s.bind(("127.0.0.1", 8080))
            s.listen(1)
            self.assertIn("ports already in use by another process: 8080", launcher("start", ok=False))
        self.assertEqual(lab.containers(), {})

        lab.compose("--profile", "agents", "up", "-d", "private-fixture")
        try:
            self.assertIn("other services of this Compose project are running: private-fixture", launcher("start", ok=False))
            self.assertEqual(list(lab.containers()), ["private-fixture"])
        finally:
            lab.compose("--profile", "agents", "down")

        out = self.start()
        self.assertNotIn("enrolling the agent", out)
        self.assertFalse(live_token() in out, "a generated credential leaked")
        self.assertEqual(identity(self.c), before)
        self.assert_single()
        kept = self.c.get("/monitors/%s/checks?%s" % (monitor["id"], span))["items"]
        self.assertIn(check["id"], [k["id"] for k in kept])
        self.assertEqual(self.c.call("GET", "/apm/traces/%s?%s" % (trace, past))[0], 200)
        old = [k for k in self.c.get("/telemetry/credentials")["items"] if k["id"] == credential][0]
        self.assertTrue(old.get("revokedAt"))
        self.assertEqual(ingest(token), 401)

    def test_3_unusable_identity_is_enrolled_again(self):
        agent = lab.find_agent(self.c)["id"]
        launcher("stop")
        # A leftover credential, as after an interrupted start.
        lab.compose("up", "-d", "--no-build", *lab.BASE, timeout=600)
        lab.wait_base()
        self.c = lab.Client()
        left = lab.wait("the API", lambda: self.c.post("/telemetry/credentials", {"name": lab.CREDENTIAL}), timeout=60)
        lab.helper("echo broken > /identity/agent.crt")

        since = lab.now().replace(microsecond=0)
        out = self.start()
        self.assertIn("enrolling the agent", out)
        self.assertFalse(env_of("lab-agent")["HEIMDALL_AGENT_ENROLLMENT_TOKEN"] in out, "a generated credential leaked")
        self.assertEqual(lab.find_agent(self.c)["id"], agent)
        self.assertNotIn(left["id"], [k["id"] for k in lab.lab_credentials(self.c)])
        self.assert_private_recovered(since)
        self.assert_single()

    def test_4_expired_authority_and_revoked_agent_are_replaced(self):
        authority = lab.helper("cat /trust/ca.crt")
        agent = lab.find_agent(self.c)["id"]
        self.c.post("/agents/%s/revoke" % agent)
        launcher("stop")
        lab.helper("echo 1 > /keys/created")

        since = lab.now().replace(microsecond=0)
        out = self.start()
        self.assertIn("replacing the expired lab certificate authority", out)
        self.assertNotEqual(lab.helper("cat /trust/ca.crt"), authority)
        self.assertNotEqual(lab.find_agent(self.c)["id"], agent)
        self.assert_private_recovered(since)
        self.assert_single()


class Reset(unittest.TestCase):
    def test_only_a_confirmed_reset_deletes_lab_data(self):
        self.assertLessEqual(LAB_VOLUMES, volumes())
        self.assertIn("reset --yes", launcher("reset", ok=False))
        self.assertLessEqual(LAB_VOLUMES, volumes())
        self.assertTrue(lab.running(lab.containers(), "heimdall-api-demo"))

        other = "heimdall-lab-check-unrelated"
        lab.run(["docker", "volume", "create", other])
        try:
            launcher("reset", "--yes")
            self.assertFalse(LAB_VOLUMES & volumes())
            self.assertIn(other, volumes())
            self.assertEqual(lab.containers(), {})
        finally:
            lab.run(["docker", "volume", "rm", other])


def main(argv):
    cases = [Data, Isolation]
    if argv in (["--lifecycle"], ["--reset"]):
        cases.append(Lifecycle)
    if argv == ["--reset"]:
        cases.append(Reset)
    if argv and argv not in (["--lifecycle"], ["--reset"]):
        print(__doc__, file=sys.stderr)
        return 2
    suite = unittest.TestSuite(unittest.defaultTestLoader.loadTestsFromTestCase(c) for c in cases)
    return 0 if unittest.TextTestRunner(verbosity=2).run(suite).wasSuccessful() else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
