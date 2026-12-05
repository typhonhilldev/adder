# Commands

| Command | Description |
| --- | --- |
| `adder init` | Write a starter `adder.yaml`, never overwriting one. |
| `adder derive` | Run every scan and rewrite the derived files that changed. `--watch` keeps them current as you edit. See [watching](#watching). |
| `adder check` | Report derived files that are out of date, writing nothing. Exits 3 when any are. |
| `adder new <generator> [input=value...]` | Create files with a generator, then update the derived files. Without a generator, lists them. |
| `adder test [generator...]` | Run generator tests against their golden files. `--update` rewrites them. |
| `adder list` | List the generators and derived outputs. |
| `adder describe <generator>` | Show a generator's inputs, with the values its scans allow now, and the files it creates. |
| `adder explain <file>` | Show which output and template produced a file, and whether it is up to date. |
| `adder graph` | Print a [Mermaid](https://mermaid.js.org) flowchart of what each derived output and generator depends on. `--from` shows only what a change can affect. See [the graph](#the-graph). |
| `adder mcp` | Serve these commands to coding agents as MCP tools. `--write` adds the ones that write. See [coding agents](agents.md#mcp). |
| `adder completion <shell>` | Print a completion script for bash, zsh, fish, or powershell. |

adder finds `adder.yaml` in the current directory or the nearest parent with one, the way `go` finds `go.mod`, so commands work from anywhere in the repository.

## Flags

| Flag | Commands | Description |
| --- | --- | --- |
| `--root <dir>` | all | Repository root, holding `adder.yaml`. |
| `-c`, `--config <file>` | all | Configuration file. The root is its directory, unless `--root` says otherwise. |
| `--format <format>` | all | How to report: `text`, the default, `json` for one JSON object ([JSON output](#json-output)), or `github` or `gitlab` for CI ([CI formats](#ci-formats)). |
| `--json` | all | Short for `--format json`. |
| `-q`, `--quiet` | all | Print only problems, and diffs asked for with `--diff`. |
| `-v`, `--verbose` | all | Also print unchanged files, and for `derive` and `check`, how many items each scan found. |
| `-n`, `--dry-run` | `derive`, `new` | Show what would change without writing anything. |
| `--diff` | `derive`, `check`, `new` | Also show each change as a unified diff. Writes nothing. |
| `--out <dir>` | `derive` | Write outputs under another directory instead of the root. |
| `--stdout <file>` | `derive` | Print the content `derive` would write to one output file, given from the current directory, and write nothing. |
| `--watch` | `derive` | Derive again whenever a file a run reads changes, until Ctrl-C. See [watching](#watching). |
| `--from <path>` | `graph` | Show only what a file or directory, given from the current directory, reaches. Repeat it for several. |
| `--inputs <file>` | `new` | Read inputs from a JSON object, or `-` for standard input. Arguments override it. |
| `--update` | `test` | Rewrite the golden files with what the generators create now. |

`adder new <generator>` takes its inputs as arguments, `name=report`, or a bool input's bare name, `withTest`, for true. Arguments override `--inputs`. `adder new <generator> --help` lists the inputs.

Completion covers generator names, their inputs, input values from `values` and `valuesFrom`, and output files for `adder explain` and `adder derive --stdout`. In a terminal, statuses and problem codes are in color, unless `NO_COLOR` is set or `TERM` is `dumb`.

## Monorepos

A repository can hold several `adder.yaml` files, such as one per service. Each is independent, with its own directory as its root. Scan wildcards, and the search for stale files, stop at directories with their own `adder.yaml` or `go.mod`.

`derive`, `check`, `list`, `graph`, and `test` take directory patterns, as `go` does:

```console
$ adder check ./...
would be updated    services/search/handlers/names.gen.go
adder: 1 derived file is out of date; run 'adder derive' to update it
```

`./...` runs every `adder.yaml` at or below the current directory, skipping `testdata`, `vendor`, and directories starting with `.` or `_`, and `./services/search` runs one. Paths are shown from the current directory, a problem in one configuration does not stop the others, and the exit status is the most serious. `adder test ./... driver` runs the `driver` tests of every configuration that has the generator. See [`examples/monorepo`](../examples/monorepo).

## Watching

`adder derive --watch` derives, then derives again whenever a file it reads changes, until Ctrl-C, so a derived file follows a template or the code it reads while you edit them:

```console
$ adder derive --watch
updated    drivers/drivers.gen.go
adder: watching for changes; press Ctrl-C to stop
updated    drivers/drivers.gen.go
templates/drivers.go.tmpl:4: function "toSnak" not defined [template-syntax]
updated    drivers/drivers.gen.go
```

- Each run is a whole `derive`, and prints as `derive` does, so a run that changes nothing prints nothing. A run with a problem prints it and writes nothing, and watching goes on. A warning is printed once.
- It watches what a run reads: `adder.yaml`, which is loaded again when it changes, the templates and partials, `go.mod`, the directories the scans read, including those a wildcard would add, and the outputs, so an output edited by hand is put back. A scan with `typeCheck` adds the Go files below the root, `go.sum`, and `go.work`, and a scanner's scan without `dirs` adds every file below the root, skipping the directories wildcards skip. A pack's templates are built into adder and are not watched.
- It compares the size and modification time of each file about four times a second, and runs once a poll finds nothing new, so a `git checkout` or a formatter that saves many files makes one run. What it writes itself does not start another run.
- With directory patterns, each configuration they match at the start is watched, and a change runs only the configurations that read it. A deleted `adder.yaml` is no longer watched, and a new one needs a restart.
- Ctrl-C ends it with exit code 0. It exits with code 1 at the start only when there is nothing to watch, such as when no `adder.yaml` is found.
- `--out` and `--quiet` work as for `derive`, and `--quiet` also leaves out the line saying it is watching. `--watch` cannot be combined with `--dry-run`, `--diff`, `--stdout`, or `--format json`, `github`, or `gitlab`, which exit with code 2. `adder mcp` has no tool for it, since agents run `derive` when they need it.

## The graph

`adder graph` prints what each derived output and generator depends on, as a Mermaid flowchart that GitHub, GitLab, and most documentation tools render in a `mermaid` code block: the scans its templates read, with their kind and directories, the templates, and the partials they include. A generator also depends on the scans its inputs take `valuesFrom` or `unique` from, and those its file paths and message refer to.

```console
$ adder graph
flowchart LR
  generator_driver["driver<br/>generator"]
  output_drivers_2fdrivers_2egen_2ego["drivers/drivers.gen.go"]
  scan_Drivers["Drivers<br/>funcs in drivers/*"]
  template_templates_2fdrivers_2ego_2etmpl["templates/drivers.go.tmpl"]
  template_templates_2fnew_2fcache_2ego_2etmpl["templates/new/cache.go.tmpl"]
  template_templates_2fnew_2fdriver_2ego_2etmpl["templates/new/driver.go.tmpl"]
  scan_Drivers --> generator_driver
  scan_Drivers --> template_templates_2fdrivers_2ego_2etmpl
  template_templates_2fdrivers_2ego_2etmpl --> output_drivers_2fdrivers_2egen_2ego
  template_templates_2fnew_2fcache_2ego_2etmpl --> generator_driver
  template_templates_2fnew_2fdriver_2ego_2etmpl --> generator_driver
```

`--from` shows only what a file or directory reaches, such as the outputs and generators a change to a template, a partial, or scanned code can affect, and marks what it matched. The file need not exist, so it can be one about to be added:

```console
$ adder graph --from drivers/gcs/gcs.go
```

A generator's templates reach the generator, so `--from` also names the generator tests to run after changing one:

```console
$ adder graph --from templates/new/driver.go.tmpl
flowchart LR
  generator_driver["driver<br/>generator"]
  template_templates_2fnew_2fdriver_2ego_2etmpl["templates/new/driver.go.tmpl"]:::from
  template_templates_2fnew_2fdriver_2ego_2etmpl --> generator_driver
  classDef from stroke-width:3px
```

- The graph comes from `adder.yaml` and the templates alone: no scan runs, so it works while the code does not compile, and it is the same on every run. A template that reaches a scan indirectly, such as through `index`, is not connected to it; `adder check` gives the exact answer after the change.
- A scan nothing reads appears on its own. A generator's new files may land in scanned directories, but the graph does not connect them, since their paths depend on the inputs; `adder new --dry-run` lists the outputs a run updates.
- With `--format json`, the graph is `nodes` and `edges`, for tools that draw it another way. Node ids are stable, but read the other fields rather than parsing them.
- Nothing but the flowchart goes to standard output, even with `--quiet`, so it can be written to a file.

## Problems and exit codes

adder reports every problem it finds, not only the first, each with its position, a stable code, and often a hint:

```text
config/defaults.env:2: want KEY=value [scanner]
	hint: comment lines start with #
```

| Exit code | Meaning |
| --- | --- |
| `0` | Success. |
| `1` | adder ran and found a problem. |
| `2` | adder was invoked incorrectly, such as with an unknown flag or an invalid input. |
| `3` | `adder check` found derived files that are out of date. |

Warnings, such as the use of something [deprecated](compatibility.md#deprecation), are printed the same way with `warning:` before them, and never change the exit code:

```text
adder.yaml:3:3: warning: generator "driver" is deprecated: use adder new store [deprecated]
```

The codes are stable, so tools can rely on them, while the messages may change:

| Code | Meaning |
| --- | --- |
| `error` | A problem without a more specific code. |
| `io` | A file could not be read or written. |
| `yaml-syntax` | `adder.yaml` is not valid YAML. |
| `unknown-field` | `adder.yaml` has a key adder does not recognize. |
| `invalid-value` | A value has the wrong type or is malformed, such as an invalid pattern. |
| `missing-field` | A required setting is absent. |
| `unsupported-version` | The configuration declares a schema version this release does not understand. |
| `invalid-name` | A scan, var, generator, input, or pack use name does not have the required form. |
| `reserved-name` | A scan name collides with data adder provides: `Module`, `Vars`, `Inputs`, `Item`, or `Options`. |
| `unsafe-path` | A path is absolute, escapes its root, uses backslashes, or goes through a symbolic link. |
| `duplicate-path` | Two outputs write the same file. |
| `duplicate-name` | A name is taken twice, such as two generator tests with one name, a generator a pack use adds under a name already taken, or two partials defining one template. |
| `no-match` | A scan's directory pattern matched no directories, a partial pattern matched no files, or `derive --stdout` was given a file that no output writes. |
| `go-syntax` | A scanned Go file does not parse. |
| `template-syntax` | A template does not parse. |
| `template-exec` | A template failed while rendering, for example by referencing a missing field. |
| `invalid-output` | A template rendered Go that does not parse. |
| `invalid-directive` | An `//adder:` directive is malformed or repeated on one declaration. |
| `unknown-generator` | `adder new` was given a generator that `adder.yaml` does not declare. |
| `missing-input` | A required generator input was not given. |
| `invalid-input` | A generator input has the wrong type, fails a restriction, or is not declared. |
| `file-exists` | A file already exists where adder would write: a generator's new file, an output's path holding a file adder did not generate, or the `adder.yaml` that `adder init` writes. |
| `usage` | With `--json`, adder was invoked incorrectly, such as with an unknown flag. |
| `golden-mismatch` | A generator test's files differ from its golden files. |
| `type-check` | A type-aware scan could not load its packages: code that does not type check, a missing dependency, or no `go` command. |
| `unknown-pack` | The configuration uses a pack that adder was not built with. |
| `invalid-pack` | A pack cannot be registered, such as a duplicate pack, function, or scanner name. |
| `unknown-scanner` | A scan names a scanner that no pack provides. |
| `scanner` | A custom scanner failed. |
| `interrupted` | The command was interrupted, such as by Ctrl-C. |
| `deprecated` | A warning, not a problem: something deprecated was used, and still works ([deprecation](compatibility.md#deprecation)). |

## JSON output

With `--format json`, every command that runs prints exactly one JSON object on standard output and nothing on standard error, whether it succeeds or fails, with the same exit codes. Help, shell completion, and `adder new` without a generator print text as usual; `adder list --format json` lists the generators. Scripts and coding agents can drive adder without parsing text:

```console
$ adder new command name=report withTest --dry-run --format json
{
  "generator": "command",
  "dryRun": true,
  "changes": [
    {"path": "commands/report/report.go", "status": "created"},
    {"path": "commands/report/report_test.go", "status": "created"}
  ],
  "message": "Write the command in commands/report/report.go.",
  "warnings": [],
  "problems": []
}
```

| Command | Fields |
| --- | --- |
| `derive` | `dryRun`, `changes`, `problems` |
| `check` | `changes`, `problems` |
| `new` | `generator`, `dryRun`, `changes`, `message`, `problems` |
| `init` | `changes`, `problems` |
| `list` | `generators`, each with `name`, `description`, `pos`, and when they apply `pack`, `use`, and `deprecated`; `outputs`; `problems` |
| `describe` | `name`, `description`, `inputs`, `files`, `runs`, each with `generator`, `inputs` as written, and `when` or `unless` when it applies, `message`, `derive`, `deprecated` when it applies, `inputSchema`, `problems` |
| `explain` | `path`, `generated`, `source`, `output`, `scans`, `status`, `problems` |
| `graph` | `nodes`, each with `id`, `kind` (`scan`, `template`, `partial`, `output`, or `generator`), and when they apply `name`, `scanKind`, `dirs`, `path`, `pack`, `use`, and `matched`; `edges`, each with `from`, `to`, and `each` when it applies; `problems` |
| `test` | `tests`, each with `generator`, `name`, `passed`, and `changes`, then `problems` |

- `changes` lists every file in the plan, with its `path` and a `status`: `unchanged`, `created`, `updated`, `skipped`, or `removed`. For `new`, a file a generator creates or skips has `generator`, which names the generator it belongs to, one the generator run from the command line [runs](configuration.md#running-other-generators) included. With `--diff`, a change that writes or removes a file has a `diff`.
- `warnings` is always present, and empty when there are none. Warnings have the same fields as problems, and report something that did not stop the command, such as the use of something [deprecated](compatibility.md#deprecation), with the code `deprecated`.
- `problems` is always present, and empty on success. Each has a `code` and a `message`, and when known, a `pos` with `file`, `line`, and `column`, and `pack` for a file in a pack, and a `hint`.
- Every object ends with `warnings` and `problems`, after the fields in the table.
- With directory patterns, the object has `configs`, one entry per configuration with its `config` path and the command's fields, and `problems` for anything that concerns no one configuration.
- `describe`'s `inputSchema` is a JSON Schema (draft 2020-12) for the object `--inputs` accepts, the shape MCP uses for tool inputs.

A coding agent can find and run any generator this way: `adder list --format json`, then `adder describe <generator> --format json`, then `adder new <generator> --inputs - --dry-run --format json` to preview, and the same without `--dry-run` to write.

`--json` is short for `--format json`, and is planned for removal in v2.

## CI formats

`--format github` and `--format gitlab` report problems, warnings, and the outputs `adder check` finds out of date where the CI system shows them, with paths relative to the repository root (`GITHUB_WORKSPACE` or `CI_PROJECT_DIR`). Exit codes are the same as with any other format.

- `github` prints the usual text output, plus a [workflow command](https://docs.github.com/actions/reference/workflows-and-actions/workflow-commands) for each finding, which GitHub shows as an annotation on the pull request: `::error file=drivers/drivers.gen.go,title=adder%3A out-of-date::drivers/drivers.gen.go is out of date; run adder derive`. Problems are errors and warnings are warnings, titled with their code.
- `gitlab` prints only a [Code Quality](https://docs.gitlab.com/ci/testing/code_quality/) report on standard output, and the text output on standard error. Problems are `major`, warnings `minor`, and each entry has a fingerprint so GitLab can follow it across runs.

An out-of-date output is titled `out-of-date`, a name of these formats rather than a diagnostic code. [Integrations](integrations.md) shows both in CI jobs.
