# Web UI

```sh
kubectl topo-impact serve -n production --open
```

![Impact analysis in the web UI](images/impact.jpg)

Screenshots use the fictional demo cluster in [`examples/demo`](../examples/demo): try it with `kubectl topo-impact serve -f examples/demo/`.

The UI is one HTML file embedded in the binary (`pkg/web/index.html`): no npm build, no
CDN, no external fonts. The same page powers `-o html`, an offline snapshot.

## Layout

| Area | Contents |
|---|---|
| Header | 🌌 Universe button, namespace switcher (also lists *Universe*), search, scan time, problems button, **Rescan**, EN/한국어, light/dark theme |
| KPI strip | Health donut (Healthy / Progressing / Degraded), Pods ready, problems (with unverified count), top relations, composition by category |
| Left | Kind filters with counts, view toggles, legend |
| Canvas | The graph, laid out in lanes so traffic reads left to right: classes → gateways → routes → services → workloads → controllers → pods → config & storage → infra |
| Right | Details for the selection, impact results, or the problem list |

## Universe → galaxy → solar system

`serve` opens on the **Universe**: the whole cluster at once.

| Kubernetes | In the UI |
|---|---|
| Cluster | The universe. Cluster Nodes are the stars of the *cluster core* in the middle; hovering a galaxy shows which Nodes its Pods run on. |
| Namespace | A slowly rotating spiral **galaxy**. Size follows the number of resources; colour is health (blue healthy, amber Pods not ready or degraded, red when `check` finds problems). The label shows apps and ready Pods. |
| Cross-namespace reference | A glowing route between two galaxies, with particles travelling along it. |
| Application | A **solar system** inside the galaxy (see below). |
| Resource | A Kubernetes-style heptagon badge. |

Click a galaxy (or a row in the right panel) to fly into it; **Esc** or the 🌌 button flies back out. The KPI strip and right panel switch to cluster-wide figures in the universe: galaxies by health, Pods ready, problems, largest namespaces, Nodes. The namespace picker also lists *Universe (all namespaces)*. The universe is scanned once with all namespaces; entering a galaxy reuses that scan.

## Two views inside a galaxy

| View | Use it for |
|---|---|
| **Systems** (default) | Seeing the namespace at a glance, in a starfield. Each application is a **solar system**: its lead workload is the sun, its Services, controllers, Pods and config orbit around it (one orbit up to 8 members, two above), ordered by role. Systems are packed across the galaxy with gaps between them; relations between two systems are bundled into one glowing line, and links to shared resources (Nodes, classes, ConfigMaps used by many workloads, which sit on an outer ring) appear only on hover or selection. A system with a failing member glows red and shows `⚠ ready/total`. Resources are drawn as Kubernetes-style heptagon badges with the kind abbreviation (`deploy`, `svc`, `pod`, `cm`…), a readiness ring and a Pod count. Names are placed greedily by priority so they never overlap: system names always, lead workloads from medium zoom, everything else as you zoom in. Drag any resource to move its whole system. |
| **Flow** | Reading structure precisely. Fixed lanes left to right: classes → gateways → routes → services → workloads → controllers → pods → config & storage → infra. |

Switch with the *Systems / Flow* toggle at the bottom right of the canvas; the choice is remembered.

## Reading the graph (Flow view)

- **Card**: category color (network, workloads, pods, config, storage, infra), kind
  abbreviation, kind and status reason (`Deployment · 2/2 ready`), name.
- **Status dot**: green healthy, amber progressing, red degraded (pulses). No dot means
  the kind has no status.
- **Red `!` badge**: the resource has a problem from `check`.
- **Edges**: animated dashed lines are the request path (`ROUTES_TO`, `ATTACHES_TO`,
  `SELECTS`, `TARGETS`, `HAS_ENDPOINTS`); solid lines are other references; red dashed
  are broken; dotted are unverified.
- **Dashed card**: synthetic node, known only from a reference; its line says why
  (missing, unverified, no permission).
