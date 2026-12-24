// topo-impact: evidence-backed Kubernetes relationship graph, impact analysis and broken-reference checks.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/spro1/kubectl-topo-impact/pkg/source"
	"github.com/spro1/kubectl-topo-impact/pkg/topo"
	"github.com/spro1/kubectl-topo-impact/pkg/web"
)

var version = "dev" // set at build time: -ldflags "-X main.version=..."

func init() { // `go install …@vX.Y.Z` carries the module version but no -ldflags
	if bi, ok := debug.ReadBuildInfo(); ok && version == "dev" && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		version = strings.TrimPrefix(bi.Main.Version, "v")
	}
}

var usage = map[string]string{
	"en": `kubectl topo-impact - Kubernetes relationship graph with evidence and impact analysis

Usage:
  kubectl topo-impact serve  [-n NS] [--port 7070] [--open]          web UI on 127.0.0.1
  kubectl topo-impact scan   [-n NS | -A] [-o json|dot|mermaid|html] [--output FILE]
  kubectl topo-impact graph  KIND/NAME [--depth 2] [--direction up|down|both] [-o json|dot|mermaid|html]
  kubectl topo-impact impact KIND/NAME [--action delete|change|unavailable] [--depth 4] [-o text|json]
  kubectl topo-impact check  [-n NS] [-o text|json]                   exits 1 when problems are found
  kubectl topo-impact version

Source (all commands):
  --kubeconfig, --context, -n/--namespace, -A/--all-namespaces, --secrets=none|metadata
  -f PATH   read manifests (file or directory, repeatable) instead of a cluster

Language:
  --lang en|ko   (or KUBECTL_TOPO_LANG); default en
`,
	"ko": `kubectl topo-impact - 근거가 붙은 Kubernetes 관계 그래프와 영향 분석

사용법:
  kubectl topo-impact serve  [-n NS] [--port 7070] [--open]          127.0.0.1에서 웹 UI 실행
  kubectl topo-impact scan   [-n NS | -A] [-o json|dot|mermaid|html] [--output FILE]
  kubectl topo-impact graph  KIND/NAME [--depth 2] [--direction up|down|both] [-o json|dot|mermaid|html]
  kubectl topo-impact impact KIND/NAME [--action delete|change|unavailable] [--depth 4] [-o text|json]
  kubectl topo-impact check  [-n NS] [-o text|json]                   문제가 있으면 exit 1
  kubectl topo-impact version

입력 (모든 명령):
  --kubeconfig, --context, -n/--namespace, -A/--all-namespaces, --secrets=none|metadata
  -f PATH   클러스터 대신 매니페스트 파일·디렉터리를 읽음 (여러 번 지정 가능)

언어:
  --lang en|ko   (또는 KUBECTL_TOPO_LANG). 기본값 en
`,
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// preLang takes --lang out of args before anything else is parsed, so help and
// parse errors are localized too and --lang may appear anywhere.
func preLang(args []string) (string, []string) {
	lang := os.Getenv("KUBECTL_TOPO_LANG")
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "--lang" && i+1 < len(args) {
			lang = args[i+1]
			i++
		} else if v, ok := strings.CutPrefix(args[i], "--lang="); ok {
			lang = v
		} else {
			rest = append(rest, args[i])
		}
	}
	if lang == "" {
		lang = "en"
	}
	return lang, rest
}

