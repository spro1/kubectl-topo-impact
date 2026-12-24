package web

import (
	"bufio"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/spro1/kubectl-topo-impact/pkg/topo"
)

func TestLocalOnly(t *testing.T) {
	h := (&Server{Namespaces: nil, DefaultNS: "default"}).Handler()
	for _, c := range []struct {
		host, origin string
		want         int
	}{
		{"127.0.0.1:7070", "", http.StatusOK},
		{"localhost:7070", "http://localhost:7070", http.StatusOK},
		{"evil.example", "", http.StatusForbidden},                      // DNS rebinding
		{"127.0.0.1:7070", "http://evil.example", http.StatusForbidden}, // cross-site fetch
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host = c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("host %q origin %q: got %d, want %d", c.host, c.origin, w.Code, c.want)
		}
	}
}

// Object names end up inside a <script> block; they must not be able to close it.
func TestWriteHTMLEscapes(t *testing.T) {
	u := &unstructured.Unstructured{}
	u.SetAPIVersion("v1")
	u.SetKind("ConfigMap")
	u.SetNamespace("default")
	u.SetName("x</script><script>alert(1)</script>")
	var buf bytes.Buffer
	if err := WriteHTML(&buf, topo.Build([]*unstructured.Unstructured{u}, topo.Options{}), "en"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "<script>alert(1)") {
		t.Error("object name broke out of the boot script")
	}
}

// Cross-site requests are refused even without an Origin header (e.g. an <img> pointing here).
func TestCrossSiteRefused(t *testing.T) {
	h := (&Server{DefaultNS: "default"}).Handler()
	for site, want := range map[string]int{"cross-site": http.StatusForbidden, "same-site": http.StatusForbidden, "same-origin": http.StatusOK, "none": http.StatusOK} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host = "127.0.0.1:7070"
		r.Header.Set("Sec-Fetch-Site", site)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("Sec-Fetch-Site %s: got %d, want %d", site, w.Code, want)
		}
	}
}

// Following a link from another site opens the page, but the API and framed loads stay refused.
func TestCrossSiteLinkOpensPageOnly(t *testing.T) {
	h := (&Server{DefaultNS: "default"}).Handler()
	for _, c := range []struct {
		path, dest string
		want       int
	}{{"/", "document", http.StatusOK}, {"/", "iframe", http.StatusForbidden}, {"/api/universe", "document", http.StatusForbidden}} {
		r := httptest.NewRequest("GET", c.path, nil)
		r.Host = "127.0.0.1:7070"
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		r.Header.Set("Sec-Fetch-Mode", "navigate")
		r.Header.Set("Sec-Fetch-Dest", c.dest)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s as %s: got %d, want %d", c.path, c.dest, w.Code, c.want)
		}
	}
}

// With namespace-scoped RBAC the universe scan is empty; namespace views must come from Load(ns).
func TestNamespaceViewNotCutFromIncompleteUniverse(t *testing.T) {
	cm := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": map[string]any{"name": "c", "namespace": "team"}}}
	s := &Server{DefaultNS: "team",
		LoadAll: func(context.Context) (*topo.Graph, error) {
			return topo.Build(nil, topo.Options{Forbidden: map[string]bool{"core/ConfigMap": true}}), nil
		},
		Load: func(context.Context, string) (*topo.Graph, error) {
			return topo.Build([]*unstructured.Unstructured{cm}, topo.Options{}), nil
		},
	}
	h := s.Handler()
	get := func(path string) string {
		r := httptest.NewRequest("GET", path, nil)
		r.Host = "127.0.0.1:7070"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Body.String()
	}
	get("/api/v1/universe")
	if body := get("/api/v1/graph?namespace=team"); !strings.Contains(body, `"core/ConfigMap/team/c"`) {
		t.Errorf("namespace view was cut from an incomplete universe: %s", body)
	}
}

// A cluster change reaches the page as an SSE "change" event, and the next request rescans.
func TestEventsInvalidateCache(t *testing.T) {
	changes := make(chan struct{}, 1)
	loads := 0
	s := &Server{DefaultNS: "a", Debounce: time.Millisecond,
		Load: func(context.Context, string) (*topo.Graph, error) {
			loads++
			return topo.Build(nil, topo.Options{}), nil
		},
		Watch: func(context.Context, string, bool) (<-chan struct{}, error) { return changes, nil }}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	get := func(path string) *http.Response {
		r, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	get("/api/v1/graph?namespace=a").Body.Close()
	get("/api/v1/graph?namespace=a").Body.Close()
	if loads != 1 {
		t.Fatalf("second request should hit the cache, loads=%d", loads)
	}
	ev := get("/api/v1/events?namespace=a")
	defer ev.Body.Close()
	if ct := ev.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}
	sc := bufio.NewScanner(ev.Body)
	next := func() string {
		for sc.Scan() {
			if e, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
				return e
			}
		}
		return ""
	}
	if e := next(); e != "ready" {
		t.Fatalf("first event %q", e)
	}
	changes <- struct{}{}
	if e := next(); e != "change" {
		t.Fatalf("event %q, want change", e)
	}
	get("/api/v1/graph?namespace=a").Body.Close()
	if loads != 2 {
		t.Fatalf("a change must drop the cached scan, loads=%d", loads)
	}
}

// A busy cluster signals changes without pause; a viewer is told to rescan at most once per MinRescan.
func TestEventsMinRescan(t *testing.T) {
	changes := make(chan struct{}, 1)
	s := &Server{DefaultNS: "a", Debounce: time.Millisecond, MinRescan: 300 * time.Millisecond,
		Watch: func(context.Context, string, bool) (<-chan struct{}, error) { return changes, nil }}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	ev, err := http.Get(srv.URL + "/api/v1/events?namespace=a")
	if err != nil {
		t.Fatal(err)
	}
	defer ev.Body.Close()
	sc := bufio.NewScanner(ev.Body)
	var at []time.Time
	for len(at) < 2 && sc.Scan() {
		switch sc.Text() {
		case "event: ready":
			changes <- struct{}{}
		case "event: change":
			at = append(at, time.Now())
			changes <- struct{}{}
		}
	}
	if len(at) < 2 || at[1].Sub(at[0]) < 250*time.Millisecond {
		t.Fatalf("rescans not spaced by MinRescan: %v", at)
	}
}
