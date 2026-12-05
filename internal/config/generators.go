package config

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"typhonhill.dev/adder/internal/diag"
)

// Generator creates new files from templates. It runs as adder new <name>.
type Generator struct {
	Description string           `yaml:"description"`
	Inputs      map[string]Input `yaml:"inputs"`
	Files       []File           `yaml:"files"`
	// Run lists the generators the generator runs, in order, after its own files.
	Run []Run `yaml:"run"`
	// Message is a template printed after the files are created, such as the next steps to take.
	Message string `yaml:"message"`
	// Derive recomputes the derived outputs with the new files in place. It defaults to true.
	Derive *bool `yaml:"derive"`
	// Tests are sample inputs and the files the generator should create from them, for adder test.
	Tests []GeneratorTest `yaml:"tests"`
	// Deprecated marks the generator as on its way out, saying what to use instead. adder new warns when it runs.
	Deprecated string `yaml:"deprecated"`

	// Pos is where the generator is declared, for reporting problems found while generating.
	Pos diag.Pos `yaml:"-"`
	// Pack and Use name the pack and the use a generator comes from, for a generator a pack declares. Its
	// templates are in the pack.
	Pack, Use string `yaml:"-"`
}

// GeneratorTest is a generator run with sample inputs, compared with the files under Want.
type GeneratorTest struct {
	Name   string         `yaml:"name"`
	Inputs map[string]any `yaml:"inputs"`
	// Want is a slash-separated directory relative to the configuration file's directory, holding the files the
	// generator should create at their paths in the repository.
	Want string `yaml:"want"`

	// Pos is where the test is declared, for reporting its problems and failures.
	Pos diag.Pos `yaml:"-"`
}

// Input types.
const (
	InputString = "string"
	InputBool   = "bool"
)

// Input is a value given to a generator, on the command line as name=value or in a JSON object of inputs.
type Input struct {
	Type string `yaml:"type"`
	Help string `yaml:"help"`
	// Default makes a string input optional. Without one, the input is required.
	Default *string `yaml:"default"`
	// Pattern must match the whole value.
	Pattern Pattern `yaml:"pattern"`
	// Values lists the allowed values.
	Values []string `yaml:"values"`
	// ValuesFrom takes the allowed values from a scan, written as Scan.Field.
	ValuesFrom string `yaml:"valuesFrom"`
	// Unique rejects values a scan already has, written as Scan.Field.
	Unique string `yaml:"unique"`
	// Deprecated marks the input as on its way out, saying what to use instead. adder new warns when it is given.
	// A deprecated string input needs a default, so that leaving it out works.
	Deprecated string `yaml:"deprecated"`

	// Pos is where the input is declared, for reporting problems with its settings.
	Pos diag.Pos `yaml:"-"`

	whole *regexp.Regexp
}

// Required reports whether the input must be given.
func (in Input) Required() bool {
	return in.Type == InputString && in.Default == nil
}

// Anchored returns the input's pattern anchored to match whole values, as adder applies it, or "" without one.
func (in Input) Anchored() string {
	if in.whole == nil {
		return ""
	}
	return in.whole.String()
}

// MatchesPattern reports whether value satisfies the input's pattern, which must match all of it.
func (in Input) MatchesPattern(value string) bool {
	return in.whole == nil || in.whole.MatchString(value)
}

// File policies for a generated file that already exists.
const (
	IfExistsFail = "fail"
	IfExistsSkip = "skip"
)

// File is one file a generator creates.
type File struct {
	// Template is a slash-separated path relative to the configuration file's directory, or to the root of Pack.
	Template string `yaml:"template"`
	// Pack names the pack holding the template, for a file rendering a pack's template.
	Pack string `yaml:"pack"`
	// Path is a template for the slash-separated path of the new file, relative to the repository root.
	Path string `yaml:"path"`
	// When and Unless name a bool input that includes or excludes the file.
	When   string `yaml:"when"`
	Unless string `yaml:"unless"`
	// IfExists says what to do when the file already exists: fail or skip. Existing files are never overwritten.
	IfExists string `yaml:"ifExists"`

	// Pos is where the file is declared, for reporting problems found while generating it.
	Pos diag.Pos `yaml:"-"`
}

