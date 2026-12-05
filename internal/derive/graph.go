package derive

import (
	"cmp"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"typhonhill.dev/adder/internal/config"
	"typhonhill.dev/adder/internal/diag"
	"typhonhill.dev/adder/internal/scan"
)

// DependencyGraph is what each derived output and generator depends on, for adder graph: its scans, templates,
// and partials.
type DependencyGraph struct {
	// Nodes are sorted by ID, and Edges by the IDs of their ends.
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

// Kinds of node.
const (
	NodeScan      = "scan"
	NodeTemplate  = "template"
	NodePartial   = "partial"
	NodeOutput    = "output"
	NodeGenerator = "generator"
)

// Node is a scan, template, partial, output, or generator.
type Node struct {
	// ID is stable and unique within the configuration, but opaque: readers use the other fields.
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Name is a scan's or generator's. ScanKind and Dirs describe a scan: ScanKind is funcs, types, values, files,
	// or scanner.
	Name     string   `json:"name,omitempty"`
	ScanKind string   `json:"scanKind,omitempty"`
	Dirs     []string `json:"dirs,omitempty"`
	// Path is a template's or partial's, in the directory holding adder.yaml or in its pack, or an output's, which
	// is a path template for an output with each.
	Path string `json:"path,omitempty"`
	// Pack and Use name the pack the node comes from and the use it belongs to.
	Pack string `json:"pack,omitempty"`
	Use  string `json:"use,omitempty"`
	// Matched reports that a path the graph starts from matched the node.
	Matched bool `json:"matched,omitempty"`
}

// Edge runs from a node to one that depends on it, such as from a generator to those that run it.
type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Each marks the edge from the scan an output renders a file for each item of.
	Each bool `json:"each,omitempty"`
}

// Start is the slash-separated paths a graph starts from: Repo relative to the repository root, which match
// scans, and Templates relative to the directory holding adder.yaml, which match its templates and partials.
// Either holds a directory to match everything in it.
type Start struct {
	Repo, Templates []string
}

// Graph returns what each derived output and generator depends on, from the configuration and its templates alone:
// templates are parsed but not rendered, and no scan runs. With start, it holds only the nodes the paths match and
// those they reach.
func Graph(cfg *config.Config, src Sources, start *Start) (*DependencyGraph, error) {
	var all []prepared
	var problems diag.List
	for _, u := range units(cfg, src) {
		set, err := templates(u, src)
		problems = append(problems, diag.From(err)...)
		all = append(all, prepared{unit: u, set: set})
	}
	borrowed, err := borrowedTemplates(cfg, src)
	problems = append(problems, diag.From(err)...)
	if err := problems.Err(); err != nil {
		return nil, err
	}

	g := &graphBuilder{nodes: make(map[string]*Node), edges: make(map[Edge]bool)}
	byUse := make(map[string]prepared, len(all))
	for _, u := range all {
		byUse[u.use] = u
		names := slices.Sorted(maps.Keys(u.cfg.Derive.Scans))
		for _, name := range names {
			s := u.cfg.Derive.Scans[name]
			n := g.add(Node{ID: nodeID(NodeScan, name, u.pack, u.use), Kind: NodeScan, Name: name, ScanKind: scanKind(s), Dirs: s.Dirs, Pack: u.pack, Use: u.use})
			n.Matched = start != nil && slices.ContainsFunc(start.Repo, func(p string) bool { return scan.Reads(src.Repo, s, p, isDir(src.Repo, p)) })
		}
		g.partials(u, src, start)
		for _, out := range u.cfg.Derive.Outputs {
			r := u
			if out.Pack != "" && u.pack == "" {
				r = borrowed[out.Pack] // a pack's template rendered with the configuration's own scans
				g.partials(r, src, start)
			}
			tmpl := g.add(Node{ID: nodeID(NodeTemplate, out.Template, out.Pack, out.Use), Kind: NodeTemplate, Path: out.Template, Pack: out.Pack, Use: out.Use})
			tmpl.Matched = start != nil && r.pack == "" && within(src.Templates, start.Templates, out.Template)
			output := g.add(Node{ID: nodeID(NodeOutput, out.Path, u.pack, u.use), Kind: NodeOutput, Path: out.Path, Pack: u.pack, Use: u.use})
			g.edges[Edge{From: tmpl.ID, To: output.ID}] = true
			if out.Each != "" {
				g.edges[Edge{From: nodeID(NodeScan, out.Each, u.pack, u.use), To: output.ID, Each: true}] = true
			}
			problems = append(problems, g.template(r, u.unit, tmpl.ID, out.Template, out.Pos, names)...)
		}
	}
	for _, command := range slices.Sorted(maps.Keys(cfg.Generators)) {
		gen := cfg.Generators[command]
		u := byUse[gen.Use]
		names := slices.Sorted(maps.Keys(u.cfg.Derive.Scans))
		node := g.add(Node{ID: nodeID(NodeGenerator, command, gen.Pack, gen.Use), Kind: NodeGenerator, Name: command, Pack: gen.Pack, Use: gen.Use})
		scanned := func(name string) {
			g.edges[Edge{From: nodeID(NodeScan, name, u.pack, u.use), To: node.ID}] = true
		}
		for _, in := range gen.Inputs {
			for _, ref := range []string{in.ValuesFrom, in.Unique} {
				if name, _, ok := strings.Cut(ref, "."); ok {
					scanned(name)
				}
			}
		}
		for _, r := range gen.Run {
			run := cfg.Generators[r.Generator]
			g.edges[Edge{From: nodeID(NodeGenerator, r.Generator, run.Pack, run.Use), To: node.ID}] = true
		}
		texts := []string{gen.Message}
		for _, file := range gen.Files {
			texts = append(texts, file.Path)
			r, pack := u, gen.Pack
			if file.Pack != "" {
				r, pack = borrowed[file.Pack], file.Pack // a pack's template rendered with the configuration's own scans
				g.partials(r, src, start)
			}
			tmpl := g.add(Node{ID: nodeID(NodeTemplate, file.Template, pack, gen.Use), Kind: NodeTemplate, Path: file.Template, Pack: pack, Use: gen.Use})
			tmpl.Matched = start != nil && r.pack == "" && within(src.Templates, start.Templates, file.Template)
			g.edges[Edge{From: tmpl.ID, To: node.ID}] = true
			problems = append(problems, g.template(r, u.unit, tmpl.ID, file.Template, file.Pos, names)...)
		}
		for _, text := range texts {
			for _, name := range u.set.TextReferences(text, names) {
				scanned(name)
			}
		}
	}
	if err := problems.Err(); err != nil {
		return nil, err
	}
	if start != nil {
		g.prune()
	}

	graph := &DependencyGraph{Nodes: make([]Node, 0, len(g.nodes)), Edges: make([]Edge, 0, len(g.edges))}
	for _, id := range slices.Sorted(maps.Keys(g.nodes)) {
		graph.Nodes = append(graph.Nodes, *g.nodes[id])
	}
	graph.Edges = slices.AppendSeq(graph.Edges, maps.Keys(g.edges))
	slices.SortFunc(graph.Edges, func(a, b Edge) int { return cmp.Or(strings.Compare(a.From, b.From), strings.Compare(a.To, b.To)) })
	return graph, nil
}

