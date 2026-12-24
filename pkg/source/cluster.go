package source

import (
	"context"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/metadata"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/spro1/kubectl-topo-impact/pkg/topo"
)

type ClusterOptions struct {
	Kubeconfig, Context, Namespace string
	AllNamespaces                  bool
	Secrets                        bool // list Secret metadata (never data); needs list on secrets
	UserAgent                      string
	Lang                           string
}

type kindSpec struct {
	group, version, resource, kind string
	cluster                        bool
	metaOnly                       bool // fetch PartialObjectMetadata: name, labels, owners only
}

var kinds = []kindSpec{
	{"", "v1", "pods", "Pod", false, false},
	{"", "v1", "services", "Service", false, false},
	{"", "v1", "configmaps", "ConfigMap", false, true},
	{"", "v1", "serviceaccounts", "ServiceAccount", false, false},
	{"", "v1", "persistentvolumeclaims", "PersistentVolumeClaim", false, false},
	{"", "v1", "persistentvolumes", "PersistentVolume", true, false},
	{"", "v1", "nodes", "Node", true, true},
	{"apps", "v1", "deployments", "Deployment", false, false},
	{"apps", "v1", "replicasets", "ReplicaSet", false, false},
	{"apps", "v1", "statefulsets", "StatefulSet", false, false},
	{"apps", "v1", "daemonsets", "DaemonSet", false, false},
	{"batch", "v1", "jobs", "Job", false, false},
	{"batch", "v1", "cronjobs", "CronJob", false, false},
	{"discovery.k8s.io", "v1", "endpointslices", "EndpointSlice", false, false},
	{"networking.k8s.io", "v1", "ingresses", "Ingress", false, false},
	{"networking.k8s.io", "v1", "ingressclasses", "IngressClass", true, true},
	{"storage.k8s.io", "v1", "storageclasses", "StorageClass", true, true},
	{"autoscaling", "v2", "horizontalpodautoscalers", "HorizontalPodAutoscaler", false, false},
	{"policy", "v1", "poddisruptionbudgets", "PodDisruptionBudget", false, false},
}

// Gateway API versions vary per cluster; the served preferred version is used.
var gatewayKinds = []kindSpec{
	{"gateway.networking.k8s.io", "", "gateways", "Gateway", false, false},
	{"gateway.networking.k8s.io", "", "gatewayclasses", "GatewayClass", true, false},
	{"gateway.networking.k8s.io", "", "httproutes", "HTTPRoute", false, false},
	{"gateway.networking.k8s.io", "", "referencegrants", "ReferenceGrant", false, false},
}

// Cluster lists the supported kinds once (no watch). Kinds the user may not list
// are skipped and recorded, so their references show as forbidden, not broken.
func Cluster(ctx context.Context, o ClusterOptions) ([]*unstructured.Unstructured, topo.Options, error) {
	rc, ns, err := config(o)
	if err != nil {
		return nil, topo.Options{}, err
	}
	dyn, err := dynamic.NewForConfig(rc)
	if err != nil {
		return nil, topo.Options{}, err
	}
	meta, err := metadata.NewForConfig(rc)
	if err != nil {
		return nil, topo.Options{}, err
	}
	disc, err := discovery.NewDiscoveryClientForConfig(rc)
	if err != nil {
		return nil, topo.Options{}, err
	}

	opts := topo.Options{Lang: o.Lang, Live: true, Collected: map[string]bool{}, Forbidden: map[string]bool{}}
	if !o.AllNamespaces {
		opts.Namespaces = []string{ns}
	}
	if !o.Secrets {
		opts.Warnings = append(opts.Warnings, topo.M("Secrets not collected; Secret references are unverified (use --secrets=metadata)"))
	}
	list, err := kindList(disc, o.Secrets)
	if err != nil {
		return nil, topo.Options{}, err
	}

	var objs []*unstructured.Unstructured
	for _, k := range list {
		gk := topo.GK(k.group, k.kind)
		target := ns
		if k.cluster {
			target = ""
		}
		items, err := listAll(ctx, dyn, meta, k, target)
		switch {
		case apierrors.IsForbidden(err):
			opts.Forbidden[gk] = true
			opts.Warnings = append(opts.Warnings, topo.M("no permission to list %s; its references are marked forbidden", gk))
			continue
		case apierrors.IsNotFound(err):
			opts.Warnings = append(opts.Warnings, topo.M("%s/%s not served by this cluster", k.group, k.version))
			continue
		case err != nil:
			return nil, topo.Options{}, fmt.Errorf("list %s: %w", gk, err)
		}
		opts.Collected[gk] = true
		objs = append(objs, items...)
	}
	return objs, opts, nil
}