// Run is a generator that another runs, with the inputs it gives it.
type Run struct {
	// Generator is a command name, or in pack.yaml, the name of a generator of the same pack.
	Generator string `yaml:"generator"`
	// Inputs are by input name: templates rendered with the running generator's data and read as name=value
	// arguments are, or true or false.
	Inputs map[string]any `yaml:"inputs"`
	// When and Unless name a bool input of the running generator that includes or excludes the run.
	When   string `yaml:"when"`
	Unless string `yaml:"unless"`

	// Pos is where the run is declared, for reporting problems found while generating it.
	Pos diag.Pos `yaml:"-"`
}

var (
	kebabName = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$`)
	inputName = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)
	scanField = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\.([A-Za-z_][A-Za-z0-9_]*)$`)
)

// IsName reports whether s has the form of the names of generators, tests, packs, and scanners: lowercase
// words joined by hyphens.
func IsName(s string) bool {
	return kebabName.MatchString(s)
}

func (c *Config) normalizeGenerators() {
	for name, gen := range c.Generators {
		for key, in := range gen.Inputs {
			if in.Type == "" {
				in.Type = InputString
			}
			in.whole = in.Pattern.anchored()
			gen.Inputs[key] = in
		}
		for i := range gen.Tests {
			gen.Tests[i].Want = cleanSlash(gen.Tests[i].Want)
		}
		for i := range gen.Files {
			f := &gen.Files[i]
			f.Template = cleanSlash(f.Template)
			if f.IfExists == "" {
				f.IfExists = IfExistsFail
			}
		}
		c.Generators[name] = gen
	}
}

func (c *Config) recordGeneratorPositions(pos positions) {
	for name, gen := range c.Generators {
		at := "generators." + name
		gen.Pos = pos.at(at)
		for key, in := range gen.Inputs {
			in.Pos = pos.at(at + ".inputs." + key)
			gen.Inputs[key] = in
		}
		for i := range gen.Files {
			gen.Files[i].Pos = pos.at(at + ".files." + strconv.Itoa(i))
		}
		for i := range gen.Run {
			gen.Run[i].Pos = pos.at(at + ".run." + strconv.Itoa(i))
		}
		for i := range gen.Tests {
			gen.Tests[i].Pos = pos.at(at + ".tests." + strconv.Itoa(i))
		}
		c.Generators[name] = gen
	}
}

func (c *Config) validateGenerators(pos positions) diag.List {
	var errs diag.List
	for _, name := range slices.Sorted(maps.Keys(c.Generators)) {
		gen := c.Generators[name]
		at := "generators." + name
		if !IsName(name) {
			errs = append(errs, &diag.Diagnostic{
				Code:    diag.InvalidName,
				Pos:     pos.at(at),
				Message: fmt.Sprintf("generator %q: name must be lowercase words joined by hyphens", name),
				Hint:    "generator names are commands, such as adder new http-handler",
			})
		}
		if len(gen.Files) == 0 && len(gen.Run) == 0 {
			errs = append(errs, diag.Errorf(diag.MissingField, pos.at(at), "generator %q: files or run is required", name))
		}

		for _, key := range slices.Sorted(maps.Keys(gen.Inputs)) {
			errs = append(errs, c.validateInput(name, key, gen.Inputs[key], at+".inputs."+key, pos)...)
		}

		for i, f := range gen.Files {
			errs = append(errs, validateFile(name, i, f, gen.Inputs, at+".files."+strconv.Itoa(i), pos)...)
		}
		for i, r := range gen.Run {
			field, runAt := fmt.Sprintf("generator %q: run %d", name, i), at+".run."+strconv.Itoa(i)
			if r.Generator == "" {
				errs = append(errs, diag.Errorf(diag.MissingField, pos.at(runAt), "%s: generator is required", field))
			}
			errs = append(errs, validateConditions(field, r.When, r.Unless, gen.Inputs, runAt, pos)...)
		}
		names := make(map[string]bool, len(gen.Tests))
		for i, test := range gen.Tests {
			errs = append(errs, validateTest(name, i, test, gen.Inputs, names, at+".tests."+strconv.Itoa(i), pos)...)
		}
	}
	return errs
}

