package source

import (
	"context"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
)

// listAll follows the continue token, stamps apiVersion and kind (list items omit them)
// and drops managedFields; an error such as Forbidden comes back as it is.
func TestListAllPages(t *testing.T) {
	gvr := schema.GroupVersionResource{Version: "v1", Resource: "pods"}
	c := dynfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{gvr: "PodList"})
	calls := 0
	c.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		calls++
		l := &unstructured.UnstructuredList{Object: map[string]any{"apiVersion": "v1", "kind": "PodList"}}
		name := "p2"
		if calls == 1 {
			name = "p1"
			l.SetContinue("next")
		}
		l.Items = []unstructured.Unstructured{{Object: map[string]any{
			"metadata": map[string]any{"name": name, "namespace": "a", "managedFields": []any{map[string]any{"manager": "m"}}}}}}
		return true, l, nil
	})
	got, err := listAll(context.Background(), c, nil, podKind[0], "a")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].GetName() != "p1" || got[1].GetName() != "p2" {
		t.Fatalf("want p1 and p2 from two pages, got %d objects in %d calls", len(got), calls)
	}
	for _, u := range got {
		if u.GetKind() != "Pod" || u.GetAPIVersion() != "v1" || u.GetManagedFields() != nil {
			t.Errorf("%s: kind %q, apiVersion %q, managedFields %v", u.GetName(), u.GetKind(), u.GetAPIVersion(), u.GetManagedFields())
		}
	}

	c.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(gvr.GroupResource(), "", nil)
	})
	if _, err := listAll(context.Background(), c, nil, podKind[0], "a"); !apierrors.IsForbidden(err) {
		t.Errorf("want Forbidden, got %v", err)
	}
}
