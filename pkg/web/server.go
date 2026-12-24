// Package web serves the topology viewer and renders it as a single offline HTML file.
package web

import (
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spro1/kubectl-topo-impact/pkg/topo"
)

//go:embed index.html
var page string

// boot is injected into the page; Data is set only for the offline HTML export.
type boot struct {
	Mode      string   `json:"mode"` // serve | static
	Lang      string   `json:"lang"`
	Namespace string   `json:"namespace"`
	Data      *payload `json:"data,omitempty"`
}

type payload struct {
	Graph *topo.Graph      `json:"graph"`
	Check topo.CheckResult `json:"check"`
}

func render(w io.Writer, b boot) error {
	j, err := json.Marshal(b) // json escapes <, > and &, so it cannot close the script tag
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, strings.Replace(page, "{{BOOT}}", string(j), 1))
	return err
}

// WriteHTML renders a self-contained viewer: no server, no network. Impact analysis needs `serve`.
func WriteHTML(w io.Writer, g *topo.Graph, lang string) error {
	return render(w, boot{Mode: "static", Lang: lang, Data: &payload{g, topo.Check(g.WithLang(lang))}})
}

type Server struct {
	Load       func(ctx context.Context, ns string) (*topo.Graph, error)
	LoadAll    func(ctx context.Context) (*topo.Graph, error) // whole cluster, for the universe view
	Namespaces func(ctx context.Context) ([]string, error)
	// Watch signals cluster changes in ns ("" with all = every namespace) until ctx ends; nil = no live updates.
	Watch     func(ctx context.Context, ns string, all bool) (<-chan struct{}, error)
	Debounce  time.Duration // how long a burst of changes is gathered into one rescan (default 2s)
	MinRescan time.Duration // least time between two rescans of one viewer, however busy the cluster (default 10s)
	DefaultNS string
	Lang      string

	mu    sync.Mutex // one scan at a time; scans are cached per namespace until refresh
	cache map[string]*topo.Graph
	all   *topo.Graph
}

// universe loads (or reuses) the whole-cluster graph. Namespace views are then cut
// from it, so entering a galaxy from the universe needs no second scan.
func (s *Server) universe(ctx context.Context, refresh bool) (*topo.Graph, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.all != nil && !refresh {
		return s.all, nil
	}
	// a scan serves every waiting viewer, so closing the tab that started it must not cancel it
	g, err := s.LoadAll(context.WithoutCancel(ctx))
	if err != nil {
		return nil, err
	}
	s.all, s.cache = g, nil
	return g, nil
}

func (s *Server) graph(ctx context.Context, ns string, refresh bool) (*topo.Graph, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if g := s.cache[ns]; g != nil && !refresh {
		return g, nil
	}
	// Reuse the universe scan only when it saw every kind: with namespace-scoped RBAC the
	// cluster-wide lists are forbidden and the cut would be empty, while Load(ns) works.
	if s.all != nil && !refresh && ns != "" && s.all.Complete() {
		g := s.all.InNamespace(ns)
		if s.cache == nil {
			s.cache = map[string]*topo.Graph{}
		}
		s.cache[ns] = g
		return g, nil
	}
	g, err := s.Load(context.WithoutCancel(ctx), ns)
	if err != nil {
		return nil, err
	}
	if refresh {
		s.all = nil // a rescanned namespace would disagree with the older universe scan
	}
	if s.cache == nil {
		s.cache = map[string]*topo.Graph{}
	}
	s.cache[ns] = g
	return g, nil
}

// invalidate drops cached scans a change may have made stale. The universe always goes:
// namespace views can be cut from it.
func (s *Server) invalidate(ns string, all bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.all = nil
	if all {
		s.cache = nil
	} else {
		delete(s.cache, ns)
	}
}