func (c *Config) validateInput(gen, name string, in Input, at string, pos positions) diag.List {
	var errs diag.List
	field := fmt.Sprintf("generator %q: input %q", gen, name)
	if !inputName.MatchString(name) {
		errs = append(errs, &diag.Diagnostic{
			Code:    diag.InvalidName,
			Pos:     pos.at(at),
			Message: field + ": name must be lowerCamelCase",
			Hint:    "input names are template fields and arguments: packageName is .Inputs.packageName and packageName=...",
		})
	}

	switch in.Type {
	case InputString:
	case InputBool:
		for _, setting := range []struct {
			key string
			set bool
		}{
			{"default", in.Default != nil},
			{"pattern", in.Pattern.Regexp != nil},
			{"values", in.Values != nil},
			{"valuesFrom", in.ValuesFrom != ""},
			{"unique", in.Unique != ""},
		} {
			if setting.set {
				errs = append(errs, &diag.Diagnostic{
					Code:    diag.InvalidValue,
					Pos:     pos.at(at + "." + setting.key),
					Message: fmt.Sprintf("%s: %s only applies to string inputs", field, setting.key),
					Hint:    "bool inputs are false unless given, as cache or cache=true",
				})
			}
		}
		return errs
	default:
		return append(errs, &diag.Diagnostic{
			Code:    diag.InvalidValue,
			Pos:     pos.at(at + ".type"),
			Message: fmt.Sprintf("%s: unknown type %q", field, in.Type),
			Hint:    "type is string or bool",
		})
	}

	if in.Deprecated != "" && in.Default == nil {
		errs = append(errs, needsDefault(pos.at(at+".deprecated"), field, "input"))
	}
	if in.Values != nil && in.ValuesFrom != "" {
		errs = append(errs, diag.Errorf(diag.InvalidValue, pos.at(at+".valuesFrom"), "%s: use values or valuesFrom, not both", field))
	}
	if in.Default != nil {
		def := *in.Default
		if !in.MatchesPattern(def) {
			errs = append(errs, diag.Errorf(diag.InvalidValue, pos.at(at+".default"), "%s: default %q does not match the pattern %s", field, def, in.Pattern))
		}
		if in.Values != nil && !slices.Contains(in.Values, def) {
			errs = append(errs, diag.Errorf(diag.InvalidValue, pos.at(at+".default"), "%s: default %q is not one of the values", field, def))
		}
	}
	for _, ref := range []struct{ key, value string }{{"valuesFrom", in.ValuesFrom}, {"unique", in.Unique}} {
		if ref.value == "" {
			continue
		}
		m := scanField.FindStringSubmatch(ref.value)
		switch {
		case m == nil:
			errs = append(errs, &diag.Diagnostic{
				Code:    diag.InvalidValue,
				Pos:     pos.at(at + "." + ref.key),
				Message: fmt.Sprintf("%s: %s %q must name a scan and a field", field, ref.key, ref.value),
				Hint:    "write Scan.Field, such as Drivers.Package",
			})
		case !c.hasScan(m[1]):
			errs = append(errs, diag.Errorf(diag.InvalidValue, pos.at(at+"."+ref.key), "%s: %s refers to %q, which is not a scan", field, ref.key, m[1]))
		}
	}
	return errs
}

func (c *Config) hasScan(name string) bool {
	_, ok := c.Derive.Scans[name]
	return ok
}

func validateFile(gen string, i int, f File, inputs map[string]Input, at string, pos positions) diag.List {
	var errs diag.List
	field := fmt.Sprintf("generator %q: file %d", gen, i)
	if f.Template == "" {
		errs = append(errs, diag.Errorf(diag.MissingField, pos.at(at), "%s: template is required", field))
	} else if d := CheckPath(pos.at(at+".template"), fmt.Sprintf("%s: template %q", field, f.Template), f.Template); d != nil {
		errs = append(errs, d)
	}
	if strings.TrimSpace(f.Path) == "" {
		errs = append(errs, diag.Errorf(diag.MissingField, pos.at(at), "%s: path is required", field))
	}

	errs = append(errs, validateConditions(field, f.When, f.Unless, inputs, at, pos)...)

	switch f.IfExists {
	case IfExistsFail, IfExistsSkip:
	default:
		errs = append(errs, &diag.Diagnostic{
			Code:    diag.InvalidValue,
			Pos:     pos.at(at + ".ifExists"),
			Message: fmt.Sprintf("%s: unknown ifExists %q", field, f.IfExists),
			Hint:    "ifExists is fail or skip; adder never overwrites a file people own",
		})
	}
	return errs
}

