// Package scaffold creates new files from the generators in adder.yaml.
package scaffold

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"typhonhill.dev/adder/internal/config"
	"typhonhill.dev/adder/internal/derive"
	"typhonhill.dev/adder/internal/diag"
	"typhonhill.dev/adder/internal/pack"
	"typhonhill.dev/adder/internal/plan"
	"typhonhill.dev/adder/internal/render"
)

// Result is what running a generator does.
type Result struct {
	// Plan holds the new files, then the derived outputs.
	Plan *plan.Plan
	// Message is the generator's rendered message, empty when it has none.
	Message string
}

// Plan computes the files the generator called name creates and the derived outputs they change, without
// writing anything. Inputs are by input name: strings for string inputs and booleans for bool inputs.
// New files are created in src.Repo, and derived outputs are compared with src.Existing.
func Plan(ctx context.Context, cfg *config.Config, src derive.Sources, name string, inputs map[string]any) (*Result, error) {
	res, created, err := planFiles(ctx, cfg, src, name, inputs)
	if err != nil {
		return nil, err
	}
	if gen := cfg.Generators[name]; gen.Derive == nil || *gen.Derive {
		withNew := src
		withNew.Repo = overlay{base: src.Repo, files: created}
		withNew.Overlay = created
		derived, err := derive.Plan(ctx, cfg, withNew)
		if err != nil {
			return nil, err
		}
		res.Plan.Changes = append(res.Plan.Changes, derived.Changes...)
	}
	return res, nil
}

// planFiles plans the files the generator called name creates, with those of the generators it runs, without the
// derived outputs, and returns the content of the new ones by path.
func planFiles(ctx context.Context, cfg *config.Config, src derive.Sources, name string, inputs map[string]any) (*Result, map[string][]byte, error) {
	if _, ok := cfg.Generators[name]; !ok {
		return nil, nil, unknownGenerator(cfg, name)
	}
	g := &generation{ctx: ctx, cfg: cfg, src: src, plan: &plan.Plan{}, created: make(map[string][]byte), owners: make(map[string]owner), units: make(map[string]unitData)}
	msg, err := g.run(name, inputs, nil, diag.Pos{})
	if err != nil {
		return nil, nil, err
	}
	return &Result{Plan: g.plan, Message: msg}, g.created, nil
}

// generation is one run of adder new: the plan of every generator it runs.
type generation struct {
	ctx     context.Context
	cfg     *config.Config
	src     derive.Sources
	plan    *plan.Plan
	created map[string][]byte // the content of the new files, by path
	owners  map[string]owner  // the run of a generator each planned file belongs to, by path
	units   map[string]unitData
	runs    int // the runs of generators so far
}

// owner is the run of a generator a file belongs to: a generator run twice has two.
type owner struct {
	generator string
	run       int
}

// unitData is the templates and data of a pack use, or of the configuration itself, prepared once per run.
type unitData struct {
	set  *render.Set
	data map[string]any
}

