# Architecture

topo-impact is one Go binary. It reads Kubernetes objects (from a cluster or from
manifest files), turns them into a graph where every edge carries the field it came
from, and answers three questions on that graph: *how is this connected*, *what breaks
if this changes*, and *which references are broken*. The CLI and the web UI share
the same core.

![Universe view](images/universe.jpg)

![A namespace as solar systems](images/galaxy.jpg)

## Components

```mermaid
flowchart BT
    API["Kubernetes API<br/>get · list only"]
    FILES["Manifest files<br/>-f PATH"]
    subgraph BIN["topo-impact (single binary)"]
        SRC["pkg/source<br/>Cluster(): list once per kind<br/>Files(): YAML/JSON decode"]
        BUILD["pkg/topo · Build<br/>nodes, status normalization"]
        RES["pkg/topo · resolvers<br/>one per relation family<br/>evidence + confidence + state"]
        G[("Graph<br/>byID · in · out · byUID · ofKind")]
        IMP["pkg/topo · Impact<br/>rule per (relation, direction, action)"]
        CHK["pkg/topo · Check<br/>broken refs, empty Services"]
        EXP["pkg/topo · export<br/>JSON · DOT · Mermaid"]
        WEB["pkg/web<br/>HTTP API + embedded UI<br/>offline HTML"]
        CLI["cmd/kubectl-topo_impact<br/>scan · graph · impact · check · serve"]
    end
    BROWSER["Browser"]
    TERM["Terminal / CI"]

    API --> SRC
    FILES --> SRC
    SRC --> BUILD --> RES --> G
    G --> IMP
    G --> CHK
    G --> EXP
    IMP --> WEB
    CHK --> WEB
    G --> WEB
    IMP --> CLI
    CHK --> CLI
    EXP --> CLI
    WEB --> CLI
    CLI --> TERM
    WEB --> BROWSER
```

| Package | Responsibility | Depends on |
|---|---|---|
| `pkg/topo` | Graph model, resolvers, impact analysis, check, exports, message catalog (en/ko). No network, no client-go clients. | `k8s.io/api`, `k8s.io/apimachinery` |
| `pkg/source` | Loads objects. `Cluster` lists each supported kind once (dynamic + metadata clients); `Files` decodes manifests. Reports what was collected, forbidden or skipped. | `client-go`, `pkg/topo` |
| `pkg/web` | `Server` (HTTP API, local-only guard) and `WriteHTML` (self-contained offline viewer). The UI is one embedded `index.html` with no external assets. | `pkg/topo` |
| `cmd/kubectl-topo_impact` | Flags, language selection, command dispatch, text formatting. | all of the above |

`pkg/topo` is the library boundary: anything that can produce `[]*unstructured.Unstructured`
can use it, and it never talks to a cluster.

## Data flow

1. **Collect.** `source.Cluster` resolves the kubeconfig, then lists each kind with
   pagination (500 per page). ConfigMaps, Nodes, IngressClasses, StorageClasses and
   (opt-in) Secrets are fetched as `PartialObjectMetadata`, so their bodies never
   reach the process. `managedFields` is dropped. A `403` marks the kind *forbidden*;
   a `404` (API group not served, e.g. no Gateway API) skips it with a warning.
2. **Build.** `topo.Build` creates a node per object. Against a live cluster (or a
   `kubectl get -o yaml` snapshot that includes `status`) it
   normalizes status to `Healthy | Progressing | Degraded | Unknown` (Pods: phase,
   readiness, waiting reason; workloads: ready vs. desired replicas).
3. **Resolve.** Each resolver reads one object and emits the edges whose evidence
   lives in that object. A reference to an object that is not in the graph creates a
   *synthetic* node, and the edge state says why it is missing (see below).
4. **Use.** `Impact`, `Check`, `Subgraph`, `InNamespace` and the exporters read the
   graph. Views (`Subgraph`, `InNamespace`) share the full graph's indices, so impact
   analysis on a namespace view still sees cross-namespace dependents.

## Graph model

```text
NodeID  = "<group>/<Kind>/<namespace>/<name>"      core group → "core", cluster scope → "_"
Node    = id, uid, group, kind, namespace, name, status, reason, labels, summary, synthetic
Edge    = source, target, relation, confidence, state, evidence[], attrs
Evidence= type, fieldPath, detail
```

The ID includes the API group so a CRD kind can never collide with a built-in kind of
the same name. JSON output carries `schemaVersion: v1alpha1`; that is the
compatibility contract for scripts.

### Confidence and state

| Field | Value | Meaning |
|---|---|---|
| confidence | `exact` | Named by name or UID in a field |
| confidence | `derived` | Computed from a label selector or a naming rule |
| confidence | `inferred` | Reserved for heuristic adapters; not produced today |
| state | `resolved` | Target exists |
| state | `dangling` | Target kind was collected in scope and the object is missing |
| state | `not-permitted` | Cross-namespace Gateway API reference with no matching ReferenceGrant |
| state | `forbidden` | No RBAC permission to list the target kind |
| state | `unknown` | Target kind or namespace was not collected (e.g. Secrets without `--secrets=metadata`, a kind absent from manifest files) |

