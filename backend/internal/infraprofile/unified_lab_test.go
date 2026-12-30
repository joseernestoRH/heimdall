package infraprofile

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	labAPI   = "heimdall-api-demo"
	labToken = "${HEIMDALL_LAB_INGEST_TOKEN:-}"
)

// labProducers share the API network namespace to reach loopback ingest.
var labProducers = []string{"lab-apm-java", "lab-apm-go", "lab-traffic", "lab-infra-fixture", "lab-infra-collector"}

func labOverlay(t *testing.T) obj {
	return parse(t, read(t, "local/docker-compose.unified.yml"))[0]
}

func checkLab(c obj) []string {
	var p problems
	walk(c, func(k string, v any) {
		switch k {
		case "privileged", "cap_add", "devices", "pid", "ipc", "userns_mode", "volumes_from", "ports", "extends",
			"HEIMDALL_DEMO_FIXTURE_ALLOWLIST", "HEIMDALL_DEV_OWNER_AUTH", "HEIMDALL_AUTH_MODE", "HEIMDALL_PROBE_TLS_INSECURE":
			p.need(false, "%s is not allowed in the overlay", k)
		}
		if s, ok := v.(string); ok {
			for _, bad := range []string{".sock", "/var/run", "/proc", "/sys"} {
				p.need(!strings.Contains(s, bad), "%s refers to %s", k, bad)
			}
		}
	})
	svcs := sub(c, "services")
	env := sub(svcs, labAPI, "environment")
	for _, k := range []string{"HEIMDALL_OTLP_HTTP_ADDR", "HEIMDALL_OTLP_GRPC_ADDR"} {
		p.need(strings.HasPrefix(str(env, k), "127.0.0.1:"), "%s is not loopback", k)
	}
	p.need(str(env, "HEIMDALL_CLICKHOUSE_ENDPOINT") == "http://telemetry-clickhouse:8123", "telemetry is not stored in ClickHouse")
	p.need(slices.Contains(strs(svcs, "telemetry-clickhouse", "profiles"), "unified"), "ClickHouse is not in the unified profile")
	p.need(get(svcs, labAPI, "env_file") == nil && get(svcs, labAPI, "build") == nil, "the API base definition changed")

	for name, s := range svcs {
		for _, v := range strs(s, "volumes") {
			src, _, _ := strings.Cut(v, ":")
			if strings.HasPrefix(src, ".") || strings.HasPrefix(src, "/") {
				p.need(v == "./telemetry/collector-infra-demo.yaml:/etc/collector.yaml:ro" ||
					v == "./agent/destinations.example.json:/etc/heimdall/config/policy.json:ro", "%s mounts %s", name, v)
			}
		}
		if !strings.HasPrefix(name, "lab-") {
			p.need(name == labAPI || name == "telemetry-clickhouse", "overlay changes %s", name)
			continue
		}
		p.need(slices.Contains(strs(s, "security_opt"), "no-new-privileges:true"), "%s allows new privileges", name)
		if slices.Contains(labProducers, name) {
			p.need(str(s, "network_mode") == "service:"+labAPI, "%s leaves the shared namespace", name)
			p.need(str(s, "mem_limit") != "", "%s has no memory limit", name)
		} else {
			p.need(get(s, "network_mode") == nil, "%s sets a network mode", name)
		}
		if name != "lab-init" {
			p.need(slices.Contains(strs(s, "cap_drop"), "ALL"), "%s keeps capabilities", name)
		}
	}
	for _, name := range labProducers {
		p.need(get(svcs, name) != nil, "%s is missing", name)
	}
	for _, name := range []string{"lab-apm-java", "lab-apm-go"} {
		p.need(str(svcs, name, "environment", "OTEL_EXPORTER_OTLP_HEADERS") == "Authorization=Bearer%20"+labToken, "%s token must come from outside", name)
	}
	p.need(str(svcs, "lab-infra-collector", "environment", "HEIMDALL_INGEST_TOKEN") == labToken, "collector token must come from outside")
	p.need(str(svcs, "lab-agent", "environment", "HEIMDALL_AGENT_ENROLLMENT_TOKEN") == "${HEIMDALL_LAB_ENROLLMENT_TOKEN:-}", "enrollment token must come from outside")
	cpus, _ := get(svcs, "lab-infra-fixture", "cpus").(float64)
	p.need(cpus == 0.5 && str(svcs, "lab-infra-fixture", "mem_limit") == "128m", "constrained workload limits")

	// The generator sends its requests one after another and then pauses.
	script := strings.Join(strs(svcs, "lab-traffic", "command"), " ")
	urls := regexp.MustCompile(`http://[^\s"';]+`).FindAllString(script, -1)
	for _, u := range urls {
		p.need(regexp.MustCompile(`^http://127\.0\.0\.1:818[12]/(ok|pay|fail)$`).MatchString(u), "traffic targets %s", u)
	}
	pause := 0
	if m := regexp.MustCompile(`sleep (\d+)`).FindStringSubmatch(script); m != nil {
		pause, _ = strconv.Atoi(m[1])
	}
	p.need(len(urls) > 0 && pause > 0 && len(urls) <= 3*pause && !strings.Contains(script, "&"), "traffic is not bounded")
	return p
}

