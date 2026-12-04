// Package derive rebuilds files whose content follows from the repository's source code.
package derive

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"golang.org/x/mod/modfile"

	"typhonhill.dev/adder/internal/config"
	"typhonhill.dev/adder/internal/diag"
	"typhonhill.dev/adder/internal/header"
	"typhonhill.dev/adder/internal/pack"
	"typhonhill.dev/adder/internal/plan"
	"typhonhill.dev/adder/internal/render"
	"typhonhill.dev/adder/internal/scan"
)

// Sources are the file systems a plan reads from.
type Sources struct {
	// Repo is the repository root holding the scanned code and go.mod.
	Repo fs.FS
	// Templates is the directory holding the configuration file; template paths resolve against it.
	Templates fs.FS
	// Existing holds the current outputs. Nil means none exist yet.
	Existing fs.FS

	// RepoDir, TemplatesDir, and ExistingDir name the directories behind each file system. They affect the file
	// paths reported in diagnostics, and type-aware scans read the repository from RepoDir, so it must be set
	// for them.
	RepoDir, TemplatesDir, ExistingDir string

	// Overlay holds files Repo has that are not on disk yet, by slash-separated path, for type-aware scans.
	Overlay map[string][]byte

	// Packs are the packs adder was built with. Nil means none.
	Packs *pack.Registry
}

// unit is the scans and outputs of a configuration, or of one use of a pack, with where its templates are.
type unit struct {
	cfg       *config.Config
	templates fs.FS
	dir       string // the directory behind templates, for the configuration's own
	pack      string // the pack, for a use
	use       string
	options   map[string]any
}

// units returns the configuration's own unit, then one for each use of a pack, in name order.
func units(cfg *config.Config, src Sources) []unit {
	all := []unit{{cfg: cfg, templates: src.Templates, dir: src.TemplatesDir}}
	for _, name := range slices.Sorted(maps.Keys(cfg.Packs)) {
		use := cfg.Packs[name]
		all = append(all, unit{cfg: use.Config, templates: use.FS, pack: use.Pack, use: name, options: use.Options})
	}
	return all
}

// packUnit is the unit whose templates are those of a pack the configuration's own outputs or files render. It
// has no scans of its own.
func packUnit(cfg *config.Config, pack string) unit {
	pt := cfg.PackTemplates[pack]
	return unit{cfg: &config.Config{Partials: pt.Partials}, templates: pt.FS, pack: pack}
}

// PackTemplates parses the templates and partials of a pack the configuration's own outputs or generator files
// render.
func PackTemplates(cfg *config.Config, src Sources, pack string) (*render.Set, error) {
	return templates(packUnit(cfg, pack), src)
}

// locate returns the problems in err with positions in the unit's templates usable from the current directory,
// attributing those without a position to decl.
func (u unit) locate(err error, decl diag.Pos) diag.List {
	if u.pack != "" {
		return diag.InPack(err, u.pack, decl)
	}
	return diag.Locate(err, u.dir, decl)
}

// prepared is a unit with its templates parsed and its scans run.
type prepared struct {
	unit
	set  *render.Set
	data map[string]any
}

// Plan computes every derived output and how it differs from the existing files, without writing anything.
// It reports every problem it finds rather than stopping at the first.
func Plan(ctx context.Context, cfg *config.Config, src Sources) (*plan.Plan, error) {
	var all []prepared
	var problems diag.List
	for _, u := range units(cfg, src) {
		set, data, err := prepare(ctx, u, src)
		if canceled(err) {
			return nil, err
		}
		problems = append(problems, diag.From(err)...)
		all = append(all, prepared{u, set, data})
	}
	borrowed, err := borrowedTemplates(cfg, src)
	problems = append(problems, diag.From(err)...)
	if err := problems.Err(); err != nil {
		return nil, err
	}

	// Single outputs claim their paths first, so an item rendering onto one is reported wherever it appears.
	paths := make(map[string]bool)
	for _, u := range all {
		for _, out := range u.cfg.Derive.Outputs {
			if out.Each == "" {
				paths[out.Path] = true
			}
		}
	}
	var p plan.Plan
	for _, u := range all {
		for _, out := range u.cfg.Derive.Outputs {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			r := u
			if out.Pack != "" && u.pack == "" {
				r = borrowed[out.Pack]
				r.data = u.data // a pack's template rendered with the configuration's own data
			}
			warnDeprecated(ctx, r, src, out.Template, out.Pos)
			if out.Each == "" {
				problems = append(problems, renderOutput(r, r.data, src, out, out.Path, &p)...)
				continue
			}
			diag.Warn(ctx, r.locate(r.set.TextDeprecations(out.Path, src.Packs.DeprecatedFuncs()), out.Pos)...)
			found, err := planEach(ctx, r, src, out, &p, paths)
			if err != nil {
				return nil, err
			}
			problems = append(problems, found...)
		}
	}
	if err := problems.Err(); err != nil {
		return nil, err
	}
	return &p, nil
}

