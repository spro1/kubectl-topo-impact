# topo-impact for Headlamp

Brings [kubectl topo-impact](https://github.com/spro1/kubectl-topo-impact) into
[Headlamp](https://headlamp.dev):

- **Every resource page** gets an *Impact analysis* section: what breaks if this resource is
  deleted, changed or becomes unavailable, with severity, reason and the path that carries
  the impact. Broken references of the resource are listed above it.
- **Topo impact** in the sidebar lists every broken reference in the cluster (missing
  ConfigMaps, Secrets, Services, IngressClasses, cross-namespace routes without a
  ReferenceGrant, Services without backends).

The analysis is the same Go code as the CLI (`pkg/topo`), compiled to WebAssembly and run in
your browser. Data is read through Headlamp with **your own permissions**: kinds you cannot
list are shown as unverified, not broken. Secrets are never read.

## Build

Needs Go and Node.js 20+. From the repository root:

```sh
make headlamp        # builds the WebAssembly module, then the plugin into headlamp-plugin/dist/
```

## Try it in Headlamp (desktop)

With Headlamp running:

```sh
make headlamp-wasm   # once, and after changes to pkg/topo
cd headlamp-plugin
npm start            # builds and installs the plugin into Headlamp, rebuilding on changes
```

## Limits

- The bundle is about 5.5 MB (4.1 MB gzipped) because it carries the WebAssembly module.
- Each analysis lists the supported kinds across the whole cluster once and is reused for a
  minute; on very large clusters the first open of a resource page takes a few seconds.
- With namespace-scoped permissions, cluster-wide lists are denied and those kinds show as
  unverified.