Separating *missing* from *could not see* is what keeps `check` honest: only
`dangling` and `not-permitted` are reported as problems; `forbidden` and `unknown` are
counted as *unverified*.

The full relation catalogue is in [relations.md](relations.md).

## Execution modes

| Mode | Collection | Scope | Output |
|---|---|---|---|
| `scan`, `graph`, `impact`, `check` | list once, then exit | `-n NS` (default: kubeconfig namespace) or `-A` | stdout / `--output FILE` |
| `serve` | one all-namespace list for the universe, reused for each namespace; cached until **Rescan** or a watched change (falls back to a per-namespace list when cluster-wide listing is denied) | whole cluster, then one namespace at a time | HTTP on `127.0.0.1` |
| `-f PATH` (any command) | decode files once | namespaces found in the files | same as above |
| `-o html` | as the command | as the command | one offline HTML file |

A namespace view keeps the objects of that namespace plus their direct neighbours: the
cluster-scoped objects (Nodes, PVs, classes) and objects in other namespaces that something
in the namespace points at, or that point into it.

## Web UI

The server exposes five read-only endpoints (see [web-ui.md](web-ui.md)) and serves a
single HTML page that lays everything out in the browser at three levels:

- **Universe**: one galaxy per namespace, packed around a core of cluster Nodes
  (`/api/v1/universe`, built by `topo.BuildUniverse`).
- **Systems** (default inside a namespace): each application is a solar system, the lead
  workload at the centre and its members on one or two orbits, packed with gaps; links
  between systems are bundled and names are placed so they never overlap.
- **Flow**: the lane layout below.

Flow view details:

- **Lanes** are fixed by kind so traffic reads left to right:
  classes → gateways → routes → services → workloads → controllers → pods →
  config/storage → infra.
- The tallest lane is stacked evenly; every other lane is placed outward from it, each
  node at the mean height of its already-placed neighbors, then nudged down to avoid
  overlap. Short lanes (one Gateway, two routes) line up with what they connect to.
- Pods are grouped per owner by default (`Pods ×N · r/N ready`), EndpointSlices and
  scaled-to-zero ReplicaSets are hidden by default; both are toggles.

## Design decisions

| Area | Original plan | Implemented | Why |
|---|---|---|---|
| Collection | informer + SSE incremental updates | list per scan; metadata watches only signal a change (SSE), which drops the cache and the page rescans | One scan path for Rescan and live updates, so a live view can never disagree with a fresh scan; no object cache to keep consistent. Cost: a full list per burst of changes (gathered for 2 s). |
| UI stack | React + React Flow + elkjs | one embedded HTML file, SVG, built-in lane layout | No npm build, no CDN, works offline and inside the binary. |
| Resolver interface | `Requires()` + `Resolve()` | a list of resolver functions | Permission handling moved to collection: a missing kind turns into `forbidden`/`unknown` edge states instead of disabling a resolver. |
| Impact depth | hops, default 4 | non-ownership hops, default 4 | Deployment → ReplicaSet → Pod costs nothing, so Ingress is reachable at the default depth. |
| Unmodeled dependents | silently not propagated | listed as **Not analyzed** | "No impact" must never mean "no rule". |
| CLI flags | cli-runtime | standard `flag` with kubectl-compatible names | Smaller binary; `--as` and other impersonation flags are not supported yet. |
| Event timeline | P0 | not implemented | `kubectl events --for` covers it. |
| Helm / in-cluster deployment | MVP | Helm chart, access via `kubectl port-forward` only | No login in the UI yet, so the Pod keeps the loopback-only server and the chart adds no Service or Ingress. |

## Performance (measured)

Against a 1.35 cluster with 29 namespaces, 226 Pods and 1,189 objects:

| Measurement | Result |
|---|---|
| `scan -A` wall time | 2.5 s |
| `scan -A` peak RSS | 87 MB |
| Graph size | 1,189 nodes, 1,714 edges |

## Known limits

- Only **declared** configuration is analyzed. Calls made through cluster DNS, or
  applications reading ConfigMaps through the API, are invisible. Every impact result
  says so.
- References are taken from Pod **templates** of top-level workloads. During a rollout,
  an old ReplicaSet may still run Pods with different references; injected sidecar
  volumes are not seen.
- Plain manifests have no Pods, so `Service → Pod` selection (and therefore
  workload → Service impact) is not computed; impact results say so. Snapshots that
  include `status` are treated as live and get the full analysis.
- Gateway API: `HTTPRoute` only (no GRPCRoute/TCPRoute yet).