func TestUnifiedLabOverlay(t *testing.T) {
	if p := checkLab(labOverlay(t)); len(p) > 0 {
		t.Fatal(p)
	}
	java := string(read(t, "local/telemetry/apm-java/src/main/java/demo/apm/Application.java"))
	if !strings.Contains(java, "http://127.0.0.1:8182/ok") {
		t.Fatal("Java /pay does not call the Go service on loopback")
	}
	if strings.Contains(java, "0.0.0.0") {
		t.Fatal("Java producer names a non-loopback address")
	}
	goService := string(read(t, "local/telemetry/apm-go/main.go"))
	if !strings.Contains(goService, "propagation.TraceContext{}") {
		t.Fatal("Go producer does not extract W3C trace context")
	}
	if !strings.Contains(java, "java pay completed") || !strings.Contains(java, "java uncorrelated") {
		t.Fatal("Java producer does not emit correlated and uncorrelated logs")
	}
	if !strings.Contains(goService, "go ok served") || !strings.Contains(goService, "go uncorrelated") {
		t.Fatal("Go producer does not emit correlated and uncorrelated logs")
	}
	for name, breakIt := range map[string]func(s obj){
		"privileged": func(s obj) { sub(s, "lab-agent")["privileged"] = true },
		"published":  func(s obj) { sub(s, labAPI)["ports"] = []any{"127.0.0.1:4318:4318"} },
		"ingest":     func(s obj) { sub(s, labAPI, "environment")["HEIMDALL_OTLP_HTTP_ADDR"] = "0.0.0.0:4318" },
		"allowlist": func(s obj) {
			sub(s, labAPI, "environment")["HEIMDALL_DEMO_FIXTURE_ALLOWLIST"] = "172.28.0.0/24"
		},
		"dev auth":  func(s obj) { sub(s, labAPI, "environment")["HEIMDALL_DEV_OWNER_AUTH"] = "true" },
		"host net":  func(s obj) { sub(s, "lab-apm-go")["network_mode"] = "host" },
		"socket":    func(s obj) { sub(s, "lab-agent")["volumes"] = []any{"/var/run/docker.sock:/s"} },
		"token":     func(s obj) { sub(s, "lab-infra-collector", "environment")["HEIMDALL_INGEST_TOKEN"] = "fixed" },
		"no memory": func(s obj) { delete(sub(s, "lab-apm-java"), "mem_limit") },
		"flood": func(s obj) {
			sub(s, "lab-traffic")["command"] = []any{"while true; do curl http://127.0.0.1:8181/ok; done"}
		},
		"external": func(s obj) {
			sub(s, "lab-traffic")["command"] = []any{"while true; do curl http://example.com/; sleep 5; done"}
		},
	} {
		c := labOverlay(t)
		breakIt(sub(c, "services"))
		if len(checkLab(c)) == 0 {
			t.Errorf("%s accepted", name)
		}
	}
}

