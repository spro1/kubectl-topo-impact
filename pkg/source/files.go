// Package source loads Kubernetes objects from manifest files or a live cluster.
package source

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/yaml"

	"github.com/spro1/k8s-topology-viewer/pkg/topo"
)

// Files reads YAML/JSON manifests (files or directories, multi-document, List kinds).
// Namespaced objects without a namespace get defaultNS, as kubectl apply would.
// A kind counts as collected only if at least one object of it was read, so a
// reference to an absent kind is reported as unverified rather than broken.
// Files that carry status (kubectl get -o yaml snapshots) are treated as live state.
func Files(paths []string, defaultNS string) ([]*unstructured.Unstructured, topo.Options, error) {
	var objs []*unstructured.Unstructured
	collected := map[string]bool{}
	live := false
	add := func(u *unstructured.Unstructured) {
		if u.GetKind() == "" || u.GetName() == "" {
			return
		}
		if u.GetNamespace() == "" && !topo.ClusterScoped(u.GetKind()) {
			u.SetNamespace(defaultNS)
		}
		gv, _ := schema.ParseGroupVersion(u.GetAPIVersion())
		collected[topo.GK(gv.Group, u.GetKind())] = true
		if st, ok := u.Object["status"].(map[string]any); ok && len(st) > 0 {
			live = true // a snapshot taken with `kubectl get -o yaml`: its status is meaningful
		}
		objs = append(objs, u)
	}
	for _, root := range paths {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			switch filepath.Ext(p) {
			case ".yaml", ".yml", ".json":
			default:
				if p != root { // skip non-manifests inside directories, but honor an explicit file
					return nil
				}
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if err := decode(b, add); err != nil {
				return fmt.Errorf("%s: %w", p, err)
			}
			return nil
		})
		if err != nil {
			return nil, topo.Options{}, err
		}
	}
	return objs, topo.Options{Collected: collected, Live: live}, nil // caller sets Lang
}

func decode(b []byte, add func(*unstructured.Unstructured)) error {
	d := yaml.NewYAMLOrJSONDecoder(bytes.NewReader(b), 4096)
	for {
		var raw json.RawMessage
		if err := d.Decode(&raw); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		if len(bytes.TrimSpace(raw)) == 0 || string(raw) == "null" {
			continue
		}
		obj, _, err := unstructured.UnstructuredJSONScheme.Decode(raw, nil, nil)
		if err != nil {
			return err
		}
		switch o := obj.(type) {
		case *unstructured.Unstructured:
			add(o)
		case *unstructured.UnstructuredList:
			for i := range o.Items {
				add(&o.Items[i])
			}
		}
	}
}
