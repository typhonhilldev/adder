package derive

import (
	"reflect"
	"slices"
	"testing"
	"testing/fstest"

	"typhonhill.dev/adder/internal/config"
	"typhonhill.dev/adder/internal/diag"
)

// graphLines describes g one line per node, marking those matched with a star, then one per edge.
func graphLines(g *DependencyGraph) []string {
	var lines []string
	for _, n := range g.Nodes {
		if n.Matched {
			lines = append(lines, n.ID+" *")
			continue
		}
		lines = append(lines, n.ID)
	}
	for _, e := range g.Edges {
		arrow := " -> "
		if e.Each {
			arrow = " -each-> "
		}
		lines = append(lines, e.From+arrow+e.To)
	}
	return lines
}

func TestGraph(t *testing.T) {
	templates := fstest.MapFS{
		"templates/drivers.go.tmpl":       {Data: []byte("{{ template \"license\" . }}\npackage drivers\n{{ range .Drivers }}{{ .Name }}{{ end }}\n")},
		"templates/page.md.tmpl":          {Data: []byte("# {{ .Item.Name }}\n")},
		"templates/partials/license.tmpl": {Data: []byte(`{{ define "license" }}// {{ .Vars.License }}{{ end }}`)},
		"templates/partials/unused.tmpl":  {Data: []byte(`{{ define "unused" }}{{ end }}`)},
		"templates/broken.tmpl":           {Data: []byte(`{{ .Drivers`)},
	}
	repo := fstest.MapFS{
		"go.mod":               {Data: []byte("module example.com/m\n")},
		"drivers/s3/s3.go":     {Data: []byte("package s3\n")},
		"docs/sections/a.md":   {Data: []byte("a\n")},
		"cmd/tool/main.go":     {Data: []byte("package main\n")},
		"drivers/s3/README.md": {Data: []byte("s3\n")},
	}
	at := diag.Pos{File: "adder.yaml", Line: 7}
	cfg := func() *config.Config {
		return &config.Config{
			Version:  1,
			Partials: []config.Partial{{Pattern: "templates/partials/*.tmpl", Pos: at}},
			Derive: config.Derive{
				Scans: map[string]config.Scan{
					"Drivers":  {Dirs: []string{"drivers/*"}},
					"Sections": {Dirs: []string{"docs/sections"}, Files: &config.FileMatch{}},
					"Tools":    {Dirs: []string{"cmd/*"}},
				},
				Outputs: []config.Output{
					{Template: "templates/drivers.go.tmpl", Path: "drivers/drivers.gen.go", Pos: at},
					{Template: "templates/page.md.tmpl", Path: "docs/{{ .Item.Name }}", Each: "Sections", Pos: at},
				},
			},
		}
	}
	whole := []string{
		"output:docs/{{ .Item.Name }}",
		"output:drivers/drivers.gen.go",
		"partial:templates/partials/license.tmpl",
		"partial:templates/partials/unused.tmpl",
		"scan:Drivers",
		"scan:Sections",
		"scan:Tools",
		"template:templates/drivers.go.tmpl",
		"template:templates/page.md.tmpl",
		"partial:templates/partials/license.tmpl -> template:templates/drivers.go.tmpl",
		"scan:Drivers -> template:templates/drivers.go.tmpl",
		"scan:Sections -each-> output:docs/{{ .Item.Name }}",
		"template:templates/drivers.go.tmpl -> output:drivers/drivers.gen.go",
		"template:templates/page.md.tmpl -> output:docs/{{ .Item.Name }}",
	}
	drivers := []string{
		"output:drivers/drivers.gen.go",
		"scan:Drivers *",
		"template:templates/drivers.go.tmpl",
		"scan:Drivers -> template:templates/drivers.go.tmpl",
		"template:templates/drivers.go.tmpl -> output:drivers/drivers.gen.go",
	}

	tests := []struct {
		name     string
		setup    func(cfg *config.Config)
		start    *Start
		want     []string
		wantCode diag.Code
	}{
		{name: "every output", want: whole},
		{name: "from a scanned file", start: &Start{Repo: []string{"drivers/s3/s3.go"}}, want: drivers},
		{name: "from a file not created yet", start: &Start{Repo: []string{"drivers/gcs/gcs.go"}}, want: drivers},
		{name: "from a directory holding scanned directories", start: &Start{Repo: []string{"drivers"}}, want: drivers},
		{
			name:  "from a partial",
			start: &Start{Templates: []string{"templates/partials/license.tmpl"}},
			want: []string{
				"output:drivers/drivers.gen.go",
				"partial:templates/partials/license.tmpl *",
				"template:templates/drivers.go.tmpl",
				"partial:templates/partials/license.tmpl -> template:templates/drivers.go.tmpl",
				"template:templates/drivers.go.tmpl -> output:drivers/drivers.gen.go",
			},
		},
		{
			name:  "from a template and a listed file",
			start: &Start{Repo: []string{"docs/sections/b.md"}, Templates: []string{"templates/page.md.tmpl"}},
			want: []string{
				"output:docs/{{ .Item.Name }}",
				"scan:Sections *",
				"template:templates/page.md.tmpl *",
				"scan:Sections -each-> output:docs/{{ .Item.Name }}",
				"template:templates/page.md.tmpl -> output:docs/{{ .Item.Name }}",
			},
		},
		{
			name:  "from a scan no output reads",
			start: &Start{Repo: []string{"cmd/tool/main.go"}},
			want:  []string{"scan:Tools *"},
		},
		{
			name:  "from the directory of every template",
			start: &Start{Templates: []string{"templates"}},
			want: []string{
				"output:docs/{{ .Item.Name }}",
				"output:drivers/drivers.gen.go",
				"partial:templates/partials/license.tmpl *",
				"partial:templates/partials/unused.tmpl *",
				"template:templates/drivers.go.tmpl *",
				"template:templates/page.md.tmpl *",
				"partial:templates/partials/license.tmpl -> template:templates/drivers.go.tmpl",
				"template:templates/drivers.go.tmpl -> output:drivers/drivers.gen.go",
				"template:templates/page.md.tmpl -> output:docs/{{ .Item.Name }}",
			},
		},
		{name: "from a file no scan reads", start: &Start{Repo: []string{"drivers/s3/README.md"}}, want: nil},
		{name: "from nothing", start: &Start{}, want: nil},
		{
			name: "two outputs of one template",
			setup: func(cfg *config.Config) {
				cfg.Derive.Outputs = append(cfg.Derive.Outputs, config.Output{Template: "templates/drivers.go.tmpl", Path: "drivers/copy.gen.go", Pos: at})
			},
			start: &Start{Repo: []string{"drivers/s3"}},
			want: []string{
				"output:drivers/copy.gen.go",
				"output:drivers/drivers.gen.go",
				"scan:Drivers *",
				"template:templates/drivers.go.tmpl",
				"scan:Drivers -> template:templates/drivers.go.tmpl",
				"template:templates/drivers.go.tmpl -> output:drivers/copy.gen.go",
				"template:templates/drivers.go.tmpl -> output:drivers/drivers.gen.go",
			},
		},
		{
			name: "a template that does not parse",
			setup: func(cfg *config.Config) {
				cfg.Derive.Outputs = append(cfg.Derive.Outputs, config.Output{Template: "templates/broken.tmpl", Path: "broken.txt", Pos: at})
			},
			wantCode: diag.TemplateSyntax,
		},
		{
			name:     "partials that do not load",
			setup:    func(cfg *config.Config) { cfg.Partials = []config.Partial{{Pattern: "missing/*.tmpl", Pos: at}} },
			wantCode: diag.NoMatch,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := cfg()
			if tt.setup != nil {
				tt.setup(c)
			}
			g, err := Graph(c, Sources{Repo: repo, Templates: templates}, tt.start)
			if tt.wantCode != "" {
				if list := diag.From(err); len(list) == 0 || list[0].Code != tt.wantCode {
					t.Errorf("Graph() error = %v, want %s", err, tt.wantCode)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := graphLines(g); !slices.Equal(got, tt.want) {
				t.Errorf("Graph() =\n%q\nwant\n%q", got, tt.want)
			}
		})
	}
}

func TestGraphGenerators(t *testing.T) {
	templates := fstest.MapFS{
		"templates/drivers.go.tmpl":       {Data: []byte("package drivers\n{{ range .Drivers }}{{ .Name }}{{ end }}\n")},
		"templates/new/driver.go.tmpl":    {Data: []byte("{{ template \"license\" . }}\npackage {{ .Inputs.name }}\n")},
		"templates/new/cache.go.tmpl":     {Data: []byte("package {{ .Inputs.name }}\n")},
		"templates/new/broken.tmpl":       {Data: []byte(`{{ .Inputs.name`)},
		"templates/partials/license.tmpl": {Data: []byte(`{{ define "license" }}// {{ .Vars.License }}{{ end }}`)},
	}
	at := diag.Pos{File: "adder.yaml", Line: 9}
	cfg := func() *config.Config {
		return &config.Config{
			Version:  1,
			Partials: []config.Partial{{Pattern: "templates/partials/*.tmpl", Pos: at}},
			Derive: config.Derive{
				Scans: map[string]config.Scan{
					"Drivers": {Dirs: []string{"drivers/*"}},
					"Kinds":   {Dirs: []string{"kinds"}, Values: &config.ValueMatch{}},
					"Layout":  {Dirs: []string{"layout"}, Files: &config.FileMatch{}},
					"Notes":   {Dirs: []string{"notes"}, Files: &config.FileMatch{}},
					"Tools":   {Dirs: []string{"cmd/*"}},
				},
				Outputs: []config.Output{{Template: "templates/drivers.go.tmpl", Path: "drivers/drivers.gen.go", Pos: at}},
			},
			Generators: map[string]config.Generator{
				"driver": {
					Inputs: map[string]config.Input{
						"name":  {Unique: "Drivers.Package"},
						"kind":  {ValuesFrom: "Kinds.Name"},
						"cache": {Type: "bool"},
					},
					Files: []config.File{
						{Template: "templates/new/driver.go.tmpl", Path: "drivers/{{ .Inputs.name }}/{{ .Inputs.name }}.go", Pos: at},
						{Template: "templates/new/cache.go.tmpl", Path: "{{ (index .Layout 0).Dir }}/{{ .Inputs.name }}/cache.go", When: "cache", Pos: at},
					},
					Message: "See {{ len .Notes }} notes.",
				},
				"registry": {Files: []config.File{{Template: "templates/drivers.go.tmpl", Path: "drivers/copy.go", Pos: at}}},
			},
		}
	}

	tests := []struct {
		name     string
		setup    func(cfg *config.Config)
		start    *Start
		want     []string
		wantCode diag.Code
	}{
		{
			name: "every generator",
			want: []string{
				"generator:driver",
				"generator:registry",
				"output:drivers/drivers.gen.go",
				"partial:templates/partials/license.tmpl",
				"scan:Drivers",
				"scan:Kinds",
				"scan:Layout",
				"scan:Notes",
				"scan:Tools",
				"template:templates/drivers.go.tmpl",
				"template:templates/new/cache.go.tmpl",
				"template:templates/new/driver.go.tmpl",
				"partial:templates/partials/license.tmpl -> template:templates/new/driver.go.tmpl",
				"scan:Drivers -> generator:driver",
				"scan:Drivers -> template:templates/drivers.go.tmpl",
				"scan:Kinds -> generator:driver",
				"scan:Layout -> generator:driver",
				"scan:Notes -> generator:driver",
				"template:templates/drivers.go.tmpl -> generator:registry",
				"template:templates/drivers.go.tmpl -> output:drivers/drivers.gen.go",
				"template:templates/new/cache.go.tmpl -> generator:driver",
				"template:templates/new/driver.go.tmpl -> generator:driver",
			},
		},
		{
			name:  "from a generator's template",
			start: &Start{Templates: []string{"templates/new/cache.go.tmpl"}},
			want: []string{
				"generator:driver",
				"template:templates/new/cache.go.tmpl *",
				"template:templates/new/cache.go.tmpl -> generator:driver",
			},
		},
		{
			name:  "from a partial",
			start: &Start{Templates: []string{"templates/partials/license.tmpl"}},
			want: []string{
				"generator:driver",
				"partial:templates/partials/license.tmpl *",
				"template:templates/new/driver.go.tmpl",
				"partial:templates/partials/license.tmpl -> template:templates/new/driver.go.tmpl",
				"template:templates/new/driver.go.tmpl -> generator:driver",
			},
		},
		{
			name:  "from a template an output and a generator render",
			start: &Start{Repo: []string{"drivers/gcs/gcs.go"}},
			want: []string{
				"generator:driver",
				"generator:registry",
				"output:drivers/drivers.gen.go",
				"scan:Drivers *",
				"template:templates/drivers.go.tmpl",
				"scan:Drivers -> generator:driver",
				"scan:Drivers -> template:templates/drivers.go.tmpl",
				"template:templates/drivers.go.tmpl -> generator:registry",
				"template:templates/drivers.go.tmpl -> output:drivers/drivers.gen.go",
			},
		},
		{
			name:  "from a scan a message refers to",
			start: &Start{Repo: []string{"notes/a.md"}},
			want:  []string{"generator:driver", "scan:Notes *", "scan:Notes -> generator:driver"},
		},
		{
			name: "from a template of a generator that others run",
			setup: func(cfg *config.Config) {
				cfg.Generators["bundle"] = config.Generator{Run: []config.Run{{Generator: "driver", When: "cache"}}}
				cfg.Generators["outer"] = config.Generator{Run: []config.Run{{Generator: "bundle"}}}
			},
			start: &Start{Templates: []string{"templates/new/cache.go.tmpl"}},
			want: []string{
				"generator:bundle",
				"generator:driver",
				"generator:outer",
				"template:templates/new/cache.go.tmpl *",
				"generator:bundle -> generator:outer",
				"generator:driver -> generator:bundle",
				"template:templates/new/cache.go.tmpl -> generator:driver",
			},
		},
		{
			name: "a generator's template that does not parse",
			setup: func(cfg *config.Config) {
				cfg.Generators["broken"] = config.Generator{Files: []config.File{{Template: "templates/new/broken.tmpl", Path: "x.go", Pos: at}}}
			},
			wantCode: diag.TemplateSyntax,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := cfg()
			if tt.setup != nil {
				tt.setup(c)
			}
			g, err := Graph(c, Sources{Repo: fstest.MapFS{}, Templates: templates}, tt.start)
			if tt.wantCode != "" {
				if list := diag.From(err); len(list) == 0 || list[0].Code != tt.wantCode {
					t.Errorf("Graph() error = %v, want %s", err, tt.wantCode)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := graphLines(g); !slices.Equal(got, tt.want) {
				t.Errorf("Graph() =\n%q\nwant\n%q", got, tt.want)
			}
		})
	}
}

func TestGraphNodes(t *testing.T) {
	// One graph holds a node of each kind, so the table is of the nodes it has.
	templates := fstest.MapFS{
		"list.tmpl": {Data: []byte(`{{ template "x" }}{{ .Cmds }}`)},
		"_x.tmpl":   {Data: []byte(`{{ define "x" }}{{ end }}`)},
	}
	cfg := &config.Config{
		Version:  1,
		Partials: []config.Partial{{Pattern: "_*.tmpl"}},
		Derive: config.Derive{
			Scans: map[string]config.Scan{
				"Cmds": {Dirs: []string{"cmds/*", "tools/*"}, Types: &config.TypeMatch{}},
				"Env":  {Scanner: &config.ScannerMatch{Name: "env"}},
			},
			Outputs: []config.Output{{Template: "list.tmpl", Path: "cmds/list.txt"}},
		},
		Generators: map[string]config.Generator{"cmd": {Files: []config.File{{Template: "list.tmpl", Path: "cmds/x.txt"}}}},
	}
	g, err := Graph(cfg, Sources{Repo: fstest.MapFS{}, Templates: templates}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		want Node
	}{
		{name: "a generator", want: Node{ID: "generator:cmd", Kind: NodeGenerator, Name: "cmd"}},
		{name: "an output", want: Node{ID: "output:cmds/list.txt", Kind: NodeOutput, Path: "cmds/list.txt"}},
		{name: "a partial", want: Node{ID: "partial:_x.tmpl", Kind: NodePartial, Path: "_x.tmpl"}},
		{name: "a scan", want: Node{ID: "scan:Cmds", Kind: NodeScan, Name: "Cmds", ScanKind: "types", Dirs: []string{"cmds/*", "tools/*"}}},
		{name: "a scanner's scan", want: Node{ID: "scan:Env", Kind: NodeScan, Name: "Env", ScanKind: "scanner"}},
		{name: "a template", want: Node{ID: "template:list.tmpl", Kind: NodeTemplate, Path: "list.tmpl"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			i := slices.IndexFunc(g.Nodes, func(n Node) bool { return n.ID == tt.want.ID })
			if i < 0 {
				t.Fatalf("no node %q in %v", tt.want.ID, g.Nodes)
			}
			if !reflect.DeepEqual(g.Nodes[i], tt.want) {
				t.Errorf("node = %+v, want %+v", g.Nodes[i], tt.want)
			}
		})
	}
}