func run(args []string, stdout, stderr io.Writer) int {
	lang, args := preLang(args)
	tr := func(format string, a ...any) string { return topo.Tr(lang, format, a...) }
	fail := func(err error) int { fmt.Fprintln(stderr, tr("error: %v", err)); return 2 }
	if !slices.Contains(topo.Languages, lang) {
		lang = "en"
		return fail(errors.New(tr("--lang must be en or ko")))
	}
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(stdout, usage[lang])
		return 0
	}
	cmd, args := args[0], args[1:]
	if cmd == "version" {
		fmt.Fprintln(stdout, version)
		return 0
	}
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage[lang]) }
	var (
		files                         multi
		kubeconfig, kctx, ns, secrets string
		all, open                     bool
		out, outFile, dir, action     string
		depth, port                   int
	)
	fs.Var(&files, "f", "")
	fs.StringVar(&kubeconfig, "kubeconfig", "", "")
	fs.StringVar(&kctx, "context", "", "")
	fs.StringVar(&ns, "n", "", "")
	fs.StringVar(&ns, "namespace", "", "")
	fs.BoolVar(&all, "A", false, "")
	fs.BoolVar(&all, "all-namespaces", false, "")
	fs.StringVar(&secrets, "secrets", "none", "")
	fs.StringVar(&out, "o", "", "")
	fs.StringVar(&outFile, "output", "", "")
	fs.StringVar(&dir, "direction", "both", "")
	fs.StringVar(&action, "action", "delete", "")
	fs.IntVar(&depth, "depth", 0, "")
	fs.IntVar(&port, "port", 7070, "")
	fs.BoolVar(&open, "open", false, "")

	var pos []string // allow flags after positional args, kubectl style
	for {
		if err := fs.Parse(args); err != nil {
			return 2
		}
		if fs.NArg() == 0 {
			break
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}

	switch cmd {
	case "scan", "graph", "impact", "check", "serve":
	default:
		return fail(errors.New(tr("unknown command %q (see --help)", cmd)))
	}
	if (cmd == "graph" || cmd == "impact") != (len(pos) == 1) || len(pos) > 1 {
		return fail(errors.New(tr("%s: unexpected arguments %v", cmd, pos)))
	}
	if secrets != "none" && secrets != "metadata" {
		return fail(errors.New(tr("--secrets must be none or metadata")))
	}
	// validate before --output is created, so a typo cannot truncate an existing file
	formats := []string{"", "text", "json"}
	if cmd == "scan" || cmd == "graph" {
		formats = []string{"", "json", "dot", "mermaid", "html"}
	}
	if !slices.Contains(formats, out) {
		return fail(errors.New(tr("unknown output %q", out)))
	}
	act := topo.Action(action)
	if act != topo.Delete && act != topo.Change && act != topo.Unavailable {
		return fail(errors.New(tr("--action must be delete, change or unavailable")))
	}
	if !slices.Contains([]string{"up", "down", "both"}, dir) {
		return fail(errors.New(tr("--direction must be up, down or both")))
	}
	co := source.ClusterOptions{Kubeconfig: kubeconfig, Context: kctx, Namespace: ns, AllNamespaces: all,
		Secrets: secrets == "metadata", UserAgent: "kubectl-topo-impact/" + version, Lang: lang}

	if cmd == "serve" {
		return serve(co, files, port, open, lang, stdout, stderr)
	}

	g, err := load(context.Background(), co, files)
	if err != nil {
		return fail(err)
	}
	if len(files) == 0 && !all && len(g.Scope.Namespaces) == 1 {
		ns = g.Scope.Namespaces[0]
	}
	for _, w := range g.Warnings {
		fmt.Fprintln(stderr, tr("warning: %s", w))
	}

	var id topo.NodeID
	if cmd == "graph" || cmd == "impact" { // before --output is created, so a wrong name cannot truncate an existing file
		if id, err = g.Lookup(pos[0], ns); err != nil {
			return fail(err)
		}
	}
	w := stdout
	var f *os.File
	if outFile != "" {
		if f, err = os.Create(outFile); err != nil {
			return fail(err)
		}
		w = f
	}
	code := 0

	switch cmd {
	case "scan", "graph":
		if cmd == "graph" {
			if depth == 0 {
				depth = 2
			}
			g = g.Subgraph(id, depth, dir)
		}
		switch out {
		case "", "json":
			err = topo.WriteJSON(w, g)
		case "dot":
			err = topo.WriteDOT(w, g)
		case "mermaid":
			err = topo.WriteMermaid(w, g)
		case "html":
			err = web.WriteHTML(w, g, lang)
		}
	case "impact":
		if depth == 0 {
			depth = 4
		}
		res := topo.Impact(g, id, act, depth)
		if out == "json" {
			err = topo.WriteJSON(w, res)
		} else {
			printImpact(w, g, res, tr)
		}
	case "check":
		res := topo.Check(g)
		if out == "json" {
			err = topo.WriteJSON(w, res)
		} else {
			printCheck(w, res, tr)
		}
		if len(res.Problems) > 0 {
			code = 1
		}
	}
	if f != nil {
		if cerr := f.Close(); err == nil {
			err = cerr // a failed close can mean the file was not fully written
		}
	}
	if err != nil {
		return fail(err)
	}
	return code
}

func load(ctx context.Context, co source.ClusterOptions, files []string) (*topo.Graph, error) {
	if len(files) > 0 {
		defNS := co.Namespace
		if defNS == "" {
			defNS = "default"
		}
		objs, opts, err := source.Files(files, defNS)
		if err != nil {
			return nil, err
		}
		opts.Lang = co.Lang
		return topo.Build(objs, opts), nil
	}
	objs, opts, err := source.Cluster(ctx, co)
	if err != nil {
		return nil, err
	}
	g := topo.Build(objs, opts)
	if len(opts.Namespaces) == 1 { // drop cluster-scoped objects (Nodes, PVs) unrelated to the namespace
		g = g.InNamespace(opts.Namespaces[0])
	}
	return g, nil
}

