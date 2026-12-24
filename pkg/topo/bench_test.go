package topo_test

import (
	"fmt"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/spro1/kubectl-topo-impact/pkg/topo"
)

// BenchmarkBuild builds a graph of 5000 Pods, 200 Deployments and 500 Services in 20 namespaces.
func BenchmarkBuild(b *testing.B) {
	var objs []*unstructured.Unstructured
	for n := range 20 {
		ns := fmt.Sprintf("ns-%d", n)
		for d := range 10 {
			app := fmt.Sprintf("app-%d", d)
			spec := map[string]any{"containers": []any{map[string]any{"name": "c", "image": "x",
				"envFrom": []any{map[string]any{"configMapRef": map[string]any{"name": "cfg"}}}}}}
			objs = append(objs, obj("apps/v1", "Deployment", ns, app, map[string]any{
				"spec": map[string]any{"replicas": int64(25), "template": map[string]any{"spec": spec}}, "status": map[string]any{"readyReplicas": int64(25)}}))
			for p := range 25 {
				pod := obj("v1", "Pod", ns, fmt.Sprintf("%s-%d", app, p), map[string]any{"spec": spec, "status": map[string]any{"phase": "Running",
					"conditions":        []any{map[string]any{"type": "Ready", "status": "True"}},
					"containerStatuses": []any{map[string]any{"name": "c", "ready": true, "state": map[string]any{"running": map[string]any{}}}}}})
				pod.SetLabels(map[string]string{"app": app})
				objs = append(objs, pod)
			}
		}
		for s := range 25 {
			objs = append(objs, obj("v1", "Service", ns, fmt.Sprintf("svc-%d", s), map[string]any{
				"spec": map[string]any{"selector": map[string]any{"app": fmt.Sprintf("app-%d", s%10)}}}))
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		topo.Build(objs, topo.Options{Live: true})
	}
}
