package infra

import (
	"strings"
	"testing"
)

func podAttrs(uid string) map[string]string {
	return map[string]string{"k8s.cluster.name": "demo", "k8s.namespace.name": "shop", "k8s.pod.name": "web-0", "k8s.pod.uid": uid}
}

func classify(t *testing.T, owner, metric string, res, pt map[string]string) Class {
	t.Helper()
	c, ok := Classify(metric, res, pt)
	if !ok {
		t.Fatalf("%s not classified", metric)
	}
	return c.Bind(owner)
}

func TestIdentity(t *testing.T) {
	a := classify(t, "o1", "k8s.pod.cpu.time", podAttrs("u1"), nil)
	b := classify(t, "o1", "k8s.pod.memory.working_set", podAttrs("u2"), nil)
	if a.Resource.ID != b.Resource.ID || a.Instance == b.Instance {
		t.Fatalf("recreated pod: %+v %+v", a, b)
	}
	if !ValidID(a.Resource.ID) || a.PodID != a.Resource.ID {
		t.Fatalf("bad id %+v", a)
	}
	if other := classify(t, "o2", "k8s.pod.cpu.time", podAttrs("u1"), nil); other.Resource.ID == a.Resource.ID {
		t.Fatal("owners share an id")
	}
	attrs := podAttrs("u1")
	attrs["k8s.container.name"], attrs["container.id"], attrs["k8s.deployment.name"] = "app", "c1", "web"
	c1 := classify(t, "o1", "container.cpu.time", attrs, nil)
	attrs["container.id"] = "c2"
	c2 := classify(t, "o1", "container.cpu.time", attrs, nil)
	if c1.Resource.ID != c2.Resource.ID || c1.PodID != a.Resource.ID {
		t.Fatal("container identity depends on container.id")
	}
	w := classify(t, "o1", "k8s.deployment.desired", attrs, nil)
	if c1.OwnerID() != w.Resource.ID || w.Resource.WorkloadKind != "deployment" {
		t.Fatalf("owner %q != %q", c1.OwnerID(), w.Resource.ID)
	}
	h1 := classify(t, "o1", "system.cpu.logical.count", map[string]string{"host.id": "x"}, nil)
	h2 := classify(t, "o1", "system.cpu.logical.count", map[string]string{"host.name": "x"}, nil)
	if h1.Resource.ID == h2.Resource.ID {
		t.Fatal("host id and host name keys collide")
	}
}

func TestUnclassified(t *testing.T) {
	missing := podAttrs("")
	long := podAttrs("u1")
	long["k8s.pod.name"] = strings.Repeat("a", 254)
	ctrl := podAttrs("u1")
	ctrl["k8s.namespace.name"] = "a\nb"
	cases := []struct {
		metric  string
		res, pt map[string]string
	}{
		{"http.server.duration", podAttrs("u"), nil},
		{"k8s.pod.cpu.time", nil, podAttrs("u")},
		{"k8s.pod.cpu.time", missing, nil},
		{"k8s.pod.cpu.time", long, nil},
		{"k8s.pod.cpu.time", ctrl, nil},
		{"system.cpu.time", map[string]string{"service.name": "x"}, nil},
	}
	for _, c := range cases {
		if _, ok := Classify(c.metric, c.res, c.pt); ok {
			t.Errorf("%s %v classified", c.metric, c.res)
		}
	}
}

func TestLabels(t *testing.T) {
	res := map[string]string{"host.name": "h", "secretish": "v"}
	c := classify(t, "o", "system.network.io", res, map[string]string{"device": "eth0", "direction": "receive", "extra": "1"})
	if len(c.Labels) != 3 || c.Labels["device"] != "eth0" || c.Problem() != "" {
		t.Fatalf("labels %v", c.Labels)
	}
	bad := classify(t, "o", "system.network.io", res, map[string]string{"device": "eth0", "direction": "up"})
	if bad.Problem() != ReasonInvalid {
		t.Fatalf("problem %q", bad.Problem())
	}
	attrs := podAttrs("u")
	attrs["k8s.deployment.name"] = "bad\x00"
	attrs["k8s.replicaset.name"] = "rs"
	p := classify(t, "o", "heimdall.pod.info", attrs, nil)
	if p.Labels[LabelOwnerKind] != "replicaset" {
		t.Fatalf("labels %v", p.Labels)
	}
}
