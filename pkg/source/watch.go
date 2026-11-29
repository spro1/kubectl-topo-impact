package source

import (
	"context"
	"errors"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/metadata"
)

// ErrNoWatch means no kind could be watched (no watch permission): live updates are off.
var ErrNoWatch = errors.New("no permission to watch any kind; live updates are off (Rescan still works)")

// Watch signals on the returned channel whenever an object of a kind Cluster lists changes
// in ns ("" = every namespace), until ctx ends. Signals coalesce: the channel holds at most one.
// Only metadata is watched, which is enough to know that something changed.
func Watch(ctx context.Context, o ClusterOptions, ns string) (<-chan struct{}, error) {
	rc, _, err := config(o)
	if err != nil {
		return nil, err
	}
	md, err := metadata.NewForConfig(rc)
	if err != nil {
		return nil, err
	}
	disc, err := discovery.NewDiscoveryClientForConfig(rc)
	if err != nil {
		return nil, err
	}
	list, err := kindList(disc, o.Secrets)
	if err != nil {
		return nil, err
	}
	return watchKinds(ctx, md, list, ns)
}

func watchKinds(ctx context.Context, md metadata.Interface, list []kindSpec, ns string) (<-chan struct{}, error) {
	ch := make(chan struct{}, 1)
	notify := func() {
		select {
		case ch <- struct{}{}:
		default: // a signal is already pending
		}
	}
	watching := 0
	for _, k := range list {
		target := ns
		if k.cluster {
			target = ""
		}
		r := md.Resource(schema.GroupVersionResource{Group: k.group, Version: k.version, Resource: k.resource}).Namespace(target)
		rv, w, err := start(ctx, r)
		if apierrors.IsForbidden(err) || apierrors.IsNotFound(err) {
			continue // Cluster records these kinds as forbidden or not served
		} else if err != nil {
			return nil, err
		}
		watching++
		go follow(ctx, r, rv, w, notify)
	}
	if watching == 0 {
		return nil, ErrNoWatch
	}
	return ch, nil
}

// start watches from the current state: a one-item list gives the resourceVersion, so the
// watch does not replay every existing object as ADDED.
func start(ctx context.Context, r metadata.ResourceInterface) (string, watch.Interface, error) {
	l, err := r.List(ctx, metav1.ListOptions{Limit: 1})
	if err != nil {
		return "", nil, err
	}
	w, err := r.Watch(ctx, metav1.ListOptions{ResourceVersion: l.ResourceVersion, AllowWatchBookmarks: true})
	return l.ResourceVersion, w, err
}

// follow resumes the watch from the last seen resourceVersion when the server closes it,
// and restarts from the current state (signalling a change, since events may be missed)
// when that version has expired.
func follow(ctx context.Context, r metadata.ResourceInterface, rv string, w watch.Interface, notify func()) {
	for {
		for ev := range w.ResultChan() {
			switch ev.Type {
			case watch.Error:
				rv = "" // usually 410 Gone: resourceVersion too old
			case watch.Bookmark:
				if a, err := meta.Accessor(ev.Object); err == nil {
					rv = a.GetResourceVersion()
				}
			default:
				if a, err := meta.Accessor(ev.Object); err == nil {
					rv = a.GetResourceVersion()
				}
				notify()
			}
		}
		w.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second): // do not hammer the API server on repeated failures
			}
			var err error
			if rv == "" {
				rv, w, err = start(ctx, r)
				if err == nil {
					notify()
				}
			} else {
				w, err = r.Watch(ctx, metav1.ListOptions{ResourceVersion: rv, AllowWatchBookmarks: true})
				if apierrors.IsGone(err) || apierrors.IsResourceExpired(err) {
					rv = ""
				}
			}
			if err == nil {
				break
			}
		}
	}
}