// graphBuilder collects a graph's nodes, by ID, and its edges.
type graphBuilder struct {
	nodes map[string]*Node
	edges map[Edge]bool
}

// add adds n unless a node with its ID is there already, and returns the node with that ID.
func (g *graphBuilder) add(n Node) *Node {
	if found, ok := g.nodes[n.ID]; ok {
		return found
	}
	g.nodes[n.ID] = &n
	return &n
}

// template adds the edges to the template node id, of the template name in r's set, from the scans of u it refers
// to, among names, and the partials it includes.
func (g *graphBuilder) template(r prepared, u unit, id, name string, decl diag.Pos, names []string) diag.List {
	refs, err := r.set.References(name, names)
	if err != nil {
		return r.locate(err, decl)
	}
	for _, ref := range refs {
		g.edges[Edge{From: nodeID(NodeScan, ref, u.pack, u.use), To: id}] = true
	}
	included, err := r.set.Includes(name)
	if err != nil {
		return r.locate(err, decl)
	}
	for _, partial := range included {
		g.edges[Edge{From: nodeID(NodePartial, partial, r.pack, ""), To: id}] = true
	}
	return nil
}

// partials adds the unit's partial files. Those of a pack are shared by its uses.
func (g *graphBuilder) partials(u prepared, src Sources, start *Start) {
	for _, partial := range u.set.Partials() {
		n := g.add(Node{ID: nodeID(NodePartial, partial, u.pack, ""), Kind: NodePartial, Path: partial, Pack: u.pack})
		n.Matched = start != nil && u.pack == "" && within(src.Templates, start.Templates, partial)
	}
}

// prune leaves the matched nodes and those they reach, and the edges between them.
func (g *graphBuilder) prune() {
	next := make(map[string][]string)
	for e := range g.edges {
		next[e.From] = append(next[e.From], e.To)
	}
	reached := make(map[string]bool)
	var visit func(id string)
	visit = func(id string) {
		if !reached[id] {
			reached[id] = true
			for _, to := range next[id] {
				visit(to)
			}
		}
	}
	for id, n := range g.nodes {
		if n.Matched {
			visit(id)
		}
	}
	maps.DeleteFunc(g.nodes, func(id string, _ *Node) bool { return !reached[id] })
	maps.DeleteFunc(g.edges, func(e Edge, _ bool) bool { return !reached[e.From] })
}

// nodeID names a node by its kind and name, with the pack it comes from and the use it belongs to, in the words of
// generated-code headers, such as "template:templates/registry.go.tmpl in pack store for cache".
func nodeID(kind, name, pack, use string) string {
	id := kind + ":" + name
	if pack != "" {
		id += " in pack " + pack
	}
	if use != "" {
		id += " for " + use
	}
	return id
}

func scanKind(s config.Scan) string {
	switch {
	case s.Scanner != nil:
		return "scanner"
	case s.Files != nil:
		return "files"
	case s.Types != nil:
		return "types"
	case s.Values != nil:
		return "values"
	default:
		return "funcs"
	}
}

// within reports whether name is one of paths, or in one that is a directory of fsys.
func within(fsys fs.FS, paths []string, name string) bool {
	return slices.ContainsFunc(paths, func(p string) bool {
		return p == name || (isDir(fsys, p) && (p == "." || strings.HasPrefix(name, p+"/")))
	})
}

func isDir(fsys fs.FS, name string) bool {
	info, err := fs.Stat(fsys, name)
	return err == nil && info.IsDir()
}