func serve(co source.ClusterOptions, files []string, port int, open bool, lang string, stdout, stderr io.Writer) int {
	tr := func(format string, a ...any) string { return topo.Tr(lang, format, a...) }
	fail := func(err error) int { fmt.Fprintln(stderr, tr("error: %v", err)); return 2 }
	s := &web.Server{Lang: lang}
	if len(files) > 0 { // manifests are read once; each namespace is a view of the same graph
		g, err := load(context.Background(), co, files)
		if err != nil {
			return fail(err)
		}
		set := map[string]bool{}
		for _, n := range g.Nodes {
			if n.Namespace != "" && !n.Synthetic {
				set[n.Namespace] = true
			}
		}
		names := make([]string, 0, len(set))
		for n := range set {
			names = append(names, n)
		}
		sort.Strings(names)
		if len(names) == 0 {
			names = []string{"default"}
		}
		s.DefaultNS = co.Namespace
		if !set[s.DefaultNS] {
			s.DefaultNS = names[0]
		}
		s.Load = func(_ context.Context, ns string) (*topo.Graph, error) { return g.InNamespace(ns), nil }
		s.LoadAll = func(context.Context) (*topo.Graph, error) { return g, nil }
		s.Namespaces = func(context.Context) ([]string, error) { return names, nil }
	} else {
		def, err := source.DefaultNamespace(co)
		if err != nil {
			return fail(err)
		}
		s.DefaultNS = def
		s.Load = func(ctx context.Context, ns string) (*topo.Graph, error) {
			o := co
			o.Namespace, o.AllNamespaces = ns, false
			if ns == "" {
				o.Namespace = def
			}
			return load(ctx, o, nil)
		}
		s.Namespaces = func(ctx context.Context) ([]string, error) { return source.Namespaces(ctx, co) }
		s.Watch = func(ctx context.Context, ns string, all bool) (<-chan struct{}, error) {
			if all {
				ns = ""
			} else if ns == "" {
				ns = def
			}
			return source.Watch(ctx, co, ns)
		}
		s.LoadAll = func(ctx context.Context) (*topo.Graph, error) {
			o := co
			o.Namespace, o.AllNamespaces = "", true
			return load(ctx, o, nil)
		}
	}

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return fail(err)
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/", ln.Addr().(*net.TCPAddr).Port)
	fmt.Fprintln(stdout, tr("Serving on %s (Ctrl+C to stop)", url))
	if open {
		openBrowser(url)
	}
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		c := make(chan os.Signal, 1)
		signal.Notify(c, os.Interrupt)
		<-c
		srv.Close()
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fail(err)
	}
	return 0
}

func openBrowser(url string) {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		c = exec.Command("open", url)
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		c = exec.Command("xdg-open", url)
	}
	_ = c.Start() // best effort; the URL is printed anyway
}

func printImpact(w io.Writer, g *topo.Graph, r topo.ImpactResult, tr func(string, ...any) string) {
	n := g.Node(r.Target)
	name := n.Name
	if n.Namespace != "" {
		name = n.Namespace + "/" + name
	}
	fmt.Fprintln(w, tr("Target  %s %s  (%s)", n.Kind, name, r.Action))
	section := func(title string, direct bool) {
		var lines []string
		for _, f := range r.Findings {
			if (len(f.Path) == 2) != direct {
				continue
			}
			label := f.Node.Short()
			if !direct {
				parts := make([]string, len(f.Path)-1)
				for i, p := range f.Path[1:] {
					parts[i] = p.Short()
				}
				label = strings.Join(parts, " -> ")
			}
			lines = append(lines, fmt.Sprintf("  %-16s %s\n  %-16s %s", strings.ToUpper(string(f.Severity)), label, "", f.Reason))
		}
		if len(lines) > 0 {
			fmt.Fprintf(w, "\n%s\n%s\n", tr(title), strings.Join(lines, "\n"))
		}
	}
	section("Direct impact", true)
	section("Indirect impact", false)
	if len(r.Findings) == 0 {
		fmt.Fprintln(w, "\n"+tr("No impact found by the modeled rules."))
	}
	if len(r.Unanalyzed) > 0 {
		fmt.Fprintf(w, "\n%s\n  %s\n", tr("Not analyzed (dependents with no rule for this action)"), strings.Join(r.Unanalyzed, "\n  "))
	}
	fmt.Fprintf(w, "\n%s\n  %s\n", tr("Limits"), strings.Join(r.Limits, "\n  "))
}

func printCheck(w io.Writer, r topo.CheckResult, tr func(string, ...any) string) {
	for _, p := range r.Problems {
		fmt.Fprintf(w, "%-14s %s  %s", strings.ToUpper(p.Code), p.Node.Namespaced(), p.Message)
		if p.FieldPath != "" {
			fmt.Fprintf(w, "  [%s]", p.FieldPath)
		}
		fmt.Fprintln(w)
	}
	fmt.Fprint(w, tr("%d problem(s)", len(r.Problems)))
	if r.Unverified > 0 {
		fmt.Fprint(w, tr(", %d reference(s) not verified (no permission or not collected)", r.Unverified))
	}
	fmt.Fprintln(w)
}
