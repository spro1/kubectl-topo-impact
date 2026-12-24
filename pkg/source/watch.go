package source

import (
	"context"
	"errors"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/metadata"
	"k8s.io/client-go/rest"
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
	disc, err := discovery.NewDiscoveryClientForConfig(rc)
	if err != nil {
		return nil, err
	}
	md, err := metadata.NewForConfig(unbounded(rc))
	if err != nil {
		return nil, err
	}
	list, err := kindList(disc, o.Secrets)
	if err != nil {
		return nil, err
	}
	return watchKinds(ctx, md, list, ns)
}

// unbounded is rc without the request timeout, which would cut each long-lived watch off.
// The lists that set a watch up are bounded in start instead.
func unbounded(rc *rest.Config) *rest.Config {
	c := rest.CopyConfig(rc)
	c.Timeout = 0
	return c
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
		var seen map[types.UID]string
		if k.metaOnly {
			seen = map[types.UID]string{}
		}
		rv, w, err := start(ctx, r, seen)
		if apierrors.IsForbidden(err) || apierrors.IsNotFound(err) {
			continue // Cluster records these kinds as forbidden or not served
		} else if err != nil {
			return nil, err
		}
		watching++
		go follow(ctx, r, rv, w, seen, notify)
	}
	if watching == 0 {
		return nil, ErrNoWatch
	}
	return ch, nil
}

// fingerprint is what the graph reads from a metadata-only kind (ConfigMap, Node, ...).
// Heartbeats and leader-election renewals change only annotations or status: no rescan.
func fingerprint(o runtime.Object) (types.UID, string, bool) {
	a, err := meta.Accessor(o)
	if err != nil {
		return "", "", false
	}
	return a.GetUID(), fmt.Sprint(a.GetLabels(), a.GetOwnerReferences()), true
}

// start watches from the current state: a list gives the resourceVersion, so the watch
// does not replay every existing object as ADDED. With seen (metadata-only kinds) the
// list is complete and records each object's fingerprint; otherwise one item is enough.
func start(ctx context.Context, r metadata.ResourceInterface, seen map[types.UID]string) (string, watch.Interface, error) {
	lo := metav1.ListOptions{Limit: 1}
	if seen != nil {
		lo.Limit = 500
	}
	var rv string
	for {
		lctx, cancel := context.WithTimeout(ctx, requestTimeout)
		l, err := r.List(lctx, lo)
		cancel()
		if err != nil {
			return "", nil, err
		}
		if rv == "" {
			rv = l.ResourceVersion // every page belongs to the first page's snapshot
		}
		if seen == nil {
			break
		}
		for i := range l.Items {
			if uid, fp, ok := fingerprint(&l.Items[i]); ok {
				seen[uid] = fp
			}
		}
		if l.Continue == "" {
			break
		}
		lo.Continue = l.Continue
	}
	w, err := r.Watch(ctx, metav1.ListOptions{ResourceVersion: rv, AllowWatchBookmarks: true})
	return rv, w, err
}

// follow resumes the watch from the last seen resourceVersion when the server closes it,
// and restarts from the current state (signalling a change, since events may be missed)
// when that version has expired.
func follow(ctx context.Context, r metadata.ResourceInterface, rv string, w watch.Interface, seen map[types.UID]string, notify func()) {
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
				if seen != nil {
					uid, fp, ok := fingerprint(ev.Object)
					if ok && ev.Type == watch.Modified && seen[uid] == fp {
						continue
					}
					if ev.Type == watch.Deleted {
						delete(seen, uid)
					} else if ok {
						seen[uid] = fp
					}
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
				rv, w, err = start(ctx, r, seen)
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
