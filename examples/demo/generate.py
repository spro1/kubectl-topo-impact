# Generates a fictional cluster snapshot for demos and screenshots. No real data.
import json, sys
items = []
NODES = ["node-a", "node-b", "node-c"]
def add(o): items.append(o)
def meta(kind, ns, name, labels=None, uid=None, owner=None):
    m = {"name": name}
    if ns: m["namespace"] = ns
    if labels: m["labels"] = labels
    if uid: m["uid"] = uid
    if owner: m["ownerReferences"] = [{"apiVersion": owner[0], "kind": owner[1], "name": owner[2], "uid": owner[3], "controller": True}]
    return m
def podspec(app, cms=(), secrets=(), pvc=None, sa=None, missing_cm=None):
    c = {"name": app, "image": f"example.com/{app}:1.0"}
    env_from = [{"configMapRef": {"name": x}} for x in cms]
    if env_from: c["envFrom"] = env_from
    if secrets: c["env"] = [{"name": "TOKEN", "valueFrom": {"secretKeyRef": {"name": s, "key": "token"}}} for s in secrets]
    spec = {"containers": [c]}
    vols = []
    if pvc: vols.append({"name": "data", "persistentVolumeClaim": {"claimName": pvc}})
    if missing_cm: vols.append({"name": "extra", "configMap": {"name": missing_cm}})
    if vols: spec["volumes"] = vols
    if sa: spec["serviceAccountName"] = sa
    return spec
n = 0
def workload(ns, app, replicas=2, ready=None, kind="Deployment", **kw):
    global n
    ready = replicas if ready is None else ready
    duid, rsuid = f"uid-{ns}-{app}", f"uid-{ns}-{app}-rs"
    tmpl = {"metadata": {"labels": {"app": app}}, "spec": podspec(app, **kw)}
    add({"apiVersion": "apps/v1", "kind": kind, "metadata": meta(kind, ns, app, {"app": app}, duid),
         "spec": {"replicas": replicas, "selector": {"matchLabels": {"app": app}}, "template": tmpl},
         "status": {"desiredNumberScheduled": replicas, "numberReady": ready} if kind == "DaemonSet" else {"readyReplicas": ready}})
    owner = ("apps/v1", kind, app, duid)
    if kind == "Deployment":
        rs = f"{app}-7c9d8"
        add({"apiVersion": "apps/v1", "kind": "ReplicaSet", "metadata": meta("ReplicaSet", ns, rs, {"app": app}, rsuid, owner),
             "spec": {"replicas": replicas, "template": tmpl}, "status": {"readyReplicas": ready}})
        owner = ("apps/v1", "ReplicaSet", rs, rsuid)
    for i in range(replicas):
        ok = i < ready
        st = {"phase": "Running", "conditions": [{"type": "Ready", "status": "True" if ok else "False"}]}
        if not ok: st["containerStatuses"] = [{"name": app, "ready": False, "state": {"waiting": {"reason": "CrashLoopBackOff"}}}]
        add({"apiVersion": "v1", "kind": "Pod", "metadata": meta("Pod", ns, f"{owner[2]}-{i}x{n % 7}", {"app": app}, f"uid-{ns}-{app}-p{i}", owner),
             "spec": {"nodeName": NODES[(n + i) % 3], **podspec(app, **kw)}, "status": st})
    n += 1
def service(ns, app, port=80):
    add({"apiVersion": "v1", "kind": "Service", "metadata": meta("Service", ns, app), "spec": {"selector": {"app": app}, "ports": [{"port": port}]}})
def cm(ns, name): add({"apiVersion": "v1", "kind": "ConfigMap", "metadata": meta("ConfigMap", ns, name)})

for nd in NODES: add({"apiVersion": "v1", "kind": "Node", "metadata": {"name": nd}})
add({"apiVersion": "storage.k8s.io/v1", "kind": "StorageClass", "metadata": {"name": "fast-ssd"}})
add({"apiVersion": "networking.k8s.io/v1", "kind": "IngressClass", "metadata": {"name": "edge"}})
add({"apiVersion": "gateway.networking.k8s.io/v1", "kind": "GatewayClass", "metadata": {"name": "edge-gw"}})

