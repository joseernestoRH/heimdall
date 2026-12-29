package infraprofile

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func demoCompose(t *testing.T) obj { return parse(t, read(t, "local/docker-compose.infra.yml"))[0] }
func demoCollector(t *testing.T) obj {
	return parse(t, read(t, "local/telemetry/collector-infra-demo.yaml"))[0]
}

func checkDemo(c obj) []string {
	var p problems
	walk(c, func(k string, v any) {
		switch k {
		case "privileged", "cap_add", "devices", "pid", "ipc", "userns_mode", "volumes_from":
			p.need(false, "%s is not allowed", k)
		}
		if s, ok := v.(string); ok {
			for _, bad := range []string{".sock", "/var/run", "/run/", "/proc", "/sys"} {
				p.need(!strings.Contains(s, bad), "%s refers to %s", k, bad)
			}
		}
	})
	svcs := sub(c, "services")
	env := sub(svcs, "infra-api", "environment")
	for _, k := range []string{"HEIMDALL_HTTP_ADDR", "HEIMDALL_OTLP_HTTP_ADDR", "HEIMDALL_OTLP_GRPC_ADDR"} {
		p.need(strings.HasPrefix(str(env, k), "127.0.0.1:"), "%s is not loopback", k)
	}
	for name, s := range svcs {
		if name == "infra-api" {
			p.need(get(s, "network_mode") == nil, "api network")
			p.need(slices.Equal(strs(s, "ports"), []string{"127.0.0.1:18090:8090"}), "published ports %v", get(s, "ports"))
			continue
		}
		p.need(str(s, "network_mode") == "service:infra-api", "%s leaves the shared namespace", name)
		p.need(get(s, "ports") == nil, "%s publishes ports", name)
		p.need(slices.Equal(strs(s, "cap_drop"), []string{"ALL"}), "%s keeps capabilities", name)
		for _, v := range list(s, "volumes") {
			p.need(v == "./telemetry/collector-infra-demo.yaml:/etc/collector.yaml:ro", "%s mounts %v", name, v)
		}
	}
	p.need(get(svcs, "infra-api", "volumes") == nil, "api mounts volumes")
	p.need(slices.Equal(strs(svcs, "infra-console-forward", "command"), []string{"forward", "0.0.0.0:8090", "127.0.0.1:8080"}), "forwarder target")
	p.need(str(svcs, "infra-collector", "environment", "HEIMDALL_INGEST_TOKEN") == "${HEIMDALL_DEMO_TOKEN:-}", "token must come from outside")
	f := sub(svcs, "infra-fixture")
	cpus, _ := f["cpus"].(float64)
	p.need(cpus == 0.5 && str(f, "mem_limit") == "128m", "constrained workload limits")
	return p
}

func TestDemoCompose(t *testing.T) {
	if p := checkDemo(demoCompose(t)); len(p) > 0 {
		t.Fatal(p)
	}
	src := string(read(t, "local/telemetry/infra-fixture/main.go"))
	if !strings.Contains(src, `Addr: "127.0.0.1:10255"`) {
		t.Error("fixture does not listen on loopback")
	}
	for name, breakIt := range map[string]func(s obj){
		"privileged": func(s obj) { sub(s, "infra-collector")["privileged"] = true },
		"socket":     func(s obj) { sub(s, "infra-fixture")["volumes"] = []any{"/var/run/docker.sock:/s"} },
		"ingest":     func(s obj) { sub(s, "infra-api", "environment")["HEIMDALL_OTLP_HTTP_ADDR"] = "0.0.0.0:4318" },
		"published":  func(s obj) { sub(s, "infra-api")["ports"] = []any{"127.0.0.1:4318:4318"} },
		"host net":   func(s obj) { sub(s, "infra-collector")["network_mode"] = "host" },
		"forward": func(s obj) {
			sub(s, "infra-console-forward")["command"] = []any{"forward", "0.0.0.0:8090", "127.0.0.1:4318"}
		},
		"no cpu":    func(s obj) { delete(sub(s, "infra-fixture"), "cpus") },
		"no memory": func(s obj) { delete(sub(s, "infra-fixture"), "mem_limit") },
	} {
		c := demoCompose(t)
		breakIt(sub(c, "services"))
		if len(checkDemo(c)) == 0 {
			t.Errorf("%s accepted", name)
		}
	}
}

// The demo reuses the normalization of the shipped profiles.
func TestDemoCollectorReusesProfiles(t *testing.T) {
	c := demoCollector(t)
	if e := str(c, "exporters", "otlp_http", "endpoint"); e != "http://127.0.0.1:4318" || len(sub(c, "exporters")) != 1 {
		t.Errorf("exporter %s", e)
	}
	if e := str(c, "receivers", "kubelet_stats", "endpoint"); e != "http://127.0.0.1:10255" {
		t.Errorf("kubelet %s", e)
	}
	if len(sub(c, "receivers")) != 3 || len(sub(c, "service", "pipelines")) != 3 {
		t.Error("three pipelines expected")
	}
	for _, name := range []string{"host", "node", "cluster"} {
		shipped := profile(t, name)
		want, got := sub(shipped, "service", "pipelines", "metrics"), sub(c, "service", "pipelines", "metrics/"+name)
		if !reflect.DeepEqual(want["receivers"], got["receivers"]) || !reflect.DeepEqual(want["exporters"], got["exporters"]) {
			t.Errorf("%s: ends differ", name)
		}
		var order []string
		for _, pr := range strs(want, "processors") {
			id := pr
			switch {
			case pr == "memory_limiter" || pr == "batch":
			case strings.Contains(pr, "/"):
				id = pr + "-" + name
			default:
				id = pr + "/" + name
			}
			if pr == "batch" && name != "host" {
				order = append(order, "transform/demo-age")
			}
			order = append(order, id)
			a, b := sub(shipped, "processors", pr), sub(c, "processors", id)
			if pr == "batch" {
				a["timeout"] = b["timeout"]
			}
			if !reflect.DeepEqual(a, b) {
				t.Errorf("%s differs from %s of %s", id, pr, name)
			}
		}
		if g := strs(got, "processors"); !slices.Equal(g, order) {
			t.Errorf("%s: order %v", name, g)
		}
	}
	relabel := func(c obj) string {
		return fmt.Sprint(get(list(c, "receivers", "prometheus", "config", "scrape_configs")[0], "metric_relabel_configs"))
	}
	if relabel(c) != relabel(profile(t, "cluster")) {
		t.Error("relabeling differs")
	}
}
