//go:build js && wasm

// topo-wasm exposes pkg/topo to JavaScript (the Headlamp plugin) as globalThis.topoImpact:
//
//	load(objectsJSON, optionsJSON) -> JSON {graph, check}   builds and keeps the graph
//	impact(id, action, depth)      -> JSON ImpactResult     on the kept graph
//
// Errors come back as JSON {"error": "..."}. Objects need apiVersion and kind set
// (API list items omit them).
package main

import (
	"encoding/json"
	"fmt"
	"syscall/js"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/spro1/kubectl-topo-impact/pkg/topo"
)

var g *topo.Graph

func out(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		b, _ = json.Marshal(map[string]string{"error": err.Error()})
	}
	return string(b)
}

func fail(format string, a ...any) any {
	return out(map[string]string{"error": fmt.Sprintf(format, a...)})
}

func load(_ js.Value, args []js.Value) any {
	if len(args) < 1 {
		return fail("load(objectsJSON, optionsJSON)")
	}
	var raw []map[string]any
	if err := json.Unmarshal([]byte(args[0].String()), &raw); err != nil {
		return fail("objects: %v", err)
	}
	var opts topo.Options // field names match case-insensitively: {"live":true,"forbidden":{"core/Secret":true}}
	if len(args) > 1 && args[1].Type() == js.TypeString {
		if err := json.Unmarshal([]byte(args[1].String()), &opts); err != nil {
			return fail("options: %v", err)
		}
	}
	objs := make([]*unstructured.Unstructured, 0, len(raw))
	for _, o := range raw {
		objs = append(objs, &unstructured.Unstructured{Object: o})
	}
	g = topo.Build(objs, opts)
	return out(map[string]any{"graph": g, "check": topo.Check(g)})
}

func impact(_ js.Value, args []js.Value) any {
	if g == nil {
		return fail("call load first")
	}
	if len(args) < 2 {
		return fail("impact(id, action, depth)")
	}
	id, act := topo.NodeID(args[0].String()), topo.Action(args[1].String())
	if g.Node(id) == nil {
		return fail("unknown id %q", id)
	}
	if act != topo.Delete && act != topo.Change && act != topo.Unavailable {
		return fail("action must be delete, change or unavailable")
	}
	depth := 4
	if len(args) > 2 && args[2].Type() == js.TypeNumber && args[2].Int() > 0 {
		depth = args[2].Int()
	}
	return out(topo.Impact(g, id, act, depth))
}

func main() {
	js.Global().Set("topoImpact", js.ValueOf(map[string]any{
		"load":   js.FuncOf(load),
		"impact": js.FuncOf(impact),
	}))
	select {} // keep the Go runtime alive for callbacks
}
