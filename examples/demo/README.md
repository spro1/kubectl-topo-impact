# Demo cluster

`cluster.json` is a **fictional** cluster snapshot (5 namespaces, 3 Nodes, 66 objects)
used for screenshots and for trying topo-impact without a cluster. All names are
invented. It includes three intentional problems:

| Problem | Where |
|---|---|
| Deployment references a missing ConfigMap | `checkout/payments` → `payments-rules` |
| Service has no ready endpoints (Pods in CrashLoopBackOff) | `checkout/payments` |
| HTTPRoute crosses namespaces without a ReferenceGrant | `edge-gateway/api` → `catalog/catalog` |

```sh
kubectl topo-impact serve -f examples/demo/ --open
kubectl topo-impact check -f examples/demo/
kubectl topo-impact impact deploy/web -n storefront --action delete -f examples/demo/
```

Regenerate with `python3 examples/demo/generate.py examples/demo/cluster.json`.
