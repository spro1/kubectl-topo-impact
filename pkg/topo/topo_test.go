package topo_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/spro1/kubectl-topo-impact/pkg/source"
	"github.com/spro1/kubectl-topo-impact/pkg/topo"
)

func fixture(t *testing.T) *topo.Graph {
	t.Helper()
	objs, opts, err := source.Files([]string{"testdata/fixture.yaml"}, "default")
	if err != nil {
		t.Fatal(err)
	}
	opts.Live = true
	return topo.Build(objs, opts)
}

func edge(g *topo.Graph, src topo.NodeID, rel topo.Relation, tgt topo.NodeID) *topo.Edge {
	for _, e := range g.Out(src) {
		if e.Relation == rel && e.Target == tgt {
			return e
		}
	}
	return nil
}

const (
	deployAPI = topo.NodeID("apps/Deployment/production/api")
	worker    = topo.NodeID("apps/Deployment/production/worker")
	cm        = topo.NodeID("core/ConfigMap/production/api-config")
	svcAPI    = topo.NodeID("core/Service/production/api")
	route     = topo.NodeID("gateway.networking.k8s.io/HTTPRoute/production/web")
)

func TestEdges(t *testing.T) {
	g := fixture(t)
	cases := []struct {
		src   topo.NodeID
		rel   topo.Relation
		tgt   topo.NodeID
		state topo.EdgeState
		nEv   int
	}{
		{deployAPI, topo.References, cm, topo.Resolved, 2}, // envFrom + volume merged
		{deployAPI, topo.RunsAs, "core/ServiceAccount/production/api-sa", topo.Resolved, 1},
		{deployAPI, topo.References, "core/Secret/production/db-secret", topo.Unverified, 1}, // Secrets not collected
		{worker, topo.References, "core/ConfigMap/production/missing-config", topo.Dangling, 1},
		{deployAPI, topo.Owns, "apps/ReplicaSet/production/api-7d", topo.Resolved, 1},
		{svcAPI, topo.Selects, "core/Pod/production/api-7d-a", topo.Resolved, 1},
		{svcAPI, topo.HasEndpoints, "discovery.k8s.io/EndpointSlice/production/api-xyz", topo.Resolved, 1},
		{route, topo.RoutesTo, "core/Service/shared/shared", topo.NotPermitted, 1},
		{route, topo.RoutesTo, "core/Service/other/granted", topo.Resolved, 1},
		{route, topo.AttachesTo, "gateway.networking.k8s.io/Gateway/production/gw", topo.Resolved, 1},
		{"core/PersistentVolumeClaim/production/data", topo.BoundTo, "core/PersistentVolume/_/pv-1", topo.Resolved, 1},
		{"core/Pod/production/api-7d-a", topo.RunsOn, "core/Node/_/node-1", topo.Resolved, 1},
	}
	for _, c := range cases {
		e := edge(g, c.src, c.rel, c.tgt)
		if e == nil {
			t.Errorf("missing edge %s %s %s", c.src, c.rel, c.tgt)
			continue
		}
		if e.State != c.state || len(e.Evidence) != c.nEv {
			t.Errorf("%s %s %s: state %s evidence %d, want %s %d", c.src, c.rel, c.tgt, e.State, len(e.Evidence), c.state, c.nEv)
		}
	}
	// Pods owned by a template controller carry no reference edges of their own.
	if e := edge(g, "core/Pod/production/api-7d-a", topo.References, cm); e != nil {
		t.Error("owned Pod should not repeat its template's references")
	}
	var buf bytes.Buffer
	if err := topo.WriteJSON(&buf, g); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "do-not-export") {
		t.Error("literal env value leaked into the export")
	}
}

func TestCheck(t *testing.T) {
	r := topo.Check(fixture(t))
	got := map[string]bool{}
	for _, p := range r.Problems {
		got[p.Code+" "+p.Node.Short()] = true
	}
	for _, want := range []string{"dangling Deployment/worker", "not-permitted HTTPRoute/web", "no-backends Service/orphan"} {
		if !got[want] {
			t.Errorf("missing problem %q in %v", want, got)
		}
	}
	if len(r.Problems) != 3 {
		t.Errorf("want 3 problems (optional ref is not one), got %v", r.Problems)
	}
	if r.Unverified == 0 {
		t.Error("Secret references should count as unverified")
	}
}

