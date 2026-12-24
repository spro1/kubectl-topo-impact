package topo

import (
	"fmt"
	"slices"
	"sort"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	utiljson "k8s.io/apimachinery/pkg/util/json"
)

// Build turns objects into a graph. Objects are only read; env literal values
// and other spec content never reach the output.
// Decode reads a JSON array of objects for Build. Whole numbers become int64, as the API
// clients give them: encoding/json gives float64 and every replica count then reads as 0.
func Decode(data []byte) ([]*unstructured.Unstructured, error) {
	var raw []map[string]any
	if err := utiljson.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	objs := make([]*unstructured.Unstructured, 0, len(raw))
	for _, o := range raw {
		objs = append(objs, &unstructured.Unstructured{Object: o})
	}
	return objs, nil
}

func Build(objs []*unstructured.Unstructured, o Options) *Graph {
	g := &Graph{
		SchemaVersion: SchemaVersion,
		Scope:         Scope{Namespaces: o.Namespaces, Live: o.Live},
		msgs:          slices.Clone(o.Warnings),
		Nodes:         []*Node{}, // never null in JSON: clients iterate these
		Edges:         []*Edge{},
		GeneratedAt:   time.Now().UTC(),
		opts:          o,
		byID:          map[NodeID]*Node{},
		byUID:         map[string]*Node{},
		ofKind:        map[string][]*Node{},
		podsByNS:      map[string][]*Node{},
		out:           map[NodeID][]*Edge{},
		in:            map[NodeID][]*Edge{},
		edgeKey:       map[string]*Edge{},
		obj:           map[NodeID]*unstructured.Unstructured{},
	}
	for _, u := range objs {
		g.addObject(u)
	}
	for _, n := range slices.Clone(g.Nodes) { // resolvers append synthetic nodes
		for _, r := range resolvers {
			r(g, n, g.obj[n.ID])
		}
	}
	for id, u := range g.obj { // raw objects are only re-read for these kinds; dropping the rest bounds memory
		if !keepRaw[GK(g.byID[id].Group, u.GetKind())] {
			delete(g.obj, id)
		}
	}
	g.renderWarnings()
	sort.Slice(g.Nodes, func(i, j int) bool { return g.Nodes[i].ID < g.Nodes[j].ID })
	sort.SliceStable(g.Edges, func(i, j int) bool {
		a, b := g.Edges[i], g.Edges[j]
		if a.Source != b.Source {
			return a.Source < b.Source
		}
		if a.Relation != b.Relation {
			return a.Relation < b.Relation
		}
		return a.Target < b.Target
	})
	return g
}

// keepRaw lists the kinds whose full objects Check and Impact read after the build
// (Service spec, PV reclaim policy, PDB status, ReferenceGrant rules).
var keepRaw = map[string]bool{"core/Service": true, "core/PersistentVolume": true, "policy/PodDisruptionBudget": true, gwGroup + "/ReferenceGrant": true}

func (g *Graph) warn(format string, a ...any) { g.msgs = append(g.msgs, M(format, a...)) }

func (g *Graph) renderWarnings() {
	g.Warnings = make([]string, len(g.msgs))
	for i, m := range g.msgs {
		g.Warnings[i] = m.In(g.opts.Lang)
	}
}

func (g *Graph) addObject(u *unstructured.Unstructured) {
	gv, _ := schema.ParseGroupVersion(u.GetAPIVersion())
	id := ID(gv.Group, u.GetKind(), u.GetNamespace(), u.GetName())
	if g.byID[id] != nil {
		g.warn("duplicate object %s ignored", id)
		return
	}
	n := &Node{ID: id, UID: string(u.GetUID()), Group: gv.Group, Kind: u.GetKind(),
		Namespace: u.GetNamespace(), Name: u.GetName(), Labels: u.GetLabels(), Status: Unknown}
	if g.opts.Live {
		n.Status, n.Reason, n.Summary = status(n.Kind, u)
	}
	g.add(n)
	g.obj[id] = u
	if n.UID != "" {
		g.byUID[n.UID] = n
	}
}

func (g *Graph) add(n *Node) {
	g.Nodes = append(g.Nodes, n)
	g.byID[n.ID] = n
	k := GK(n.Group, n.Kind)
	g.ofKind[k] = append(g.ofKind[k], n)
	if k == "core/Pod" && !n.Synthetic {
		g.podsByNS[n.Namespace] = append(g.podsByNS[n.Namespace], n)
	}
}

