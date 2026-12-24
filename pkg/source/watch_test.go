package source

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/metadata/fake"
	k8stesting "k8s.io/client-go/testing"
)

var podKind = []kindSpec{{"", "v1", "pods", "Pod", false, false}}

func TestWatchSignalsChange(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := fake.NewSimpleMetadataClient(fake.NewTestScheme())
	ch, err := watchKinds(ctx, c, podKind, "a")
	if err != nil {
		t.Fatal(err)
	}
	pod := &metav1.PartialObjectMetadata{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"},
		ObjectMeta: metav1.ObjectMeta{Name: "p", Namespace: "a"}}
	if err := c.Tracker().Create(schema.GroupVersionResource{Version: "v1", Resource: "pods"}, pod, "a"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("no change signalled after a Pod was created")
	}
}

func TestWatchForbiddenEverywhere(t *testing.T) {
	c := fake.NewSimpleMetadataClient(fake.NewTestScheme())
	c.PrependReactor("list", "*", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "", errors.New("rbac"))
	})
	if _, err := watchKinds(context.Background(), c, podKind, "a"); !errors.Is(err, ErrNoWatch) {
		t.Fatalf("want ErrNoWatch, got %v", err)
	}
}

// Leader-election renewals and heartbeats touch only annotations or status of metadata-only
// kinds; they must not trigger a rescan. A label change can change the graph and must.
func TestWatchIgnoresMetadataNoise(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gvr := schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}
	cm := &metav1.PartialObjectMetadata{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"},
		ObjectMeta: metav1.ObjectMeta{Name: "leader", Namespace: "a", UID: "u1"}}
	c := fake.NewSimpleMetadataClient(fake.NewTestScheme())
	if err := c.Tracker().Create(gvr, cm, "a"); err != nil {
		t.Fatal(err)
	}
	ch, err := watchKinds(ctx, c, []kindSpec{{"", "v1", "configmaps", "ConfigMap", false, true}}, "a")
	if err != nil {
		t.Fatal(err)
	}
	update := func(mut func(*metav1.PartialObjectMetadata)) {
		o := cm.DeepCopy()
		mut(o)
		if err := c.Tracker().Update(gvr, o, "a"); err != nil {
			t.Fatal(err)
		}
	}
	update(func(o *metav1.PartialObjectMetadata) { o.Annotations = map[string]string{"leader": "renewed"} })
	select {
	case <-ch:
		t.Fatal("an annotation-only change triggered a rescan")
	case <-time.After(300 * time.Millisecond):
	}
	update(func(o *metav1.PartialObjectMetadata) { o.Labels = map[string]string{"app": "x"} })
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("a label change was not signalled")
	}
}

// Every request is bounded, so a silent API server cannot hang a scan; only the watch client is not.
func TestRequestTimeout(t *testing.T) {
	kc := filepath.Join(t.TempDir(), "config")
	os.WriteFile(kc, []byte("apiVersion: v1\nkind: Config\ncurrent-context: c\nclusters: [{name: c, cluster: {server: \"http://127.0.0.1:1\"}}]\ncontexts: [{name: c, context: {cluster: c}}]\n"), 0o600)
	rc, _, err := config(ClusterOptions{Kubeconfig: kc})
	if err != nil {
		t.Fatal(err)
	}
	if rc.Timeout != 30*time.Second || unbounded(rc).Timeout != 0 || rc.Timeout == 0 {
		t.Errorf("timeout %v, for watches %v; want 30s and none", rc.Timeout, unbounded(rc).Timeout)
	}
}
