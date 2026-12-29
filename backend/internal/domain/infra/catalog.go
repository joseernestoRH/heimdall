package infra

import (
	"math"
	"slices"
	"sort"
)

// Dim is one dimension of a catalogued metric.
type Dim struct {
	Key      string
	Enum     []string
	Optional bool
	Limit    int // distinct free values per resource and metric
}

func (d Dim) allows(v string) bool { return d.Enum == nil || slices.Contains(d.Enum, v) }

// Def describes one accepted source metric.
type Def struct {
	Kind     Kind
	Workload string
	Role     string
	Counter  bool
	Unit     string
	Dims     []Dim
	Integer  bool
	Min, Max float64
}

const maxValue = 1 << 53

var (
	cpuStates = []string{"user", "nice", "system", "interrupt", "softirq", "idle", "wait", "steal"}
	memStates = []string{"used", "free", "buffered", "cached", "inactive", "slab_reclaimable", "slab_unreclaimable"}
	netDir    = Dim{Key: "direction", Enum: []string{"receive", "transmit"}}
	device    = Dim{Key: "device", Limit: MaxDimensions}
	iface     = Dim{Key: "interface", Limit: MaxDimensions}
)

var catalog = buildCatalog()

func buildCatalog() map[string]Def {
	m := map[string]Def{}
	add := func(name string, d Def) {
		if d.Max == 0 {
			d.Max = maxValue
		}
		m[name] = d
	}
	host := func(name, role, unit string, counter bool, dims ...Dim) {
		add(name, Def{Kind: KindHost, Role: role, Unit: unit, Counter: counter, Dims: dims})
	}
	host("system.cpu.time", "cpu", "s", true, Dim{Key: "state", Enum: cpuStates}, Dim{Key: "cpu", Optional: true, Limit: MaxCPUs})
	host("system.cpu.logical.count", "cpu.capacity", "{cpu}", false)
	for _, w := range []string{"1m", "5m", "15m"} {
		host("system.cpu.load_average."+w, "load."+w, "{thread}", false)
	}
	host("system.memory.usage", "memory", "By", false, Dim{Key: "state", Enum: memStates})
	host("system.memory.limit", "memory.capacity", "By", false)
	host("system.filesystem.usage", "fs", "By", false, Dim{Key: "mountpoint", Limit: MaxDimensions}, Dim{Key: "state", Enum: []string{"used", "free", "reserved"}})
	host("system.disk.io", "disk", "By", true, device, Dim{Key: "direction", Enum: []string{"read", "write"}})
	host("system.disk.io_time", "disk.busy", "s", true, device)
	host("system.network.io", "net", "By", true, device, netDir)
	host("system.network.errors", "net.errors", "{errors}", true, device, netDir)
	host("system.network.dropped", "net.dropped", "{packets}", true, device, netDir)

	for prefix, kind := range map[string]Kind{"container": KindContainer, "k8s.pod": KindPod, "k8s.node": KindNode} {
		add(prefix+".cpu.time", Def{Kind: kind, Role: "cpu.usage", Counter: true, Unit: "s"})
		add(prefix+".memory.working_set", Def{Kind: kind, Role: "memory.usage", Unit: "By"})
		add(prefix+".filesystem.usage", Def{Kind: kind, Role: "filesystem.usage", Unit: "By"})
		add(prefix+".filesystem.capacity", Def{Kind: kind, Role: "filesystem.capacity", Unit: "By"})
		if kind != KindContainer {
			add(prefix+".network.io", Def{Kind: kind, Role: "net", Counter: true, Unit: "By", Dims: []Dim{iface, netDir}})
			add(prefix+".network.errors", Def{Kind: kind, Role: "net.errors", Counter: true, Unit: "1", Dims: []Dim{iface, netDir}})
		}
	}
	for _, what := range []string{"request", "limit"} {
		add("k8s.container.cpu_"+what, Def{Kind: KindContainer, Role: "cpu." + what, Unit: "{cpu}"})
		add("k8s.container.memory_"+what, Def{Kind: KindContainer, Role: "memory." + what, Unit: "By"})
	}
	add("k8s.container.restarts", Def{Kind: KindContainer, Role: "restarts.total", Unit: "{restart}", Integer: true})
	add("k8s.container.ready", Def{Kind: KindContainer, Role: "ready", Integer: true, Max: 1})
	add("k8s.pod.phase", Def{Kind: KindPod, Role: "phase", Integer: true, Min: 1, Max: 5})
	add("heimdall.pod.info", Def{Kind: KindPod, Role: "info"})
	for _, w := range [][4]string{
		{"deployment", "desired", "available", "{pod}"},
		{"replicaset", "desired", "available", "{pod}"},
		{"statefulset", "desired_pods", "ready_pods", "{pod}"},
		{"daemonset", "desired_scheduled_nodes", "ready_nodes", "{node}"},
	} {
		add("k8s."+w[0]+"."+w[1], Def{Kind: KindWorkload, Workload: w[0], Role: "replicas.desired", Unit: w[3], Integer: true})
		add("k8s."+w[0]+"."+w[2], Def{Kind: KindWorkload, Workload: w[0], Role: "replicas.available", Unit: w[3], Integer: true})
	}
	add("k8s.node.allocatable_cpu", Def{Kind: KindNode, Role: "cpu.limit", Unit: "{cpu}"})
	add("k8s.node.allocatable_memory", Def{Kind: KindNode, Role: "memory.limit", Unit: "By"})
	add("k8s.node.condition_ready", Def{Kind: KindNode, Role: "ready", Integer: true, Min: -1, Max: 1})
	return m
}

// Lookup returns the definition of a source metric.
func Lookup(metric string) (Def, bool) {
	d, ok := catalog[metric]
	return d, ok
}

// CatalogNames lists every accepted source metric.
func CatalogNames() []string {
	out := make([]string, 0, len(catalog))
	for n := range catalog {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// SummaryMetrics are the source metrics a list summary needs.
func SummaryMetrics() []string {
	var out []string
	for _, n := range CatalogNames() {
		switch catalog[n].Role {
		case "cpu", "cpu.capacity", "memory", "memory.capacity", "cpu.usage", "memory.usage", "cpu.limit", "memory.limit",
			"phase", "info", "replicas.desired", "replicas.available":
			out = append(out, n)
		}
	}
	return out
}

func (d Def) check(p Point) string {
	if d.Counter {
		if p.Type != "sum" || !p.Monotonic || (p.Temporality != "cumulative" && p.Temporality != "delta") {
			return ReasonType
		}
	} else if p.Type != "gauge" && !(p.Type == "sum" && !p.Monotonic && p.Temporality == "cumulative") {
		return ReasonType
	}
	if p.Unit != d.Unit {
		return ReasonUnit
	}
	if p.Invalid || math.IsNaN(p.Value) || p.Value < d.Min || p.Value > d.Max || (d.Integer && p.Value != math.Trunc(p.Value)) {
		return ReasonInvalid
	}
	return ""
}