// borrowedTemplates parses the templates of each pack the configuration's own outputs or files render, by pack.
func borrowedTemplates(cfg *config.Config, src Sources) (map[string]prepared, error) {
	borrowed := make(map[string]prepared, len(cfg.PackTemplates))
	var problems diag.List
	for _, pack := range slices.Sorted(maps.Keys(cfg.PackTemplates)) {
		u := packUnit(cfg, pack)
		set, err := templates(u, src)
		problems = append(problems, diag.From(err)...)
		borrowed[pack] = prepared{unit: u, set: set}
	}
	return borrowed, problems.Err()
}

// renderOutput adds the output rendered to target to p.
func renderOutput(u prepared, data map[string]any, src Sources, out config.Output, target string, p *plan.Plan) diag.List {
	content, err := u.set.File(out.Template, target, data)
	if err == nil {
		content, err = header.Ensure(target, content, out.Source())
	}
	if err != nil {
		return u.locate(err, out.Pos)
	}
	if err := p.Add(src.Existing, target, content); err != nil {
		return diag.Locate(err, src.ExistingDir, out.Pos)
	}
	if change := p.Changes[len(p.Changes)-1]; change.Status == plan.Updated && !replaceable(change) {
		p.Changes = p.Changes[:len(p.Changes)-1]
		hint := "adder never overwrites files people own; move or delete the file, or write the output somewhere else"
		if header.Foreign(change.Path, change.Old) {
			hint = "another tool generated this file; delete it once, as when moving to adder, and adder generates it from then on"
		}
		return diag.Locate(&diag.Diagnostic{
			Code:    diag.FileExists,
			Pos:     diag.Pos{File: target},
			Message: fmt.Sprintf("file already exists and adder did not generate it, so it is not replaced by %s", out.Source()),
			Hint:    hint,
		}, src.ExistingDir, out.Pos)
	}
	return nil
}

// replaceable reports whether derive may overwrite a file with an output: only when the file has adder's header,
// naming any template so that templates can be renamed. Files of a type without comments, such as JSON, get no
// header, so adder cannot tell its own apart and replaces them as before.
func replaceable(c plan.Change) bool {
	if !header.Supported(c.Path) {
		return true
	}
	_, ours := header.Parse(c.Path, c.Old)
	return ours
}

// planEach adds the output rendered for each item of its scan to p, then the files it generated before that it
// no longer produces. Paths holds every path planned so far.
func planEach(ctx context.Context, u prepared, src Sources, out config.Output, p *plan.Plan, paths map[string]bool) (diag.List, error) {
	items := itemsOf(u.data[out.Each])
	produced := make(map[string]bool, len(items))
	var problems diag.List
	for i, item := range items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		itemData := maps.Clone(u.data)
		itemData["Item"] = item
		target, err := itemPath(u.set, out, describeItem(item, i, out.Each), itemData, paths)
		if err != nil {
			problems = append(problems, diag.From(err)...)
			continue
		}
		paths[target], produced[target] = true, true
		problems = append(problems, renderOutput(u, itemData, src, out, target, p)...)
	}
	if len(problems) > 0 {
		return problems, nil
	}

	stale, err := staleFiles(ctx, src.Existing, out, produced)
	if canceled(err) {
		return nil, err
	}
	if err != nil {
		return diag.Locate(err, src.ExistingDir, out.Pos), nil
	}
	p.Changes = append(p.Changes, stale...)
	return nil, nil
}

