# kubectl-topo Helm chart

Runs kubectl-topo's web UI inside the cluster with a read-only identity.

```sh
helm install topo oci://ghcr.io/spro1/charts/kubectl-topo -n kube-topology-viewer --create-namespace
kubectl -n kube-topology-viewer port-forward deploy/topo-kubectl-topo 7070
```

From a checkout: `helm install topo deploy/helm/kubectl-topo -n kube-topology-viewer --create-namespace`.

## Access model

The UI has no login. The server listens on `127.0.0.1` inside the Pod and the chart creates no
Service or Ingress, so the only way in is `kubectl port-forward`: whoever has
`pods/portforward` in the release namespace can open it, and sees what the chart's read-only
ClusterRole allows. Do not add an Ingress without an authenticating proxy in front.

## Values

| Key | Default | Meaning |
|---|---|---|
| `image.repository` | `ghcr.io/spro1/kubectl-topo` | Image |
| `image.tag` | chart `appVersion` | Image tag |
| `imagePullSecrets` | `[]` | Needed while the image is in a private registry |
| `language` | `en` | UI and message language: `en` or `ko` (users can still switch in the UI) |
| `secrets.metadata` | `false` | Verify referenced Secrets exist, from metadata only. Grants `list secrets`; see [security](../../../docs/security.md) |
| `rbac.create` | `true` | Read-only ClusterRole (`list` only) and binding (kept identical to `deploy/rbac` by `make chart`) |
| `serviceAccount.create` / `.name` | `true` / release fullname (e.g. `topo-kubectl-topo`) | ServiceAccount to run as |
| `port` | `7070` | Port inside the Pod, used by `port-forward` |
| `resources` | 50m / 128Mi request, 512Mi limit | Pod resources |
| `podAnnotations`, `nodeSelector`, `tolerations`, `affinity` | empty | Scheduling |

The Pod runs as non-root on distroless with a read-only root filesystem, no privilege escalation,
all capabilities dropped and the RuntimeDefault seccomp profile.