# storefront: healthy web tier behind an Ingress
cm("storefront", "web-config"); cm("storefront", "feature-flags")
add({"apiVersion": "v1", "kind": "ServiceAccount", "metadata": meta("ServiceAccount", "storefront", "web")})
workload("storefront", "web", 3, cms=("web-config", "feature-flags"), secrets=("web-session",), sa="web")
service("storefront", "web")
workload("storefront", "search", 2, cms=("feature-flags",)); service("storefront", "search")
add({"apiVersion": "networking.k8s.io/v1", "kind": "Ingress", "metadata": meta("Ingress", "storefront", "shop"),
     "spec": {"ingressClassName": "edge", "tls": [{"secretName": "shop-tls"}], "rules": [{"host": "shop.example.com", "http": {"paths": [
         {"path": "/", "pathType": "Prefix", "backend": {"service": {"name": "web", "port": {"number": 80}}}},
         {"path": "/search", "pathType": "Prefix", "backend": {"service": {"name": "search", "port": {"number": 80}}}}]}}]}})
add({"apiVersion": "autoscaling/v2", "kind": "HorizontalPodAutoscaler", "metadata": meta("HorizontalPodAutoscaler", "storefront", "web"),
     "spec": {"scaleTargetRef": {"apiVersion": "apps/v1", "kind": "Deployment", "name": "web"}, "maxReplicas": 6}})
add({"apiVersion": "policy/v1", "kind": "PodDisruptionBudget", "metadata": meta("PodDisruptionBudget", "storefront", "web"),
     "spec": {"selector": {"matchLabels": {"app": "web"}}}, "status": {"disruptionsAllowed": 1}})
add({"apiVersion": "gateway.networking.k8s.io/v1beta1", "kind": "ReferenceGrant", "metadata": meta("ReferenceGrant", "storefront", "from-edge"),
     "spec": {"from": [{"group": "gateway.networking.k8s.io", "kind": "HTTPRoute", "namespace": "edge-gateway"}], "to": [{"group": "", "kind": "Service"}]}})

# checkout: one degraded service and a broken reference
cm("checkout", "checkout-config")
workload("checkout", "checkout", 2, cms=("checkout-config",)); service("checkout", "checkout")
workload("checkout", "payments", 2, ready=0, cms=("checkout-config",), missing_cm="payments-rules"); service("checkout", "payments")
workload("checkout", "notify", 1); service("checkout", "notify")

# catalog: API plus a stateful database
cm("catalog", "catalog-config")
workload("catalog", "catalog", 2, cms=("catalog-config",)); service("catalog", "catalog")
workload("catalog", "catalog-db", 1, kind="StatefulSet", pvc="data-catalog-db-0"); service("catalog", "catalog-db", 5432)
add({"apiVersion": "v1", "kind": "PersistentVolumeClaim", "metadata": meta("PersistentVolumeClaim", "catalog", "data-catalog-db-0"),
     "spec": {"volumeName": "pv-catalog-0", "storageClassName": "fast-ssd"}})
add({"apiVersion": "v1", "kind": "PersistentVolume", "metadata": {"name": "pv-catalog-0"}, "spec": {"persistentVolumeReclaimPolicy": "Delete"}})

# edge-gateway: Gateway API front door routing across namespaces
add({"apiVersion": "gateway.networking.k8s.io/v1", "kind": "Gateway", "metadata": meta("Gateway", "edge-gateway", "public"),
     "spec": {"gatewayClassName": "edge-gw", "listeners": [{"name": "https", "port": 443, "protocol": "HTTPS", "tls": {"certificateRefs": [{"name": "public-tls"}]}}]}})
add({"apiVersion": "gateway.networking.k8s.io/v1", "kind": "HTTPRoute", "metadata": meta("HTTPRoute", "edge-gateway", "api"),
     "spec": {"parentRefs": [{"name": "public"}], "rules": [{"backendRefs": [
         {"name": "web", "namespace": "storefront", "port": 80},
         {"name": "catalog", "namespace": "catalog", "port": 80}]}]}})
workload("edge-gateway", "public-proxy", 2); service("edge-gateway", "public-proxy")

# observability
workload("observability", "grafana", 1, cms=("grafana-dashboards",)); service("observability", "grafana")
cm("observability", "grafana-dashboards")
workload("observability", "node-exporter", 3, kind="DaemonSet")

json.dump({"apiVersion": "v1", "kind": "List", "items": items}, open(sys.argv[1], "w"), indent=1)
print(len(items), "objects")
