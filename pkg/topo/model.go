// Package topo builds an evidence-backed relationship graph from Kubernetes
// objects and answers impact and broken-reference questions about it.
package topo

import (
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const SchemaVersion = "v1alpha1"

// NodeID is "<group>/<Kind>/<namespace>/<name>"; core group is "core", cluster scope is "_".
type NodeID string

func ID(group, kind, namespace, name string) NodeID {
	if group == "" {
		group = "core"
	}
	if namespace == "" {
		namespace = "_"
	}
	return NodeID(group + "/" + kind + "/" + namespace + "/" + name)
}

// Short renders an ID as Kind/name for human output.
func (id NodeID) Short() string {
	p := strings.SplitN(string(id), "/", 4)
	if len(p) != 4 {
		return string(id)
	}
	return p[1] + "/" + p[3]
}

// Namespaced renders an ID as Kind/namespace/name (Kind/name when cluster-scoped).
func (id NodeID) Namespaced() string {
	p := strings.SplitN(string(id), "/", 4)
	if len(p) != 4 {
		return string(id)
	}
	if p[2] == "_" {
		return p[1] + "/" + p[3]
	}
	return p[1] + "/" + p[2] + "/" + p[3]
}

// GK is the group/Kind key used for collected and forbidden sets.
func GK(group, kind string) string {
	if group == "" {
		group = "core"
	}
	return group + "/" + kind
}

var clusterScoped = map[string]bool{
	"Node": true, "PersistentVolume": true, "StorageClass": true, "GatewayClass": true,
	"IngressClass": true, "Namespace": true, "ClusterRole": true, "ClusterRoleBinding": true,
	"CustomResourceDefinition": true, "PriorityClass": true,
}

func ClusterScoped(kind string) bool { return clusterScoped[kind] }

type Status string

const (
	Healthy     Status = "Healthy"
	Progressing Status = "Progressing"
	Degraded    Status = "Degraded"
	Unknown     Status = "Unknown"
)

type Relation string

const (
	Owns          Relation = "OWNS"
	Selects       Relation = "SELECTS"
	HasEndpoints  Relation = "HAS_ENDPOINTS"
	Targets       Relation = "TARGETS"
	RoutesTo      Relation = "ROUTES_TO"
	UsesTLS       Relation = "USES_TLS"
	AttachesTo    Relation = "ATTACHES_TO"
	Class         Relation = "CLASS"
	References    Relation = "REFERENCES"
	RunsAs        Relation = "RUNS_AS"
	Mounts        Relation = "MOUNTS"
	Claims        Relation = "CLAIMS"
	BoundTo       Relation = "BOUND_TO"
	ProvisionedBy Relation = "PROVISIONED_BY"
	Scales        Relation = "SCALES"
	Protects      Relation = "PROTECTS"
	RunsOn        Relation = "RUNS_ON"
)

type Confidence string

const (
	Exact    Confidence = "exact"    // named by name or UID
	Derived  Confidence = "derived"  // computed from a selector or naming rule
	Inferred Confidence = "inferred" // heuristic; reserved for adapters
)

type EdgeState string

const (
	Resolved     EdgeState = "resolved"
	Dangling     EdgeState = "dangling"      // target kind was collected in scope, object is missing
	NotPermitted EdgeState = "not-permitted" // cross-namespace ref without a ReferenceGrant
	Forbidden    EdgeState = "forbidden"     // no RBAC permission to list the target kind
	Unverified   EdgeState = "unknown"       // target kind or namespace was not collected
)

type Node struct {
	ID        NodeID            `json:"id"`
	UID       string            `json:"uid,omitempty"`
	Group     string            `json:"group"`
	Kind      string            `json:"kind"`
	Namespace string            `json:"namespace,omitempty"`
	Name      string            `json:"name"`
	Status    Status            `json:"status"`
	Reason    string            `json:"reason,omitempty"`
	Labels    map[string]string `json:"labels,omitempty"`
	Summary   map[string]any    `json:"summary,omitempty"`
	Synthetic bool              `json:"synthetic,omitempty"` // known only from a reference
}

type Evidence struct {
	Type      string         `json:"type"`
	FieldPath string         `json:"fieldPath"`
	Detail    map[string]any `json:"detail,omitempty"`
}

type Edge struct {
	Source     NodeID         `json:"source"`
	Target     NodeID         `json:"target"`
	Relation   Relation       `json:"relation"`
	Confidence Confidence     `json:"confidence"`
	State      EdgeState      `json:"state"`
	Evidence   []Evidence     `json:"evidence"`
	Attrs      map[string]any `json:"attrs,omitempty"`
}

// Optional reports whether every reference behind the edge is marked optional.
func (e *Edge) Optional() bool {
	for _, ev := range e.Evidence {
		if ev.Detail["optional"] != true {
			return false
		}
	}
	return len(e.Evidence) > 0
}

type Scope struct {
	Namespaces []string `json:"namespaces,omitempty"` // empty: all namespaces
	Live       bool     `json:"live"`                 // built from a cluster, status is meaningful
	Focus      NodeID   `json:"focus,omitempty"`
	Depth      int      `json:"depth,omitempty"`
}

// Options describes what was collected, so a missing target can be told apart
// from one we could not see.
type Options struct {
	Live       bool
	Namespaces []string        // collected namespaces; empty means all
	Collected  map[string]bool // GK -> listed successfully; nil means every kind
	Forbidden  map[string]bool // GK -> list was denied by RBAC
	Warnings   []Msg
	Lang       string // "en" (default) or "ko" for human-readable text
}

type Graph struct {
	SchemaVersion string    `json:"schemaVersion"`
	Scope         Scope     `json:"scope"`
	Nodes         []*Node   `json:"nodes"`
	Edges         []*Edge   `json:"edges"`
	Warnings      []string  `json:"warnings,omitempty"`
	GeneratedAt   time.Time `json:"generatedAt"`

	opts     Options
	msgs     []Msg // warnings, untranslated; Warnings is their rendering in opts.Lang
	byID     map[NodeID]*Node
	byUID    map[string]*Node
	ofKind   map[string][]*Node
	podsByNS map[string][]*Node
	out, in  map[NodeID][]*Edge
	edgeKey  map[string]*Edge
	obj      map[NodeID]*unstructured.Unstructured
}

// WithLang returns a view of g whose analyses (Impact, Check, Lookup) speak lang.
func (g *Graph) WithLang(lang string) *Graph {
	c := *g
	c.opts.Lang = lang
	c.renderWarnings()
	return &c
}

// Complete reports whether every kind could be listed (no RBAC denials).
func (g *Graph) Complete() bool { return len(g.opts.Forbidden) == 0 }

func (g *Graph) Node(id NodeID) *Node  { return g.byID[id] }
func (g *Graph) Out(id NodeID) []*Edge { return g.out[id] }
func (g *Graph) In(id NodeID) []*Edge  { return g.in[id] }
func (g *Graph) object(id NodeID) map[string]any {
	if u := g.obj[id]; u != nil {
		return u.Object
	}
	return nil
}
