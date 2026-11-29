// Lists the kinds topo-impact understands through Headlamp's API proxy, with the
// signed-in user's own permissions. Mirrors pkg/source/cluster.go.
import { ApiProxy } from '@kinvolk/headlamp-plugin/lib';

interface Kind {
  group: string;
  version: string;
  resource: string;
  kind: string;
  meta?: boolean; // only metadata is needed (name, labels, owners)
  cluster?: boolean; // cluster-scoped
}

const KINDS: Kind[] = [
  { group: '', version: 'v1', resource: 'pods', kind: 'Pod' },
  { group: '', version: 'v1', resource: 'services', kind: 'Service' },
  { group: '', version: 'v1', resource: 'configmaps', kind: 'ConfigMap', meta: true },
  { group: '', version: 'v1', resource: 'serviceaccounts', kind: 'ServiceAccount' },
  { group: '', version: 'v1', resource: 'persistentvolumeclaims', kind: 'PersistentVolumeClaim' },
  { group: '', version: 'v1', resource: 'persistentvolumes', kind: 'PersistentVolume', cluster: true },
  { group: '', version: 'v1', resource: 'nodes', kind: 'Node', meta: true, cluster: true },
  { group: 'apps', version: 'v1', resource: 'deployments', kind: 'Deployment' },
  { group: 'apps', version: 'v1', resource: 'replicasets', kind: 'ReplicaSet' },
  { group: 'apps', version: 'v1', resource: 'statefulsets', kind: 'StatefulSet' },
  { group: 'apps', version: 'v1', resource: 'daemonsets', kind: 'DaemonSet' },
  { group: 'batch', version: 'v1', resource: 'jobs', kind: 'Job' },
  { group: 'batch', version: 'v1', resource: 'cronjobs', kind: 'CronJob' },
  { group: 'discovery.k8s.io', version: 'v1', resource: 'endpointslices', kind: 'EndpointSlice' },
  { group: 'networking.k8s.io', version: 'v1', resource: 'ingresses', kind: 'Ingress' },
  { group: 'networking.k8s.io', version: 'v1', resource: 'ingressclasses', kind: 'IngressClass', meta: true, cluster: true },
  { group: 'storage.k8s.io', version: 'v1', resource: 'storageclasses', kind: 'StorageClass', meta: true, cluster: true },
  { group: 'autoscaling', version: 'v2', resource: 'horizontalpodautoscalers', kind: 'HorizontalPodAutoscaler' },
  { group: 'policy', version: 'v1', resource: 'poddisruptionbudgets', kind: 'PodDisruptionBudget' },
];
const GATEWAY = 'gateway.networking.k8s.io';
const GATEWAY_KINDS: [string, string][] = [
  ['gateways', 'Gateway'],
  ['gatewayclasses', 'GatewayClass'],
  ['httproutes', 'HTTPRoute'],
  ['referencegrants', 'ReferenceGrant'],
];
const META_ACCEPT = 'application/json;as=PartialObjectMetadataList;g=meta.k8s.io;v=v1,application/json';

export const gk = (group: string, kind: string) => `${group || 'core'}/${kind}`;

/** The graph node id pkg/topo gives an object (topo.ID). */
export function nodeId(apiVersion: string, kind: string, namespace: string | undefined, name: string) {
  const group = apiVersion.includes('/') ? apiVersion.split('/')[0] : '';
  return `${group || 'core'}/${kind}/${namespace || '_'}/${name}`;
}

const status = (e: any): number | undefined => e?.status;

async function listAll(k: Kind, namespace?: string): Promise<any[]> {
  const apiVersion = k.group ? `${k.group}/${k.version}` : k.version;
  const ns = namespace ? `/namespaces/${encodeURIComponent(namespace)}` : '';
  const base = k.group ? `/apis/${apiVersion}${ns}/${k.resource}` : `/api/${k.version}${ns}/${k.resource}`;
  const items: any[] = [];
  let cont = '';
  do {
    const q = new URLSearchParams({ limit: '500' });
    if (cont) q.set('continue', cont);
    const list = await ApiProxy.request(`${base}?${q}`, k.meta ? { headers: { Accept: META_ACCEPT } } : {});
    for (const it of list.items || []) {
      if (it.metadata) delete it.metadata.managedFields;
      items.push({ ...it, apiVersion, kind: k.kind }); // list items omit both
    }
    cont = list.metadata?.continue || '';
  } while (cont);
  return items;
}

async function gatewayKinds(): Promise<Kind[]> {
  try {
    const g = await ApiProxy.request(`/apis/${GATEWAY}`);
    const version = g.preferredVersion?.version;
    return version
      ? GATEWAY_KINDS.map(([resource, kind]) => ({ group: GATEWAY, version, resource, kind, cluster: kind === 'GatewayClass' }))
      : [];
  } catch {
    return []; // Gateway API not installed
  }
}

export interface Snapshot {
  objects: any[];
  options: {
    live: boolean;
    collected: Record<string, boolean>;
    forbidden: Record<string, boolean>;
    namespaces?: string[];
  };
  /** The namespace the scan fell back to, or null when every kind was listed cluster-wide. */
  scope: string | null;
}

/**
 * Lists every kind across the cluster. Kinds the user may not list are marked forbidden,
 * so references to them show as unverified instead of broken. Secrets are never read.
 * With fallbackNamespace, a namespaced kind the user may not list cluster-wide is listed in
 * that namespace instead (namespace-scoped RBAC); references into other namespaces then
 * count as unverified.
 */
export async function collect(fallbackNamespace?: string): Promise<Snapshot> {
  const kinds = [...KINDS, ...(await gatewayKinds())];
  const collected: Record<string, boolean> = {};
  const forbidden: Record<string, boolean> = {};
  let scope: string | null = null;
  // Items, [] when the API is not served, or null when the user may not list it.
  const tryList = async (k: Kind, ns?: string): Promise<any[] | null> => {
    try {
      return await listAll(k, ns);
    } catch (e) {
      const s = status(e);
      if (s === 404) return [];
      if (s === 403 || s === 401) return null;
      throw e;
    }
  };
  const lists = await Promise.all(
    kinds.map(async k => {
      let items = await tryList(k);
      if (items === null && !k.cluster && fallbackNamespace) {
        items = await tryList(k, fallbackNamespace);
        if (items !== null) scope = fallbackNamespace;
      }
      if (items === null) {
        forbidden[gk(k.group, k.kind)] = true;
        return [];
      }
      collected[gk(k.group, k.kind)] = true;
      return items;
    })
  );
  return {
    objects: lists.flat(),
    options: { live: true, collected, forbidden, ...(scope ? { namespaces: [scope] } : {}) },
    scope,
  };
}
