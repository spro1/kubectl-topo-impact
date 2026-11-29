package source

import (
	"context"
	"errors"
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
