// Command infra-fixture serves a synthetic kubelet summary and kube-state-metrics
// exposition for the local T015 demo. One pod reports this container's own usage.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	mib       = 1 << 20
	namespace = "shop"
	node      = "demo-node"
	// change is when the restart, the replacement and the stop happen.
	change = 30 * time.Second
)

type pod struct {
	name, uid, ownerKind, owner string
	start, ctrStart             time.Time
	usage
	cpuReq, memReq float64
	restarts       int
	net            float64
}

type fixture struct {
	once  sync.Once
	start time.Time
	now   func() time.Time
	self  func() (usage, error)
}

func (f *fixture) pods(now time.Time) []pod {
	// The scenario begins with the first scrape, however late the collector starts.
	f.once.Do(func() {
		if f.start.IsZero() {
			f.start = now.Truncate(time.Second)
		}
	})
	el := now.Sub(f.start)
	born := f.start.Add(-time.Hour)
	at := f.start.Add(change)
	synth := func(name, uid, kind, owner string, start time.Time, cores, mem float64) pod {
		age := now.Sub(start).Seconds()
		return pod{name: name, uid: uid, ownerKind: kind, owner: owner, start: start, ctrStart: start,
			usage: usage{cpuSeconds: age * cores, memory: mem * mib}, net: age * 20000}
	}
	web := synth("web-7d9f8c6b5-aaaaa", "uid-web-a", "ReplicaSet", "web-7d9f8c6b5", born, 0.2, 180)
	web.cpuLimit, web.memoryLimit, web.cpuReq, web.memReq = 0.5, 256*mib, 0.25, 128*mib
	other := synth("web-7d9f8c6b5-bbbbb", "uid-web-b", "ReplicaSet", "web-7d9f8c6b5", born, 0.3, 150)
	if el >= change {
		other = synth("web-7d9f8c6b5-ccccc", "uid-web-c", "ReplicaSet", "web-7d9f8c6b5", at, 0.3, 140)
	}
	other.cpuLimit, other.memoryLimit, other.cpuReq, other.memReq = 0.5, 256*mib, 0.25, 128*mib

	db := synth("db-0", "uid-db-0", "StatefulSet", "db", born, 0.4, 600)
	db.cpuLimit, db.memoryLimit, db.cpuReq, db.memReq = 1, 1024*mib, 0.5, 512*mib
	if el >= change {
		db.ctrStart, db.restarts = at, 1
	}
	// No limits. Recreated under the same name with a new instance.
	cache := synth("cache-5c6d7f8g9-ddddd", "uid-cache", "ReplicaSet", "cache-5c6d7f8g9", born, 0.1, 90)
	if el >= change {
		cache = synth(cache.name, "uid-cache-2", cache.ownerKind, cache.owner, at, 0.1, 90)
	}
	cache.cpuReq, cache.memReq = 0.1, 64*mib
	out := []pod{web, other, db, cache}
	if el < change { // this source stops reporting
		out = append(out, synth("legacy-6f7g8h9j2-eeeee", "uid-legacy", "ReplicaSet", "legacy-6f7g8h9j2", born, 0.05, 60))
	}
	if u, err := f.self(); err == nil {
		out = append(out, pod{name: "burner-8h9j2k4m5-fffff", uid: "uid-burner", ownerKind: "ReplicaSet", owner: "burner-8h9j2k4m5",
			start: f.start.Add(-time.Second), ctrStart: f.start.Add(-time.Second), usage: u, cpuReq: 0.25, memReq: 64 * mib})
	}
	return out
}

type m = map[string]any

func stats(o m, now time.Time, cpu, mem float64) m {
	t := now.UTC().Format(time.RFC3339)
	o["cpu"] = m{"time": t, "usageCoreNanoSeconds": uint64(cpu * 1e9)}
	o["memory"] = m{"time": t, "workingSetBytes": uint64(mem)}
	return o
}

func fsStats(now time.Time, used, capacity uint64) m {
	return m{"time": now.UTC().Format(time.RFC3339), "usedBytes": used, "capacityBytes": capacity, "availableBytes": capacity - used}
}

func netStats(now time.Time, b float64) m {
	return m{"time": now.UTC().Format(time.RFC3339), "name": "eth0", "rxBytes": uint64(b), "txBytes": uint64(b / 2), "rxErrors": 0, "txErrors": 0}
}