func findings(r topo.ImpactResult) map[string]topo.Severity {
	m := map[string]topo.Severity{}
	for _, f := range r.Findings {
		m[f.Node.Short()] = f.Severity
	}
	return m
}

func TestImpact(t *testing.T) {
	g := fixture(t)
	cases := []struct {
		target topo.NodeID
		act    topo.Action
		want   map[string]topo.Severity
	}{
		{cm, topo.Change, map[string]topo.Severity{
			"Deployment/api": topo.ActionRequired, "Deployment/worker": topo.ActionRequired}}, // envFrom; subPath
		{deployAPI, topo.Delete, map[string]topo.Severity{
			"Service/api": topo.Outage, "Ingress/api": topo.Outage, "HTTPRoute/web": topo.SevDegraded, // route keeps 2 other backends
			"PodDisruptionBudget/api-pdb": topo.SevDegraded, "Pod/api-7d-a": topo.Info}},
		{"core/Pod/production/api-7d-a", topo.Unavailable, map[string]topo.Severity{
			"Service/api": topo.SevDegraded, "Deployment/api": topo.SevDegraded}},
		{"core/Node/_/node-1", topo.Unavailable, map[string]topo.Severity{
			"Deployment/api": topo.Outage, "Service/api": topo.Outage, "Ingress/api": topo.Outage}},
		{"core/PersistentVolumeClaim/production/data", topo.Delete, map[string]topo.Severity{
			"PersistentVolume/pv-1": topo.Outage, "Deployment/worker": topo.Info}},
	}
	for _, c := range cases {
		got := findings(topo.Impact(g, c.target, c.act, 4))
		for k, v := range c.want {
			if got[k] != v {
				t.Errorf("%s %s: %s = %q, want %q (all: %v)", c.target.Short(), c.act, k, got[k], v, got)
			}
		}
	}
	// Pod loss is reported on its workload, not on a Gateway that owns the workload.
	got := findings(topo.Impact(g, "core/Pod/production/gw-istio-1-a", topo.Unavailable, 4))
	if got["Deployment/gw-istio"] != topo.Outage || got["Gateway/gw"] != "" {
		t.Errorf("gateway-owned workload: %v", got)
	}
	// A Service going down does not take its EndpointSlices with it.
	if s, ok := findings(topo.Impact(g, deployAPI, topo.Delete, 4))["EndpointSlice/api-xyz"]; ok {
		t.Errorf("EndpointSlice should not be reported, got %q", s)
	}
	// Optional references do not break new Pods.
	r := topo.Impact(g, "core/ConfigMap/production/optional-config", topo.Delete, 4)
	if s := findings(r)["Deployment/worker"]; s != topo.Info {
		t.Errorf("optional ref delete: got %q", s)
	}
	// A dependent with no rule must be reported, never silently dropped.
	r = topo.Impact(g, "core/ServiceAccount/production/api-sa", topo.Change, 4)
	if len(r.Unanalyzed) == 0 || len(r.Findings) != 0 {
		t.Errorf("ServiceAccount change should be unanalyzed, got %+v", r)
	}
}

func TestLookup(t *testing.T) {
	g := fixture(t)
	for ref, want := range map[string]topo.NodeID{
		"cm/api-config": cm, "deployment.apps/api": deployAPI, "deploy/worker": worker,
		"no/node-1": "core/Node/_/node-1", "httproutes/web": route,
	} {
		if id, err := g.Lookup(ref, "production"); err != nil || id != want {
			t.Errorf("Lookup(%s) = %s, %v", ref, id, err)
		}
	}
	if id, err := g.Lookup("svc/api", ""); err != nil || id != svcAPI {
		t.Errorf("svc/api must not match Deployment/api: %s, %v", id, err)
	}
	if _, err := g.Lookup("cm/nope", "production"); err == nil {
		t.Error("unknown object should fail")
	}
}

// A cached graph must show its warnings in whatever language the viewer asks for.
func TestWarningsFollowLanguage(t *testing.T) {
	g := topo.Build(nil, topo.Options{Warnings: []topo.Msg{topo.M("no permission to list %s; its references are marked forbidden", "core/Secret")}})
	if en := g.Warnings[0]; !strings.HasPrefix(en, "no permission to list core/Secret") {
		t.Errorf("en: %q", en)
	}
	if ko := g.WithLang("ko").Warnings[0]; !strings.Contains(ko, "조회 권한이 없어") {
		t.Errorf("ko: %q", ko)
	}
	if g.Warnings[0] != g.WithLang("en").Warnings[0] {
		t.Error("WithLang must not mutate the original graph")
	}
}