// absentState says why a target is not in the graph.
func (g *Graph) absentState(group, kind, ns string) EdgeState {
	gk := GK(group, kind)
	switch {
	case g.opts.Forbidden[gk]:
		return Forbidden
	case g.opts.Collected != nil && !g.opts.Collected[gk]:
		return Unverified
	case ns != "" && len(g.opts.Namespaces) > 0 && !slices.Contains(g.opts.Namespaces, ns):
		return Unverified
	}
	return Dangling
}

// ensure returns the node for a reference, adding a synthetic node when absent.
func (g *Graph) ensure(group, kind, ns, name string) (NodeID, EdgeState) {
	if ClusterScoped(kind) {
		ns = ""
	}
	id := ID(group, kind, ns, name)
	n := g.byID[id]
	if n != nil && !n.Synthetic {
		return id, Resolved
	}
	if n == nil {
		g.add(&Node{ID: id, Group: group, Kind: kind, Namespace: ns, Name: name, Status: Unknown, Synthetic: true})
	}
	return id, g.absentState(group, kind, ns)
}

func (g *Graph) link(src NodeID, rel Relation, group, kind, ns, name string, c Confidence, ev Evidence) *Edge {
	if name == "" {
		return nil
	}
	tgt, st := g.ensure(group, kind, ns, name)
	return g.addEdge(src, rel, tgt, c, st, ev)
}

// addEdge merges evidence when the same (source, relation, target) is seen again.
func (g *Graph) addEdge(src NodeID, rel Relation, tgt NodeID, c Confidence, st EdgeState, ev Evidence) *Edge {
	k := string(src) + "|" + string(rel) + "|" + string(tgt)
	if e := g.edgeKey[k]; e != nil {
		e.Evidence = append(e.Evidence, ev)
		return e
	}
	e := &Edge{Source: src, Target: tgt, Relation: rel, Confidence: c, State: st, Evidence: []Evidence{ev}}
	g.edgeKey[k] = e
	g.Edges = append(g.Edges, e)
	g.out[src] = append(g.out[src], e)
	g.in[tgt] = append(g.in[tgt], e)
	return e
}

// ev builds evidence; false, "" and nil detail values are dropped to keep output small.
func ev(typ, path string, kv ...any) Evidence {
	e := Evidence{Type: typ, FieldPath: path}
	for i := 0; i+1 < len(kv); i += 2 {
		if v := kv[i+1]; v != false && v != "" && v != nil {
			if e.Detail == nil {
				e.Detail = map[string]any{}
			}
			e.Detail[kv[i].(string)] = v
		}
	}
	return e
}

func convert[T any](m map[string]any) (*T, error) {
	var t T
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(m, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

func status(kind string, u *unstructured.Unstructured) (Status, string, map[string]any) {
	switch kind {
	case "Pod":
		// only the status: converting the whole Pod took a third of the build
		m, _, _ := unstructured.NestedMap(u.Object, "status")
		st, err := convert[corev1.PodStatus](m)
		if err != nil {
			return Unknown, "", nil
		}
		ready := false
		for _, c := range st.Conditions {
			if c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue {
				ready = true
			}
		}
		sum := map[string]any{"ready": ready, "phase": string(st.Phase)}
		for _, cs := range st.ContainerStatuses {
			if w := cs.State.Waiting; w != nil && w.Reason != "" && w.Reason != "ContainerCreating" {
				return Degraded, w.Reason, sum
			}
		}
		switch st.Phase {
		case corev1.PodRunning:
			if ready {
				return Healthy, "", sum
			}
			return Progressing, "not ready", sum
		case corev1.PodSucceeded:
			return Healthy, "Completed", sum
		case corev1.PodFailed:
			return Degraded, "Failed", sum
		case corev1.PodPending:
			return Progressing, "Pending", sum
		}
		return Unknown, "", sum
	case "Deployment", "StatefulSet", "ReplicaSet":
		want, found, _ := unstructured.NestedInt64(u.Object, "spec", "replicas")
		if !found {
			want = 1
		}
		ready, _, _ := unstructured.NestedInt64(u.Object, "status", "readyReplicas")
		return replicaStatus(want, ready)
	case "DaemonSet":
		want, _, _ := unstructured.NestedInt64(u.Object, "status", "desiredNumberScheduled")
		ready, _, _ := unstructured.NestedInt64(u.Object, "status", "numberReady")
		return replicaStatus(want, ready)
	}
	return Unknown, "", nil
}

func replicaStatus(want, ready int64) (Status, string, map[string]any) {
	sum := map[string]any{"replicas": want, "readyReplicas": ready}
	reason := fmt.Sprintf("%d/%d ready", ready, want)
	switch {
	case ready >= want:
		return Healthy, reason, sum
	case ready == 0:
		return Degraded, reason, sum
	}
	return Progressing, reason, sum
}