// itemPath renders the output's path for an item and checks that it is a new file name inside the root.
func itemPath(set *render.Set, out config.Output, item string, data map[string]any, paths map[string]bool) (string, error) {
	field := fmt.Sprintf("output %q: path %q", out.Template, out.Path)
	rendered, err := set.Text(out.Path, data)
	if err != nil {
		return "", diag.Prefix(err, out.Pos, field+": ")
	}
	field += fmt.Sprintf(" renders as %q for %s, which", rendered, item)
	target, d := config.CheckFile(out.Pos, field, rendered)
	switch {
	case d != nil:
		return "", d
	case paths[target]:
		return "", &diag.Diagnostic{
			Code:    diag.DuplicatePath,
			Pos:     out.Pos,
			Message: field + " is also written by another item or output",
			Hint:    "use the item in the path, such as {{ .Item.Dir }}/{{ .Item.Name | toSnakeCase }}.gen.go",
		}
	}
	return target, nil
}

// itemsOf returns the items of a scan, from the built-in scans or a custom scanner.
func itemsOf(v any) []any {
	switch v := v.(type) {
	case []scan.Item:
		items := make([]any, len(v))
		for i, item := range v {
			items[i] = item
		}
		return items
	case []any:
		return v
	}
	return nil
}

// describeItem names an item in a problem: a declaration by name and file, or a scanner's item by its place.
func describeItem(item any, i int, scanName string) string {
	if it, ok := item.(scan.Item); ok {
		return it.Name + " in " + it.File
	}
	return fmt.Sprintf("item %d of %s", i, scanName)
}

// runScanner runs the custom scanner of the scan called name. Problems the scanner reports at a file are
// placed in the repository; others are attributed to the scan.
func runScanner(ctx context.Context, src Sources, name string, s config.Scan) ([]any, error) {
	scanner, ok := src.Packs.Scanner(s.Scanner.Name)
	if !ok {
		return nil, diag.Errorf(diag.UnknownScanner, s.Scanner.Pos, "scan %q: adder was built without scanner %q", name, s.Scanner.Name)
	}
	dirs, err := scan.Dirs(src.Repo, s)
	if err != nil {
		return nil, diag.Locate(err, src.RepoDir, s.Pos)
	}
	items, err := scanner(ctx, pack.ScanInput{FS: src.Repo, Dirs: dirs, Decode: s.Scanner.Decode})
	switch {
	case canceled(err):
		return nil, err
	case err != nil:
		list := diag.From(err)
		for _, d := range list {
			switch {
			case d.Code == diag.Other:
				d.Code, d.Message = diag.Scanner, fmt.Sprintf("scan %q: scanner %q: %s", name, s.Scanner.Name, d.Message)
			case d.Code == diag.Scanner && d.Pos.File != "" && src.RepoDir != "":
				d.Pos.File = filepath.Join(src.RepoDir, filepath.FromSlash(d.Pos.File))
			}
			if d.Pos == (diag.Pos{}) {
				d.Pos = s.Pos
			}
		}
		return nil, list
	case items == nil:
		return []any{}, nil
	}
	return items, nil
}

// staleFiles finds the files the output generated that it no longer produces: files matching its path, whose
// header names its template. It skips the directories ** skips, and never follows symbolic links.
func staleFiles(ctx context.Context, existing fs.FS, out config.Output, produced map[string]bool) ([]plan.Change, error) {
	if existing == nil {
		return nil, nil
	}
	pattern, dir, err := render.PathPattern(out.Path)
	if err != nil {
		return nil, err
	}
	if err := plan.CheckLinks(existing, dir); err != nil {
		return nil, err
	}
	var stale []plan.Change
	err = fs.WalkDir(existing, dir, func(name string, entry fs.DirEntry, err error) error {
		switch {
		case name == dir && errors.Is(err, fs.ErrNotExist):
			return fs.SkipAll
		case err != nil:
			return diag.Wrap(diag.IO, diag.Pos{File: name}, err)
		case ctx.Err() != nil:
			return ctx.Err()
		case entry.IsDir():
			if name != dir && (scan.Ignored(entry.Name()) || scan.Boundary(existing, name)) {
				return fs.SkipDir
			}
			return nil
		case !entry.Type().IsRegular() || produced[name] || !pattern.MatchString(name):
			return nil
		}
		content, err := fs.ReadFile(existing, name)
		if err != nil {
			return diag.Wrap(diag.IO, diag.Pos{File: name}, err)
		}
		if source, ok := header.Parse(name, content); ok && source == out.Source() {
			stale = append(stale, plan.Change{Path: name, Status: plan.Removed, Old: content})
		}
		return nil
	})
	return stale, err
}

