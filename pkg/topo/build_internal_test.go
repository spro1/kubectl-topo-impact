package topo

import (
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// Only the kinds Check and Impact re-read keep their raw object after the build.
func TestRawObjectsDropped(t *testing.T) {
	mk := func(apiVersion, kind, name string) *unstructured.Unstructured {
		return &unstructured.Unstructured{Object: map[string]any{"apiVersion": apiVersion, "kind": kind, "metadata": map[string]any{"name": name, "namespace": "ns"}}}
	}
	g := Build([]*unstructured.Unstructured{mk("v1", "Pod", "p"), mk("v1", "ConfigMap", "c"), mk("v1", "Service", "s"), mk("policy/v1", "PodDisruptionBudget", "b")}, Options{})
	if len(g.obj) != 2 || g.obj["core/Service/ns/s"] == nil || g.obj["policy/PodDisruptionBudget/ns/b"] == nil {
		t.Errorf("kept raw objects: %v", len(g.obj))
	}
}
