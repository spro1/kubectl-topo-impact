package topo

import (
	"fmt"
	"strconv"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	policyv1 "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// A resolver emits the edges whose evidence lives in obj (which may be the
// edge's target, e.g. ownerReferences). Each relation family is one resolver.
type resolver func(g *Graph, n *Node, u *unstructured.Unstructured)

var resolvers = []resolver{
	resolveOwners, resolveWorkload, resolveService, resolveEndpointSlice, resolveIngress,
	resolveGateway, resolveHTTPRoute, resolvePVC, resolveStatefulSetClaims, resolveHPA, resolvePDB,
}

const gwGroup = "gateway.networking.k8s.io"

func is(n *Node, group, kind string) bool { return n.Group == group && n.Kind == kind }

func resolveOwners(g *Graph, n *Node, u *unstructured.Unstructured) {
	for i, r := range u.GetOwnerReferences() {
		e := ev("owner-reference", fmt.Sprintf("metadata.ownerReferences[%d]", i), "controller", r.Controller != nil && *r.Controller)
		if owner := g.byUID[string(r.UID)]; owner != nil {
			g.addEdge(owner.ID, Owns, n.ID, Exact, Resolved, e)
			continue
		}
		gv, _ := schema.ParseGroupVersion(r.APIVersion)
		id, st := g.ensure(gv.Group, r.Kind, n.Namespace, r.Name)
		if st == Resolved { // same name, different UID: the owner was recreated
			st = Dangling
		}
		g.addEdge(id, Owns, n.ID, Exact, st, e)
	}
}

func podSpecPath(n *Node) []string {
	switch {
	case is(n, "", "Pod"):
		return []string{"spec"}
	case n.Group == "apps" || is(n, "batch", "Job") || is(n, "", "ReplicationController"):
		return []string{"spec", "template", "spec"}
	case is(n, "batch", "CronJob"):
		return []string{"spec", "jobTemplate", "spec", "template", "spec"}
	}
	return nil
}

// templateOwners stamp their Pod template into children, so children carry no refs of their own.
var templateOwners = map[string]bool{"Deployment": true, "ReplicaSet": true, "StatefulSet": true,
	"DaemonSet": true, "Job": true, "CronJob": true, "ReplicationController": true}

func resolveWorkload(g *Graph, n *Node, u *unstructured.Unstructured) {
	path := podSpecPath(n)
	if path == nil {
		return
	}
	m, found, _ := unstructured.NestedMap(u.Object, path...)
	if !found {
		return
	}
	spec, err := convert[corev1.PodSpec](m)
	if err != nil {
		g.warn("%s: cannot read pod spec: %v", n.ID, err)
		return
	}
	base, ns := strings.Join(path, "."), n.Namespace
	if n.Kind == "Pod" && spec.NodeName != "" {
		g.link(n.ID, RunsOn, "", "Node", "", spec.NodeName, Exact, ev("nodeName", "spec.nodeName"))
	}
	if c := metav1.GetControllerOf(u); c != nil && templateOwners[c.Kind] && g.byUID[string(c.UID)] != nil {
		return // refs are attached once, to the top-level template owner, when that owner is in the graph
	}
	ref := func(kind, name string, e Evidence) { g.link(n.ID, References, "", kind, ns, name, Exact, e) }
	opt := func(b *bool) bool { return b != nil && *b }

	subPath := map[string]bool{}
	for _, cs := range [][]corev1.Container{spec.InitContainers, spec.Containers} {
		for _, c := range cs {
			for _, vm := range c.VolumeMounts {
				if vm.SubPath != "" || vm.SubPathExpr != "" {
					subPath[vm.Name] = true
				}
			}
		}
	}
	containers := func(field string, cs []corev1.Container) {
		for i, c := range cs {
			cp := fmt.Sprintf("%s.%s[%d]", base, field, i)
			for j, e := range c.Env { // literal env values are never read
				if e.ValueFrom == nil {
					continue
				}
				p := fmt.Sprintf("%s.env[%d].valueFrom", cp, j)
				if r := e.ValueFrom.ConfigMapKeyRef; r != nil {
					ref("ConfigMap", r.Name, ev("env", p+".configMapKeyRef", "key", r.Key, "optional", opt(r.Optional)))
				}
				if r := e.ValueFrom.SecretKeyRef; r != nil {
					ref("Secret", r.Name, ev("env", p+".secretKeyRef", "key", r.Key, "optional", opt(r.Optional)))
				}
			}
			for j, e := range c.EnvFrom {
				p := fmt.Sprintf("%s.envFrom[%d]", cp, j)
				if r := e.ConfigMapRef; r != nil {
					ref("ConfigMap", r.Name, ev("envFrom", p+".configMapRef", "optional", opt(r.Optional)))
				}
				if r := e.SecretRef; r != nil {
					ref("Secret", r.Name, ev("envFrom", p+".secretRef", "optional", opt(r.Optional)))
				}
			}
		}
	}
	containers("initContainers", spec.InitContainers)
	containers("containers", spec.Containers)

	for i, v := range spec.Volumes {
		p := fmt.Sprintf("%s.volumes[%d]", base, i)
		switch {
		case v.ConfigMap != nil:
			ref("ConfigMap", v.ConfigMap.Name, ev("volume", p+".configMap", "subPath", subPath[v.Name], "optional", opt(v.ConfigMap.Optional)))
		case v.Secret != nil:
			ref("Secret", v.Secret.SecretName, ev("volume", p+".secret", "subPath", subPath[v.Name], "optional", opt(v.Secret.Optional)))
		case v.Projected != nil:
			for j, s := range v.Projected.Sources {
				sp := fmt.Sprintf("%s.projected.sources[%d]", p, j)
				if s.ConfigMap != nil {
					ref("ConfigMap", s.ConfigMap.Name, ev("projected", sp+".configMap", "subPath", subPath[v.Name], "optional", opt(s.ConfigMap.Optional)))
				}
				if s.Secret != nil {
					ref("Secret", s.Secret.Name, ev("projected", sp+".secret", "subPath", subPath[v.Name], "optional", opt(s.Secret.Optional)))
				}
			}
		case v.PersistentVolumeClaim != nil:
			g.link(n.ID, Mounts, "", "PersistentVolumeClaim", ns, v.PersistentVolumeClaim.ClaimName, Exact, ev("volume", p+".persistentVolumeClaim"))
		}
	}
	for i, s := range spec.ImagePullSecrets {
		ref("Secret", s.Name, ev("imagePullSecret", fmt.Sprintf("%s.imagePullSecrets[%d]", base, i)))
	}
	if spec.ServiceAccountName != "" {
		g.link(n.ID, RunsAs, "", "ServiceAccount", ns, spec.ServiceAccountName, Exact, ev("serviceAccountName", base+".serviceAccountName"))
	}
}

func (g *Graph) pods(ns string) []*Node { return g.podsByNS[ns] }

func resolveService(g *Graph, n *Node, u *unstructured.Unstructured) {
	if !is(n, "", "Service") {
		return
	}
	set, _, _ := unstructured.NestedStringMap(u.Object, "spec", "selector")
	if len(set) == 0 {
		return
	}
	sel := labels.SelectorFromSet(set)
	for _, p := range g.pods(n.Namespace) {
		if sel.Matches(labels.Set(p.Labels)) {
			g.addEdge(n.ID, Selects, p.ID, Derived, Resolved, ev("label-selector", "spec.selector", "selector", sel.String()))
		}
	}
}

func resolveEndpointSlice(g *Graph, n *Node, u *unstructured.Unstructured) {
	if !is(n, "discovery.k8s.io", "EndpointSlice") {
		return
	}
	if svc := n.Labels[discoveryv1.LabelServiceName]; svc != "" {
		id, st := g.ensure("", "Service", n.Namespace, svc)
		g.addEdge(id, HasEndpoints, n.ID, Exact, st, ev("label", "metadata.labels['"+discoveryv1.LabelServiceName+"']"))
	}
	es, err := convert[discoveryv1.EndpointSlice](u.Object)
	if err != nil {
		return
	}
	for i, ep := range es.Endpoints {
		r := ep.TargetRef
		if r == nil || r.Kind != "Pod" {
			continue
		}
		ns := r.Namespace
		if ns == "" {
			ns = n.Namespace
		}
		if e := g.link(n.ID, Targets, "", "Pod", ns, r.Name, Exact, ev("targetRef", fmt.Sprintf("endpoints[%d].targetRef", i))); e != nil {
			e.Attrs = map[string]any{"ready": ep.Conditions.Ready == nil || *ep.Conditions.Ready}
		}
	}
}

func resolveIngress(g *Graph, n *Node, u *unstructured.Unstructured) {
	if !is(n, "networking.k8s.io", "Ingress") {
		return
	}
	ing, err := convert[networkingv1.Ingress](u.Object)
	if err != nil {
		return
	}
	ns := n.Namespace
	if c := ing.Spec.IngressClassName; c != nil {
		g.link(n.ID, Class, "networking.k8s.io", "IngressClass", "", *c, Exact, ev("ingressClassName", "spec.ingressClassName"))
	}
	if b := ing.Spec.DefaultBackend; b != nil && b.Service != nil {
		g.link(n.ID, RoutesTo, "", "Service", ns, b.Service.Name, Exact, ev("backend", "spec.defaultBackend.service"))
	}
	for i, r := range ing.Spec.Rules {
		if r.HTTP == nil {
			continue
		}
		for j, p := range r.HTTP.Paths {
			if p.Backend.Service != nil {
				g.link(n.ID, RoutesTo, "", "Service", ns, p.Backend.Service.Name, Exact,
					ev("backend", fmt.Sprintf("spec.rules[%d].http.paths[%d].backend.service", i, j), "host", r.Host, "path", p.Path))
			}
		}
	}
	for i, t := range ing.Spec.TLS {
		g.link(n.ID, UsesTLS, "", "Secret", ns, t.SecretName, Exact, ev("tls", fmt.Sprintf("spec.tls[%d].secretName", i)))
	}
}

// Minimal Gateway API shapes: only the fields relations are computed from.
type gwRef struct {
	Group     *string `json:"group,omitempty"`
	Kind      *string `json:"kind,omitempty"`
	Namespace *string `json:"namespace,omitempty"`
	Name      string  `json:"name"`
}

func (r gwRef) resolve(group, kind, ns string) (string, string, string) {
	if r.Group != nil {
		group = *r.Group
	}
	if r.Kind != nil {
		kind = *r.Kind
	}
	if r.Namespace != nil {
		ns = *r.Namespace
	}
	return group, kind, ns
}

type gatewaySpec struct {
	Spec struct {
		GatewayClassName string `json:"gatewayClassName"`
		Listeners        []struct {
			TLS *struct {
				CertificateRefs []gwRef `json:"certificateRefs"`
			} `json:"tls,omitempty"`
		} `json:"listeners"`
	} `json:"spec"`
}

type httpRouteSpec struct {
	Spec struct {
		ParentRefs []gwRef `json:"parentRefs"`
		Rules      []struct {
			BackendRefs []gwRef `json:"backendRefs"`
		} `json:"rules"`
	} `json:"spec"`
}

type referenceGrantSpec struct {
	Spec struct {
		From []struct {
			Group     string `json:"group"`
			Kind      string `json:"kind"`
			Namespace string `json:"namespace"`
		} `json:"from"`
		To []struct {
			Group string  `json:"group"`
			Kind  string  `json:"kind"`
			Name  *string `json:"name,omitempty"`
		} `json:"to"`
	} `json:"spec"`
}

// granted reports whether a ReferenceGrant in toNS admits the reference.
func (g *Graph) granted(from *Node, toGroup, toKind, toNS, toName string) bool {
	for _, rg := range g.ofKind[GK(gwGroup, "ReferenceGrant")] {
		if rg.Namespace != toNS || rg.Synthetic {
			continue
		}
		s, err := convert[referenceGrantSpec](g.object(rg.ID))
		if err != nil {
			continue
		}
		fromOK := false
		for _, f := range s.Spec.From {
			fromOK = fromOK || (f.Group == from.Group && f.Kind == from.Kind && f.Namespace == from.Namespace)
		}
		for _, t := range s.Spec.To {
			if fromOK && t.Group == toGroup && t.Kind == toKind && (t.Name == nil || *t.Name == toName) {
				return true
			}
		}
	}
	return false
}

// crossRef links a Gateway API reference, applying ReferenceGrant rules across namespaces.
func (g *Graph) crossRef(n *Node, rel Relation, group, kind, ns, name string, e Evidence) {
	edge := g.link(n.ID, rel, group, kind, ns, name, Exact, e)
	if edge == nil || ns == n.Namespace || g.granted(n, group, kind, ns, name) {
		return
	}
	switch g.absentState(gwGroup, "ReferenceGrant", ns) {
	case Dangling: // grants in ns were collected and none matches
		edge.State = NotPermitted
		edge.Attrs = map[string]any{"reason": g.t("no ReferenceGrant in %s allows this reference", ns)}
	default:
		if edge.State == Resolved {
			edge.State = Unverified
		}
	}
}

func resolveGateway(g *Graph, n *Node, u *unstructured.Unstructured) {
	if !is(n, gwGroup, "Gateway") {
		return
	}
	s, err := convert[gatewaySpec](u.Object)
	if err != nil {
		return
	}
	g.link(n.ID, Class, gwGroup, "GatewayClass", "", s.Spec.GatewayClassName, Exact, ev("gatewayClassName", "spec.gatewayClassName"))
	for i, l := range s.Spec.Listeners {
		if l.TLS == nil {
			continue
		}
		for j, r := range l.TLS.CertificateRefs {
			grp, kind, ns := r.resolve("", "Secret", n.Namespace)
			g.crossRef(n, UsesTLS, grp, kind, ns, r.Name, ev("tls", fmt.Sprintf("spec.listeners[%d].tls.certificateRefs[%d]", i, j)))
		}
	}
}

func resolveHTTPRoute(g *Graph, n *Node, u *unstructured.Unstructured) {
	if !is(n, gwGroup, "HTTPRoute") {
		return
	}
	s, err := convert[httpRouteSpec](u.Object)
	if err != nil {
		return
	}
	for i, r := range s.Spec.ParentRefs {
		grp, kind, ns := r.resolve(gwGroup, "Gateway", n.Namespace)
		// parent attachment across namespaces is governed by the Gateway's allowedRoutes, not ReferenceGrant
		g.link(n.ID, AttachesTo, grp, kind, ns, r.Name, Exact, ev("parentRef", fmt.Sprintf("spec.parentRefs[%d]", i)))
	}
	for i, rule := range s.Spec.Rules {
		for j, r := range rule.BackendRefs {
			grp, kind, ns := r.resolve("", "Service", n.Namespace)
			g.crossRef(n, RoutesTo, grp, kind, ns, r.Name, ev("backendRef", fmt.Sprintf("spec.rules[%d].backendRefs[%d]", i, j)))
		}
	}
}

func resolvePVC(g *Graph, n *Node, u *unstructured.Unstructured) {
	if !is(n, "", "PersistentVolumeClaim") {
		return
	}
	vol, _, _ := unstructured.NestedString(u.Object, "spec", "volumeName")
	g.link(n.ID, BoundTo, "", "PersistentVolume", "", vol, Exact, ev("volumeName", "spec.volumeName"))
	sc, _, _ := unstructured.NestedString(u.Object, "spec", "storageClassName")
	g.link(n.ID, ProvisionedBy, "storage.k8s.io", "StorageClass", "", sc, Exact, ev("storageClassName", "spec.storageClassName"))
}

func resolveStatefulSetClaims(g *Graph, n *Node, u *unstructured.Unstructured) {
	if !is(n, "apps", "StatefulSet") {
		return
	}
	sts, err := convert[appsv1.StatefulSet](u.Object)
	if err != nil {
		return
	}
	// Claims are named <template>-<statefulset>-<ordinal>. Matching the existing PVCs by name
	// (rather than counting up to spec.replicas) also finds claims kept after a scale-down and
	// does not loop on a huge replica count.
	for _, p := range g.ofKind[GK("", "PersistentVolumeClaim")] {
		if p.Synthetic || p.Namespace != n.Namespace {
			continue
		}
		for i, t := range sts.Spec.VolumeClaimTemplates {
			ord, ok := strings.CutPrefix(p.Name, t.Name+"-"+n.Name+"-")
			if o, err := strconv.Atoi(ord); ok && err == nil && o >= 0 && strconv.Itoa(o) == ord {
				g.addEdge(n.ID, Claims, p.ID, Derived, Resolved, ev("volumeClaimTemplate", fmt.Sprintf("spec.volumeClaimTemplates[%d]", i), "ordinal", o))
			}
		}
	}
}
func resolveHPA(g *Graph, n *Node, u *unstructured.Unstructured) {
	if n.Kind != "HorizontalPodAutoscaler" {
		return
	}
	ref, _, _ := unstructured.NestedStringMap(u.Object, "spec", "scaleTargetRef")
	gv, _ := schema.ParseGroupVersion(ref["apiVersion"])
	g.link(n.ID, Scales, gv.Group, ref["kind"], n.Namespace, ref["name"], Exact, ev("scaleTargetRef", "spec.scaleTargetRef"))
}

func resolvePDB(g *Graph, n *Node, u *unstructured.Unstructured) {
	if !is(n, "policy", "PodDisruptionBudget") {
		return
	}
	pdb, err := convert[policyv1.PodDisruptionBudget](u.Object)
	if err != nil {
		return
	}
	sel, err := metav1.LabelSelectorAsSelector(pdb.Spec.Selector)
	if err != nil {
		g.warn("%s: bad selector: %v", n.ID, err)
		return
	}
	for _, p := range g.pods(n.Namespace) {
		if sel.Matches(labels.Set(p.Labels)) {
			g.addEdge(n.ID, Protects, p.ID, Derived, Resolved, ev("label-selector", "spec.selector", "selector", sel.String()))
		}
	}
}