// validateConditions checks the when and unless of a file or run, which must name a bool input of the generator.
func validateConditions(field, when, unless string, inputs map[string]Input, at string, pos positions) diag.List {
	var errs diag.List
	if when != "" && unless != "" {
		errs = append(errs, diag.Errorf(diag.InvalidValue, pos.at(at+".unless"), "%s: use when or unless, not both", field))
	}
	for _, cond := range []struct{ key, input string }{{"when", when}, {"unless", unless}} {
		if cond.input == "" {
			continue
		}
		if in, ok := inputs[cond.input]; !ok || in.Type != InputBool {
			errs = append(errs, &diag.Diagnostic{
				Code:    diag.InvalidValue,
				Pos:     pos.at(at + "." + cond.key),
				Message: fmt.Sprintf("%s: %s must name a bool input, not %q", field, cond.key, cond.input),
				Hint:    "when and unless take an input name, such as when: cache",
			})
		}
	}
	return errs
}

// validateRuns checks what the runs of the configuration's own generators give the generators they name, which
// may come from a pack, and that no generator runs itself. Runs of a use's generators were checked in their
// pack. Running something deprecated adds a warning.
func (c *Config) validateRuns(pos positions) diag.List {
	var errs diag.List
	for _, name := range slices.Sorted(maps.Keys(c.Generators)) {
		gen := c.Generators[name]
		if gen.Use != "" {
			continue
		}
		for i, r := range gen.Run {
			at := "generators." + name + ".run." + strconv.Itoa(i)
			field := fmt.Sprintf("generator %q: run %d", name, i)
			target, ok := c.Generators[r.Generator]
			if !ok {
				errs = append(errs, &diag.Diagnostic{
					Code:    diag.InvalidValue,
					Pos:     pos.at(at + ".generator"),
					Message: fmt.Sprintf("%s: no generator is called %q", field, r.Generator),
					Hint:    "generators: " + strings.Join(slices.Sorted(maps.Keys(c.Generators)), ", "),
				})
				continue
			}
			if target.Deprecated != "" {
				c.Warnings = append(c.Warnings, Deprecation(pos.at(at+".generator"), fmt.Sprintf("%s: generator %q is deprecated", field, r.Generator), target.Deprecated))
			}
			errs = append(errs, c.validateRunInputs(field, r, target, at, pos)...)
		}
	}
	return append(errs, c.cycles(pos)...)
}

// validateRunInputs checks the inputs a run gives target: each must be declared, a value without {{ must be one
// the input accepts, and every required input must be given.
func (c *Config) validateRunInputs(field string, r Run, target Generator, at string, pos positions) diag.List {
	var errs diag.List
	for _, key := range slices.Sorted(maps.Keys(r.Inputs)) {
		keyAt := at + ".inputs." + key
		in, ok := target.Inputs[key]
		if !ok {
			errs = append(errs, &diag.Diagnostic{
				Code:    diag.InvalidValue,
				Pos:     pos.at(keyAt),
				Message: fmt.Sprintf("%s: generator %q has no input %q", field, r.Generator, key),
				Hint:    inputNames(target),
			})
			continue
		}
		if in.Deprecated != "" {
			c.Warnings = append(c.Warnings, Deprecation(pos.at(keyAt), fmt.Sprintf("%s: input %q of generator %q is deprecated", field, key, r.Generator), in.Deprecated))
		}
		invalid := func(format string, args ...any) {
			errs = append(errs, &diag.Diagnostic{Code: diag.InvalidValue, Pos: pos.at(keyAt), Message: fmt.Sprintf("%s: input %q ", field, key) + fmt.Sprintf(format, args...), Hint: in.Help})
		}
		switch v := r.Inputs[key].(type) {
		case bool:
			if in.Type != InputBool {
				invalid("is a string; quote the value")
			}
		case string:
			switch {
			case strings.Contains(v, "{{"):
			case in.Type == InputBool:
				if _, err := strconv.ParseBool(v); err != nil {
					invalid("must be true or false, not %q", v)
				}
			case !in.MatchesPattern(v):
				invalid("%q does not match %s", v, in.Pattern)
			case in.Values != nil && !slices.Contains(in.Values, v):
				invalid("%q is not one of: %s", v, strings.Join(in.Values, ", "))
			}
		default:
			invalid("must be a string, or true or false")
		}
	}
	for _, key := range slices.Sorted(maps.Keys(target.Inputs)) {
		if _, given := r.Inputs[key]; !given && target.Inputs[key].Required() {
			errs = append(errs, &diag.Diagnostic{
				Code:    diag.MissingField,
				Pos:     pos.at(at),
				Message: fmt.Sprintf("%s: generator %q needs input %q", field, r.Generator, key),
				Hint:    target.Inputs[key].Help,
			})
		}
	}
	return errs
}