// events streams "change" (Server-Sent Events) after the cluster changed and the cache
// was dropped, so the page reloads its view and gets a fresh scan.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	if s.Watch == nil {
		http.Error(w, "live updates not available", http.StatusNotFound)
		return
	}
	q := r.URL.Query()
	ns, all := q.Get("namespace"), q.Get("all") == "1"
	ch, err := s.Watch(r.Context(), ns, all)
	if err != nil {
		reply(w, nil, err)
		return
	}
	fl, _ := w.(http.Flusher)
	send := func(msg string) bool {
		_, err := io.WriteString(w, msg)
		if fl != nil {
			fl.Flush()
		}
		return err == nil
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	debounce := s.Debounce
	if debounce <= 0 {
		debounce = 2 * time.Second
	}
	minRescan := s.MinRescan
	if minRescan <= 0 {
		minRescan = 10 * time.Second
	}
	var last time.Time                            // when this viewer was last told to rescan
	keepalive := time.NewTicker(30 * time.Second) // keeps port-forwards and proxies from idling out
	defer keepalive.Stop()
	if !send("event: ready\ndata: {}\n\n") {
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			if !send(": keepalive\n\n") {
				return
			}
		case <-ch:
			// gather a burst (a rollout touches dozens of objects) into one rescan
			select {
			case <-r.Context().Done():
				return
			case <-time.After(max(debounce, minRescan-time.Since(last))):
			}
			select {
			case <-ch: // already covered by the rescan below
			default:
			}
			s.invalidate(ns, all)
			last = time.Now()
			if !send("event: change\ndata: {}\n\n") {
				return
			}
		}
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; frame-ancestors 'none'")
		render(w, boot{Mode: "serve", Lang: s.Lang, Namespace: s.DefaultNS})
	})
	mux.HandleFunc("GET /api/v1/namespaces", func(w http.ResponseWriter, r *http.Request) {
		names, err := s.Namespaces(r.Context())
		if err != nil { // e.g. no permission to list namespaces: offer the default only
			names = []string{s.DefaultNS}
		}
		reply(w, names, nil)
	})
	mux.HandleFunc("GET /api/v1/graph", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		g, err := s.graph(r.Context(), q.Get("namespace"), q.Get("refresh") == "1")
		if err != nil {
			reply(w, nil, err)
			return
		}
		gl := g.WithLang(q.Get("lang"))
		reply(w, payload{gl, topo.Check(gl)}, nil)
	})
	mux.HandleFunc("GET /api/v1/universe", func(w http.ResponseWriter, r *http.Request) {
		if s.LoadAll == nil {
			http.Error(w, "universe view not available", http.StatusNotFound)
			return
		}
		q := r.URL.Query()
		g, err := s.universe(r.Context(), q.Get("refresh") == "1")
		if err != nil {
			reply(w, nil, err)
			return
		}
		reply(w, topo.BuildUniverse(g.WithLang(q.Get("lang"))), nil)
	})
	mux.HandleFunc("GET /api/v1/events", s.events)
	mux.HandleFunc("GET /api/v1/impact", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		g, err := s.graph(r.Context(), q.Get("namespace"), false)
		if err != nil {
			reply(w, nil, err)
			return
		}
		id, act := topo.NodeID(q.Get("id")), topo.Action(q.Get("action"))
		if g.Node(id) == nil || (act != topo.Delete && act != topo.Change && act != topo.Unavailable) {
			http.Error(w, "bad id or action", http.StatusBadRequest)
			return
		}
		depth, _ := strconv.Atoi(q.Get("depth"))
		if depth <= 0 {
			depth = 4
		}
		reply(w, topo.Impact(g.WithLang(q.Get("lang")), id, act, depth), nil)
	})
	return localOnly(mux)
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		v = map[string]string{"error": err.Error()}
	}
	json.NewEncoder(w).Encode(v)
}

// localOnly rejects requests whose Host or Origin is not loopback. Binding to
// 127.0.0.1 alone does not stop DNS rebinding from a page in the user's browser.
func localOnly(h http.Handler) http.Handler {
	loopback := func(hostport string) bool {
		host, _, err := net.SplitHostPort(hostport)
		if err != nil {
			host = hostport
		}
		return host == "localhost" || host == "127.0.0.1" || host == "::1"
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !loopback(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		// Browsers label every request; anything a different site triggers (an <img> or a
		// form pointing here) is refused, even without an Origin header. Following a link to
		// the page itself is allowed: it is what the user sees, and framing is forbidden by CSP.
		pageOpen := r.Method == http.MethodGet && r.URL.Path == "/" &&
			r.Header.Get("Sec-Fetch-Mode") == "navigate" && r.Header.Get("Sec-Fetch-Dest") == "document"
		if f := r.Header.Get("Sec-Fetch-Site"); f != "" && f != "same-origin" && f != "none" && !pageOpen {
			http.Error(w, "forbidden cross-site request", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" {
			if u, err := url.Parse(o); err != nil || !loopback(u.Host) {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}
