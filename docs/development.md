# Development

## Layout

```text
cmd/kubectl-topo_impact/  CLI entry point: flags, language, commands, text output
deploy/helm/              Helm chart (port-forward access, read-only RBAC)
examples/demo/            fictional demo cluster snapshot and its generator
hack/rbacsync/            check that the chart's RBAC matches deploy/rbac
pkg/topo/                 core library: model, build, resolvers, impact, check, export, i18n
pkg/topo/testdata/        fixture.yaml: a small "live" namespace used by tests
pkg/source/               cluster and manifest loading
pkg/web/                  HTTP server, embedded index.html, offline HTML export
deploy/rbac/              ClusterRoles
docs/                     documentation
```

## Build and test

```sh
make build      # bin/kubectl-topo_impact, static, stripped
make test       # go vet + go test
make lint       # gofmt check
make vuln       # govulncheck on source and binary; must report nothing
make install    # PREFIX=/usr/local by default
make chart      # helm lint + check the chart's RBAC matches deploy/rbac
make image      # container image with docker or podman
make dist       # release archives for macOS, Linux, Windows + checksums.txt
make pages      # regenerate the live demo at docs/demo/ (after UI or demo changes)
```

Without make: `go build -o kubectl-topo_impact ./cmd/kubectl-topo_impact`, `go vet ./cmd/... ./pkg/... ./hack/...`,
`go test ./pkg/...`.

`make test` covers `./cmd/... ./pkg/... ./hack/...`.

What the tests cover:

| Test | Guards |
|---|---|
| `TestEdges` | Every relation family against the fixture, edge states (`dangling`, `unknown`, `not-permitted`), evidence merging, no literal env values in exports |
| `TestCheck` | Problems found, optional refs ignored, unverified counted |
| `TestImpact` | ConfigMap change (env vs. subPath), workload delete (Service quorum, Ingress, partial HTTPRoute, PDB), Pod/Node unavailable, PVC delete (reclaim policy), Gateway-owned workloads, *Not analyzed* |
| `TestLookup` | kubectl-style `KIND/NAME` resolution |
| `TestUniverse` | Per-namespace galaxies, cross-namespace bridges, Node stars |
| `TestFilesLiveFromStatus` | Manifests with `status` are live, plain manifests are not |
| `TestWarningsFollowLanguage`, `TestEmptyGraphJSON` | Cached warnings re-render per language; empty graphs serialize `[]` |
| `TestOrphanPodKeepsReferences`, `TestStatefulSetClaimsByName`, `TestManifestImpactNamesItsLimit`, `TestRawObjectsDropped` | Review fixes: Pods without a visible controller, claims by name (no loop on `replicas`), manifest-mode limit, bounded memory |
| `TestCrossSiteRefused`, `TestNamespaceViewNotCutFromIncompleteUniverse` | Cross-site requests refused; namespace views with namespace-scoped RBAC |
| `TestKoreanCatalogComplete` | Every translated string has a Korean entry with the same format verbs |
| `TestLocalOnly`, `TestWriteHTMLEscapes` | Web server loopback guard, HTML export escaping |

### Against a real cluster

```sh
KUBECONFIG=… ./kubectl-topo_impact check -A
KUBECONFIG=… ./kubectl-topo_impact serve -n some-namespace --open
```

Everything is read-only, so any cluster you can read is safe to test against.

## Adding a relation

1. Add the `Relation` constant in `pkg/topo/model.go`.
2. Write a resolver in `pkg/topo/resolvers.go` and append it to `resolvers`. A resolver
   receives one object and emits edges whose evidence lives in that object. Use
   `g.link(src, rel, group, kind, ns, name, confidence, ev(type, fieldPath, …))`: it
   creates synthetic targets and sets the edge state for you.
3. If the kind is new, add it to `kinds` in `pkg/source/cluster.go` (`metaOnly: true` if
   only names and owners are needed) and to `deploy/rbac/clusterrole-readonly.yaml`.
4. Add impact rules in `rule()` in `pkg/topo/impact.go`, including which side is the
   dependent (`dependent()`); combinations without a rule show up as *Not analyzed*.
5. Extend `testdata/fixture.yaml` and `TestEdges` / `TestImpact`.
6. Document it in [relations.md](relations.md) and [impact-analysis.md](impact-analysis.md).
7. In the UI, give the kind a lane and category in `COL` / `CAT` / `ABBR` in
   `pkg/web/index.html` (kinds without an entry get the Operators · CRD lane).

## Adding or changing text

Human-readable text goes through the catalog; the English string is the key.

- Go: `g.t("…", args)` inside `pkg/topo`, `topo.Tr(lang, "…", args)` elsewhere, `tr("…")`
  in the CLI. Add the Korean entry to `ko` in `pkg/topo/i18n.go`.
  `TestKoreanCatalogComplete` fails if an entry is missing or its `%` verbs differ.
- UI: add the key to both `DICT.en` and `DICT.ko` in `pkg/web/index.html` and use `t("key")`.
- Never translate codes (`DANGLING`, `OUTAGE`), relation names or JSON keys.

Adding a language: add a catalog map, include it in `Tr` and `Languages`, add a `DICT`
entry and a header button in the UI, and extend the catalog test.

## UI notes

- One file, no build step. Check the script before committing:
  `node --check` on the extracted `<script>` content.
- Colors: category hues are a validated categorical palette for both themes; status and
  severity colors are fixed and always paired with a text label.
- Respect `prefers-reduced-motion` for any new animation.

## Dependencies

Before adding or upgrading a module, check it with `make vuln`. Prefer the standard
library and the Kubernetes libraries already in use; the web UI deliberately has no
third-party packages. Policy and fix procedure: [security.md](security.md#dependencies).

## Commit conventions

Small, focused commits; tests and docs in the same change as the behavior they cover.
