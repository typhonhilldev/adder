package cli

import (
	"cmp"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"typhonhill.dev/adder/internal/derive"
)

// graphReport is what graph reports.
type graphReport struct {
	*derive.DependencyGraph
	problems
}

// chart is the graph of one configuration, with its directory when graph runs over several.
type chart struct {
	dir   string
	graph *derive.DependencyGraph
}

func newGraphCommand(opts *globalOptions) *cobra.Command {
	var from []string
	cmd := &cobra.Command{
		Use:   "graph [directories]",
		Short: "Show which outputs and generators depend on which scans, templates, and partials",
		Long: `graph prints a Mermaid flowchart of what each derived output and generator depends on: the scans its
templates read, the templates, and the partials they include. It reads adder.yaml and the templates, and runs no
scan. With --from, it shows only what the given files or directories reach, such as the outputs and generators a
change can affect.
With directory patterns, such as ./... or ./services/api, it runs over every adder.yaml they match, each a
subgraph.`,
		Args: patternArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if opts.format != formatText && opts.format != formatJSON {
				return &usageError{fmt.Errorf("graph prints a flowchart and cannot be combined with --format %s", opts.format), cmd.CommandPath()}
			}
			var charts []chart
			newReport := func() report {
				return &graphReport{DependencyGraph: &derive.DependencyGraph{Nodes: []derive.Node{}, Edges: []derive.Edge{}}}
			}
			err := runConfigs(cmd, opts, args, newReport, func(run configRun, r report) error {
				src, closeSources, err := opts.open(run.cfg, run.root)
				if err != nil {
					return err
				}
				defer closeSources()
				var start *derive.Start
				if cmd.Flags().Changed("from") {
					start = &derive.Start{Repo: inside(run.root, from), Templates: inside(run.cfg.Dir, from)}
				}
				g, err := derive.Graph(run.cfg, src, start)
				if err != nil {
					return err
				}
				r.(*graphReport).DependencyGraph = g
				c := chart{graph: g}
				if run.several {
					c.dir = cmp.Or(run.prefix, ".")
				}
				charts = append(charts, c)
				return nil
			})
			if !opts.json && len(charts) > 0 {
				printGraph(cmd.OutOrStdout(), charts)
			}
			return err
		},
	}
	cmd.Flags().StringArrayVar(&from, "from", nil, "show only what this file or directory reaches; repeat it for several")
	return cmd
}

// inside returns the paths, given from the current directory, that are in dir, as slash-separated paths relative
// to it.
func inside(dir string, paths []string) []string {
	var in []string
	for _, p := range paths {
		if rel, err := rootRelative(dir, p); err == nil {
			in = append(in, rel)
		}
	}
	return in
}

// printGraph writes the charts as one Mermaid flowchart, each configuration with nodes in a subgraph of its own
// when there are several, whose ID starts its nodes' IDs, and the nodes --from matched in the class from.
func printGraph(w io.Writer, charts []chart) {
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	var edges []string
	matched := false
	for _, c := range charts {
		indent, prefix := "  ", ""
		if c.dir != "" && len(c.graph.Nodes) == 0 {
			continue // nothing --from matched is in the configuration
		}
		if c.dir != "" {
			prefix = mermaidEscape(c.dir) + "__"
			fmt.Fprintf(&b, "  subgraph %s[\"%s\"]\n", prefix, mermaidLabel.Replace(c.dir))
			indent = "    "
		}
		for _, n := range c.graph.Nodes {
			class := ""
			if n.Matched {
				class, matched = ":::from", true
			}
			fmt.Fprintf(&b, "%s%s%s[\"%s\"]%s\n", indent, prefix, mermaidID(n.ID), nodeLabel(n), class)
		}
		if c.dir != "" {
			b.WriteString("  end\n")
		}
		for _, e := range c.graph.Edges {
			arrow := "-->"
			if e.Each {
				arrow = "-->|each|"
			}
			edges = append(edges, fmt.Sprintf("  %s%s %s %s%s\n", prefix, mermaidID(e.From), arrow, prefix, mermaidID(e.To)))
		}
	}
	b.WriteString(strings.Join(edges, ""))
	if matched {
		b.WriteString("  classDef from stroke-width:3px\n")
	}
	_, _ = io.WriteString(w, b.String()) // nothing useful can be done when standard output fails
}

// nodeLabel is what a node shows: a scan's name, kind, and directories, a generator's name, or a path, then the
// pack and use it comes from.
func nodeLabel(n derive.Node) string {
	lines := []string{n.Path}
	switch n.Kind {
	case derive.NodeScan:
		kind := n.ScanKind
		if len(n.Dirs) > 0 {
			kind += " in " + strings.Join(n.Dirs, ", ")
		}
		lines = []string{n.Name, kind}
	case derive.NodeGenerator:
		lines = []string{n.Name, "generator"}
	}
	switch {
	case n.Use != "":
		lines = append(lines, fmt.Sprintf("in pack %s for %s", n.Pack, n.Use))
	case n.Pack != "":
		lines = append(lines, "in pack "+n.Pack)
	}
	for i, line := range lines {
		lines[i] = mermaidLabel.Replace(line)
	}
	return strings.Join(lines, "<br/>")
}

// mermaidLabel writes the characters Mermaid would read as markup in a quoted label as its entity codes.
var mermaidLabel = strings.NewReplacer(`#`, "#35;", `"`, "#34;", `&`, "#38;", `<`, "#60;", `>`, "#62;")

// mermaidID is a node's ID as a Mermaid node ID: its kind, then _ and the rest escaped, so scan:Drivers is
// scan_Drivers, which is never a keyword such as end.
func mermaidID(id string) string {
	kind, rest, _ := strings.Cut(id, ":")
	return kind + "_" + mermaidEscape(rest)
}

// mermaidEscape writes every byte of s other than an ASCII letter or digit as _ and two hex digits, so the result
// can be part of a Mermaid ID, and never holds __.
func mermaidEscape(s string) string {
	var b strings.Builder
	for i := range len(s) {
		switch c := s[i]; {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "_%02x", c)
		}
	}
	return b.String()
}
