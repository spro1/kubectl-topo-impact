package topo

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

func WriteJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func WriteDOT(w io.Writer, g *Graph) error {
	var b strings.Builder
	b.WriteString("digraph topology {\n  rankdir=LR;\n  node [shape=box, fontname=\"Helvetica\"];\n")
	for _, n := range g.Nodes {
		style := ""
		if n.Synthetic {
			style = ", style=dashed"
		}
		fmt.Fprintf(&b, "  %q [label=%q%s];\n", n.ID, n.Kind+"\n"+nsName(n), style)
	}
	for _, e := range g.Edges {
		style := ""
		switch e.State {
		case Dangling, NotPermitted:
			style = ", style=dashed, color=red"
		case Forbidden, Unverified:
			style = ", style=dotted"
		}
		fmt.Fprintf(&b, "  %q -> %q [label=%q%s];\n", e.Source, e.Target, e.Relation, style)
	}
	b.WriteString("}\n")
	_, err := io.WriteString(w, b.String())
	return err
}

func WriteMermaid(w io.Writer, g *Graph) error {
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	idx := map[NodeID]string{}
	for i, n := range g.Nodes {
		idx[n.ID] = fmt.Sprintf("n%d", i)
		fmt.Fprintf(&b, "  n%d[\"%s<br/>%s\"]\n", i, mmEsc.Replace(n.Kind), mmEsc.Replace(nsName(n)))
	}
	for _, e := range g.Edges {
		arrow := "-->"
		if e.State != Resolved {
			arrow = "-.->"
		}
		fmt.Fprintf(&b, "  %s %s|%s| %s\n", idx[e.Source], arrow, e.Relation, idx[e.Target])
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// mmEsc keeps names from manifests inside a Mermaid label (no closing quote, no raw HTML, one line).
var mmEsc = strings.NewReplacer(`"`, "#quot;", "<", "#lt;", ">", "#gt;", "\n", " ", "\r", " ")

func nsName(n *Node) string {
	if n.Namespace == "" {
		return n.Name
	}
	return n.Namespace + "/" + n.Name
}

// Subgraph keeps nodes within depth hops of focus. dir: "down" follows outgoing
// edges, "up" incoming, anything else both.
func (g *Graph) Subgraph(focus NodeID, depth int, dir string) *Graph {
	keep := map[NodeID]bool{focus: true}
	frontier := []NodeID{focus}
	for range depth {
		var next []NodeID
		add := func(id NodeID) {
			if !keep[id] {
				keep[id] = true
				next = append(next, id)
			}
		}
		for _, id := range frontier {
			if dir != "up" {
				for _, e := range g.out[id] {
					add(e.Target)
				}
			}
			if dir != "down" {
				for _, e := range g.in[id] {
					add(e.Source)
				}
			}
		}
		frontier = next
	}
	sub := g.only(keep)
	sub.Scope.Focus, sub.Scope.Depth = focus, depth
	return sub
}

// InNamespace keeps the objects of ns plus their direct neighbors elsewhere
// (Nodes, PVs, cross-namespace backends), so no edge is cut in half.
func (g *Graph) InNamespace(ns string) *Graph {
	keep := map[NodeID]bool{}
	for _, n := range g.Nodes {
		if n.Namespace == ns {
			keep[n.ID] = true
			for _, e := range g.out[n.ID] {
				keep[e.Target] = true
			}
			for _, e := range g.in[n.ID] {
				keep[e.Source] = true
			}
		}
	}
	sub := g.only(keep)
	sub.Scope.Namespaces = []string{ns}
	return sub
}

// only returns a view restricted to keep. Indices stay shared with g, so impact
// analysis on a view still sees the whole graph.
func (g *Graph) only(keep map[NodeID]bool) *Graph {
	sub := *g
	sub.Nodes, sub.Edges = []*Node{}, []*Edge{}
	for _, n := range g.Nodes {
		if keep[n.ID] {
			sub.Nodes = append(sub.Nodes, n)
		}
	}
	for _, e := range g.Edges {
		if keep[e.Source] && keep[e.Target] {
			sub.Edges = append(sub.Edges, e)
		}
	}
	return &sub
}

var kindAliases = map[string]string{
	"cm": "configmap", "svc": "service", "deploy": "deployment", "sts": "statefulset", "ds": "daemonset",
	"rs": "replicaset", "po": "pod", "no": "node", "pvc": "persistentvolumeclaim", "pv": "persistentvolume",
	"sa": "serviceaccount", "hpa": "horizontalpodautoscaler", "pdb": "poddisruptionbudget", "ing": "ingress",
	"sc": "storageclass", "cj": "cronjob", "eps": "endpointslice", "gtw": "gateway",
}

// Lookup resolves "kind/name" (kubectl style: cm/x, deployment.apps/x, pods/x) in namespace ns.
func (g *Graph) Lookup(ref, ns string) (NodeID, error) {
	kind, name, ok := strings.Cut(ref, "/")
	if !ok || name == "" {
		return "", errors.New(g.t("expected KIND/NAME, got %q", ref))
	}
	kind, _, _ = strings.Cut(strings.ToLower(kind), ".")
	if a, ok := kindAliases[kind]; ok {
		kind = a
	}
	var found []NodeID
	for _, n := range g.Nodes {
		k := strings.ToLower(n.Kind)
		if n.Name != name || (kind != k && kind != k+"s" && kind != k+"es") {
			continue
		}
		if ClusterScoped(n.Kind) || ns == "" || n.Namespace == ns {
			found = append(found, n.ID)
		}
	}
	switch len(found) {
	case 0:
		return "", errors.New(g.t("%s not found in the collected scope", ref))
	case 1:
		return found[0], nil
	}
	return "", errors.New(g.t("%s is ambiguous: %v (use -n)", ref, found))
}
