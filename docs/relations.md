# Relations

Every edge is `source --RELATION--> target`, with one or more pieces of evidence
(`type`, `fieldPath`, optional `detail`). When the same relation between the same pair is
found in several fields, the evidence is merged onto one edge: a Deployment that uses a
ConfigMap both through `envFrom` and as a volume has one `REFERENCES` edge with two
evidence entries, because the two behave differently on change (see
[impact-analysis.md](impact-analysis.md)).

Implementation: `pkg/topo/resolvers.go`.

## Catalogue

| Relation | Source → Target | Evidence field(s) | Evidence type | Confidence |
|---|---|---|---|---|
| `OWNS` | any owner → any object | `metadata.ownerReferences[i]` (matched by UID) | `owner-reference` | exact |
| `SELECTS` | Service → Pod | `spec.selector` vs. Pod labels, same namespace | `label-selector` | derived |
| `HAS_ENDPOINTS` | Service → EndpointSlice | label `kubernetes.io/service-name` on the slice | `label` | exact |
| `TARGETS` | EndpointSlice → Pod | `endpoints[i].targetRef` (attr `ready`) | `targetRef` | exact |
| `ROUTES_TO` | Ingress → Service | `spec.defaultBackend.service`, `spec.rules[i].http.paths[j].backend.service` (detail: host, path) | `backend` | exact |
| `ROUTES_TO` | HTTPRoute → Service | `spec.rules[i].backendRefs[j]` | `backendRef` | exact |
| `ATTACHES_TO` | HTTPRoute → Gateway | `spec.parentRefs[i]` | `parentRef` | exact |
| `CLASS` | Ingress → IngressClass | `spec.ingressClassName` | `ingressClassName` | exact |
| `CLASS` | Gateway → GatewayClass | `spec.gatewayClassName` | `gatewayClassName` | exact |
| `USES_TLS` | Ingress → Secret | `spec.tls[i].secretName` | `tls` | exact |
| `USES_TLS` | Gateway → Secret | `spec.listeners[i].tls.certificateRefs[j]` | `tls` | exact |
| `REFERENCES` | workload → ConfigMap / Secret | `…env[j].valueFrom.configMapKeyRef / secretKeyRef` (detail: key, optional) | `env` | exact |
| | | `…envFrom[j].configMapRef / secretRef` (detail: optional) | `envFrom` | exact |
| | | `…volumes[k].configMap / secret` (detail: subPath, optional) | `volume` | exact |
| | | `…volumes[k].projected.sources[s].configMap / secret` | `projected` | exact |
| | | `…imagePullSecrets[i]` | `imagePullSecret` | exact |
| `RUNS_AS` | workload → ServiceAccount | `…serviceAccountName` (only when set) | `serviceAccountName` | exact |
| `MOUNTS` | workload → PersistentVolumeClaim | `…volumes[k].persistentVolumeClaim.claimName` | `volume` | exact |
| `CLAIMS` | StatefulSet → PersistentVolumeClaim | `spec.volumeClaimTemplates[i]` + name rule `<template>-<sts>-<ordinal>` (only existing claims) | `volumeClaimTemplate` | derived |
| `BOUND_TO` | PersistentVolumeClaim → PersistentVolume | `spec.volumeName` | `volumeName` | exact |
| `PROVISIONED_BY` | PersistentVolumeClaim → StorageClass | `spec.storageClassName` | `storageClassName` | exact |
| `SCALES` | HorizontalPodAutoscaler → workload | `spec.scaleTargetRef` | `scaleTargetRef` | exact |
| `PROTECTS` | PodDisruptionBudget → Pod | `spec.selector` vs. Pod labels | `label-selector` | derived |
| `RUNS_ON` | Pod → Node | `spec.nodeName` | `nodeName` | exact |

`…` is the Pod spec path of the source: `spec` for a Pod, `spec.template.spec` for
Deployment, ReplicaSet, StatefulSet, DaemonSet, Job and ReplicationController,
`spec.jobTemplate.spec.template.spec` for CronJob. Init containers and containers are
both scanned.

## Where references are attached

Reference edges (`REFERENCES`, `RUNS_AS`, `MOUNTS`) are attached **once, to the
top-level template owner**, not to every Pod. A Pod or ReplicaSet whose controller is a
Deployment, ReplicaSet, StatefulSet, DaemonSet, Job, CronJob or ReplicationController
carries no reference edges of its own. Pods owned by anything else (an operator CRD, or
no owner) get their own. `RUNS_ON` is attached to every Pod.

This keeps edge counts proportional to workloads, not replicas. The cost: during a
rollout, Pods of an older ReplicaSet may still use references the template no longer has.

## Edge state

| State | Set when |
|---|---|
| `resolved` | The target object exists. |
| `dangling` | The target's kind was collected in the target's namespace and the object is not there. For `OWNS`, also when an object with the owner's name exists but has a different UID (the owner was recreated). |
| `not-permitted` | A Gateway API reference crosses namespaces and no `ReferenceGrant` in the target namespace allows it (`from` group/kind/namespace of the source, `to` group/kind and optional name). Attr `reason` explains. |
| `forbidden` | Listing the target's kind returned HTTP 403. |
| `unknown` | The target's kind was not collected (e.g. Secrets without `--secrets=metadata`, a kind absent from manifest files), or the target namespace is outside the scanned scope. |

`check` reports `dangling` (except when every piece of evidence is `optional: true`) and
`not-permitted`. `forbidden` and `unknown` are counted as *unverified*.

`HTTPRoute.parentRefs` across namespaces are **not** checked against ReferenceGrant: that
attachment is governed by the Gateway's `allowedRoutes`, which is not modeled yet.

## Synthetic nodes

A reference to an object that is not in the graph creates a node with
`synthetic: true` so the edge has an endpoint. The UI draws it dashed and labels it with
why it is missing. Synthetic nodes are never counted as resources.

## Not modeled yet

NetworkPolicy, RBAC (RoleBinding → Role/ClusterRole), Gateway API routes other than
HTTPRoute, Helm/Argo CD/Flux grouping, service-mesh and CNI adapters (`inferred`
confidence is reserved for those).