// run plans the files of the generator called name, then those of the generators it runs. Chain holds the
// generators running it, outermost first, and decl is the run declaring it, where problems without a position
// are reported. Only the outermost generator's message is rendered.
func (g *generation) run(name string, inputs map[string]any, chain []string, decl diag.Pos) (string, error) {
	gen := g.cfg.Generators[name]
	u, ok := g.units[gen.Use]
	if !ok {
		set, data, err := derive.Prepare(g.ctx, g.cfg, g.src, gen.Use)
		if err != nil {
			return "", err
		}
		u = unitData{set, data}
		g.units[gen.Use] = u
	}
	self := owner{name, g.runs}
	g.runs++
	chain = append(slices.Clip(chain), name)
	inChain := func(err error) diag.List {
		if len(chain) == 1 {
			return diag.From(err)
		}
		return diag.Prefix(err, decl, strings.Join(chain, " → ")+": ")
	}
	values, err := resolve(gen, inputs, u.data)
	if err != nil {
		return "", inChain(err).Err()
	}
	data := maps.Clone(u.data)
	data["Inputs"] = values

	var own, others diag.List // problems of this generator, and of those it runs, already named
	for i, f := range gen.Files {
		if err := g.ctx.Err(); err != nil {
			return "", err
		}
		if !included(f.When, f.Unless, values) {
			continue
		}
		change, err := newFile(g.ctx, g.cfg, g.src, gen, u.set, data, i, f, self, g.owners)
		if err != nil {
			own = append(own, diag.From(err)...)
			continue
		}
		change.Generator = name
		g.owners[change.Path] = self
		g.plan.Changes = append(g.plan.Changes, change)
		if change.Status == plan.Created {
			g.created[change.Path] = change.New
		}
	}
	for _, r := range gen.Run {
		if !included(r.When, r.Unless, values) {
			continue
		}
		target := g.cfg.Generators[r.Generator]
		given, err := runInputs(g.ctx, u.set, data, r, target, g.src)
		if err == nil {
			_, err = g.run(r.Generator, given, chain, r.Pos)
			if g.ctx.Err() != nil {
				return "", g.ctx.Err()
			}
		} else {
			err = diag.Prefix(err, r.Pos, strings.Join(append(slices.Clip(chain), r.Generator), " → ")+": ").Err()
		}
		others = append(others, diag.From(err)...)
	}

	var msg string
	if gen.Message != "" && len(chain) == 1 {
		diag.Warn(g.ctx, diag.Locate(u.set.TextDeprecations(gen.Message, g.src.Packs.DeprecatedFuncs()), "", gen.Pos)...)
		msg, err = u.set.Text(gen.Message, data)
		if err != nil {
			own = append(own, diag.Prefix(err, gen.Pos, "message: ")...)
		}
	}
	if err := own.Err(); err != nil {
		own = inChain(err)
	}
	return msg, append(own, others...).Err()
}

// runInputs renders the inputs a run gives target with the running generator's data, reading each as a
// name=value argument is read.
func runInputs(ctx context.Context, set *render.Set, data map[string]any, r config.Run, target config.Generator, src derive.Sources) (map[string]any, error) {
	given := make(map[string]any, len(r.Inputs))
	var problems diag.List
	for _, key := range slices.Sorted(maps.Keys(r.Inputs)) {
		text, ok := r.Inputs[key].(string)
		if !ok {
			given[key] = r.Inputs[key] // a bool, as the configuration was checked
			continue
		}
		diag.Warn(ctx, diag.Locate(set.TextDeprecations(text, src.Packs.DeprecatedFuncs()), "", r.Pos)...)
		value, err := set.Text(text, data)
		if err != nil {
			problems = append(problems, diag.Prefix(err, r.Pos, fmt.Sprintf("input %s: ", key))...)
			continue
		}
		if target.Inputs[key].Type != config.InputBool {
			given[key] = value
			continue
		}
		b, err := strconv.ParseBool(value)
		if err != nil {
			problems = append(problems, diag.Errorf(diag.InvalidInput, diag.Pos{}, "input %s %q must be true or false", key, value))
			continue
		}
		given[key] = b
	}
	return given, problems.Err()
}

