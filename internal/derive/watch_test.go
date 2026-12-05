package derive

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"typhonhill.dev/adder/internal/config"
	"typhonhill.dev/adder/internal/pack"
	"typhonhill.dev/adder/internal/plan"
)

// writeFiles writes files, by slash-separated path, below dir.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		name = filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWatch(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		// run derives first, so the outputs of its plan are watched.
		run bool
		// want lists what the snapshot holds, by slash-separated path from the root, directories ending in a slash.
		want []string
	}{
		{
			name: "templates, partials, scanned directories, a use's scans, and outputs",
			files: map[string]string{
				config.FileName: `version: 1
partials: [templates/_*.tmpl]
derive:
  scans:
    Drivers: {dirs: ["drivers/*"], funcs: {name: ^New$}}
  outputs:
    - {template: templates/drivers.go.tmpl, path: drivers/drivers.gen.go}
packs:
  stores: {pack: store, with: {dirs: ["stores/*"], out: gen/stores}}
`,
				"go.mod":                     "module example.com/m\n",
				"templates/_head.tmpl":       `{{ define "head" }}package drivers{{ end }}`,
				"templates/drivers.go.tmpl":  "{{ template \"head\" }}\n\n// {{ range .Drivers }}{{ .Package }} {{ end }}\n",
				"templates/notes.txt":        "not read\n",
				"drivers/s3/s3.go":           "package s3\n\nfunc New() {}\n",
				"drivers/s3/README.md":       "not read\n",
				"drivers/local.go":           "package drivers\n",
				"stores/a/a.go":              "package a\n\nfunc NewStore() {}\n",
				"node_modules/left/index.js": "not read\n",
			},
			run: true,
			want: []string{
				config.FileName, "drivers/drivers.gen.go", "drivers/s3/", "drivers/s3/s3.go", "gen/stores/new_store.gen.go",
				"gen/stores/registry.gen.go", "go.mod", "stores/a/", "stores/a/a.go", "templates/_head.tmpl",
				"templates/drivers.go.tmpl",
			},
		},
		{
			name: "a configuration that has not planned, with a template not written yet",
			files: map[string]string{
				config.FileName: `version: 1
derive:
  scans:
    Drivers: {dirs: ["drivers/*"], funcs: {name: ^New$}}
  outputs:
    - {template: templates/drivers.go.tmpl, path: drivers/drivers.gen.go}
`,
				"drivers/s3/s3.go": "package s3\n\nfunc New() {}\n",
			},
			want: []string{config.FileName, "drivers/s3/", "drivers/s3/s3.go"},
		},
		{
			name: "every Go file and go.sum for a type-aware scan",
			files: map[string]string{
				config.FileName: `version: 1
derive:
  scans:
    Drivers: {dirs: ["drivers/*"], typeCheck: true, funcs: {name: ^New$}}
`,
				"go.mod":                "module example.com/m\n",
				"go.sum":                "",
				"main.go":               "package main\n",
				"internal/x/x.go":       "package x\n",
				"internal/x/x_test.go":  "package x\n",
				"drivers/s3/s3.go":      "package s3\n\nfunc New() {}\n",
				"testdata/fixture.go":   "package fixture\n",
				"nested/go.mod":         "module example.com/nested\n",
				"nested/n.go":           "package nested\n",
				"internal/x/README.txt": "not read\n",
			},
			want: []string{
				config.FileName, "drivers/s3/", "drivers/s3/s3.go", "go.mod", "go.sum", "internal/x/x.go", "main.go",
			},
		},
		{
			name: "the whole repository for a scanner without dirs",
			files: map[string]string{
				config.FileName: `version: 1
derive:
  scans:
    Env: {scanner: {name: env}}
`,
				"config/defaults.env": "A=1\n",
				".git/HEAD":           "ref: refs/heads/main\n",
			},
			want: []string{config.FileName, "config/defaults.env"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			writeFiles(t, root, tt.files)
			packs, err := pack.New([]pack.Pack{
				{Name: "store", FS: storePack},
				{Name: "local", Scanners: map[string]pack.Scanner{"env": func(context.Context, pack.ScanInput) ([]any, error) { return nil, nil }}},
			})
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(root, config.FileName)
			cfg, err := config.Load(file, packs)
			if err != nil {
				t.Fatal(err)
			}
			opts := Options{Root: root, Packs: packs}
			var p *plan.Plan
			if tt.run {
				if p, err = Run(context.Background(), cfg, opts); err != nil {
					t.Fatal(err)
				}
			}
			got := []string{}
			for name, stamp := range Watch(cfg, file, opts, p).Snapshot() {
				rel, err := filepath.Rel(root, name)
				if err != nil {
					t.Fatal(err)
				}
				rel = filepath.ToSlash(rel)
				if info, err := os.Stat(name); err == nil && info.IsDir() {
					if stamp != (Stamp{}) {
						t.Errorf("directory %s has stamp %v, want none", rel, stamp)
					}
					rel += "/"
				}
				got = append(got, rel)
			}
			slices.Sort(got)
			if !slices.Equal(got, tt.want) {
				t.Errorf("Snapshot holds %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWatchUnloaded(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{config.FileName: "version: [\n", "go.mod": "module example.com/m\n"})
	file := filepath.Join(root, config.FileName)
	got := slices.Sorted(maps.Keys(Watch(nil, file, Options{Root: root}, nil).Snapshot()))
	if want := []string{file, filepath.Join(root, "go.mod")}; !slices.Equal(got, want) {
		t.Errorf("Snapshot holds %q, want %q", got, want)
	}
}

func TestChangedDuring(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(root, "out")
	w := Watch(nil, filepath.Join(root, config.FileName), Options{Root: root, OutDir: out}, nil)
	start := time.Unix(100, 0)
	old, late := start.Add(-time.Second).UnixNano(), start.Add(time.Second).UnixNano()
	src, gen := filepath.Join(root, "a.go"), filepath.Join(out, "a.gen.go")
	wrote := &plan.Plan{Changes: []plan.Change{{Path: "a.gen.go", Status: plan.Updated}}}
	tests := []struct {
		name          string
		before, after Snapshot
		p             *plan.Plan
		want          bool
	}{
		{name: "nothing", before: Snapshot{src: {1, old}}, after: Snapshot{src: {1, old}}},
		{name: "a file edited", before: Snapshot{src: {1, old}}, after: Snapshot{src: {2, late}}, want: true},
		{name: "a file deleted", before: Snapshot{src: {1, old}}, after: Snapshot{}, want: true},
		{name: "an output the run wrote", before: Snapshot{gen: {1, old}}, after: Snapshot{gen: {2, late}}, p: wrote},
		{name: "an output the run removed", before: Snapshot{gen: {1, old}}, after: Snapshot{}, p: &plan.Plan{Changes: []plan.Change{{Path: "a.gen.go", Status: plan.Removed}}}},
		{name: "an output the run left unchanged, edited", before: Snapshot{gen: {1, old}}, after: Snapshot{gen: {2, late}}, p: &plan.Plan{Changes: []plan.Change{{Path: "a.gen.go", Status: plan.Unchanged}}}, want: true},
		{name: "a file first watched now, modified before the run", before: Snapshot{}, after: Snapshot{src: {1, old}}},
		{name: "a file first watched now, modified during the run", before: Snapshot{}, after: Snapshot{src: {1, late}}, want: true},
		{name: "a directory first watched now", before: Snapshot{}, after: Snapshot{root: {}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := w.ChangedDuring(tt.before, tt.after, start, tt.p); got != tt.want {
				t.Errorf("ChangedDuring = %v, want %v", got, tt.want)
			}
		})
	}
}