// Empty graphs and views must serialize nodes and edges as [], never null.
func TestEmptyGraphJSON(t *testing.T) {
	for name, g := range map[string]*topo.Graph{
		"empty build":     topo.Build(nil, topo.Options{}),
		"empty namespace": fixture(t).InNamespace("nothing-here"),
	} {
		var buf bytes.Buffer
		if err := topo.WriteJSON(&buf, g); err != nil {
			t.Fatal(err)
		}
		if out := buf.String(); strings.Contains(out, `"nodes": null`) || strings.Contains(out, `"edges": null`) {
			t.Errorf("%s: null collections in %s", name, out)
		}
	}
}

func TestUniverse(t *testing.T) {
	u := topo.BuildUniverse(fixture(t))
	gal := map[string]topo.Galaxy{}
	for _, g := range u.Galaxies {
		gal[g.Namespace] = g
	}
	p := gal["production"]
	// api and gw-istio Deployments, worker Deployment; Pods and ReplicaSets are controlled, not systems
	if p.Systems != 3 || p.Pods != 3 || p.PodsReady != 3 || p.Problems != 3 { // dangling ref, missing ReferenceGrant, Service without backends
		t.Errorf("production galaxy: %+v", p)
	}
	bridges := map[string]int{}
	for _, b := range u.Bridges {
		bridges[b.From+"->"+b.To] = b.Count
	}
	if bridges["production->shared"] != 1 || bridges["production->other"] != 1 {
		t.Errorf("bridges: %v", bridges)
	}
	if len(u.Stars) != 1 || u.Stars[0].Name != "node-1" || u.Stars[0].Pods["production"] != 2 {
		t.Errorf("stars: %+v", u.Stars)
	}
}

// Manifests that carry status (kubectl get -o yaml snapshots) are live state; plain manifests are not.
func TestFilesLiveFromStatus(t *testing.T) {
	if _, opts, err := source.Files([]string{"testdata/fixture.yaml"}, "default"); err != nil || !opts.Live {
		t.Errorf("fixture with status should be live: %v %v", opts.Live, err)
	}
	if _, opts, err := source.Files([]string{"../../deploy/rbac"}, "default"); err != nil || opts.Live {
		t.Errorf("plain manifests should not be live: %v %v", opts.Live, err)
	}
}

func obj(apiVersion, kind, ns, name string, fields map[string]any) *unstructured.Unstructured {
	m := map[string]any{"apiVersion": apiVersion, "kind": kind, "metadata": map[string]any{"name": name, "namespace": ns}}
	for k, v := range fields {
		m[k] = v
	}
	return &unstructured.Unstructured{Object: m}
}

// A Pod whose controller is not in the graph (RBAC, orphan, pod-only file) keeps its own references.
func TestOrphanPodKeepsReferences(t *testing.T) {
	pod := obj("v1", "Pod", "ns", "p", map[string]any{"spec": map[string]any{"containers": []any{map[string]any{"name": "c",
		"envFrom": []any{map[string]any{"configMapRef": map[string]any{"name": "cfg"}}}}}}})
	pod.SetOwnerReferences([]metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "ReplicaSet", Name: "rs", UID: "missing", Controller: ptr(true)}})
	g := topo.Build([]*unstructured.Unstructured{pod, obj("v1", "ConfigMap", "ns", "cfg", nil)}, topo.Options{})
	if edge(g, "core/Pod/ns/p", topo.References, "core/ConfigMap/ns/cfg") == nil {
		t.Fatal("references of a Pod with an absent controller were dropped")
	}
	r := topo.Impact(g, "core/ConfigMap/ns/cfg", topo.Delete, 4)
	if findings(r)["Pod/p"] == "" {
		t.Errorf("impact missed the Pod: %+v", r)
	}
}