// kindList is every kind Cluster lists (and Watch watches) on this cluster.
func kindList(disc discovery.DiscoveryInterface, secrets bool) ([]kindSpec, error) {
	list := append([]kindSpec{}, kinds...)
	if secrets {
		list = append(list, kindSpec{"", "v1", "secrets", "Secret", false, true})
	}
	groups, err := disc.ServerGroups()
	if err != nil {
		return nil, fmt.Errorf("discovery: %w", err)
	}
	for _, g := range groups.Groups {
		if g.Name == "gateway.networking.k8s.io" {
			for _, k := range gatewayKinds {
				k.version = g.PreferredVersion.Version
				list = append(list, k)
			}
		}
	}
	return list, nil
}

func listAll(ctx context.Context, dyn dynamic.Interface, meta metadata.Interface, k kindSpec, ns string) ([]*unstructured.Unstructured, error) {
	gvr := schema.GroupVersionResource{Group: k.group, Version: k.version, Resource: k.resource}
	apiVersion := schema.GroupVersion{Group: k.group, Version: k.version}.String()
	var res []*unstructured.Unstructured
	lo := metav1.ListOptions{Limit: 500}
	for {
		var cont string
		if k.metaOnly {
			l, err := meta.Resource(gvr).Namespace(ns).List(ctx, lo)
			if err != nil {
				return nil, err
			}
			for i := range l.Items {
				m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&l.Items[i].ObjectMeta)
				if err != nil {
					return nil, err
				}
				delete(m, "managedFields")
				u := &unstructured.Unstructured{Object: map[string]any{"metadata": m}}
				u.SetAPIVersion(apiVersion)
				u.SetKind(k.kind)
				res = append(res, u)
			}
			cont = l.Continue
		} else {
			l, err := dyn.Resource(gvr).Namespace(ns).List(ctx, lo)
			if err != nil {
				return nil, err
			}
			for i := range l.Items {
				u := &l.Items[i]
				unstructured.RemoveNestedField(u.Object, "metadata", "managedFields")
				u.SetAPIVersion(apiVersion)
				u.SetKind(k.kind)
				res = append(res, u)
			}
			cont = l.GetContinue()
		}
		if cont == "" {
			return res, nil
		}
		lo.Continue = cont
	}
}

const requestTimeout = 30 * time.Second

func config(o ClusterOptions) (*rest.Config, string, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = o.Kubeconfig
	cc := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{CurrentContext: o.Context})
	rc, err := cc.ClientConfig()
	if err != nil {
		return nil, "", err
	}
	rc.UserAgent = o.UserAgent
	rc.Timeout = requestTimeout // per request: an unresponsive API server must not hang a scan forever
	ns := o.Namespace
	if ns == "" && !o.AllNamespaces {
		if ns, _, err = cc.Namespace(); err != nil {
			return nil, "", err
		}
	}
	return rc, ns, nil
}

// DefaultNamespace is -n if given, else the kubeconfig context's namespace.
func DefaultNamespace(o ClusterOptions) (string, error) {
	_, ns, err := config(o)
	return ns, err
}

// Namespaces lists namespace names; callers fall back to the default namespace when denied.
func Namespaces(ctx context.Context, o ClusterOptions) ([]string, error) {
	rc, _, err := config(o)
	if err != nil {
		return nil, err
	}
	meta, err := metadata.NewForConfig(rc)
	if err != nil {
		return nil, err
	}
	l, err := meta.Resource(schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	names := make([]string, len(l.Items))
	for i, it := range l.Items {
		names[i] = it.Name
	}
	return names, nil
}
