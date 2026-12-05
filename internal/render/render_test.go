package render

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"text/template"

	"typhonhill.dev/adder/internal/diag"
)

func templates(content string) fstest.MapFS {
	return fstest.MapFS{"t.tmpl": &fstest.MapFile{Data: []byte(content)}}
}

func TestFile(t *testing.T) {
	data := map[string]any{"Names": []string{"b", "a"}}
	tests := []struct {
		name     string
		template string
		outPath  string
		want     string
	}{
		{
			name:     "go output is formatted",
			template: "package x\nvar   Names = []string{ {{- range .Names }}\"{{ . }}\",{{ end -}} }\n",
			outPath:  "x.go",
			want:     "package x\n\nvar Names = []string{\"b\", \"a\"}\n",
		},
		{
			name:     "go output drops unused imports",
			template: "package x\nimport (\n\"fmt\"\n\"strings\"\n)\nvar N = strings.Join({{ printf \"%#v\" .Names }}, \",\")\n",
			outPath:  "x.go",
			want:     "package x\n\nimport (\n\t\"strings\"\n)\n\nvar N = strings.Join([]string{\"b\", \"a\"}, \",\")\n",
		},
		{
			name:     "other output is left alone",
			template: "{{ range sortAlpha .Names }}{{ . }}   {{ end }}",
			outPath:  "x.txt",
			want:     "a   b   ",
		},
		{
			name:     "crlf endings are normalized",
			template: "first\r\n{{ len .Names }}\r\n",
			outPath:  "x.txt",
			want:     "first\n2\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			set, err := NewSet(templates(tt.template), nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			got, err := set.File("t.tmpl", tt.outPath, data)
			if err != nil {
				t.Fatalf("File() error = %v", err)
			}
			if string(got) != tt.want {
				t.Errorf("File() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFileErrors(t *testing.T) {
	data := map[string]any{"Names": []string{"a"}, "Module": "example.com/x", "Vars": map[string]string{"License": "MIT"}, "Empty": map[string]string{}}
	tests := []struct {
		name     string
		fsys     fstest.MapFS
		outPath  string
		want     diag.Diagnostic
		wantHint string
	}{
		{
			name:    "missing template",
			fsys:    fstest.MapFS{},
			outPath: "x.txt",
			want:    diag.Diagnostic{Code: diag.IO, Pos: diag.Pos{File: "t.tmpl"}},
		},
		{
			name:    "syntax",
			fsys:    templates("line one\n{{ .Names "),
			outPath: "x.txt",
			want:    diag.Diagnostic{Code: diag.TemplateSyntax, Pos: diag.Pos{File: "t.tmpl", Line: 2}},
		},
		{
			name:     "missing key",
			fsys:     templates("ok\n  {{ .Nmes }}"),
			outPath:  "x.txt",
			want:     diag.Diagnostic{Code: diag.TemplateExec, Pos: diag.Pos{File: "t.tmpl", Line: 2, Column: 6}, Message: `<.Nmes>: map has no entry for key "Nmes"`},
			wantHint: "available fields: Empty, Module, Names, Vars",
		},
		{
			name:     "missing key in a nested map",
			fsys:     templates("{{ .Vars.Licence }}"),
			outPath:  "x.txt",
			want:     diag.Diagnostic{Code: diag.TemplateExec, Pos: diag.Pos{File: "t.tmpl", Line: 1, Column: 9}},
			wantHint: "available fields: License",
		},
		{
			name:     "missing key in an empty map",
			fsys:     templates("{{ .Empty.X }}"),
			outPath:  "x.txt",
			want:     diag.Diagnostic{Code: diag.TemplateExec, Pos: diag.Pos{File: "t.tmpl", Line: 1, Column: 10}},
			wantHint: "no fields are available here",
		},
		{
			name:     "missing key from the root",
			fsys:     templates(`{{ range $k, $v := .Vars }}{{ $.Vars.Nope }}{{ end }}`),
			outPath:  "x.txt",
			want:     diag.Diagnostic{Code: diag.TemplateExec, Pos: diag.Pos{File: "t.tmpl", Line: 1, Column: 32}},
			wantHint: "available fields: License",
		},
		{
			name:     "undefined template without partials",
			fsys:     templates(`{{ template "license" }}`),
			outPath:  "x.txt",
			want:     diag.Diagnostic{Code: diag.TemplateExec, Pos: diag.Pos{File: "t.tmpl", Line: 1, Column: 13}},
			wantHint: "no partials are defined; list templates with {{ define }} blocks under partials in adder.yaml",
		},
		{
			name:     "invalid go",
			fsys:     templates("package x\n\nfunc {{ index .Names 0 }}( {\n"),
			outPath:  "x.go",
			want:     diag.Diagnostic{Code: diag.InvalidOutput, Pos: diag.Pos{File: "t.tmpl"}},
			wantHint: "the rendered line is: func a( {",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			set, err := NewSet(tt.fsys, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			_, err = set.File("t.tmpl", tt.outPath, data)
			list := diag.From(err)
			if len(list) != 1 {
				t.Fatalf("File() error = %v, want one diagnostic", err)
			}
			got := list[0]
			if got.Code != tt.want.Code || got.Pos != tt.want.Pos {
				t.Errorf("diagnostic = %s at %v, want %s at %v (%v)", got.Code, got.Pos, tt.want.Code, tt.want.Pos, got)
			}
			if tt.want.Message != "" && got.Message != tt.want.Message {
				t.Errorf("Message = %q, want %q", got.Message, tt.want.Message)
			}
			if got.Hint != tt.wantHint {
				t.Errorf("Hint = %q, want %q", got.Hint, tt.wantHint)
			}
		})
	}
}

func TestText(t *testing.T) {
	data := map[string]any{"Inputs": map[string]any{"name": "gcs"}}
	tests := []struct {
		name     string
		text     string
		want     string
		wantCode diag.Code
		wantHint string
	}{
		{name: "plain", text: "drivers/x.go", want: "drivers/x.go"},
		{name: "fields and functions", text: "drivers/{{ .Inputs.name }}/{{ toUpper .Inputs.name }}.go", want: "drivers/gcs/GCS.go"},
		{name: "syntax", text: "{{ .Inputs.name", wantCode: diag.TemplateSyntax},
		{name: "missing key", text: "{{ .Inputs.nam }}", wantCode: diag.TemplateExec, wantHint: "available fields: name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := renderText(tt.text, data)
			if tt.wantCode == "" {
				if err != nil || got != tt.want {
					t.Errorf("Text() = %q, %v, want %q", got, err, tt.want)
				}
				return
			}
			list := diag.From(err)
			if len(list) != 1 || list[0].Code != tt.wantCode || list[0].Pos != (diag.Pos{}) || list[0].Hint != tt.wantHint {
				t.Errorf("Text() error = %#v, want one %s problem without a position and hint %q", list, tt.wantCode, tt.wantHint)
			}
		})
	}
}

func TestMapKeys(t *testing.T) {
	type names map[string]string
	data := map[string]any{
		"Vars":  map[string]string{"B": "2", "A": "1"},
		"Named": names{"X": "x"},
		"Items": []string{"a"},
		"Ints":  map[int]string{1: "a"},
	}
	tests := []struct {
		name   string
		ref    string
		want   []string
		wantOK bool
	}{
		{name: "root", ref: "<.Nope>", want: []string{"Ints", "Items", "Named", "Vars"}, wantOK: true},
		{name: "nested", ref: "<.Vars.Nope>", want: []string{"A", "B"}, wantOK: true},
		{name: "from the root variable", ref: "<$.Vars.Nope>", want: []string{"A", "B"}, wantOK: true},
		{name: "named map type", ref: "<.Named.Nope>", want: []string{"X"}, wantOK: true},
		{name: "not a field reference", ref: `<index .Vars "Nope">`},
		{name: "through a missing key", ref: "<.Missing.Nope>"},
		{name: "through a list", ref: "<.Items.Nope>"},
		{name: "map without string keys", ref: "<.Ints.Nope>"},
		{name: "deeper than a string", ref: "<.Vars.A.Nope>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := mapKeys(data, tt.ref)
			if ok != tt.wantOK || !slices.Equal(got, tt.want) {
				t.Errorf("mapKeys(%q) = %v, %v, want %v, %v", tt.ref, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestSetPartials(t *testing.T) {
	fsys := fstest.MapFS{
		"_license.tmpl": {Data: []byte("{{ define \"license\" }}// License: {{ .Vars.License }}{{ end }}\r\nignored text\n")},
		"_names.tmpl":   {Data: []byte(`{{ define "names" }}{{ range . }}{{ . }} {{ end }}{{ end }}{{ define "bare" }}bare{{ end }}`)},
		"main.tmpl":     {Data: []byte("{{ template \"license\" . }}\n{{ template \"names\" .Names }}")},
		"override.tmpl": {Data: []byte(`{{ define "bare" }}mine{{ end }}{{ template "bare" }}`)},
		"after.tmpl":    {Data: []byte(`{{ template "bare" }}`)},
		"partial.tmpl":  {Data: []byte(`{{ template "names" .Names }}`)},
	}
	data := map[string]any{"Names": []string{"a", "b"}, "Vars": map[string]string{"License": "MIT"}}
	set, err := NewSet(fsys, []string{"_license.tmpl", "_names.tmpl"}, nil)
	if err != nil {
		t.Fatalf("NewSet() error = %v", err)
	}

	tests := []struct {
		name     string
		template string
		want     string
	}{
		{name: "partials see the data they are given", template: "main.tmpl", want: "// License: MIT\na b "},
		{name: "a template may redefine a partial", template: "override.tmpl", want: "mine"},
		{name: "a redefinition does not leak into later templates", template: "after.tmpl", want: "bare"},
		{name: "partials render the same through any template", template: "partial.tmpl", want: "a b "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := set.File(tt.template, "x.txt", data)
			if err != nil {
				t.Fatalf("File() error = %v", err)
			}
			if string(got) != tt.want {
				t.Errorf("File() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSetPartialErrors(t *testing.T) {
	fsys := fstest.MapFS{
		"a.tmpl":       {Data: []byte(`{{ define "license" }}A{{ end }}{{ define "a" }}{{ .Missing }}{{ end }}`)},
		"b.tmpl":       {Data: []byte(`{{ define "license" }}B{{ end }}`)},
		"broken.tmpl":  {Data: []byte("{{ define \"x\" }}\n{{ .Names ")},
		"uses-a.tmpl":  {Data: []byte(`{{ template "a" . }}`)},
		"uses-no.tmpl": {Data: []byte(`{{ template "nope" }}`)},
	}
	tests := []struct {
		name      string
		partials  []string
		template  string // when set, rendered after NewSet succeeds
		wantCodes []diag.Code
		wantPos   diag.Pos // of the first problem
		wantHint  string
	}{
		{name: "missing partial", partials: []string{"missing.tmpl"}, wantCodes: []diag.Code{diag.IO}, wantPos: diag.Pos{File: "missing.tmpl"}},
		{name: "partial syntax", partials: []string{"broken.tmpl"}, wantCodes: []diag.Code{diag.TemplateSyntax}, wantPos: diag.Pos{File: "broken.tmpl", Line: 2}},
		{name: "defined twice", partials: []string{"a.tmpl", "b.tmpl"}, wantCodes: []diag.Code{diag.DuplicateName}, wantPos: diag.Pos{File: "b.tmpl"}},
		{
			name:      "reports every problem",
			partials:  []string{"missing.tmpl", "broken.tmpl"},
			wantCodes: []diag.Code{diag.IO, diag.TemplateSyntax},
			wantPos:   diag.Pos{File: "missing.tmpl"},
		},
		{
			name:      "errors inside a partial point at the partial",
			partials:  []string{"a.tmpl"},
			template:  "uses-a.tmpl",
			wantCodes: []diag.Code{diag.TemplateExec},
			wantPos:   diag.Pos{File: "a.tmpl", Line: 1, Column: 52},
			wantHint:  "no fields are available here",
		},
		{
			name:      "undefined template lists the partials",
			partials:  []string{"a.tmpl"},
			template:  "uses-no.tmpl",
			wantCodes: []diag.Code{diag.TemplateExec},
			wantPos:   diag.Pos{File: "uses-no.tmpl", Line: 1, Column: 13},
			wantHint:  "defined templates: a, license",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			set, err := NewSet(fsys, tt.partials, nil)
			if err == nil && tt.template != "" {
				_, err = set.File(tt.template, "x.txt", map[string]any{})
			}
			list := diag.From(err)
			var codes []diag.Code
			for _, d := range list {
				codes = append(codes, d.Code)
			}
			if !slices.Equal(codes, tt.wantCodes) {
				t.Fatalf("problems = %v, want %v\n%v", codes, tt.wantCodes, err)
			}
			if list[0].Pos != tt.wantPos {
				t.Errorf("Pos = %v, want %v (%v)", list[0].Pos, tt.wantPos, list[0])
			}
			if list[0].Hint != tt.wantHint {
				t.Errorf("Hint = %q, want %q", list[0].Hint, tt.wantHint)
			}
		})
	}
}

func TestFieldValues(t *testing.T) {
	type item struct {
		Name  string
		Count int
	}
	tests := []struct {
		name    string
		field   string
		list    any
		want    []string
		wantErr bool
	}{
		{name: "structs", field: "Name", list: []item{{Name: "b"}, {Name: "a"}}, want: []string{"b", "a"}},
		{name: "pointers to structs", field: "Name", list: []*item{{Name: "p"}}, want: []string{"p"}},
		{name: "empty list", field: "Name", list: []item{}, want: []string{}},
		{name: "not a list", field: "Name", list: "x", wantErr: true},
		{name: "not a struct", field: "Name", list: []string{"x"}, wantErr: true},
		{name: "missing field", field: "Missing", list: []item{{}}, wantErr: true},
		{name: "not a string", field: "Count", list: []item{{}}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := FieldValues(tt.field, tt.list)
			if (err != nil) != tt.wantErr {
				t.Fatalf("FieldValues() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && !slices.Equal(got, tt.want) {
				t.Errorf("FieldValues() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestListFuncs(t *testing.T) {
	tests := []struct {
		name string
		fn   func([]string) []string
		in   []string
		want []string
	}{
		{name: "uniq keeps first occurrences", fn: uniq, in: []string{"b", "a", "b"}, want: []string{"b", "a"}},
		{name: "uniq of empty", fn: uniq, in: nil, want: []string{}},
		{name: "sortAlpha", fn: sortAlpha, in: []string{"b", "c", "a"}, want: []string{"a", "b", "c"}},
		{name: "sortAlpha leaves input alone", fn: sortAlpha, in: []string{"z", "y"}, want: []string{"y", "z"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := slices.Clone(tt.in)
			if got := tt.fn(tt.in); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
			if !slices.Equal(tt.in, in) {
				t.Errorf("input changed to %v", tt.in)
			}
		})
	}
}

func TestPathPattern(t *testing.T) {
	tests := []struct {
		name      string
		text      string
		wantDir   string
		matches   []string
		unmatched []string
		wantErr   bool
	}{
		{
			name:      "an action spanning directories",
			text:      "{{ .Item.Dir }}/{{ .Item.Name | toSnakeCase }}_mock.gen.go",
			wantDir:   ".",
			matches:   []string{"a/x_mock.gen.go", "a/b/c/new_store_mock.gen.go"},
			unmatched: []string{"a/x_mock.go", "a/x_mock.gen.go.bak", "x.gen.go"},
		},
		{
			name:    "a function only a pack defines",
			text:    "gen/{{ routeName .Item.Name }}.gen.go",
			wantDir: "gen",
			matches: []string{"gen/a.gen.go"},
		},
		{
			name:      "a literal directory",
			text:      "gen/mocks/{{ .Item.Package }}.gen.go",
			wantDir:   "gen/mocks",
			matches:   []string{"gen/mocks/a.gen.go"},
			unmatched: []string{"gen/a.gen.go", "other/mocks/a.gen.go"},
		},
		{
			name:    "a prefix ending inside a file name",
			text:    "internal/mock_{{ .Item.Name }}.go",
			wantDir: "internal",
			matches: []string{"internal/mock_A.go"},
		},
		{
			name:      "regular expression characters are literal",
			text:      "a+b/{{ .Item.Name }}.(gen).go",
			wantDir:   "a+b",
			matches:   []string{"a+b/x.(gen).go"},
			unmatched: []string{"aab/x.(gen).go", "a+b/x.gen.go"},
		},
		{
			name:    "a condition may render nothing",
			text:    "x{{ if .Item.Doc }}_doc{{ end }}.go",
			wantDir: ".",
			matches: []string{"x.go", "x_doc.go"},
		},
		{
			name:    "no actions",
			text:    "a/b/c.go",
			wantDir: "a/b",
			matches: []string{"a/b/c.go"},
		},
		{name: "invalid template", text: "{{ .X", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pattern, dir, err := PathPattern(tt.text)
			if tt.wantErr {
				if list := diag.From(err); len(list) != 1 || list[0].Code != diag.TemplateSyntax || list[0].Pos != (diag.Pos{}) {
					t.Errorf("PathPattern() error = %v, want one template-syntax problem without a position", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if dir != tt.wantDir {
				t.Errorf("dir = %q, want %q", dir, tt.wantDir)
			}
			for _, name := range tt.matches {
				if !pattern.MatchString(name) {
					t.Errorf("%s does not match %s", name, pattern)
				}
			}
			for _, name := range tt.unmatched {
				if pattern.MatchString(name) {
					t.Errorf("%s matches %s", name, pattern)
				}
			}
		})
	}
}

func TestReferences(t *testing.T) {
	fsys := fstest.MapFS{
		"main.tmpl": {Data: []byte(`{{ range .Drivers }}{{ .Name }}{{ $.Module }}{{ end }}` +
			`{{ if .Handlers }}{{ template "list" . }}{{ else }}{{ .Vars.X }}{{ end }}` +
			`{{ with $x := .Jobs }}{{ $x }}{{ end }}{{ index . "Indirect" }}{{ (.Chained).Field }}`)},
		"partials/list.tmpl": {Data: []byte(`{{ define "list" }}{{ range .Routes }}{{ end }}{{ template "list" . }}{{ end }}`)},
		"broken.tmpl":        {Data: []byte(`{{ .X`)},
	}
	set, err := NewSet(fsys, []string{"partials/list.tmpl"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"Chained", "Drivers", "Handlers", "Indirect", "Jobs", "Module", "Name", "Routes", "Unused"}
	tests := []struct {
		name     string
		template string
		want     []string
		wantCode diag.Code
	}{
		{
			name:     "fields, variables, branches, chains, and partials",
			template: "main.tmpl",
			want:     []string{"Chained", "Drivers", "Handlers", "Jobs", "Module", "Name", "Routes"},
		},
		{name: "missing template", template: "missing.tmpl", wantCode: diag.IO},
		{name: "invalid template", template: "broken.tmpl", wantCode: diag.TemplateSyntax},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := set.References(tt.template, names)
			if tt.wantCode != "" {
				if list := diag.From(err); len(list) != 1 || list[0].Code != tt.wantCode {
					t.Errorf("References() error = %v, want %s", err, tt.wantCode)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("References() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestTextReferences(t *testing.T) {
	set, err := NewSet(fstest.MapFS{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"Drivers", "Handlers", "Name"}
	tests := []struct {
		name string
		text string
		want []string
	}{
		{name: "fields, variables, and functions", text: `{{ len .Drivers }} {{ toUpper $.Handlers.Name }} {{ .Inputs.name }}`, want: []string{"Drivers", "Handlers"}},
		{name: "plain text", text: "drivers/x.go", want: []string{}},
		{name: "text that does not parse", text: "{{ .Drivers", want: []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := set.TextReferences(tt.text, names); !slices.Equal(got, tt.want) {
				t.Errorf("TextReferences() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestIncludes(t *testing.T) {
	fsys := fstest.MapFS{
		"partials/license.tmpl": {Data: []byte(`{{ define "license" }}// {{ .Vars.License }}{{ end }}`)},
		"partials/list.tmpl":    {Data: []byte(`{{ define "list" }}{{ template "item" . }}{{ end }}`)},
		"partials/item.tmpl":    {Data: []byte(`{{ define "item" }}{{ . }}{{ end }}{{ define "unused" }}{{ end }}`)},
		"main.tmpl":             {Data: []byte(`{{ template "license" . }}{{ if .X }}{{ template "list" . }}{{ end }}`)},
		"own.tmpl":              {Data: []byte(`{{ define "license" }}mine{{ end }}{{ template "license" . }}`)},
		"plain.tmpl":            {Data: []byte(`{{ .X }}`)},
		"broken.tmpl":           {Data: []byte(`{{ template "license"`)},
	}
	set, err := NewSet(fsys, []string{"partials/item.tmpl", "partials/license.tmpl", "partials/list.tmpl"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		template string
		want     []string
		wantCode diag.Code
	}{
		{
			name:     "partials called directly and through another partial",
			template: "main.tmpl",
			want:     []string{"partials/item.tmpl", "partials/license.tmpl", "partials/list.tmpl"},
		},
		{name: "a block the template defines itself", template: "own.tmpl", want: []string{}},
		{name: "no partials", template: "plain.tmpl", want: []string{}},
		{name: "missing template", template: "missing.tmpl", wantCode: diag.IO},
		{name: "invalid template", template: "broken.tmpl", wantCode: diag.TemplateSyntax},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := set.Includes(tt.template)
			if tt.wantCode != "" {
				if list := diag.From(err); len(list) != 1 || list[0].Code != tt.wantCode {
					t.Errorf("Includes() error = %v, want %s", err, tt.wantCode)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("Includes() = %v, want %v", got, tt.want)
			}
		})
	}
}

// renderText renders an inline template with the built-in functions.
func renderText(text string, data any) (string, error) {
	set, err := NewSet(nil, nil, nil)
	if err != nil {
		return "", err
	}
	return set.Text(text, data)
}

func TestExtraFuncs(t *testing.T) {
	fsys := fstest.MapFS{
		"_shout.tmpl": {Data: []byte(`{{ define "shout" }}{{ shout . }}{{ end }}`)},
		"file.tmpl":   {Data: []byte(`{{ shout "file" }}`)},
		"uses.tmpl":   {Data: []byte(`{{ template "shout" "partial" }}`)},
		"fails.tmpl":  {Data: []byte(`{{ fail }}`)},
	}
	extra := template.FuncMap{
		"shout": func(s string) string { return strings.ToUpper(s) + "!" },
		"fail":  func() (string, error) { return "", errors.New("no luck") },
	}
	set, err := NewSet(fsys, []string{"_shout.tmpl"}, extra)
	if err != nil {
		t.Fatalf("NewSet() error = %v", err)
	}
	tests := []struct {
		name     string
		template string // rendered as a file, or else inline
		inline   string
		want     string
		wantCode diag.Code
	}{
		{name: "in a file", template: "file.tmpl", want: "FILE!"},
		{name: "in a partial", template: "uses.tmpl", want: "PARTIAL!"},
		{name: "in an inline template", inline: `{{ shout "path" }}`, want: "PATH!"},
		{name: "an error from a function", template: "fails.tmpl", wantCode: diag.TemplateExec},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got string
			var err error
			if tt.template != "" {
				var b []byte
				b, err = set.File(tt.template, "out.txt", nil)
				got = string(b)
			} else {
				got, err = set.Text(tt.inline, nil)
			}
			if tt.wantCode != "" {
				if list := diag.From(err); len(list) != 1 || list[0].Code != tt.wantCode || !strings.Contains(list[0].Message, "no luck") {
					t.Fatalf("error = %v, want a %s problem with the function's error", err, tt.wantCode)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("got %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

func TestCheckFunc(t *testing.T) {
	tests := []struct {
		name    string
		fn      any
		wantErr string
	}{
		{name: "shout", fn: strings.ToUpper},
		{name: "lookup", fn: func(string) (int, error) { return 0, nil }},
		{name: "_under9", fn: strings.ToUpper},
		{name: "", fn: strings.ToUpper, wantErr: "a function has no name"},
		{name: "toSnakeCase", fn: strings.ToUpper, wantErr: `function "toSnakeCase" is built in`},
		{name: "printf", fn: strings.ToUpper, wantErr: `function "printf" is built in`},
		{name: "end", fn: strings.ToUpper, wantErr: `function "end" is built in`},
		{name: "9lives", fn: strings.ToUpper, wantErr: `function name "9lives" is not an identifier`},
		{name: "to-upper", fn: strings.ToUpper, wantErr: `function name "to-upper" is not an identifier`},
		{name: "value", fn: "text", wantErr: `function "value" is string, not a function`},
		{name: "missing", fn: nil, wantErr: `function "missing" is <nil>, not a function`},
		{name: "nilFunc", fn: (func())(nil), wantErr: `function "nilFunc" is func(), not a function`},
		{name: "nothing", fn: func() {}, wantErr: `function "nothing" must return one value, or a value and an error`},
		{name: "pair", fn: func() (int, int) { return 0, 0 }, wantErr: `function "pair" must return one value, or a value and an error`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CheckFunc(tt.name, tt.fn)
			got := ""
			if err != nil {
				got = err.Error()
			}
			if got != tt.wantErr {
				t.Errorf("CheckFunc(%q) = %q, want %q", tt.name, got, tt.wantErr)
			}
		})
	}
}

func TestDeprecations(t *testing.T) {
	saved := [2]map[string]string{deprecatedFuncs, deprecatedFields}
	deprecatedFuncs = map[string]string{"toLower": "use lower"}
	deprecatedFields = map[string]string{"Old": "use .New"}
	t.Cleanup(func() { deprecatedFuncs, deprecatedFields = saved[0], saved[1] })

	fsys := fstest.MapFS{
		"none.tmpl":     {Data: []byte(`{{ range .Items }}{{ toUpper .Name }}{{ .New }}{{ end }}`)},
		"funcs.tmpl":    {Data: []byte("{{ toLower .Name }}\n{{ .Name | toLower }} {{ shout .Name }}")},
		"fields.tmpl":   {Data: []byte(`{{ .Item.Old }}{{ (index .Items 0).Old }}{{ with $x := .Item }}{{ $x.Old }}{{ end }}`)},
		"branches.tmpl": {Data: []byte(`{{ if .A }}{{ else }}{{ range .Items }}{{ .Old }}{{ end }}{{ end }}`)},
		"partial.tmpl":  {Data: []byte(`{{ template "old" . }}`)},
		"_old.tmpl":     {Data: []byte("{{ define \"old\" }}\n{{ toLower .Old }}{{ end }}{{ define \"unused\" }}{{ .Old }}{{ end }}")},
		"broken.tmpl":   {Data: []byte(`{{ .X`)},
	}
	set, err := NewSet(fsys, []string{"_old.tmpl"}, template.FuncMap{"shout": strings.ToUpper})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		template string
		want     []string // each warning, as pos: message
		wantCode diag.Code
	}{
		{name: "nothing deprecated", template: "none.tmpl"},
		{
			name:     "built-in and other functions, called and piped",
			template: "funcs.tmpl",
			want: []string{
				`funcs.tmpl:1:4: function "toLower" is deprecated: use lower`,
				`funcs.tmpl:2:12: function "toLower" is deprecated: use lower`,
				`funcs.tmpl:2:26: function "shout" is deprecated: use yell`,
			},
		},
		{
			name:     "fields, chains, and variables",
			template: "fields.tmpl",
			want: []string{
				`fields.tmpl:1:9: field "Old" is deprecated: use .New`,
				`fields.tmpl:1:35: field "Old" is deprecated: use .New`,
				`fields.tmpl:1:69: field "Old" is deprecated: use .New`,
			},
		},
		{name: "inside branches", template: "branches.tmpl", want: []string{`branches.tmpl:1:43: field "Old" is deprecated: use .New`}},
		{
			name:     "in the partials a template calls, at their own positions",
			template: "partial.tmpl",
			want: []string{
				`_old.tmpl:2:4: function "toLower" is deprecated: use lower`,
				`_old.tmpl:2:12: field "Old" is deprecated: use .New`,
			},
		},
		{name: "missing template", template: "missing.tmpl", wantCode: diag.IO},
		{name: "invalid template", template: "broken.tmpl", wantCode: diag.TemplateSyntax},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			warnings, err := set.Deprecations(tt.template, map[string]string{"shout": "use yell"})
			if tt.wantCode != "" {
				if list := diag.From(err); len(list) != 1 || list[0].Code != tt.wantCode {
					t.Errorf("Deprecations() error = %v, want %s", err, tt.wantCode)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, d := range warnings {
				if d.Code != diag.Deprecated {
					t.Errorf("warning %q has code %q, want %q", d.Message, d.Code, diag.Deprecated)
				}
				got = append(got, d.Error())
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("Deprecations() = %q, want %q", got, tt.want)
			}
		})
	}
}
