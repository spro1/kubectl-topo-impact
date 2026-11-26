# Impact analysis

`impact` takes a **target** and an **action** and returns the resources affected, a
severity for each, the reason, and the path from the target. It is a rule-driven walk
over the graph, not plain reachability: whether a change crosses an edge depends on the
relation, the direction, and the action.

Implementation: `pkg/topo/impact.go`. CLI: `kubectl topo-impact impact KIND/NAME --action …`.
Web UI: the *What if…* buttons in the detail panel.

## Actions

| Action | Meaning |
|---|---|
| `delete` | The target is deleted (ownership cascades apply). |
| `change` | The target's content changes; it keeps existing. |
| `unavailable` | The target stops serving (Pod down, Node lost) but its object remains. |

## Severities

| Severity | Meaning | CLI label | UI color |
|---|---|---|---|
| `outage` | Stops serving | `OUTAGE` | red |
| `degraded` | Reduced capacity, or new Pods / requests fail | `DEGRADED` | orange |
| `action-required` | Nothing breaks, but a follow-up is needed (e.g. rollout) | `ACTION-REQUIRED` | amber |
| `info` | Worth knowing; no service effect | `INFO` | blue |

## Rules

*Dependent* is the node across the edge that may be affected. A rule either reports a
finding and stops, reports and passes an action on, or explicitly says "no effect".

| Relation | Affected side → dependent | Action | Finding | Passes on |
|---|---|---|---|---|
| `OWNS` | owner → owned | delete | info: deleted by cascade | delete |
| `OWNS` | workload or Node → owned | unavailable | info: unavailable with its owner | unavailable |
| `OWNS` | Pod → its owner (reported as the top-level workload) | delete, unavailable | degraded if some Pods remain, outage if none: *k/n Pods lost until the controller replaces them* | – |
| `SELECTS`, `TARGETS` (+ `HAS_ENDPOINTS`) | Pod → Service | delete, unavailable | Quorum over the Service's backends minus every Pod lost so far: outage *no ready endpoints left (0/n)*, else degraded *r/n endpoints still ready* | unavailable (outage only) |
| `ROUTES_TO` | Service → Ingress / HTTPRoute | delete, unavailable | outage, or degraded when the route has other backends | – |
| `ATTACHES_TO` | Gateway → HTTPRoute | delete, unavailable | outage: route loses its Gateway | – |
| `CLASS` | IngressClass / GatewayClass → Ingress / Gateway | delete | degraded: controller may stop serving it | – |
| `REFERENCES` | ConfigMap / Secret → workload | change | per evidence: `env`/`envFrom` → action-required (not applied until rollout); `volume`/`projected` → info (kubelet updates in place, ~1 min); `subPath` mount → action-required; `imagePullSecret` → info. Highest wins. | – |
| `REFERENCES` | ConfigMap / Secret → workload | delete | degraded: running Pods keep working, new Pods fail to start. Info if every reference is `optional`. | – |
| `USES_TLS` | Secret → Ingress / Gateway | delete / change | degraded: HTTPS fails / info: controller picks up the new certificate | – |
| `RUNS_AS` | ServiceAccount → workload | delete | degraded: new Pods are rejected | – |
| `MOUNTS`, `CLAIMS` | PVC → workload | delete | info: deletion waits while in use (pvc-protection) | – |
| `BOUND_TO` | PVC → PV | delete | `reclaimPolicy: Delete` → outage (data deleted); `Retain`/`Recycle` → info; unknown → action-required | – |
| `BOUND_TO` | PV → PVC | delete | info: waits while bound (pv-protection) | – |
| `PROVISIONED_BY` | StorageClass → PVC | delete | info: bound volume fine, new provisioning fails | – |
| `SCALES` | HPA → workload | delete | info: replicas stay at the current value | – |
| `PROTECTS` | PDB → Pod | delete | info: voluntary disruptions no longer limited | – |
| `PROTECTS` | Pod → PDB | delete, unavailable | degraded when Pods lost > `status.disruptionsAllowed`: drains and evictions are blocked | – |
| `RUNS_ON` | Node → Pod | delete, unavailable | info: runs on this Node | unavailable |

## Not analyzed

When a dependent exists but no rule covers the combination (for example a
ServiceAccount *change*, a Service *change* that may break a port, a Deployment template
*change*), it is listed under **Not analyzed** with the relation and action. This is
deliberate: an empty result must mean "the modeled rules found nothing", never "there is
no rule".

Which side counts as dependent: for `OWNS`, `SCALES` and `PROTECTS` the target of the
edge depends on the source; for every other relation the source depends on the target.

## Algorithm

1. Start from the target. For `delete` and `unavailable`, mark it **gone**.
2. Breadth-first over incoming and outgoing edges. For each edge, look up the rule for
   `(relation, direction, action)`.
3. A finding records the node, severity, reason and path. If the rule passes an action
   on, the node is enqueued with that action; `delete`/`unavailable` mark it gone.
4. Quorum rules (Service endpoints, PDB budget, owner replica count) count *gone* Pods.
   Every node at one BFS level is marked gone before the next level is evaluated, so a
   Service sees all the Pods its workload loses at once.
5. Each node is reported once (first, i.e. shortest, path wins). Depth counts only
   non-ownership hops (default 4), so `Deployment → ReplicaSet → Pod` is free and the
   Ingress in front of a Service is reachable at the default depth.
6. Findings are sorted by path length, then severity.

## Limits

Every result carries a **Limits** section. Always present:

> Declared configuration only: clients that reach this through cluster DNS or read it
> through the API are not visible.

For a Service target, also: callers using the Service DNS name directly are unknown.

Other limits to keep in mind:

- References come from Pod templates. Pods of an older ReplicaSet during a rollout, and
  volumes injected by admission webhooks (sidecars), are not seen.
- Pod readiness and PDB budgets are taken at scan time.
- Plain manifests (`-f` without `status`) have no Pods, so Service quorum rules have nothing to count and the result says so. Snapshots that include `status` (`kubectl get -o yaml`) are treated as live.