// StatefulSet claims are matched by name: retained claims after scale-down are found and a
// huge replica count costs nothing.
func TestStatefulSetClaimsByName(t *testing.T) {
	sts := obj("apps/v1", "StatefulSet", "ns", "db", map[string]any{"spec": map[string]any{"replicas": int64(2147483647),
		"volumeClaimTemplates": []any{map[string]any{"metadata": map[string]any{"name": "data"}}}}})
	objs := []*unstructured.Unstructured{sts}
	for _, n := range []string{"data-db-0", "data-db-7", "data-db-x", "data-db-01", "other-db-0"} {
		objs = append(objs, obj("v1", "PersistentVolumeClaim", "ns", n, nil))
	}
	start := time.Now()
	g := topo.Build(objs, topo.Options{})
	if d := time.Since(start); d > time.Second {
		t.Fatalf("build took %v", d)
	}
	var got []string
	for _, e := range g.Out("apps/StatefulSet/ns/db") {
		if e.Relation == topo.Claims {
			got = append(got, e.Target.Short())
		}
	}
	if strings.Join(got, ",") != "PersistentVolumeClaim/data-db-0,PersistentVolumeClaim/data-db-7" {
		t.Errorf("claims: %v", got)
	}
}

// Plain manifests cannot show what sits in front of a workload; the result must say so.
func TestManifestImpactNamesItsLimit(t *testing.T) {
	d := obj("apps/v1", "Deployment", "ns", "api", map[string]any{"spec": map[string]any{"template": map[string]any{"spec": map[string]any{"containers": []any{map[string]any{"name": "c"}}}}}})
	g := topo.Build([]*unstructured.Unstructured{d}, topo.Options{})
	r := topo.Impact(g, "apps/Deployment/ns/api", topo.Delete, 4)
	if !strings.Contains(strings.Join(r.Limits, " "), "Plain manifests have no Pods") {
		t.Errorf("limits: %v", r.Limits)
	}
}

func ptr[T any](v T) *T { return &v }

// Without permission to list Pods, a Service with a selector is unverified, not broken.
func TestServiceBackendsUnverifiedWithoutPods(t *testing.T) {
	svc := obj("v1", "Service", "a", "s", map[string]any{"spec": map[string]any{"selector": map[string]any{"app": "x"}}})
	for name, opts := range map[string]topo.Options{
		"forbidden":     {Live: true, Forbidden: map[string]bool{"core/Pod": true}},
		"not collected": {Live: true, Collected: map[string]bool{"core/Service": true}},
	} {
		r := topo.Check(topo.Build([]*unstructured.Unstructured{svc}, opts))
		if len(r.Problems) != 0 || r.Unverified != 1 {
			t.Errorf("%s: problems %+v, unverified %d", name, r.Problems, r.Unverified)
		}
	}
	r := topo.Check(topo.Build([]*unstructured.Unstructured{svc}, topo.Options{Live: true}))
	if len(r.Problems) != 1 || r.Problems[0].Code != "no-backends" {
		t.Errorf("listed Pods, none match: want no-backends, got %+v", r.Problems)
	}
}

// Names from manifests cannot break out of a Mermaid label.
func TestMermaidEscapesNames(t *testing.T) {
	pod := obj("v1", "Pod", "ns", "p", map[string]any{"spec": map[string]any{"containers": []any{map[string]any{"name": "c",
		"envFrom": []any{map[string]any{"configMapRef": map[string]any{"name": "x\"]\nclick n0 href \"javascript:alert(1)\"\n<img>"}}}}}}})
	var b bytes.Buffer
	topo.WriteMermaid(&b, topo.Build([]*unstructured.Unstructured{pod}, topo.Options{}))
	if s := b.String(); strings.Count(s, "\n") != 4 || strings.Contains(s, "<img") || strings.Count(s, `"`) != 4 {
		t.Errorf("label escaped its quotes:\n%s", s)
	}
}

// Objects that arrive as JSON text keep their counts: decoded as float64 they would all read as 0.
func TestDecodeKeepsCounts(t *testing.T) {
	objs, err := topo.Decode([]byte(`[{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"d","namespace":"a"},
		"spec":{"replicas":3},"status":{"readyReplicas":3}}]`))
	if err != nil {
		t.Fatal(err)
	}
	g := topo.Build(objs, topo.Options{Live: true})
	if n := g.Nodes[0]; n.Status != topo.Healthy || n.Reason != "3/3 ready" {
		t.Errorf("got %s %q, want Healthy 3/3 ready", n.Status, n.Reason)
	}
}