// Prepare parses the configuration's own partials and runs its scans, returning the templates and the data they
// render with. With use set, it does the same for that use of a pack instead.
func Prepare(ctx context.Context, cfg *config.Config, src Sources, use string) (*render.Set, map[string]any, error) {
	all := units(cfg, src)
	i := slices.IndexFunc(all, func(u unit) bool { return u.use == use })
	if i < 0 {
		return nil, nil, fmt.Errorf("no pack use %q", use)
	}
	return prepare(ctx, all[i], src)
}

// prepare parses a unit's partials and runs its scans.
func prepare(ctx context.Context, u unit, src Sources) (*render.Set, map[string]any, error) {
	set, err := templates(u, src)
	problems := diag.From(err)
	data, err := templateData(ctx, u, src)
	if canceled(err) {
		return nil, nil, err
	}
	problems = append(problems, diag.From(err)...)
	if err := problems.Err(); err != nil {
		return nil, nil, err
	}
	return set, data, nil
}

// warnDeprecated reports, through ctx, the deprecated functions and data fields that template uses. Problems
// with the template itself are left to rendering, which reports them.
func warnDeprecated(ctx context.Context, u prepared, src Sources, template string, decl diag.Pos) {
	if warnings, err := u.set.Deprecations(template, src.Packs.DeprecatedFuncs()); err == nil {
		diag.Warn(ctx, u.locate(warnings, decl)...)
	}
}

// templates parses a unit's partials into the set its outputs render with.
func templates(u unit, src Sources) (*render.Set, error) {
	var files []string
	var problems diag.List
	for _, partial := range u.cfg.Partials {
		matches, err := fs.Glob(u.templates, partial.Pattern)
		if err != nil {
			problems = append(problems, diag.Wrap(diag.InvalidValue, partial.Pos, err))
			continue
		}
		matches = slices.DeleteFunc(matches, func(name string) bool {
			info, err := fs.Stat(u.templates, name)
			return err == nil && info.IsDir()
		})
		if len(matches) == 0 {
			problems = append(problems, &diag.Diagnostic{
				Code:    diag.NoMatch,
				Pos:     partial.Pos,
				Message: fmt.Sprintf("partial %q matches no files", partial.Pattern),
				Hint:    partialsHint(u),
			})
			continue
		}
		files = append(files, matches...)
	}

	slices.Sort(files)
	set, err := render.NewSet(u.templates, slices.Compact(files), src.Packs.Funcs())
	if err != nil {
		problems = append(problems, u.locate(err, diag.Pos{})...)
	}
	if err := problems.Err(); err != nil {
		return nil, err
	}
	return set, nil
}

// templateData runs a unit's scans and adds the module path when the repository has a go.mod, and the vars of
// the configuration's own unit or the options of a use.
func templateData(ctx context.Context, u unit, src Sources) (map[string]any, error) {
	cfg := u.cfg
	// .Vars and .Options are always present, empty where they do not apply, so a template can test them.
	data := make(map[string]any, len(cfg.Derive.Scans)+3)
	data["Vars"], data["Options"] = map[string]string{}, map[string]any{}
	switch {
	case u.pack != "" && u.options != nil:
		data["Options"] = u.options
	case u.pack == "" && cfg.Vars != nil:
		data["Vars"] = cfg.Vars
	}

	gomod, err := fs.ReadFile(src.Repo, "go.mod")
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, diag.Locate(diag.Wrap(diag.IO, diag.Pos{File: "go.mod"}, err), src.RepoDir, diag.Pos{})
	}
	module := modfile.ModulePath(gomod)
	data["Module"] = module // empty without a go.mod, like .ImportPath

	var problems diag.List
	for _, name := range slices.Sorted(maps.Keys(cfg.Derive.Scans)) {
		s := cfg.Derive.Scans[name]
		if s.Scanner != nil {
			items, err := runScanner(ctx, src, name, s)
			if canceled(err) {
				return nil, err
			}
			problems = append(problems, diag.From(err)...)
			data[name] = items
			continue
		}
		var items []scan.Item
		if s.TypeCheck {
			items, err = scan.RunTyped(ctx, scan.TypedSource{FS: src.Repo, Dir: src.RepoDir, Overlay: src.Overlay}, s)
		} else {
			items, err = scan.Run(ctx, src.Repo, module, s)
		}
		if canceled(err) {
			return nil, err
		}
		if err != nil {
			problems = append(problems, diag.Locate(err, src.RepoDir, s.Pos)...)
			continue
		}
		data[name] = items
	}
	if err := problems.Err(); err != nil {
		return nil, err
	}
	return data, nil
}