// newFile renders the file f of the generator gen, in the run self, reporting the deprecated functions and fields
// in its template and path through ctx. Owners holds the run each file planned so far belongs to, by path.
func newFile(ctx context.Context, cfg *config.Config, src derive.Sources, gen config.Generator, set *render.Set, data map[string]any, i int, f config.File, self owner, owners map[string]owner) (plan.Change, error) {
	field := fmt.Sprintf("file %d: path %q", i, f.Path)
	rendered, err := set.Text(f.Path, data)
	if err != nil {
		return plan.Change{}, diag.Prefix(err, f.Pos, field+": ")
	}
	if rendered != f.Path {
		field += fmt.Sprintf(" renders as %q, which", rendered)
	}
	target, d := config.CheckFile(f.Pos, field, rendered)
	switch {
	case d != nil:
		return plan.Change{}, d
	case owners[target] == self:
		return plan.Change{}, diag.Errorf(diag.DuplicatePath, f.Pos, "%s is also created by another file of the generator", field)
	case owners[target] != owner{}:
		return plan.Change{}, diag.Errorf(diag.DuplicatePath, f.Pos, "%s is also created by generator %q", field, owners[target].generator)
	case slices.ContainsFunc(cfg.Outputs(), func(out config.Output) bool { return out.Path == target }):
		return plan.Change{}, diag.Errorf(diag.DuplicatePath, f.Pos, "%s is a derived output", field)
	}
	if err := plan.CheckLinks(src.Repo, target); err != nil {
		return plan.Change{}, diag.Locate(err, src.RepoDir, f.Pos)
	}

	pack := gen.Pack
	if f.Pack != "" {
		pack = f.Pack
		if set, err = derive.PackTemplates(cfg, src, f.Pack); err != nil {
			return plan.Change{}, diag.InPack(err, pack, f.Pos)
		}
	}
	locate := func(err error) diag.List {
		if pack != "" {
			return diag.InPack(err, pack, f.Pos)
		}
		return diag.Locate(err, src.TemplatesDir, f.Pos)
	}
	content, err := set.File(f.Template, target, data)
	if err != nil {
		return plan.Change{}, locate(err)
	}
	if warnings, err := set.Deprecations(f.Template, src.Packs.DeprecatedFuncs()); err == nil {
		diag.Warn(ctx, locate(warnings)...)
	}
	diag.Warn(ctx, diag.Locate(set.TextDeprecations(f.Path, src.Packs.DeprecatedFuncs()), "", f.Pos)...)
	_, err = fs.Stat(src.Repo, target)
	switch {
	case err == nil && f.IfExists == config.IfExistsSkip:
		return plan.Change{Path: target, Status: plan.Skipped, New: content}, nil
	case err == nil:
		return plan.Change{}, diag.Locate(&diag.Diagnostic{
			Code:    diag.FileExists,
			Pos:     diag.Pos{File: target},
			Message: "file already exists",
			Hint:    "adder never overwrites files people own; choose another name, or set ifExists: skip for files that may already exist",
		}, src.RepoDir, f.Pos)
	case !errors.Is(err, fs.ErrNotExist):
		return plan.Change{}, diag.Locate(diag.Wrap(diag.IO, diag.Pos{File: target}, err), src.RepoDir, f.Pos)
	}
	return plan.Change{Path: target, Status: plan.Created, New: content}, nil
}

// included reports whether the when or unless condition of a file or run holds.
func included(when, unless string, values map[string]any) bool {
	switch {
	case when != "":
		return values[when] == true
	case unless != "":
		return values[unless] != true
	}
	return true
}

func unknownGenerator(cfg *config.Config, name string) error {
	d := diag.Errorf(diag.UnknownGenerator, diag.Pos{}, "unknown generator %q", name)
	if names := slices.Sorted(maps.Keys(cfg.Generators)); len(names) > 0 {
		d.Hint = "generators: " + strings.Join(names, ", ")
	} else {
		d.Hint = "no generators are defined; add them under generators in adder.yaml"
	}
	return d
}

// Options locate the directories Run works in.
type Options struct {
	// Root is the repository root, where new files are created.
	Root string
	// DryRun computes the plan without writing anything.
	DryRun bool
	// Packs are the packs adder was built with.
	Packs *pack.Registry
}

// Run plans the generator called name with inputs and, unless DryRun is set, applies the plan.
func Run(ctx context.Context, cfg *config.Config, name string, inputs map[string]any, opts Options) (*Result, error) {
	src, closeSources, err := derive.Open(cfg, opts.Root, opts.Packs)
	if err != nil {
		return nil, err
	}
	defer closeSources()
	res, err := Plan(ctx, cfg, src, name, inputs)
	if err != nil || opts.DryRun {
		return res, err
	}
	repo, err := os.OpenRoot(opts.Root)
	if err != nil {
		return nil, diag.Wrap(diag.IO, diag.Pos{File: opts.Root}, err)
	}
	defer repo.Close()
	return res, res.Plan.Apply(ctx, repo)
}
