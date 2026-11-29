# CLI reference

The binary is `kubectl-topo_impact`; on `PATH` it is also `kubectl topo-impact`. Flags may come before
or after the positional argument (`impact cm/x -n prod` and `impact -n prod cm/x` are the
same).

## Commands

### `serve`

```sh
kubectl topo-impact serve [-n NS] [--port 7070] [--open]
```

Starts the web UI on `127.0.0.1:PORT` (never on other interfaces). `--port 0` picks a
free port. `--open` launches the default browser. The page opens on the universe: one scan of all
namespaces, reused when you enter a namespace and cached until **Rescan**. Against a cluster
the page updates by itself: changes to the objects in view (watched, metadata only) trigger a
quiet rescan that keeps your selection, view and open impact analysis. That needs `watch`
permission; without it the dot next to the scan time is grey and **Rescan** is the way. `-n` only sets
the default namespace. If your account cannot list across the cluster, each namespace is
scanned on its own and the page opens on your namespace. With `-f`, the files are read once and each namespace
is a view of the same graph. Stop with Ctrl+C. See [web-ui.md](web-ui.md).

### `scan`

```sh
kubectl topo-impact scan [-n NS | -A] [-o json|dot|mermaid|html] [--output FILE]
```

Outputs the whole graph. With one namespace, cluster-scoped objects are kept only when
something in the namespace references them.

### `graph`

```sh
kubectl topo-impact graph KIND/NAME [--depth 2] [--direction up|down|both] [-o json|dot|mermaid|html]
```

Neighborhood of one resource. `down` follows outgoing edges (Deployment → ReplicaSet →
Pod), `up` incoming ones, `both` (default) either.

### `impact`

```sh
kubectl topo-impact impact KIND/NAME [--action delete|change|unavailable] [--depth 4] [-o text|json]
```

Default action `delete`. See [impact-analysis.md](impact-analysis.md).

### `check`

```sh
kubectl topo-impact check [-n NS | -A] [-o text|json]
```

Reports `dangling` references (not when every reference is `optional`), `owner-missing`,
`not-permitted` (ReferenceGrant), and, against a live cluster, Services whose selector
matches no Pods (`no-backends`) or whose endpoints are all unready (`no-endpoints`).
Unverifiable references (and `no-backends` when Pods could not be listed) are counted, not reported.

### `version`, `help`

`kubectl topo-impact version`, `kubectl topo-impact --help`.

## Resource references

`KIND/NAME`, kubectl style. Kind is case-insensitive and may be singular, plural, a
short name, or `kind.group`:

| Accepted | Example |
|---|---|
| Kind, plural | `deployment/api`, `deployments/api`, `ingresses/web` |
| Kind with group | `deployment.apps/api` |
| Short names | `cm` `svc` `deploy` `sts` `ds` `rs` `po` `no` `pvc` `pv` `sa` `hpa` `pdb` `ing` `sc` `cj` `eps` `gtw` |

The name is looked up in `-n` (cluster-scoped kinds ignore it). Without `-n` in file mode,
all namespaces are searched; an ambiguous match is an error that lists the candidates.

## Source flags (all commands)

| Flag | Default | Meaning |
|---|---|---|
| `--kubeconfig PATH` | `$KUBECONFIG`, `~/.kube/config` | Kubeconfig file |
| `--context NAME` | current context | Kubeconfig context |
| `-n`, `--namespace NS` | context namespace | Namespace to collect |
| `-A`, `--all-namespaces` | off | Collect every namespace |
| `--secrets none\|metadata` | `none` | `metadata`: list Secret metadata (never data) so Secret references can be verified. Needs `list secrets`; see [security.md](security.md). |
| `-f PATH` | – | Read manifests instead of a cluster. File or directory (recursive `.yaml`, `.yml`, `.json`), repeatable. Multi-document YAML and `kind: List` are supported. Objects without a namespace get `-n` or `default`. Files that include `status` (snapshots from `kubectl get -o yaml`) are treated as live state, so readiness and endpoint checks apply. |
| `--lang en\|ko` | `en`, or `KUBECTL_TOPO_LANG` | Language of human-readable text |

## Output

| `-o` | Commands | Notes |
|---|---|---|
| `json` | scan, graph (default), impact, check | Stable schema, `schemaVersion: v1alpha1`. Codes, relation names and keys are always English; `reason`/`message` follow `--lang`. |
| `dot` | scan, graph | Graphviz. Broken edges red dashed, unverified dotted, synthetic nodes dashed. |
| `mermaid` | scan, graph | `flowchart LR`; unresolved edges `-.->`. |
| `html` | scan, graph | Self-contained offline viewer (impact needs `serve`). |
| `text` | impact (default), check (default) | Human-readable; any value other than `json` prints text for these two commands. |

`--output FILE` writes to a file instead of stdout. Warnings (skipped kinds, Secrets not
collected) go to stderr.

### JSON shapes

```jsonc
// scan / graph
{ "schemaVersion": "v1alpha1", "scope": { "namespaces": ["prod"], "live": true },
  "nodes": [ { "id": "apps/Deployment/prod/api", "group": "apps", "kind": "Deployment",
               "namespace": "prod", "name": "api", "status": "Healthy", "reason": "2/2 ready",
               "summary": { "replicas": 2, "readyReplicas": 2 } } ],
  "edges": [ { "source": "apps/Deployment/prod/api", "target": "core/ConfigMap/prod/api-config",
               "relation": "REFERENCES", "confidence": "exact", "state": "resolved",
               "evidence": [ { "type": "envFrom", "fieldPath": "spec.template.spec.containers[0].envFrom[0].configMapRef" } ] } ],
  "warnings": [], "generatedAt": "2026-11-26T09:00:00Z" }

// impact
{ "target": "core/ConfigMap/prod/api-config", "action": "change",
  "findings": [ { "node": "apps/Deployment/prod/api", "severity": "action-required",
                  "reason": "envFrom: not applied until the Pods restart (rollout)",
                  "path": ["core/ConfigMap/prod/api-config", "apps/Deployment/prod/api"] } ],
  "unanalyzed": [], "limits": ["Declared configuration only: …"] }

// check
{ "problems": [ { "code": "dangling", "node": "apps/Deployment/prod/worker",
                  "message": "REFERENCES ConfigMap/missing-config is missing",
                  "fieldPath": "spec.template.spec.volumes[1].configMap" } ],
  "unverified": 4 }
```

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success; for `check`, no problems |
| 1 | `check` found problems |
| 2 | Usage error, connection or load failure |

## CI example

```yaml
- name: Check manifests for broken references
  run: kubectl-topo_impact check -f deploy/ -o json > topo-check.json
```

A non-zero exit fails the step. Note that in file mode a reference to a kind that is
absent from the files (for example a Secret created elsewhere) is *unverified*, not a
problem.