- **`Pods ×N`**: Pods grouped by owner, one dot per Pod (green ready, red not ready).
  Double-click or *Show individual Pods* to expand.
- **Readiness bar**: workloads show ready/desired replicas as a bar under the name.
- **Lanes**: each lane is a tinted band; its title and count stay pinned at the top of
  the canvas at any zoom. Kinds topo-impact does not model (CRDs such as `Prometheus`,
  usually operators that own workloads) get their own *Operators · CRD* lane.
- **Light pulses** travel along request paths; during impact analysis they turn red
  along the blast radius. Disabled with `prefers-reduced-motion`.
- **Overview mode**: when zoomed out, cards turn into solid category-colored blocks with
  large names; degraded resources and resources with problems glow red.

EndpointSlices and scaled-to-zero ReplicaSets are hidden by default (toggles on the left).

## Interactions

| Action | Result |
|---|---|
| Hover a resource | Shows a card (kind, namespace, status, relation counts, problems) and highlights its neighbors, readable at any zoom. |
| Minimap (bottom left) | Shows the whole graph and the current viewport; click or drag to move there. |
| Click a resource | Highlights its neighbors and labels the connecting edges; the panel lists outgoing and incoming relations with every evidence `fieldPath`. |
| Double-click | Focus: show only resources within *depth* hops; adjust depth and direction in the bar at the top. |
| *What if… Deleted / Changed / Unavailable* | Runs impact analysis, frames the affected area, colors resources by severity, animates the impact path, and lists findings, *Not analyzed* and limits. |
| Click a link in the panel | Jumps to that resource (unhides its kind if needed). |
| Problems button | Lists every problem from `check`. |
| Rescan | Lists the namespace from the cluster again. |
| Live dot (next to the scan time) | Green and pulsing: the view updates by itself when the cluster changes, keeping selection, view and impact panel. Grey: no `watch` permission, use **Rescan**. |

### Keyboard

| Key | Action |
|---|---|
| `/` | Search (Enter jumps to the first match) |
| `Esc` | Close impact → close problems → clear selection → leave focus → back to the Universe (`serve`) |
| `F` | Fit to screen |

The view auto-fits until you zoom or pan; scroll to zoom, drag to pan.

## Language and theme

EN/한국어 switches all UI text immediately; in `serve` mode, problem messages and impact
reasons are fetched again in the new language. The default comes from `--lang` and the
choice is remembered in the browser. Dark is the default theme; the choice is remembered.

## HTTP API

All endpoints are `GET`, JSON, and read-only. They only answer requests whose `Host`
(and `Origin`, if present) is loopback, and refuse requests a browser marks as coming
from another site (`Sec-Fetch-Site`); only following a link to the page itself is allowed.

| Endpoint | Parameters | Returns |
|---|---|---|
| `/` | – | The page |
| `/api/v1/namespaces` | – | `["default", …]`. Falls back to the default namespace if listing is denied. |
| `/api/v1/graph` | `namespace`, `lang`, `refresh=1` | `{ "graph": Graph, "check": CheckResult }`. Cut from the universe scan when it listed every kind, otherwise listed for that namespace; cached until `refresh=1`. |
| `/api/v1/universe` | `lang`, `refresh=1` | `{ galaxies: [{namespace, objects, systems, pods, podsReady, degraded, problems, kinds}], bridges: [{from, to, count, relations}], stars: [{name, pods: {namespace: n}}], problems, unverified, warnings, generatedAt }`. Whole-cluster scan, cached until `refresh=1`. |
| `/api/v1/impact` | `namespace`, `id` (NodeID), `action`, `lang`, `depth` | `ImpactResult` |

Shapes are the same as the CLI JSON output ([cli.md](cli.md#json-shapes)).

## Offline HTML (`-o html`)

Contains the graph and the `check` result inline; opens from disk with no server.
Namespace switching filters client-side. Impact analysis is disabled (it needs
`serve`). The file contains your cluster's structure: treat it as internal.
