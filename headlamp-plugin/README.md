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

## Install

In Headlamp, open **Plugin Catalog**, search for *topo-impact* and install it. In-cluster
Headlamp can load it from the release archive `topo-impact-headlamp-<version>.tar.gz`
(see Headlamp's docs on installing plugins in a cluster).

## Build

Needs Go and Node.js 20+. From the repository root:

```sh
make headlamp        # builds the WebAssembly module, then the plugin into headlamp-plugin/dist/
```

## Try it in Headlamp (desktop)

Copy the build into Headlamp's user plugin folder and reload Headlamp (View → Reload).
On macOS (Headlamp 0.46):

```sh
make headlamp
mkdir -p ~/Library/"Application Support"/Headlamp/user-plugins/topo-impact
cp headlamp-plugin/dist/main.js headlamp-plugin/package.json \
   ~/Library/"Application Support"/Headlamp/user-plugins/topo-impact/
```

On Linux the folder is `~/.config/Headlamp/user-plugins/`. Plugins in the `plugins/`
folder (where `npm start` copies) are treated as development plugins and load only with
*Plugin Development Mode* on in Headlamp's settings.

## Limits

- The bundle is about 5.5 MB (4.1 MB gzipped) because it carries the WebAssembly module.
- Each analysis lists the supported kinds across the whole cluster once and is reused for a
  minute; on very large clusters the first open of a resource page takes a few seconds.
- With namespace-scoped permissions, a kind that cannot be listed cluster-wide is listed in
  the namespace of the resource you are viewing; references into other namespaces then show
  as unverified. The *Topo impact* page has no namespace to fall back to and covers only what
  can be listed cluster-wide.

## Publishing (maintainers)

Every `v*` tag (not pre-releases) builds the plugin, attaches
`topo-impact-headlamp-<version>.tar.gz` to the GitHub release and commits
`headlamp-plugin/artifacthub/<version>/` (the Artifact Hub entry with the archive's
SHA-256) to `main` ([`hack/headlamp-release.sh`](../hack/headlamp-release.sh)).

Registering with Artifact Hub is done once, by hand:

1. Sign in at <https://artifacthub.io>, open **Control Panel → Repositories → Add**.
2. Kind **Headlamp plugins**, name `topo-impact`, URL
   `https://github.com/spro1/kubectl-topo-impact/headlamp-plugin/artifacthub`, **Branch `main`**
   (Artifact Hub defaults to `master` and the scan fails with *couldn't find remote ref*).
3. Artifact Hub scans the folder every ~30 minutes and lists each version it finds.
4. Optional, for the *Verified publisher* badge: add `headlamp-plugin/artifacthub/artifacthub-repo.yml`
   with the `repositoryID` shown in the control panel.
