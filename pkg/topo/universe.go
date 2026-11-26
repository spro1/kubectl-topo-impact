package topo

import (
	"slices"
	"sort"
	"time"
)

// Universe summarizes a whole-cluster graph for the top-level view: one galaxy per
// namespace, intergalactic bridges for cross-namespace references, and the cluster
// Nodes as the stars Pods run on.
type Universe struct {
	Galaxies    []Galaxy  `json:"galaxies"`
	Bridges     []Bridge  `json:"bridges"`
	Stars       []Star    `json:"stars"`
	Problems    int       `json:"problems"`
	Unverified  int       `json:"unverified"`
	Warnings    []string  `json:"warnings,omitempty"`
	GeneratedAt time.Time `json:"generatedAt"`
}

type Galaxy struct {
	Namespace string         `json:"namespace"`
	Objects   int            `json:"objects"`
	Systems   int            `json:"systems"` // top-level workloads and bare Pods
	Pods      int            `json:"pods"`
	PodsReady int            `json:"podsReady"`
	Degraded  int            `json:"degraded"`
	Problems  int            `json:"problems"`
	Kinds     map[string]int `json:"kinds"`
}

type Bridge struct {
	From      string   `json:"from"`
	To        string   `json:"to"`
	Count     int      `json:"count"`
	Relations []string `json:"relations"`
}

type Star struct {
	Name string         `json:"name"`
	Pods map[string]int `json:"pods"` // namespace -> Pods scheduled on this Node
}

func BuildUniverse(g *Graph) Universe {
	u := Universe{Galaxies: []Galaxy{}, Bridges: []Bridge{}, Stars: []Star{}, Warnings: g.Warnings, GeneratedAt: g.GeneratedAt}
	gal := map[string]*Galaxy{}
	get := func(ns string) *Galaxy {
		if gal[ns] == nil {
			gal[ns] = &Galaxy{Namespace: ns, Kinds: map[string]int{}}
		}
		return gal[ns]
	}
	for _, n := range g.Nodes {
		if n.Synthetic || n.Namespace == "" {
			continue
		}
		x := get(n.Namespace)
		x.Objects++
		x.Kinds[n.Kind]++
		if n.Status == Degraded {
			x.Degraded++
		}
		if n.Kind == "Pod" {
			x.Pods++
			if n.Summary["ready"] == true {
				x.PodsReady++
			}
		}
		if (templateOwners[n.Kind] || n.Kind == "Pod") && !g.controlled(n.ID) {
			x.Systems++
		}
	}
	c := Check(g)
	u.Unverified = c.Unverified
	for _, p := range c.Problems {
		u.Problems++
		if n := g.byID[p.Node]; n != nil && n.Namespace != "" {
			get(n.Namespace).Problems++
		}
	}
	bridges := map[[2]string]*Bridge{}
	stars := map[string]*Star{}
	for _, e := range g.Edges {
		s, t := g.byID[e.Source], g.byID[e.Target]
		if e.Relation == RunsOn && !t.Synthetic {
			st := stars[t.Name]
			if st == nil {
				st = &Star{Name: t.Name, Pods: map[string]int{}}
				stars[t.Name] = st
			}
			st.Pods[s.Namespace]++
			continue
		}
		if s.Namespace == "" || t.Namespace == "" || s.Namespace == t.Namespace {
			continue
		}
		k := [2]string{s.Namespace, t.Namespace}
		b := bridges[k]
		if b == nil {
			b = &Bridge{From: k[0], To: k[1]}
			bridges[k] = b
		}
		b.Count++
		if !slices.Contains(b.Relations, string(e.Relation)) {
			b.Relations = append(b.Relations, string(e.Relation))
		}
	}
	for _, n := range g.ofKind[GK("", "Node")] { // Nodes without Pods are stars too
		if !n.Synthetic && stars[n.Name] == nil {
			stars[n.Name] = &Star{Name: n.Name, Pods: map[string]int{}}
		}
	}
	for _, x := range gal {
		u.Galaxies = append(u.Galaxies, *x)
	}
	for _, b := range bridges {
		sort.Strings(b.Relations)
		u.Bridges = append(u.Bridges, *b)
	}
	for _, s := range stars {
		u.Stars = append(u.Stars, *s)
	}
	sort.Slice(u.Galaxies, func(i, j int) bool { return u.Galaxies[i].Namespace < u.Galaxies[j].Namespace })
	sort.Slice(u.Bridges, func(i, j int) bool {
		return u.Bridges[i].From+"/"+u.Bridges[i].To < u.Bridges[j].From+"/"+u.Bridges[j].To
	})
	sort.Slice(u.Stars, func(i, j int) bool { return u.Stars[i].Name < u.Stars[j].Name })
	return u
}

// controlled reports whether a template-owning controller (Deployment, ReplicaSet, ...) owns id.
func (g *Graph) controlled(id NodeID) bool {
	for _, e := range g.in[id] {
		if e.Relation == Owns && e.State == Resolved && templateOwners[g.byID[e.Source].Kind] {
			return true
		}
	}
	return false
}
