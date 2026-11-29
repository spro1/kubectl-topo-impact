# Security

topo-impact reads cluster structure. It never writes to the cluster, never sends data
off your machine, and is designed to work without access to Secret contents.

## What it does with the cluster

- **Read-only.** The code has no write clients; it only lists and watches. The recommended
  role grants `list` and `watch` and nothing else.
- **Identifiable.** Requests carry `User-Agent: kubectl-topo-impact/<version>`, so they
  are easy to find in API server audit logs.
- **List per scan.** Each kind is listed once per scan (pages of 500).
- **Metadata watches, `serve` only.** While the page is open, `serve` watches object
  metadata of the kinds in view (no specs, no Secret data) to know when to rescan. Changes
  are gathered for 2 s into one rescan. Without `watch` permission it simply does not update
  by itself; **Rescan** still works.

## Permissions

| File | Grants |
|---|---|
| [`deploy/rbac/clusterrole-readonly.yaml`](../deploy/rbac/clusterrole-readonly.yaml) | `list` on every kind topo-impact reads, **no Secrets**, plus an example ClusterRoleBinding for a dedicated ServiceAccount |
| [`deploy/rbac/clusterrole-secrets-metadata.yaml`](../deploy/rbac/clusterrole-secrets-metadata.yaml) | Optional `list secrets` for `--secrets=metadata` |

Missing permissions are not errors. A kind that returns 403 is skipped with a warning,
and references to it are shown as `forbidden` rather than broken. For a namespace-only
user, bind the same rules as a Role: cluster-scoped kinds (Nodes, PVs, classes) then
show as `forbidden`, the universe (which lists every namespace) is empty, and the dashboard
opens on that user's namespace instead.

## Secrets

| Mode | What the process receives | What the account can do |
|---|---|---|
| default (`--secrets=none`) | Nothing about Secrets. Secret nodes are synthetic, built from names in other objects' references. | No Secret access needed |
| `--secrets=metadata` | `PartialObjectMetadata` only: name, labels, owners. Never `data`. | RBAC cannot restrict to metadata: an account with `list secrets` **can** read Secret data with other tools. |

ConfigMaps are also fetched as metadata only. Literal environment values
(`env[].value`) are never read into the graph and never exported; a test guards this.

## Network exposure (`serve`)

- Binds to `127.0.0.1` only.
- Rejects requests whose `Host` or `Origin` is not loopback. This blocks DNS-rebinding
  and cross-site requests from pages open in the same browser.
- Refuses requests a browser marks as coming from another site (`Sec-Fetch-Site`), such as
  an `<img>` or form pointing at the API. Following a link to the page itself still works;
  the page cannot be framed (`frame-ancestors 'none'`).
- `Content-Security-Policy` allows only same-origin requests and inline code; the page
  loads nothing from the network.
- No authentication: anyone with a shell on the machine can reach the port, with the
  permissions of your kubeconfig.

### In the cluster (Helm)

The chart (`deploy/helm/topo-impact`) keeps the same boundary: the server still listens on
127.0.0.1 inside the Pod, and the chart creates no Service or Ingress. Access is
`kubectl port-forward`, so whoever may port-forward in the release namespace can open the UI,
with the chart's read-only ServiceAccount. Treat that RBAC (`pods/portforward` in the
namespace) as the access control. The Pod runs as non-root (65532) on distroless with a
read-only root filesystem, no privilege escalation, all capabilities dropped and the
RuntimeDefault seccomp profile. There are no HTTP probes, because the kubelet cannot reach
a loopback-only server.

Exposing the UI more widely (Service, Ingress) would need an authenticating proxy in front;
that is not provided.

## Exported files

JSON, DOT, Mermaid and HTML exports contain resource names, labels and the structure of
your cluster. Treat them as internal documents. Object names are escaped in the HTML
export (a test injects `</script>` into a name).

## Dependencies

Policy: **no release or merge with a known vulnerability** in the Go toolchain, the
standard library, or any module that ends up in the binary.

| Layer | Choice | How it stays clean |
|---|---|---|
| Go toolchain | `go 1.27.4` in `go.mod` (minimum patch with current stdlib fixes) | Older local Go downloads this version automatically (`GOTOOLCHAIN=auto`) |
| Direct modules | `k8s.io/api`, `k8s.io/apimachinery`, `k8s.io/client-go` (latest release) | Upgraded together, as Kubernetes ships them |
| Indirect modules | as pinned by client-go, except where a fix requires newer (`golang.org/x/net`, `golang.org/x/text`) | Only vulnerable modules are bumped, to stay inside the versions client-go is tested with |
| Web UI | no third-party JavaScript or CSS, no CDN | Nothing to patch on the front end |
| CI actions | pinned to commit SHAs | Tag moves cannot change what runs |
| Container image | `golang` builder and `distroless/static:nonroot` runtime, both pinned by digest | Bump with the Go version; release builds run `make test vuln` first and attach an SBOM and provenance |

`make vuln` runs [govulncheck](https://go.dev/doc/security/vuln/) on the source and on
the built binary and fails on any finding. CI runs it on every push and pull request,
and weekly, because new advisories appear without code changes.

To fix a finding: upgrade the reported module to its *Fixed in* version with
`go get module@version && go mod tidy` (or raise the `go` line for standard-library
findings), then run `make test vuln` and, if possible, a read-only check against a real
cluster.

## Reporting

Report vulnerabilities privately as described in [SECURITY.md](../SECURITY.md), not in a public issue.
