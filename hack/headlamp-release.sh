#!/bin/sh
# Packages the built Headlamp plugin (headlamp-plugin/dist) for a release and writes its
# Artifact Hub entry: hack/headlamp-release.sh VERSION
#   dist/topo-impact-headlamp-VERSION.tar.gz             -> attach to the GitHub release
#   headlamp-plugin/artifacthub/VERSION/artifacthub-pkg.yml + README.md -> commit to main
set -eu
v=$1
root=$(cd "$(dirname "$0")/.." && pwd)
p=$root/headlamp-plugin
[ -s "$p/dist/main.js" ] || { echo "build the plugin first: make headlamp" >&2; exit 1; }

# The folder inside the archive must be the plugin name: Headlamp installs it under that name.
stage=$(mktemp -d)
trap 'rm -r "$stage"' EXIT
mkdir "$stage/topo-impact"
cp "$p/dist/main.js" "$stage/topo-impact/"
node -e 'const p=require(process.argv[1]); p.version=process.argv[2]; console.log(JSON.stringify(p,null,2))' \
  "$p/package.json" "$v" > "$stage/topo-impact/package.json"
mkdir -p "$root/dist"
tgz=$root/dist/topo-impact-headlamp-$v.tar.gz
tar -C "$stage" -czf "$tgz" topo-impact
sha=$(shasum -a 256 "$tgz" | cut -d' ' -f1)

out=$p/artifacthub/$v
mkdir -p "$out"
cp "$p/README.md" "$out/README.md"
cat > "$out/artifacthub-pkg.yml" <<EOF
version: $v
name: topo-impact
displayName: topo-impact
createdAt: "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
description: What breaks if a resource is deleted, changed or unavailable, and every broken reference in the cluster.
logoURL: https://raw.githubusercontent.com/spro1/kubectl-topo-impact/main/docs/images/logo.svg
license: Apache-2.0
homeURL: https://github.com/spro1/kubectl-topo-impact
keywords:
  - impact analysis
  - dependencies
  - broken references
  - topology
links:
  - name: Source
    url: https://github.com/spro1/kubectl-topo-impact/tree/main/headlamp-plugin
  - name: kubectl plugin (same analysis on the command line)
    url: https://github.com/spro1/kubectl-topo-impact
annotations:
  headlamp/plugin/archive-url: https://github.com/spro1/kubectl-topo-impact/releases/download/v$v/topo-impact-headlamp-$v.tar.gz
  headlamp/plugin/archive-checksum: SHA256:$sha
  headlamp/plugin/version-compat: ">=0.40"
  headlamp/plugin/distro-compat: in-cluster,web,docker-desktop,desktop
EOF
echo "$tgz"
echo "$out/artifacthub-pkg.yml"