func (f *fixture) summary(w http.ResponseWriter, _ *http.Request) {
	now := f.now()
	var pods []m
	for _, p := range f.pods(now) {
		ctrCPU := p.cpuSeconds
		if p.restarts > 0 {
			ctrCPU = now.Sub(p.ctrStart).Seconds() * 0.4
		}
		c := stats(m{"name": "app", "startTime": p.ctrStart.UTC().Format(time.RFC3339), "rootfs": fsStats(now, 20*mib, 10240*mib)}, now, ctrCPU, p.memory)
		pods = append(pods, stats(m{"podRef": m{"name": p.name, "namespace": namespace, "uid": p.uid},
			"startTime": p.start.UTC().Format(time.RFC3339), "containers": []m{c}, "network": netStats(now, p.net),
			"ephemeral-storage": fsStats(now, 30*mib, 10240*mib)}, now, p.cpuSeconds, p.memory))
	}
	boot := f.start.Add(-24 * time.Hour)
	age := now.Sub(boot).Seconds()
	n := stats(m{"nodeName": node, "startTime": boot.UTC().Format(time.RFC3339), "network": netStats(now, age*200000),
		"fs": fsStats(now, 30<<30, 80<<30)}, now, age*1.6, 5<<30)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(m{"node": n, "pods": pods})
}

func (f *fixture) metrics(w http.ResponseWriter, _ *http.Request) {
	fam := map[string][]string{}
	add := func(name, labels string, v float64) {
		fam[name] = append(fam[name], fmt.Sprintf("%s{%s} %g", name, labels, v))
	}
	pods := f.pods(f.now())
	seen := map[string]int{}
	for _, p := range pods {
		l := fmt.Sprintf(`namespace=%q,pod=%q,uid=%q`, namespace, p.name, p.uid)
		c := l + `,container="app"`
		add("kube_pod_info", fmt.Sprintf(`%s,node=%q,created_by_kind=%q,created_by_name=%q`, l, node, p.ownerKind, p.owner), 1)
		add("kube_pod_status_phase", l+`,phase="Running"`, 1)
		add("kube_pod_status_phase", l+`,phase="Pending"`, 0)
		add("kube_pod_container_status_restarts_total", c, float64(p.restarts))
		add("kube_pod_container_status_ready", c, 1)
		for _, r := range []struct {
			kind, res, unit string
			v               float64
		}{{"requests", "cpu", "core", p.cpuReq}, {"requests", "memory", "byte", p.memReq}, {"limits", "cpu", "core", p.cpuLimit}, {"limits", "memory", "byte", p.memoryLimit}} {
			if r.v > 0 {
				add("kube_pod_container_resource_"+r.kind, fmt.Sprintf(`%s,node=%q,resource=%q,unit=%q`, c, node, r.res, r.unit), r.v)
			}
		}
		seen[p.owner]++
	}
	for _, o := range []struct {
		name    string
		desired float64
	}{{"web", 3}, {"cache", 1}, {"legacy", 1}, {"burner", 1}} {
		for owner, n := range seen {
			if strings.HasPrefix(owner, o.name+"-") {
				l := fmt.Sprintf(`namespace=%q,deployment=%q`, namespace, o.name)
				add("kube_deployment_spec_replicas", l, o.desired)
				add("kube_deployment_status_replicas_available", l, float64(n))
			}
		}
	}
	l := fmt.Sprintf(`namespace=%q,statefulset="db"`, namespace)
	add("kube_statefulset_replicas", l, 1)
	add("kube_statefulset_status_replicas_ready", l, 1)
	nl := fmt.Sprintf(`node=%q`, node)
	add("kube_node_status_allocatable", nl+`,resource="cpu",unit="core"`, 4)
	add("kube_node_status_allocatable", nl+`,resource="memory",unit="byte"`, 8<<30)
	add("kube_node_status_condition", nl+`,condition="Ready",status="true"`, 1)

	names := make([]string, 0, len(fam))
	for n := range fam {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, n := range names {
		kind := "gauge"
		if strings.HasSuffix(n, "_total") {
			kind = "counter"
		}
		fmt.Fprintf(&b, "# TYPE %s %s\n%s\n", n, kind, strings.Join(fam[n], "\n"))
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	_, _ = io.WriteString(w, b.String())
}

func (f *fixture) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stats/summary", f.summary)
	mux.HandleFunc("GET /metrics", f.metrics)
	return mux
}

// forward relays the query API for the console.
func forward(listen, target string) error {
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}
		go func() {
			defer c.Close()
			s, err := net.DialTimeout("tcp", target, 5*time.Second)
			if err != nil {
				return
			}
			defer s.Close()
			go func() { _, _ = io.Copy(s, c); _ = s.Close() }()
			_, _ = io.Copy(c, s)
		}()
	}
}

func main() {
	go func() {
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGTERM, os.Interrupt)
		<-ch
		os.Exit(0)
	}()
	if len(os.Args) == 4 && os.Args[1] == "forward" {
		log.Fatal(forward(os.Args[2], os.Args[3]))
	}
	f := &fixture{now: time.Now, self: func() (usage, error) { return readCgroup("/sys/fs/cgroup") }}
	go burn()
	srv := &http.Server{Addr: "127.0.0.1:10255", Handler: f.handler(), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
