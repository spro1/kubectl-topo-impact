package topo

import (
	"slices"
	"sort"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type Action string

const (
	Delete      Action = "delete"
	Change      Action = "change"
	Unavailable Action = "unavailable"
)

type Severity string

const (
	Outage         Severity = "outage"
	SevDegraded    Severity = "degraded"
	ActionRequired Severity = "action-required"
	Info           Severity = "info"
)

var rank = map[Severity]int{Info: 0, ActionRequired: 1, SevDegraded: 2, Outage: 3}

type Finding struct {
	Node     NodeID   `json:"node"`
	Severity Severity `json:"severity"`
	Reason   string   `json:"reason"`
	Path     []NodeID `json:"path"`
}

type ImpactResult struct {
	Target     NodeID    `json:"target"`
	Action     Action    `json:"action"`
	Findings   []Finding `json:"findings"`
	Unanalyzed []string  `json:"unanalyzed,omitempty"` // dependents no rule covers: never read as "no impact"
	Limits     []string  `json:"limits"`
}

type effect struct {
	node   NodeID // overrides the node across the edge (e.g. Pod -> its Service)
	sev    Severity
	reason string
	next   Action // action passed on; "" stops propagation
}

type analyzer struct {
	g    *Graph
	gone map[NodeID]bool // deleted or unavailable so far
}

// Impact walks the graph from target, applying a rule per (relation, direction, action).
// maxDepth counts non-ownership hops, so Deployment -> ReplicaSet -> Pod costs nothing.
func Impact(g *Graph, target NodeID, act Action, maxDepth int) ImpactResult {
	res := ImpactResult{Target: target, Action: act, Findings: []Finding{},
		Limits: []string{g.t("Declared configuration only: clients that reach this through cluster DNS or read it through the API are not visible.")}}
	a := &analyzer{g: g, gone: map[NodeID]bool{}}
	if act != Change {
		a.gone[target] = true
	}
	type step struct {
		id    NodeID
		act   Action
		path  []NodeID
		depth int
	}
	seen := map[NodeID]bool{target: true}
	unanalyzed := map[string]bool{}
	// Everything at one BFS level is marked gone before the next level is evaluated,
	// so a Service sees all Pods its workload loses when its quorum is computed.
	q := []step{{target, act, []NodeID{target}, 0}}
	for len(q) > 0 {
		s := q[0]
		q = q[1:]
		visit := func(e *Edge, fromSource bool) {
			other := e.Target
			if !fromSource {
				other = e.Source
			}
			if seen[other] {
				return
			}
			eff, known := a.rule(e, fromSource, s.act, other)
			if !known {
				if dependent(e.Relation, fromSource) {
					unanalyzed[g.t("%s (%s, %s not modeled)", other.Short(), e.Relation, s.act)] = true
				}
				return
			}
			if eff == nil {
				return
			}
			if eff.node != "" {
				other = eff.node
			}
			if seen[other] {
				return
			}
			seen[other] = true
			path := append(slices.Clone(s.path), other)
			res.Findings = append(res.Findings, Finding{Node: other, Severity: eff.sev, Reason: eff.reason, Path: path})
			if eff.next == "" {
				return
			}
			if eff.next != Change {
				a.gone[other] = true
			}
			d := s.depth
			if e.Relation != Owns {
				d++
			}
			if d < maxDepth {
				q = append(q, step{other, eff.next, path, d})
			}
		}
		for _, e := range g.in[s.id] {
			visit(e, false)
		}
		for _, e := range g.out[s.id] {
			visit(e, true)
		}
	}
	for k := range unanalyzed {
		res.Unanalyzed = append(res.Unanalyzed, k)
	}
	sort.Strings(res.Unanalyzed)
	sort.SliceStable(res.Findings, func(i, j int) bool {
		a, b := res.Findings[i], res.Findings[j]
		if len(a.Path) != len(b.Path) {
			return len(a.Path) < len(b.Path)
		}
		return rank[a.Severity] > rank[b.Severity]
	})
	if n := g.Node(target); n != nil && !g.Scope.Live && (templateOwners[n.Kind] || n.Kind == "Pod") {
		res.Limits = append(res.Limits, g.t("Plain manifests have no Pods, so the Services and routes in front of this workload are not analyzed."))
	}
	if n := g.Node(target); n != nil && n.Kind == "Service" {
		res.Limits = append(res.Limits, g.t("Callers using the Service DNS name directly are unknown."))
	}
	return res
}

// dependent reports whether the node across the edge may depend on the affected one.
func dependent(rel Relation, fromSource bool) bool {
	switch rel {
	case Owns, Scales, Protects:
		return fromSource
	}
	return !fromSource
}

func (a *analyzer) rule(e *Edge, fromSource bool, act Action, other NodeID) (*effect, bool) {
	g := a.g
	removed := act == Delete || act == Unavailable
	switch e.Relation {
	case Owns:
		if fromSource {
			switch act {
			case Delete:
				return &effect{sev: Info, reason: g.t("deleted by cascade"), next: Delete}, true
			case Unavailable: // only workloads take their Pods down; a Service down leaves its slices alone
				if k := g.byID[e.Source].Kind; templateOwners[k] || k == "Node" {
					return &effect{sev: Info, reason: g.t("unavailable with its owner"), next: Unavailable}, true
				}
				return nil, true
			}
			return nil, false // a template change rolls Pods; not modeled yet
		}
		if !removed || g.byID[e.Target].Kind != "Pod" {
			return nil, true
		}
		total, lost := 0, 0
		for _, o := range g.out[e.Source] {
			if o.Relation == Owns && g.byID[o.Target].Kind == "Pod" {
				total++
				if a.gone[o.Target] {
					lost++
				}
			}
		}
		sev := SevDegraded
		if lost >= total {
			sev = Outage
		}
		return &effect{node: a.top(e.Source), sev: sev,
			reason: g.t("%d/%d Pods lost until the controller replaces them", lost, total)}, true

	case Selects, Targets, HasEndpoints:
		if fromSource {
			return nil, true
		}
		if !removed {
			return nil, e.Relation != HasEndpoints
		}
		svc := other
		if e.Relation == Targets {
			if svc = a.sliceService(other); svc == "" {
				return nil, true
			}
		}
		total, ready := a.remaining(svc)
		if ready == 0 {
			return &effect{node: svc, sev: Outage, reason: g.t("no ready endpoints left (0/%d)", total), next: Unavailable}, true
		}
		return &effect{node: svc, sev: SevDegraded, reason: g.t("%d/%d endpoints still ready", ready, total)}, true

	case RoutesTo, AttachesTo:
		if fromSource {
			return nil, true
		}
		if !removed {
			return nil, false // e.g. a port change may break the route
		}
		if e.Relation == AttachesTo {
			return &effect{sev: Outage, reason: g.t("route loses its Gateway; all its paths stop")}, true
		}
		backends := 0
		for _, o := range g.out[other] {
			if o.Relation == RoutesTo {
				backends++
			}
		}
		if backends > 1 {
			return &effect{sev: SevDegraded, reason: g.t("requests routed to this backend fail; %d other backend(s) unaffected", backends-1)}, true
		}
		return &effect{sev: Outage, reason: g.t("requests routed to this backend fail")}, true

	case Class:
		if fromSource {
			return nil, true
		}
		if act == Delete {
			return &effect{sev: SevDegraded, reason: g.t("class deleted; its controller may stop serving this")}, true
		}
		return nil, false

	case References:
		if fromSource {
			return nil, true
		}
		switch act {
		case Change:
			return referenceChange(g, e), true
		case Delete:
			var types []string
			for _, ev := range e.Evidence {
				if ev.Detail["optional"] != true && !slices.Contains(types, ev.Type) {
					types = append(types, ev.Type)
				}
			}
			if len(types) == 0 {
				return &effect{sev: Info, reason: g.t("optional reference: Pods start without it")}, true
			}
			return &effect{sev: SevDegraded, reason: g.t("running Pods keep working; new Pods fail to start (%s)", strings.Join(types, ", "))}, true
		}
		return nil, false

	case UsesTLS:
		if fromSource {
			return nil, true
		}
		switch act {
		case Delete:
			return &effect{sev: SevDegraded, reason: g.t("TLS certificate missing; HTTPS for this host fails")}, true
		case Change:
			return &effect{sev: Info, reason: g.t("new certificate is picked up by the controller")}, true
		}
		return nil, false

	case RunsAs:
		if fromSource {
			return nil, true
		}
		if act == Delete {
			return &effect{sev: SevDegraded, reason: g.t("new Pods are rejected: ServiceAccount missing")}, true
		}
		return nil, false

	case Mounts, Claims:
		if fromSource {
			return nil, true
		}
		if act == Delete {
			return &effect{sev: Info, reason: g.t("PVC deletion waits until no Pod uses it (pvc-protection)")}, true
		}
		return nil, false

	case BoundTo:
		if !fromSource {
			if act == Delete {
				return &effect{sev: Info, reason: g.t("PV deletion waits while the claim is bound (pv-protection)")}, true
			}
			return nil, false
		}
		if act != Delete {
			return nil, true
		}
		policy, _, _ := unstructured.NestedString(g.object(other), "spec", "persistentVolumeReclaimPolicy")
		switch policy {
		case "Delete":
			return &effect{sev: Outage, reason: g.t("reclaimPolicy Delete: the volume and its data are deleted")}, true
		case "":
			return &effect{sev: ActionRequired, reason: g.t("reclaimPolicy unknown: with Delete the data is deleted")}, true
		}
		return &effect{sev: Info, reason: g.t("PV becomes Released; data is kept (reclaimPolicy %s)", policy)}, true

	case ProvisionedBy:
		if fromSource {
			return nil, true
		}
		if act == Delete {
			return &effect{sev: Info, reason: g.t("bound volume unaffected; new provisioning with this class fails")}, true
		}
		return nil, false

	case Scales:
		if !fromSource {
			return nil, true
		}
		if act == Delete {
			return &effect{sev: Info, reason: g.t("autoscaling stops; replicas stay at the current value")}, true
		}
		return nil, false

	case Protects:
		if fromSource {
			if act == Delete {
				return &effect{sev: Info, reason: g.t("voluntary disruptions are no longer limited")}, true
			}
			return nil, false
		}
		if !removed {
			return nil, true
		}
		allowed, _, _ := unstructured.NestedInt64(g.object(other), "status", "disruptionsAllowed")
		lost := 0
		for _, o := range g.out[other] {
			if o.Relation == Protects && a.gone[o.Target] {
				lost++
			}
		}
		if int64(lost) <= allowed {
			return nil, true
		}
		return &effect{sev: SevDegraded, reason: g.t("%d Pods affected but the PDB allows %d disruptions: drains and evictions are blocked", lost, allowed)}, true

	case RunsOn:
		if fromSource {
			return nil, true
		}
		if removed {
			return &effect{sev: Info, reason: g.t("runs on this Node"), next: Unavailable}, true
		}
		return nil, false
	}
	return nil, false
}

func referenceChange(g *Graph, e *Edge) *effect {
	sev := Info
	var reasons []string
	for _, ev := range e.Evidence {
		s, r := Info, ""
		switch ev.Type {
		case "env", "envFrom":
			s, r = ActionRequired, g.t("%s: not applied until the Pods restart (rollout)", ev.Type)
		case "volume", "projected":
			r = g.t("volume: updated in place by the kubelet (about a minute)")
			if ev.Detail["subPath"] == true {
				s, r = ActionRequired, g.t("subPath mount: not updated until the Pods restart")
			}
		case "imagePullSecret":
			r = g.t("imagePullSecret: used on the next image pull")
		}
		if rank[s] > rank[sev] {
			sev = s
		}
		if r != "" && !slices.Contains(reasons, r) {
			reasons = append(reasons, r)
		}
	}
	return &effect{sev: sev, reason: strings.Join(reasons, "; ")}
}

// remaining counts a Service's backends and those still ready after the losses so far.
func (a *analyzer) remaining(svc NodeID) (total, ready int) {
	for pod, ok := range a.g.backends(svc) {
		total++
		if ok && !a.gone[pod] {
			ready++
		}
	}
	return total, ready
}

func (a *analyzer) sliceService(slice NodeID) NodeID {
	for _, e := range a.g.in[slice] {
		if e.Relation == HasEndpoints {
			return e.Source
		}
	}
	return ""
}

// top follows workload ownership upward, so a ReplicaSet is reported as its Deployment.
// It stops at non-workload owners such as an Istio Gateway that owns its Deployment.
func (a *analyzer) top(id NodeID) NodeID {
	for range 8 {
		var up NodeID
		for _, e := range a.g.in[id] {
			if e.Relation == Owns && e.State == Resolved && templateOwners[a.g.byID[e.Source].Kind] {
				up = e.Source
			}
		}
		if up == "" {
			break
		}
		id = up
	}
	return id
}

// backends maps each backend Pod of a Service to its readiness.
func (g *Graph) backends(svc NodeID) map[NodeID]bool {
	res := map[NodeID]bool{}
	for _, e := range g.out[svc] {
		switch e.Relation {
		case Selects:
			res[e.Target] = g.byID[e.Target].Summary["ready"] == true
		case HasEndpoints: // covers Services without a selector
			for _, t := range g.out[e.Target] {
				if _, seen := res[t.Target]; t.Relation == Targets && !seen {
					res[t.Target] = t.Attrs["ready"] == true
				}
			}
		}
	}
	return res
}