// inputNames lists a generator's inputs, for a hint.
func inputNames(gen Generator) string {
	if len(gen.Inputs) == 0 {
		return "the generator takes no inputs"
	}
	return "inputs: " + strings.Join(slices.Sorted(maps.Keys(gen.Inputs)), ", ")
}

// cycles reports each run of the configuration's own generators that closes a cycle, naming the generators in it.
func (c *Config) cycles(pos positions) diag.List {
	var errs diag.List
	done := make(map[string]bool)
	var chain []string
	var visit func(name string)
	visit = func(name string) {
		chain = append(chain, name)
		for i, r := range c.Generators[name].Run {
			switch {
			case slices.Contains(chain, r.Generator):
				loop := append(slices.Clone(chain[slices.Index(chain, r.Generator):]), r.Generator)
				errs = append(errs, &diag.Diagnostic{
					Code:    diag.InvalidValue,
					Pos:     pos.at("generators." + name + ".run." + strconv.Itoa(i) + ".generator"),
					Message: fmt.Sprintf("generator %q: run %d: generator %q runs itself: %s", name, i, r.Generator, strings.Join(loop, " → ")),
					Hint:    "a generator cannot run itself, directly or through the generators it runs",
				})
			case !done[r.Generator]:
				if _, ok := c.Generators[r.Generator]; ok {
					visit(r.Generator)
				}
			}
		}
		chain = chain[:len(chain)-1]
		done[name] = true
	}
	for _, name := range slices.Sorted(maps.Keys(c.Generators)) {
		if !done[name] && c.Generators[name].Use == "" {
			visit(name)
		}
	}
	return errs
}

// validateTest checks a generator test. Names holds the test names seen so far. Input values are checked
// against the generator's restrictions when the test runs, since those can depend on the scans.
func validateTest(gen string, i int, test GeneratorTest, inputs map[string]Input, names map[string]bool, at string, pos positions) diag.List {
	var errs diag.List
	field := fmt.Sprintf("generator %q: test %d", gen, i)
	switch {
	case test.Name == "":
		errs = append(errs, diag.Errorf(diag.MissingField, pos.at(at), "%s: name is required", field))
	case !IsName(test.Name):
		errs = append(errs, diag.Errorf(diag.InvalidName, pos.at(at+".name"), "%s: name %q must be lowercase words joined by hyphens", field, test.Name))
	case names[test.Name]:
		errs = append(errs, diag.Errorf(diag.DuplicateName, pos.at(at+".name"), "%s: another test is also called %q", field, test.Name))
	}
	names[test.Name] = true
	switch test.Want {
	case "":
		errs = append(errs, diag.Errorf(diag.MissingField, pos.at(at), "%s: want is required", field))
	case ".":
		errs = append(errs, &diag.Diagnostic{
			Code:    diag.InvalidValue,
			Pos:     pos.at(at + ".want"),
			Message: field + ": want must be a directory of its own, not the configuration's directory",
			Hint:    "use a directory under testdata, such as testdata/generators/<generator>/<test>",
		})
	default:
		if d := CheckPath(pos.at(at+".want"), fmt.Sprintf("%s: want %q", field, test.Want), test.Want); d != nil {
			errs = append(errs, d)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(test.Inputs)) {
		if _, ok := inputs[key]; !ok {
			errs = append(errs, &diag.Diagnostic{
				Code:    diag.InvalidValue,
				Pos:     pos.at(at + ".inputs." + key),
				Message: fmt.Sprintf("%s: unknown input %q", field, key),
				Hint:    "inputs are keyed by input name, such as packageName",
			})
		}
	}
	return errs
}
