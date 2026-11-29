package topo

import (
	"fmt"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type Problem struct {
	Code      string `json:"code"` // dangling | not-permitted | owner-missing | no-endpoints | no-backends
	Node      NodeID `json:"node"`
	Message   string `json:"message"`
	FieldPath string `json:"fieldPath,omitempty"`
}

type CheckResult struct {
	Problems []Problem `json:"problems"`
	// Unverified counts references whose target could not be checked (RBAC or not collected).
	// They are not problems, but "0 problems" does not cover them.
	Unverified int `json:"unverified"`
}

func Check(g *Graph) CheckResult {
	res := CheckResult{Problems: []Problem{}}
	for _, e := range g.Edges {
		fp := ""
		if len(e.Evidence) > 0 {
			fp = e.Evidence[0].FieldPath
		}
		switch e.State {
		case Dangling:
			if e.Relation == Owns {
				res.Problems = append(res.Problems, Problem{"owner-missing", e.Target,
					g.t("owner %s not found (orphaned or awaiting garbage collection)", e.Source.Short()), fp})
			} else if !e.Optional() {
				res.Problems = append(res.Problems, Problem{"dangling", e.Source,
					g.t("%s %s is missing", e.Relation, e.Target.Short()), fp})
			}
		case NotPermitted:
			res.Problems = append(res.Problems, Problem{"not-permitted", e.Source,
				fmt.Sprintf("%s %s: %v", e.Relation, e.Target.Short(), e.Attrs["reason"]), fp})
		case Forbidden, Unverified:
			res.Unverified++
		}
	}
	if !g.Scope.Live {
		return res // endpoint readiness only means something against a live cluster
	}
	for _, n := range g.Nodes { // g.Nodes, not the shared index: g may be a namespace view
		if !is(n, "", "Service") || n.Synthetic {
			continue
		}
		obj := g.object(n.ID)
		if t, _, _ := unstructured.NestedString(obj, "spec", "type"); t == "ExternalName" {
			continue
		}
		sel, _, _ := unstructured.NestedStringMap(obj, "spec", "selector")
		hasSelector := len(sel) > 0
		b := g.backends(n.ID)
		ready := 0
		for _, ok := range b {
			if ok {
				ready++
			}
		}
		switch {
		case hasSelector && len(b) == 0 && g.absentState("", "Pod", n.Namespace) != Dangling:
			res.Unverified++ // Pods not listed (forbidden or not collected): no backends is unknown, not broken
		case hasSelector && len(b) == 0:
			res.Problems = append(res.Problems, Problem{"no-backends", n.ID, g.t("selector matches no Pods"), "spec.selector"})
		case len(b) > 0 && ready == 0:
			res.Problems = append(res.Problems, Problem{"no-endpoints", n.ID, g.t("0/%d endpoints ready", len(b)), ""})
		}
	}
	return res
}