func partialsHint(u unit) string {
	if u.pack != "" {
		return "partial patterns in pack.yaml are relative to the pack's root"
	}
	return "partial patterns are relative to the directory holding adder.yaml"
}

// Open returns sources for the repository at root, whose existing outputs are in the root too, and a function
// that closes them.
func Open(cfg *config.Config, root string, packs *pack.Registry) (Sources, func(), error) {
	repo, err := os.OpenRoot(root)
	if err != nil {
		return Sources{}, nil, diag.Wrap(diag.IO, diag.Pos{File: root}, err)
	}
	templates, err := os.OpenRoot(cfg.Dir)
	if err != nil {
		_ = repo.Close()
		return Sources{}, nil, diag.Wrap(diag.IO, diag.Pos{File: cfg.Dir}, err)
	}
	src := Sources{
		Repo: repo.FS(), RepoDir: root,
		Templates: templates.FS(), TemplatesDir: cfg.Dir,
		Existing: repo.FS(), ExistingDir: root,
		Packs: packs,
	}
	// Both roots are only read, so closing them cannot lose anything.
	return src, func() { _ = repo.Close(); _ = templates.Close() }, nil
}

// Options locate the directories Run works in.
type Options struct {
	// Root is the repository root.
	Root string
	// OutDir is where outputs are written. It defaults to Root.
	OutDir string
	// DryRun computes the plan without writing anything.
	DryRun bool
	// Packs are the packs adder was built with.
	Packs *pack.Registry
}

// Run plans the derived outputs against the directories in opts and, unless DryRun is set, applies the plan.
func Run(ctx context.Context, cfg *config.Config, opts Options) (*plan.Plan, error) {
	repo, err := os.OpenRoot(opts.Root)
	if err != nil {
		return nil, diag.Wrap(diag.IO, diag.Pos{File: opts.Root}, err)
	}
	defer repo.Close()

	templates, err := os.OpenRoot(cfg.Dir)
	if err != nil {
		return nil, diag.Wrap(diag.IO, diag.Pos{File: cfg.Dir}, err)
	}
	defer templates.Close()

	outDir := cmp.Or(opts.OutDir, opts.Root)
	out, err := os.OpenRoot(outDir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		out = nil
	case err != nil:
		return nil, diag.Wrap(diag.IO, diag.Pos{File: outDir}, err)
	default:
		defer out.Close()
	}

	src := Sources{
		Repo: repo.FS(), RepoDir: opts.Root,
		Templates: templates.FS(), TemplatesDir: cfg.Dir,
		ExistingDir: outDir,
		Packs:       opts.Packs,
	}
	if out != nil {
		src.Existing = out.FS()
	}
	p, err := Plan(ctx, cfg, src)
	if err != nil || opts.DryRun || len(p.Pending()) == 0 {
		return p, err
	}

	if out == nil {
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			return nil, diag.Wrap(diag.IO, diag.Pos{File: outDir}, err)
		}
		if out, err = os.OpenRoot(outDir); err != nil {
			return nil, diag.Wrap(diag.IO, diag.Pos{File: outDir}, err)
		}
		defer out.Close()
	}
	return p, p.Apply(ctx, out)
}

// canceled reports whether err comes from the context ending, which stops a run instead of being a problem.
func canceled(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
