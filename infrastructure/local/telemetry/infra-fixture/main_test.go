package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type sum struct {
	Pods []struct {
		PodRef     struct{ Name, UID string }
		Containers []struct{ StartTime string }
	}
}

func fetch(t *testing.T, f *fixture, path string) string {
	t.Helper()
	w := httptest.NewRecorder()
	f.handler().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	return w.Body.String()
}

func TestScenario(t *testing.T) {
	start := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	now := start
	f := &fixture{now: func() time.Time { return now },
		self: func() (usage, error) {
			return usage{cpuSeconds: 5, cpuLimit: 0.5, memory: 90 * mib, memoryLimit: 128 * mib}, nil
		}}
	snap := func() (map[string]string, string) {
		var s sum
		if err := json.Unmarshal([]byte(fetch(t, f, "/stats/summary")), &s); err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, p := range s.Pods {
			out[p.PodRef.UID] = p.Containers[0].StartTime
		}
		return out, fetch(t, f, "/metrics")
	}
	before, m1 := snap()
	now = start.Add(change + 5*time.Second)
	after, m2 := snap()
	if before["uid-db-0"] == "" || after["uid-db-0"] <= before["uid-db-0"] || !strings.Contains(m2, `uid="uid-db-0",container="app"} 1`) {
		t.Error("no restart")
	}
	if before["uid-web-b"] == "" || after["uid-web-b"] != "" || after["uid-web-c"] == "" {
		t.Error("no replacement")
	}
	if before["uid-cache"] == "" || after["uid-cache"] != "" || after["uid-cache-2"] == "" {
		t.Error("no new instance")
	}
	if before["uid-legacy"] == "" || after["uid-legacy"] != "" || strings.Contains(m2, "uid-legacy") {
		t.Error("source did not stop")
	}
	for _, l := range strings.Split(m1, "\n") {
		if strings.HasPrefix(l, "kube_pod_container_resource_limits") && strings.Contains(l, "uid-cache") {
			t.Error("cache has a limit")
		}
	}
	if !strings.Contains(m1, `uid="uid-burner",container="app",node="demo-node",resource="cpu",unit="core"} 0.5`) {
		t.Error("own limit missing")
	}
}

func TestReadCgroup(t *testing.T) {
	d := t.TempDir()
	for n, v := range map[string]string{"cpu.stat": "usage_usec 2500000\nuser_usec 1\n", "cpu.max": "50000 100000\n",
		"memory.current": "1000\n", "memory.stat": "inactive_file 100\n", "memory.max": "max\n"} {
		if err := os.WriteFile(filepath.Join(d, n), []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	u, err := readCgroup(d)
	if err != nil || u != (usage{cpuSeconds: 2.5, cpuLimit: 0.5, memory: 900}) {
		t.Fatalf("%+v %v", u, err)
	}
	if _, err := readCgroup(filepath.Join(d, "none")); err == nil {
		t.Fatal("missing cgroup accepted")
	}
}
