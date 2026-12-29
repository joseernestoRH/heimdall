package infraprofile

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
)

var sets = []string{"namespace", "cluster-wide", "node", "openshift"}

func loadSet(t *testing.T, set string) []obj {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(root, "k8s/collector", set, "*.yaml"))
	if len(files) == 0 {
		t.Fatalf("no manifests in %s", set)
	}
	var out []obj
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, parse(t, b)...)
	}
	return out
}

func find(set []obj, kind string) obj {
	for _, o := range set {
		if str(o, "kind") == kind {
			return o
		}
	}
	return nil
}

func podSpec(o obj) obj { return sub(o, "spec", "template", "spec") }

var workloads = []string{"pods", "deployments", "replicasets", "statefulsets", "daemonsets"}

// grants lists "group/resource:verb".
func grants(o obj) []string {
	var out []string
	for _, r := range list(o, "rules") {
		for _, g := range strs(r, "apiGroups") {
			for _, res := range strs(r, "resources") {
				for _, v := range strs(r, "verbs") {
					out = append(out, g+"/"+res+":"+v)
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

func allowed(set string) []string {
	if set == "node" {
		return []string{"/nodes/stats:get"}
	}
	var out []string
	for _, r := range workloads {
		g := "apps"
		if r == "pods" {
			g = ""
		}
		out = append(out, g+"/"+r+":list", g+"/"+r+":watch")
	}
	if set == "cluster-wide" {
		out = append(out, "/nodes:list", "/nodes:watch")
	}
	sort.Strings(out)
	return out
}

func checkManifests(t *testing.T, set string, objs []obj) []string {
	var p problems
	roles := map[string]bool{}
	for _, o := range objs {
		if k := str(o, "kind"); k == "Role" || k == "ClusterRole" {
			roles[k+"/"+str(o, "metadata", "name")] = true
		}
	}
	for _, o := range objs {
		kind := str(o, "kind")
		p.need(slices.Contains([]string{"v1", "apps/v1", "rbac.authorization.k8s.io/v1", "networking.k8s.io/v1"}, str(o, "apiVersion")), "api %s", str(o, "apiVersion"))
		switch kind {
		case "Namespace", "ServiceAccount":
		case "Role", "ClusterRole":
			p.need(kind == "Role" || set == "cluster-wide" || set == "node", "cluster role in %s", set)
			p.need(get(o, "aggregationRule") == nil, "aggregation rule")
			for _, r := range list(o, "rules") {
				p.need(get(r, "nonResourceURLs") == nil && len(list(r, "apiGroups")) > 0 && len(list(r, "resources")) > 0, "unexpected rule")
			}
			ok := allowed(set)
			for _, g := range grants(o) {
				p.need(slices.Contains(ok, g), "grant %s", g)
			}
		case "RoleBinding", "ClusterRoleBinding":
			ref := str(o, "roleRef", "kind") + "/" + str(o, "roleRef", "name")
			p.need(roles[ref], "binding to foreign role %s", ref)
			for _, s := range list(o, "subjects") {
				p.need(str(s, "kind") == "ServiceAccount", "subject %s", str(s, "kind"))
			}
		case "ConfigMap":
			for k := range sub(o, "data") {
				p.need(!strings.Contains(strings.ToUpper(k), "TOKEN"), "credential %s in ConfigMap", k)
			}
			docs := parse(t, []byte(str(o, "data", "config.yaml")))
			if len(docs) != 1 {
				p.need(false, "missing profile")
				continue
			}
			p = append(p, checkProfile(docs[0])...)
		case "Deployment", "DaemonSet":
			p.need(kind == "Deployment" || set == "node", "DaemonSet in %s", set)
			checkPod(&p, podSpec(o))
		case "NetworkPolicy":
			s := sub(o, "spec")
			p.need(slices.Contains(strs(s, "policyTypes"), "Ingress") && slices.Contains(strs(s, "policyTypes"), "Egress"), "policy types")
			p.need(len(list(s, "ingress")) == 0, "ingress allowed")
			for _, e := range list(s, "egress") {
				p.need(len(list(e, "to")) > 0 && len(list(e, "ports")) > 0, "open egress")
				for _, to := range list(e, "to") {
					p.need(len(sub(to)) > 0 && !strings.HasSuffix(str(to, "ipBlock", "cidr"), "/0"), "open egress")
				}
			}
		default:
			p.need(false, "kind %s", kind)
		}
	}
	return p
}

func checkPod(p *problems, s obj) {
	walk(s, func(k string, v any) {
		switch k {
		case "runAsUser", "runAsGroup", "fsGroup", "hostPath", "hostPort", "hostPID", "hostIPC", "hostNetwork", "privileged", "procMount", "seLinuxOptions", "windowsOptions", "sysctls":
			p.need(false, "%s is not allowed", k)
		case "add":
			p.need(len(list(obj{"x": v}, "x")) == 0, "added capabilities")
		}
	})
	p.need(get(s, "securityContext", "runAsNonRoot") == true, "pod must run as non-root")
	p.need(str(s, "securityContext", "seccompProfile", "type") == "RuntimeDefault", "seccomp")
	for _, v := range list(s, "volumes") {
		p.need(get(v, "configMap") != nil && len(sub(v)) == 2, "volume %s", str(v, "name"))
	}
	cs := append(append(list(s, "containers"), list(s, "initContainers")...), list(s, "ephemeralContainers")...)
	p.need(len(cs) > 0, "no containers")
	for _, c := range cs {
		n, sc := str(c, "name"), sub(c, "securityContext")
		p.need(get(sc, "allowPrivilegeEscalation") == false && get(sc, "readOnlyRootFilesystem") == true && get(sc, "runAsNonRoot") != false, "%s security context", n)
		p.need(slices.Equal(strs(sc, "capabilities", "drop"), []string{"ALL"}), "%s capabilities", n)
		p.need(get(sc, "seccompProfile") == nil, "%s overrides seccomp", n)
		p.need(str(c, "resources", "limits", "cpu") != "" && str(c, "resources", "limits", "memory") != "", "%s limits", n)
		img := str(c, "image")
		p.need(img == "otel/opentelemetry-collector-contrib:0.167.0" || img == "registry.k8s.io/kube-state-metrics/kube-state-metrics:v2.21.0", "image %s", img)
		for _, e := range list(c, "env") {
			if strings.Contains(str(e, "name"), "TOKEN") {
				p.need(get(e, "value") == nil && get(e, "valueFrom", "secretKeyRef") != nil, "token must be a secretKeyRef")
			}
		}
		if strings.Contains(img, "kube-state-metrics") {
			args := strs(c, "args")
			p.need(slices.Contains(args, "--host=127.0.0.1"), "kube-state-metrics must bind loopback")
			for _, flag := range []string{"--resources=", "--metric-allowlist="} {
				p.need(slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, flag) && !strings.Contains(a, "secret") }), "missing %s", flag)
			}
		}
	}
}

func TestDefaultManifests(t *testing.T) {
	set := loadSet(t, "namespace")
	for _, k := range []string{"DaemonSet", "ClusterRole", "ClusterRoleBinding"} {
		if find(set, k) != nil {
			t.Errorf("default set has a %s", k)
		}
	}
	role := find(set, "Role")
	if !slices.Equal(grants(role), allowed("namespace")) {
		t.Errorf("grants %v", grants(role))
	}
	ns := str(role, "metadata", "namespace")
	for _, o := range set {
		if ns == "" || str(o, "metadata", "namespace") != ns {
			t.Errorf("%s outside the namespace", str(o, "kind"))
		}
	}
	found := false
	walk(podSpec(find(set, "Deployment")), func(k string, v any) {
		found = found || (k == "args" && slices.Contains(strs(obj{"a": v}, "a"), "--namespaces=$(POD_NAMESPACE)"))
	})
	if !found {
		t.Error("kube-state-metrics is not limited to one namespace")
	}
}

func TestManifests(t *testing.T) {
	for _, set := range sets {
		objs := loadSet(t, set)
		for _, p := range checkManifests(t, set, objs) {
			t.Errorf("%s: %s", set, p)
		}
		want := "cluster"
		if set == "node" {
			want = "node"
		}
		got := parse(t, []byte(str(find(objs, "ConfigMap"), "data", "config.yaml")))[0]
		if !reflect.DeepEqual(got, profile(t, want)) {
			t.Errorf("%s: embedded profile differs from %s.yaml", set, want)
		}
	}
	if g := grants(find(loadSet(t, "node"), "ClusterRole")); !slices.Equal(g, allowed("node")) {
		t.Errorf("node grants %v", g)
	}
}

func TestManifestPolicyRejects(t *testing.T) {
	rule := func(s []obj) obj { return sub(list(find(s, "Role"), "rules")[0]) }
	pod := func(s []obj) obj { return podSpec(find(s, "Deployment")) }
	ctr := func(s []obj) obj { return sub(list(pod(s), "containers")[0]) }
	for name, mut := range map[string]func([]obj){
		"secrets":    func(s []obj) { rule(s)["resources"] = []any{"secrets"} },
		"configmaps": func(s []obj) { rule(s)["resources"] = []any{"configmaps"} },
		"exec":       func(s []obj) { rule(s)["resources"] = []any{"pods/exec"} },
		"proxy":      func(s []obj) { rule(s)["resources"] = []any{"nodes/proxy"} },
		"write":      func(s []obj) { rule(s)["verbs"] = []any{"delete"} },
		"wildcard":   func(s []obj) { rule(s)["verbs"] = []any{"*"} },
		"admin":      func(s []obj) { sub(find(s, "RoleBinding"), "roleRef")["name"] = "admin" },
		"privileged": func(s []obj) { sub(ctr(s), "securityContext")["privileged"] = true },
		"escalation": func(s []obj) { sub(ctr(s), "securityContext")["allowPrivilegeEscalation"] = true },
		"uid":        func(s []obj) { sub(pod(s), "securityContext")["runAsUser"] = 1000 },
		"host net":   func(s []obj) { pod(s)["hostNetwork"] = true },
		"host path":  func(s []obj) { pod(s)["volumes"] = []any{obj{"name": "h", "hostPath": obj{"path": "/"}}} },
		"daemonset":  func(s []obj) { find(s, "Deployment")["kind"] = "DaemonSet" },
		"token": func(s []obj) {
			ctr(s)["env"] = []any{obj{"name": "HEIMDALL_INGEST_TOKEN", "value": "abc"}}
		},
		"tls": func(s []obj) {
			d := sub(find(s, "ConfigMap"), "data")
			d["config.yaml"] = strings.Replace(str(d, "config.yaml"), "insecure_skip_verify: false", "insecure_skip_verify: true", 1)
		},
		"egress": func(s []obj) { sub(find(s, "NetworkPolicy"), "spec")["egress"] = []any{obj{}} },
	} {
		s := loadSet(t, "namespace")
		mut(s)
		if len(checkManifests(t, "namespace", s)) == 0 {
			t.Errorf("%s accepted", name)
		}
	}
}
