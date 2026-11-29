<div align="center">

<img src="docs/images/logo.svg" width="88" alt="topo-impact logo">

# topo-impact

**See why your Kubernetes resources are connected, and what breaks before you change them.**

[![Go](https://img.shields.io/badge/Go-1.27.4+-00ADD8?logo=go&logoColor=white)](go.mod)
[![Kubernetes](https://img.shields.io/badge/Kubernetes-tested%201.35-326CE5?logo=kubernetes&logoColor=white)](docs/architecture.md#performance-measured)
[![Status](https://img.shields.io/badge/status-alpha-orange)](#roadmap)
[![CI](https://github.com/spro1/kubectl-topo-impact/actions/workflows/ci.yml/badge.svg)](.github/workflows/ci.yml)
[![Read-only](https://img.shields.io/badge/cluster%20access-read--only-2ea44f)](docs/security.md)
[![i18n](https://img.shields.io/badge/lang-English%20%7C%20%ED%95%9C%EA%B5%AD%EC%96%B4-8A2BE2)](README.ko.md)

[Features](#features) ·
[Install](#installation) ·
[Quick start](#quick-start) ·
[Usage](#usage-guide) ·
[Docs](#documentation) ·
[한국어](README.ko.md)

<img src="docs/images/universe.jpg" alt="topo-impact: the cluster as a universe of namespace galaxies" width="100%">

</div>

---

## Why topo-impact?

Plenty of tools draw a graph of Kubernetes resources. When you are about to delete a
ConfigMap or drain a node, though, a picture is not enough. You need to know **which
field** creates each link, **what will actually break**, and **what the tool could not
see**.

topo-impact answers those questions from the terminal, from CI, or from a local web dashboard.

## Features

| | |
|---|---|
| 🔎 **Evidence on every edge** | Each relationship records the exact field it came from (`spec.template.spec.containers[0].envFrom[0].configMapRef`), whether it is exact or selector-derived, and whether the target exists. |
| 💥 **Impact analysis** | *What if this is deleted / changed / unavailable?* Affected resources with severity (outage, degraded, action required, info), the reason, and the path. Service endpoint quorum, PDB budgets and PV reclaim policies are taken into account. |
| 🩺 **Broken-reference check** | Missing ConfigMaps, Secrets, Services, IngressClasses, ServiceAccounts; Gateway API references without a ReferenceGrant; Services with no ready endpoints. Non-zero exit for CI. |
| 📄 **Works on manifests** | Point `-f` at YAML before it is applied; no cluster required. |
| 🌌 **Your cluster as a universe** | Opens on the whole cluster: every namespace is a rotating galaxy sized by resources and coloured by health, cross-namespace references are routes between galaxies, cluster Nodes form the core. Click a galaxy to fly in. |
| 🖥️ **Monitoring-style dashboard** | KPI strip, a **Universe** of namespace galaxies, a starfield **Systems** view where each application is a solar system of Kubernetes-style heptagon badges, failing apps glow red, names never overlap, and particles travel along request paths, a precise **Flow** (lane) view, hover cards, minimap, readiness rings, one-click impact with blast-radius framing, dark and light themes. Offline single-file HTML export. |
| 🔐 **Safe by default** | Read-only, loopback-only server, no telemetry, no CDN, and **no Secret access required**. Kinds you cannot read show as *forbidden*, not broken. |
| 🌐 **English / 한국어** | CLI, messages and UI in both languages; machine-readable codes stay stable. |
| 📦 **One static binary** | ~26 MB, no CGO, UI embedded. Works as a kubectl plugin. |

### What it understands

Ownership (any kind) · Service → Pod (selector) · Service → EndpointSlice → Pod ·
Ingress → Service / TLS Secret / IngressClass · Gateway API (GatewayClass, Gateway,
HTTPRoute, ReferenceGrant) · ConfigMap / Secret / ServiceAccount references (env,
envFrom, volumes, projected, imagePullSecrets) · PVC → PV → StorageClass · StatefulSet
claims · HPA → workload · PDB → Pod · Pod → Node.
→ [Full relation catalogue](docs/relations.md)

## Installation

### Requirements

- Go **1.27.4+** to build (older Go downloads 1.27.4 automatically; it carries security fixes)
- `kubectl` access to a cluster (or just manifest files)
- Read access to the kinds above; see [Permissions](#permissions)

### With krew

The plugin is served from this repository's own [krew index](https://krew.sigs.k8s.io/docs/user-guide/custom-indexes/)
([`plugins/topo-impact.yaml`](plugins/topo-impact.yaml), updated by every release):

```sh
kubectl krew index add topo-impact https://github.com/spro1/kubectl-topo-impact.git
kubectl krew install topo-impact/topo-impact
kubectl topo-impact version
# later: kubectl krew upgrade
```

### Option 1: download a binary (no Go needed)

Pick your OS (`darwin`, `linux`) and architecture (`amd64`, `arm64`) from the
[latest release](https://github.com/spro1/kubectl-topo-impact/releases/latest):

```sh
VERSION=0.3.1 OS=darwin ARCH=arm64
curl -fsSLO https://github.com/spro1/kubectl-topo-impact/releases/download/v$VERSION/kubectl-topo_impact_${VERSION}_${OS}_${ARCH}.tar.gz
tar -xzf kubectl-topo_impact_${VERSION}_${OS}_${ARCH}.tar.gz
sudo install kubectl-topo_impact_${VERSION}_${OS}_${ARCH}/kubectl-topo_impact /usr/local/bin/
kubectl topo-impact version
```

Windows: download the `windows_amd64.zip` archive and put `kubectl-topo_impact.exe` on your `PATH`.
Every archive is listed in `checksums.txt` (SHA-256).

### Option 2: build from source

```sh
git clone https://github.com/spro1/kubectl-topo-impact.git
cd kubectl-topo-impact
make install                 # builds bin/kubectl-topo_impact and installs to /usr/local/bin
# or: make install PREFIX=$HOME/.local
```

### Option 3: `go install`

```sh
go install github.com/spro1/kubectl-topo-impact/cmd/kubectl-topo_impact@latest
```

### Option 4: in the cluster with Helm

```sh
helm install topo-impact oci://ghcr.io/spro1/charts/topo-impact -n kube-topology-viewer --create-namespace
kubectl -n kube-topology-viewer port-forward deploy/topo-impact 7070
# open http://127.0.0.1:7070
```

The chart runs one read-only Pod (distroless, non-root, read-only root filesystem) with its own
ServiceAccount and the read-only ClusterRole. The UI has no login, so it listens on 127.0.0.1
inside the Pod and there is no Service or Ingress: only people allowed to `port-forward` in that
namespace can open it. Values: [`deploy/helm/topo-impact`](deploy/helm/topo-impact/README.md).
Images and charts are published to GHCR when a `v*` tag is pushed.

### Option 5: inside Headlamp

The [Headlamp plugin](headlamp-plugin/README.md) adds impact analysis to every resource page
and a list of broken references to [Headlamp](https://headlamp.dev). It runs the same analysis
in the browser, with your own permissions. Install it from Headlamp's **Plugin Catalog**
(*topo-impact*).

### Use it as a kubectl plugin

Any executable named `kubectl-topo_impact` on your `PATH` becomes `kubectl topo-impact`:

```sh
kubectl plugin list | grep topo     # → /usr/local/bin/kubectl-topo_impact
kubectl topo-impact version
```

<details>
<summary><b>Uninstall</b></summary>

```sh
make uninstall          # or: rm "$(command -v kubectl-topo_impact)"
kubectl krew uninstall topo-impact   # if installed with krew
```
</details>

## Quick start

```sh
# 0. No cluster at hand? Explore the fictional demo cluster
kubectl topo-impact serve -f examples/demo/ --open

# 1. Open the dashboard: the whole cluster as a universe → http://127.0.0.1:7070
kubectl topo-impact serve -n production --open

# 2. Ask what happens before you change something
kubectl topo-impact impact configmap/api-config -n production --action change

# 3. Find broken references (exit code 1 if any)
kubectl topo-impact check -A
```

## Usage guide

### Explore in the browser

```sh
kubectl topo-impact serve -n production --open        # --port 8080 to change the port
```

Click a resource to see its relations and their evidence; double-click to focus;
press **What if… Deleted / Changed / Unavailable** to see the blast radius. `/` searches,
`F` fits, `Esc` steps back. Details: [docs/web-ui.md](docs/web-ui.md).

### Impact analysis

```sh
kubectl topo-impact impact deploy/api -n production --action delete
kubectl topo-impact impact node/worker-1 --action unavailable
kubectl topo-impact impact secret/db-credentials -n production --action change -o json
```

```text
$ kubectl topo-impact impact deploy/api -n production --action delete
Target  Deployment production/api  (delete)

Direct impact
  INFO             ReplicaSet/api-7d
                   deleted by cascade

Indirect impact
  INFO             ReplicaSet/api-7d -> Pod/api-7d-a
                   deleted by cascade
  INFO             ReplicaSet/api-7d -> Pod/api-7d-b
                   deleted by cascade
  OUTAGE           ReplicaSet/api-7d -> Pod/api-7d-a -> Service/api
                   no ready endpoints left (0/2)
  DEGRADED         ReplicaSet/api-7d -> Pod/api-7d-a -> PodDisruptionBudget/api-pdb
                   2 Pods affected but the PDB allows 1 disruptions: drains and evictions are blocked
  OUTAGE           ReplicaSet/api-7d -> Pod/api-7d-a -> Service/api -> Ingress/api
                   requests routed to this backend fail
  DEGRADED         ReplicaSet/api-7d -> Pod/api-7d-a -> Service/api -> HTTPRoute/web
                   requests routed to this backend fail; 2 other backend(s) unaffected

Limits
  Declared configuration only: clients that reach this through cluster DNS or read it through the API are not visible.
```

<sub>Output from the test fixture <code>pkg/topo/testdata/fixture.yaml</code>.</sub>

Dependents that no rule covers are listed under **Not analyzed**, never silently
treated as safe. Rules and severities: [docs/impact-analysis.md](docs/impact-analysis.md).

### Check for broken references

```sh
kubectl topo-impact check -n production
kubectl topo-impact check -A --secrets=metadata     # also verify that referenced Secrets exist
kubectl topo-impact check -f ./k8s/                 # manifests, before kubectl apply
```

```text
DANGLING       Deployment/production/worker  REFERENCES ConfigMap/missing-config is missing  [spec.template.spec.volumes[1].configMap]
NOT-PERMITTED  HTTPRoute/production/web  ROUTES_TO Service/shared: no ReferenceGrant in shared allows this reference  [spec.rules[0].backendRefs[1]]
NO-BACKENDS    Service/production/orphan  selector matches no Pods  [spec.selector]
3 problem(s), 4 reference(s) not verified (no permission or not collected)
```

In CI:

```yaml
- name: Check Kubernetes manifests
  run: kubectl-topo_impact check -f deploy/
```

### Export

```sh
kubectl topo-impact scan -n production -o json   > topo.json      # stable schema v1alpha1
kubectl topo-impact scan -n production -o mermaid                  # paste into Markdown
kubectl topo-impact graph deploy/api -n production --depth 2 -o dot | dot -Tsvg > api.svg
kubectl topo-impact scan -n production -o html --output topo.html # offline dashboard, one file
```

### Language

```sh
kubectl topo-impact check --lang ko
export KUBECTL_TOPO_LANG=ko         # default for every command
```

The dashboard has an EN / 한국어 switch. Codes (`OUTAGE`, `DANGLING`), relation names and JSON
keys stay English in every language.

### Command reference

| Command | Description |
|---|---|
| `serve [--port 7070] [--open]` | Web dashboard on 127.0.0.1 |
| `scan [-o json\|dot\|mermaid\|html]` | Whole graph |
| `graph KIND/NAME [--depth N] [--direction up\|down\|both]` | Neighborhood of one resource |
| `impact KIND/NAME [--action delete\|change\|unavailable] [--depth N]` | Impact analysis |
| `check [-o text\|json]` | Broken references; exit 1 on problems |
| `version` | Print version |

| Flag | Description |
|---|---|
| `-n`, `--namespace` / `-A` | Namespace scope (default: kubeconfig namespace) |
| `--kubeconfig`, `--context` | Cluster selection, as in kubectl |
| `-f PATH` | Read manifests (file or directory, repeatable) instead of a cluster |
| `--secrets none\|metadata` | Verify Secret references using metadata only (needs `list secrets`) |
| `--lang en\|ko` | Output language (or `KUBECTL_TOPO_LANG`) |
| `-o`, `--output FILE` | Output format, output file |

Exit codes: `0` ok · `1` `check` found problems · `2` usage or connection error.
Full reference: [docs/cli.md](docs/cli.md).

## Permissions

topo-impact only reads (`list`, plus `watch` for live updates in `serve`), and works with
partial access: kinds it cannot list are skipped and shown as *forbidden*.

To run it under a dedicated, read-only identity:

```sh
kubectl create namespace kube-topology-viewer
kubectl create serviceaccount kube-topology-viewer -n kube-topology-viewer
kubectl apply -f deploy/rbac/clusterrole-readonly.yaml      # ClusterRole + binding, no Secrets

# short-lived kubeconfig user for that ServiceAccount
TOKEN=$(kubectl create token kube-topology-viewer -n kube-topology-viewer --duration=8h)
kubectl config set-credentials topo-readonly --token="$TOKEN"
kubectl config set-context topo-readonly --cluster="$(kubectl config view --minify -o jsonpath='{.clusters[0].name}')" --user=topo-readonly
kubectl topo-impact check -A --context topo-readonly
```

Optional: [`clusterrole-secrets-metadata.yaml`](deploy/rbac/clusterrole-secrets-metadata.yaml)
enables `--secrets=metadata`. The process receives Secret metadata only, but RBAC cannot
enforce that, so read [docs/security.md](docs/security.md) first.

## How it works

```mermaid
flowchart LR
    K[Kubernetes API<br/>or manifest files] -->|list once| C[Collector]
    C --> R[Resolvers<br/>evidence · confidence · state]
    R --> G[(Graph)]
    G --> I[Impact engine]
    G --> X[Check]
    G --> E[JSON · DOT · Mermaid · HTML]
    I & X & G --> W[Web dashboard<br/>127.0.0.1]
    I & X & E --> T[CLI / CI]
```

Every edge has a **state**: `resolved`, `dangling` (target missing), `not-permitted`
(no ReferenceGrant), `forbidden` (no RBAC), or `unknown` (not collected). Only the
first two are problems, which keeps `check` honest when permissions are partial.
More: [docs/architecture.md](docs/architecture.md).

## Comparison

|  | topo-impact | Headlamp | KubeView | kubectl tree |
|---|:-:|:-:|:-:|:-:|
| Relationship graph | ✅ | ✅ | ✅ | ownership only |
| Field-level evidence per edge | ✅ | – | – | – |
| Impact analysis | ✅ | – | – | – |
| Broken-reference check + exit code | ✅ | – | – | – |
| Works on manifests (no cluster) | ✅ | – | – | – |
| Runs without Secret access | ✅ | depends on role | needs Secrets | ✅ |
| Resource editing | – | ✅ | – | – |

topo-impact is not a general-purpose dashboard. Pair it with one.

## Limits

- Built from **declared** configuration. Service-to-service calls by DNS name and
  applications reading ConfigMaps via the API are not visible; every impact result
  says so.
- References are read from Pod templates; Pods of an older ReplicaSet mid-rollout and
  webhook-injected volumes are not seen.
- Live updates rescan the whole view after each burst of changes (no incremental diff); on very
  busy clusters the view refreshes every few seconds.

## Roadmap

- [x] Evidence-backed graph for core, networking, Gateway API and storage kinds
- [x] Impact analysis (delete / change / unavailable) and `check`
- [x] Web dashboard (universe → namespace galaxies → app solar systems), offline HTML, English / Korean
- [x] Live updates (metadata watches + server-sent events)
- [ ] NetworkPolicy and RBAC relations
- [ ] Helm, Argo CD and Flux grouping
- [x] Container image and Helm chart (port-forward access)
- [x] krew distribution (custom index)
- [ ] Authenticated in-cluster access (OIDC proxy)
- [ ] Service-mesh / CNI adapters for observed traffic

## Documentation

| | |
|---|---|
| [Architecture](docs/architecture.md) | Components, data flow, graph model, design decisions, performance |
| [Relations](docs/relations.md) | Every relation, its evidence field and confidence, edge states |
| [Impact analysis](docs/impact-analysis.md) | Actions, severities, rules, algorithm, limits |
| [CLI reference](docs/cli.md) | Commands, flags, output formats, JSON shapes, exit codes |
| [Web UI](docs/web-ui.md) | Dashboard features, shortcuts, HTTP API |
| [Security](docs/security.md) | RBAC, Secrets, network exposure, exported data |
| [Development](docs/development.md) | Build, test, adding relations and translations |

## FAQ

<details>
<summary><b>Does it change anything in my cluster?</b></summary>

No. It only issues list requests, identified by the User-Agent
`kube-topology-viewer/<version>`. The recommended role has no write verbs.
</details>

<details>
<summary><b>Why are my Secret references "unverified"?</b></summary>

By default topo-impact does not read Secrets at all. Use `--secrets=metadata` with the
optional role to verify that they exist. Secret data is never requested.
</details>

<details>
<summary><b>The graph is huge. How do I find things?</b></summary>

Press `/` and type a name, or double-click a resource to focus on it and its neighbors.
Pods are grouped per owner, and EndpointSlices and idle ReplicaSets are hidden by default.
</details>

<details>
<summary><b>Can I expose the dashboard to my team?</b></summary>

Install the Helm chart: everyone with `port-forward` rights in its namespace can open it,
with the chart's read-only identity. Exposing it beyond that needs an authenticating proxy
(roadmap). For people without cluster access, share an offline snapshot with `-o html`.
</details>

## Contributing

```sh
make test      # go vet + unit tests
make lint      # gofmt check
make vuln      # govulncheck: source and built binary must have no known vulnerabilities
```

Adding a relation or a translation is a small, well-defined change; see
[docs/development.md](docs/development.md). Please keep tests and docs in the same pull
request as the behavior change.

## Security

Please report vulnerabilities privately as described in [SECURITY.md](SECURITY.md), not in a
public issue. See [docs/security.md](docs/security.md) for the threat model.

## License

[Apache License 2.0](LICENSE).