// The overlay inherits these guarantees from the base definition.
func TestUnifiedLabBase(t *testing.T) {
	base := parse(t, read(t, "local/docker-compose.yml"))[0]
	for name, s := range sub(base, "services") {
		for _, port := range strs(s, "ports") {
			if !strings.HasPrefix(port, "127.0.0.1:") {
				t.Errorf("%s publishes %s beyond loopback", name, port)
			}
		}
		if get(s, "privileged") != nil {
			t.Errorf("%s is privileged", name)
		}
	}
	env := string(read(t, "local/env/demo-api.env"))
	for _, want := range []string{"HEIMDALL_DEMO_FIXTURE_ALLOWLIST=172.28.0.10:80,172.28.0.20:80\n", "HEIMDALL_DEV_OWNER_AUTH=false\n", "HEIMDALL_AUTH_MODE=oidc\n"} {
		if !strings.Contains(env, want) {
			t.Errorf("demo-api.env lacks %s", want)
		}
	}
}

func TestUnifiedLabReusesFocusedDemos(t *testing.T) {
	lab := sub(labOverlay(t), "services")
	apm := sub(parse(t, read(t, "local/docker-compose.apm.yml"))[0], "services")
	inf := sub(demoCompose(t), "services")
	for _, c := range []struct {
		lab  string
		from obj
	}{{"lab-apm-java", sub(apm, "apm-java")}, {"lab-apm-go", sub(apm, "apm-go")},
		{"lab-infra-fixture", sub(inf, "infra-fixture")}, {"lab-infra-collector", sub(inf, "infra-collector")}} {
		for _, k := range [][]string{{"image"}, {"build", "context"}} {
			if got, want := str(lab[c.lab], k...), str(c.from, k...); got != want {
				t.Errorf("%s %v = %q, want %q", c.lab, k, got, want)
			}
		}
	}
	if got, want := strs(lab, "lab-infra-collector", "volumes"), strs(inf, "infra-collector", "volumes"); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("collector mounts %v, want %v", got, want)
	}
}

func TestUnifiedLabDocs(t *testing.T) {
	common := []string{"lab.sh start", "lab.sh status", "lab.sh stop", "lab.sh reset --yes", "http://localhost:3000",
		"alice-demo-pass", "bob-demo-pass", "carol-demo-pass", "Prerequisites", "synthetic", "T016"}
	for doc, extra := range map[string][]string{
		"../README.md":                   {"measured", "demo-lab.md#extending-the-lab-with-t016-and-later"},
		"../docs/operations/demo-lab.md": {"## Unified lab", "Measured", "### Where the data comes from", "### Extending the lab with T016 and later"},
	} {
		text := string(read(t, doc))
		for _, want := range append(slices.Clone(common), extra...) {
			if !strings.Contains(text, want) {
				t.Errorf("%s lacks %q", doc, want)
			}
		}
	}
}

func TestUnifiedLabRecordsT015Acceptance(t *testing.T) {
	for _, doc := range []string{"governance/ordered-backlog.md", "roadmap.md", "learning/HEIMDALL_ENGINEERING_HANDBOOK.md"} {
		text := string(read(t, "../docs/"+doc))
		if strings.Contains(text, "feat/t015-infra") {
			t.Errorf("%s still calls T015 unaccepted", doc)
		}
		if !strings.Contains(text, "pull/42") {
			t.Errorf("%s does not link the T015 merge", doc)
		}
		for n := 1; n <= 21; n++ {
			if id := "T0" + strconv.Itoa(100 + n)[1:]; !strings.Contains(text, id) {
				t.Errorf("%s lost %s", doc, id)
			}
		}
	}
}
