// Package infraprofile holds offline policy checks for the collector profiles
// and manifests.
package infraprofile

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/infra"
)

const root = "../../../infrastructure"

type obj = map[string]any

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func parse(t *testing.T, b []byte) []obj {
	t.Helper()
	dec := yaml.NewDecoder(bytes.NewReader(b))
	var out []obj
	for {
		var o obj
		if err := dec.Decode(&o); errors.Is(err, io.EOF) {
			return out
		} else if err != nil {
			t.Fatal(err)
		}
		if o != nil {
			out = append(out, o)
		}
	}
}

func get(v any, path ...string) any {
	for _, p := range path {
		m, _ := v.(obj)
		v = m[p]
	}
	return v
}
func sub(v any, path ...string) obj { m, _ := get(v, path...).(obj); return m }
func str(v any, path ...string) string {
	s, _ := get(v, path...).(string)
	return s
}
func num(v any, path ...string) int { n, _ := get(v, path...).(int); return n }
func list(v any, path ...string) []any {
	l, _ := get(v, path...).([]any)
	return l
}
func strs(v any, path ...string) []string {
	var out []string
	for _, x := range list(v, path...) {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}

// walk visits every key and value.
func walk(v any, fn func(k string, v any)) {
	switch x := v.(type) {
	case obj:
		for k, c := range x {
			fn(k, c)
			walk(c, fn)
		}
	case []any:
		for _, c := range x {
			walk(c, fn)
		}
	}
}

type problems []string

func (p *problems) need(ok bool, f string, a ...any) {
	if !ok {
		*p = append(*p, fmt.Sprintf(f, a...))
	}
}

var (
	allowRx = regexp.MustCompile(`^not IsMatch\(metric\.name, "\^\(([^)]+)\)\$\$"\)$`)
	keepRx  = regexp.MustCompile(`^keep_keys\((resource|datapoint)\.attributes, \[([^\]]*)\]\)$`)
	envRx   = regexp.MustCompile(`^\$\{env:[A-Z0-9_]+\}$`)
)

var identityKeys = []string{"host.id", "host.name", "deployment.environment.name", "k8s.cluster.name", "k8s.namespace.name", "k8s.pod.name",
	"k8s.pod.uid", "k8s.container.name", "k8s.node.name", "k8s.deployment.name", "k8s.statefulset.name", "k8s.daemonset.name", "k8s.replicaset.name"}

func within(v any, limit time.Duration) bool {
	s, _ := v.(string)
	d, err := time.ParseDuration(s)
	return err == nil && d > 0 && d <= limit
}

func bounded(n, limit int) bool { return n > 0 && n <= limit }

func checkProfile(c obj) []string {
	var p problems
	walk(c, func(k string, v any) {
		switch k {
		case "insecure", "insecure_skip_verify", "insecureSkipVerify":
			p.need(v == false, "%s must be false", k)
		case "password", "bearer_token", "credentials", "token":
			p.need(false, "%s is not allowed", k)
		}
		if s, ok := v.(string); ok {
			p.need(!strings.Contains(s, "http://"), "%s uses plain http", k)
		}
	})
	recv := sub(c, "receivers")
	p.need(len(recv) == 1, "one receiver expected")
	for name, r := range recv {
		switch name {
		case "host_metrics":
			p.need(str(r, "collection_interval") == "30s", "interval")
			p.need(get(r, "scrapers", "cpu", "metrics") == nil, "per-cpu series must stay off")
			p.need(len(sub(r, "scrapers")) == 6, "unexpected scrapers")
		case "kubelet_stats":
			p.need(str(r, "collection_interval") == "30s", "interval")
			p.need(str(r, "auth_type") == "serviceAccount", "kubelet auth")
			p.need(strings.HasPrefix(str(r, "endpoint"), "https://") && strings.HasSuffix(str(r, "endpoint"), ":10250"), "kubelet endpoint")
			p.need(get(r, "insecure_skip_verify") == false, "kubelet verification")
		case "prometheus":
			jobs := list(r, "config", "scrape_configs")
			p.need(len(jobs) == 1, "one scrape job expected")
			for _, j := range jobs {
				p.need(str(j, "scrape_interval") == "30s", "interval")
				for k := range sub(j) {
					p.need(slices.Contains([]string{"job_name", "scrape_interval", "scrape_timeout", "sample_limit", "body_size_limit", "static_configs", "metric_relabel_configs"}, k), "scrape option %s", k)
				}
				for _, sc := range list(j, "static_configs") {
					for _, target := range strs(sc, "targets") {
						p.need(strings.HasPrefix(target, "127.0.0.1:"), "scrape target %s is not loopback", target)
					}
				}
			}
		default:
			p.need(false, "receiver %s", name)
		}
	}
	proc := sub(c, "processors")
	p.need(bounded(num(proc, "memory_limiter", "limit_mib"), 200), "memory limit")
	p.need(bounded(num(proc, "batch", "send_batch_max_size"), 2000) && within(get(proc, "batch", "timeout"), 5*time.Second), "batch limit")

	pipes := sub(c, "service", "pipelines")
	p.need(len(pipes) == 1, "one pipeline expected")
	for _, pl := range pipes {
		ps := strs(pl, "processors")
		tail := []string{"resource", "filter/allow", "transform/clean", "batch"}
		p.need(len(ps) > 4 && ps[0] == "memory_limiter" && slices.Equal(ps[len(ps)-4:], tail), "pipeline order %v", ps)
		p.need(slices.Equal(strs(pl, "exporters"), []string{"otlp_http"}), "exporters")
	}

	dims := map[string]bool{}
	allow := strs(proc, "filter/allow", "metrics", "metric")
	p.need(len(allow) == 1 && str(proc, "filter/allow", "error_mode") == "propagate", "allowlist")
	for _, a := range allow {
		m := allowRx.FindStringSubmatch(a)
		if m == nil {
			p.need(false, "allowlist is not exact")
			continue
		}
		for _, n := range strings.Split(m[1], "|") {
			d, ok := infra.Lookup(strings.ReplaceAll(n, `\\.`, "."))
			p.need(ok, "metric %s is not catalogued", n)
			for _, dim := range d.Dims {
				dims[dim.Key] = true
			}
		}
	}
	for _, a := range list(proc, "resource", "attributes") {
		p.need(slices.Contains(identityKeys, str(a, "key")) && envRx.MatchString(str(a, "value")), "resource attribute %s", str(a, "key"))
	}
	cleaned := map[string]bool{}
	for _, s := range strs(proc, "transform/clean", "metric_statements") {
		m := keepRx.FindStringSubmatch(s)
		if m == nil {
			p.need(false, "unexpected statement %s", s)
			continue
		}
		cleaned[m[1]] = true
		for _, k := range strings.Split(m[2], ",") {
			k = strings.Trim(strings.TrimSpace(k), `"`)
			if k == "" {
				continue
			}
			if m[1] == "resource" {
				p.need(slices.Contains(identityKeys, k), "resource attribute %s", k)
			} else {
				p.need(dims[k] && k != "cpu", "dimension %s", k)
			}
		}
	}
	p.need(cleaned["resource"] && cleaned["datapoint"], "attributes are not cleaned")

	exp := sub(c, "exporters")
	e := sub(exp, "otlp_http")
	p.need(len(exp) == 1 && e != nil, "only otlp_http may export")
	p.need(strings.HasPrefix(str(e, "endpoint"), "https://"), "export must use https")
	p.need(get(e, "tls", "insecure") == false && get(e, "tls", "insecure_skip_verify") == false, "export verification")
	h := sub(e, "headers")
	p.need(len(h) == 1 && h["Authorization"] == "Bearer ${env:HEIMDALL_INGEST_TOKEN}", "credential must come from the environment")
	p.need(get(e, "sending_queue", "enabled") == true && bounded(num(e, "sending_queue", "queue_size"), 100), "queue limit")
	p.need(get(e, "retry_on_failure", "enabled") == true && within(get(e, "retry_on_failure", "max_elapsed_time"), time.Minute), "retry limit")
	return p
}

func profile(t *testing.T, name string) obj { return parse(t, read(t, "collector/"+name+".yaml"))[0] }

func TestProfiles(t *testing.T) {
	for name, recv := range map[string]string{"host": "host_metrics", "cluster": "prometheus", "node": "kubelet_stats"} {
		c := profile(t, name)
		if sub(c, "receivers", recv) == nil {
			t.Errorf("%s lacks %s", name, recv)
		}
		for _, p := range checkProfile(c) {
			t.Errorf("%s: %s", name, p)
		}
	}
}

func TestProfilePolicyRejects(t *testing.T) {
	exp := func(c obj) obj { return sub(c, "exporters", "otlp_http") }
	for name, mut := range map[string]func(obj){
		"skip verify":   func(c obj) { sub(exp(c), "tls")["insecure_skip_verify"] = true },
		"kubelet skip":  func(c obj) { sub(c, "receivers", "kubelet_stats")["insecure_skip_verify"] = true },
		"kubelet anon":  func(c obj) { sub(c, "receivers", "kubelet_stats")["auth_type"] = "none" },
		"plain http":    func(c obj) { exp(c)["endpoint"] = "http://x:4318" },
		"literal token": func(c obj) { sub(exp(c), "headers")["Authorization"] = "Bearer abc" },
		"no queue":      func(c obj) { delete(exp(c), "sending_queue") },
		"endless retry": func(c obj) { sub(exp(c), "retry_on_failure")["max_elapsed_time"] = "0s" },
		"no limiter":    func(c obj) { delete(sub(c, "processors"), "memory_limiter") },
		"open filter": func(c obj) {
			sub(c, "processors", "filter/allow", "metrics")["metric"] = []any{`not IsMatch(metric.name, "^(.*)$$")`}
		},
		"service name": func(c obj) {
			sub(c, "processors", "transform/clean")["metric_statements"] = []any{`keep_keys(resource.attributes, ["service.name"])`, `keep_keys(datapoint.attributes, [])`}
		},
	} {
		c := profile(t, "node")
		mut(c)
		if len(checkProfile(c)) == 0 {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestOpenShiftVariant(t *testing.T) {
	raw := string(read(t, "k8s/collector/openshift/configmap.yaml")) + string(read(t, "k8s/collector/openshift/networkpolicy.yaml"))
	for _, banned := range []string{"openshift.io", "SecurityContextConstraints", "securitycontextconstraints", "runAsUser"} {
		if strings.Contains(raw, banned) {
			t.Errorf("found %s", banned)
		}
	}
	base, variant := loadSet(t, "namespace"), loadSet(t, "openshift")
	for _, o := range variant {
		if !slices.Contains([]string{"v1", "networking.k8s.io/v1"}, str(o, "apiVersion")) {
			t.Errorf("api %s", str(o, "apiVersion"))
		}
	}
	a, b := sub(find(base, "ConfigMap"), "data"), sub(find(variant, "ConfigMap"), "data")
	if !reflect.DeepEqual(a, b) {
		t.Error("the variant changes collection settings, so identity could differ")
	}
	if !strings.Contains(raw, "openshift-dns") {
		t.Error("missing OpenShift DNS selector")
	}
}
