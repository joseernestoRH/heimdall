// Package infra holds the identity, catalog and arithmetic of infrastructure
// monitoring. It knows no collector, cluster client or store.
package infra

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Kind of an infrastructure resource.
type Kind string

const (
	KindHost      Kind = "host"
	KindNode      Kind = "node"
	KindWorkload  Kind = "workload"
	KindPod       Kind = "pod"
	KindContainer Kind = "container"
)

// ValidKind reports whether k is a known kind.
func ValidKind(k Kind) bool {
	switch k {
	case KindHost, KindNode, KindWorkload, KindPod, KindContainer:
		return true
	}
	return false
}

// MaxTextBytes bounds identity and dimension values.
const MaxTextBytes = 253

// Derived labels stored next to the allowlisted attributes.
const (
	LabelWorkloadKind = "heimdall.workload.kind"
	LabelOwnerID      = "heimdall.owner.id"
	LabelOwnerKind    = "heimdall.owner.kind"
	LabelOwnerName    = "heimdall.owner.name"
	LabelPodName      = "k8s.pod.name"
	LabelNode         = "k8s.node.name"
	labelProblem      = "heimdall.problem"
)

var workloadKinds = []string{"deployment", "statefulset", "daemonset", "replicaset"}

// Resource is the stable identity of one monitored thing.
type Resource struct {
	ID           string
	Kind         Kind
	WorkloadKind string
	Scope        string
	Namespace    string
	Name         string
}

// Class is the infrastructure classification of one metric point.
type Class struct {
	Resource Resource
	PodID    string
	Instance string
	Labels   map[string]string
	key      string
}

// OwnerID is the id of the workload reported on this point, if any.
func (c Class) OwnerID() string { return c.Labels[LabelOwnerID] }

// Problem is the reason this point cannot be used, if its dimensions are invalid.
func (c Class) Problem() string { return c.Labels[labelProblem] }

// ValidText accepts 1 to MaxTextBytes of UTF-8 without control characters.
func ValidText(s string) bool {
	if s == "" || len(s) > MaxTextBytes || !utf8.ValidString(s) || strings.TrimSpace(s) == "" {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// ValidID reports whether id has the shape of a resource id.
func ValidID(id string) bool {
	if len(id) != 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		if c := id[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func encode(parts ...string) string {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(strconv.Itoa(len(p)))
		b.WriteByte(':')
		b.WriteString(p)
	}
	return b.String()
}

func hashID(owner, key string) string {
	sum := sha256.Sum256([]byte(encode(owner) + key))
	return hex.EncodeToString(sum[:])
}

func resourceKey(r Resource, variant string) string {
	return encode(string(r.Kind), variant, r.WorkloadKind, r.Scope, r.Namespace, r.Name)
}

// Classify builds the classification of a point. Identity comes only from
// resource attributes and dimensions only from point attributes.
func Classify(metric string, resource, point map[string]string) (Class, bool) {
	def, ok := catalog[metric]
	if !ok {
		return Class{}, false
	}
	c := Class{Resource: Resource{Kind: def.Kind, WorkloadKind: def.Workload}, Labels: map[string]string{}}
	need := func(key string) (string, bool) {
		v := resource[key]
		if !ValidText(v) {
			return "", false
		}
		c.Labels[key] = v
		return v, true
	}
	r := &c.Resource
	if def.Kind == KindHost {
		variant := "id"
		name, ok := need("host.id")
		if resource["host.id"] == "" {
			variant = "name"
			name, ok = need("host.name")
		}
		if !ok {
			return Class{}, false
		}
		r.Name = name
		if display := resource["host.name"]; ValidText(display) {
			r.Name, c.Labels["host.name"] = display, display
		}
		if env := resource["deployment.environment.name"]; env != "" {
			if !ValidText(env) {
				return Class{}, false
			}
			r.Scope, c.Labels["deployment.environment.name"] = env, env
		}
		c.key = encode(string(KindHost), variant, r.Scope, name)
	} else {
		var ok1, ok2, ok3, ok4 = false, true, true, true
		r.Scope, ok1 = need("k8s.cluster.name")
		if def.Kind != KindNode {
			r.Namespace, ok2 = need("k8s.namespace.name")
		}
		switch def.Kind {
		case KindNode:
			r.Name, ok3 = need(LabelNode)
		case KindWorkload:
			r.Name, ok3 = need("k8s." + def.Workload + ".name")
			c.Labels[LabelWorkloadKind] = def.Workload
		case KindPod, KindContainer:
			r.Name, ok3 = need(LabelPodName)
			c.Instance, ok4 = need("k8s.pod.uid")
			if def.Kind == KindContainer && ok3 {
				r.Name, ok3 = need("k8s.container.name")
			}
		}
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return Class{}, false
		}
		if def.Kind == KindPod || def.Kind == KindContainer {
			if node := resource[LabelNode]; ValidText(node) {
				c.Labels[LabelNode] = node
			}
			for _, k := range workloadKinds {
				if v := resource["k8s."+k+".name"]; ValidText(v) {
					c.Labels[LabelOwnerKind], c.Labels[LabelOwnerName] = k, v
					break
				}
			}
		}
		variant := ""
		if def.Kind == KindContainer {
			variant = c.Labels[LabelPodName]
		}
		c.key = resourceKey(*r, variant)
	}
	for _, d := range def.Dims {
		v := point[d.Key]
		if v == "" && d.Optional {
			continue
		}
		if !ValidText(v) || !d.allows(v) {
			c.Labels[labelProblem] = ReasonInvalid
			continue
		}
		c.Labels[d.Key] = v
	}
	return c, true
}

// Bind derives the owner-scoped ids.
func (c Class) Bind(owner string) Class {
	c.Resource.ID = hashID(owner, c.key)
	switch c.Resource.Kind {
	case KindPod:
		c.PodID = c.Resource.ID
	case KindContainer:
		pod := Resource{Kind: KindPod, Scope: c.Resource.Scope, Namespace: c.Resource.Namespace, Name: c.Labels[LabelPodName]}
		c.PodID = hashID(owner, resourceKey(pod, ""))
	}
	if kind := c.Labels[LabelOwnerKind]; kind != "" {
		labels := make(map[string]string, len(c.Labels)+1)
		for k, v := range c.Labels {
			labels[k] = v
		}
		w := Resource{Kind: KindWorkload, WorkloadKind: kind, Scope: c.Resource.Scope, Namespace: c.Resource.Namespace, Name: c.Labels[LabelOwnerName]}
		labels[LabelOwnerID] = hashID(owner, resourceKey(w, ""))
		c.Labels = labels
	}
	return c
}

// StreamKey identifies the stream of a point inside its resource.
func (c Class) StreamKey(metric string) string {
	parts := []string{c.Resource.ID, c.Instance, metric}
	for _, d := range catalog[metric].Dims {
		parts = append(parts, c.Labels[d.Key])
	}
	return encode(append(parts, c.Problem())...)
}

// StreamLabels lists every label that can distinguish streams of one metric.
func StreamLabels() []string {
	seen := map[string]bool{labelProblem: true}
	for _, def := range catalog {
		for _, d := range def.Dims {
			seen[d.Key] = true
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
