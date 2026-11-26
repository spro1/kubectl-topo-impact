// Command rbacsync fails when the Helm chart's ClusterRole (read from stdin, as
// rendered by `helm template`) grants different rules than
// deploy/rbac/clusterrole-readonly.yaml.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/util/yaml"
)

func rules(data []byte) ([]string, error) {
	d := yaml.NewYAMLOrJSONDecoder(bytes.NewReader(data), 4096)
	for {
		var r rbacv1.ClusterRole
		if err := d.Decode(&r); errors.Is(err, io.EOF) {
			return nil, errors.New("no ClusterRole found")
		} else if err != nil {
			return nil, err
		}
		if r.Kind != "ClusterRole" {
			continue
		}
		var out []string
		for _, p := range r.Rules {
			res, verbs := slices.Clone(p.Resources), slices.Clone(p.Verbs)
			slices.Sort(res)
			slices.Sort(verbs)
			out = append(out, fmt.Sprintf("%v %v %v", p.APIGroups, res, verbs))
		}
		slices.Sort(out)
		return out, nil
	}
}

func main() {
	in, _ := io.ReadAll(os.Stdin)
	ref, _ := os.ReadFile("deploy/rbac/clusterrole-readonly.yaml")
	chart, err1 := rules(in)
	plain, err2 := rules(ref)
	if err := errors.Join(err1, err2); err != nil {
		fmt.Fprintln(os.Stderr, "rbacsync:", err)
		os.Exit(2)
	}
	if !slices.Equal(chart, plain) {
		fmt.Println("RBAC drift between the Helm chart and deploy/rbac/clusterrole-readonly.yaml")
		fmt.Println("chart:\n  " + strings.Join(chart, "\n  "))
		fmt.Println("deploy/rbac:\n  " + strings.Join(plain, "\n  "))
		os.Exit(1)
	}
	fmt.Printf("RBAC in sync: %d rules\n", len(chart))
}
