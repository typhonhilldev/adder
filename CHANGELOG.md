# Changelog

All notable changes to adder are documented here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and adder uses [semantic versioning](https://semver.org/). Before v1.0.0, a minor release may include breaking changes; they are listed under **Changed** or **Removed**.

## [Unreleased]

### Fixed

- `adder derive --watch` stopped with Ctrl-C right after a run wrote its outputs no longer leaves out that run's lines.

## [1.7.1] - 2026-12-06

v1.7.1 has the same code as v1.7.0, released from the current `main`.

### Changed

- The diagnostic codes are listed in [Problems and exit codes](docs/commands.md#problems-and-exit-codes), and the comment each kind of file's generated header uses in [Generated-file headers](docs/configuration.md#generated-file-headers).

## [1.7.0] - 2026-12-05

### Added

- `adder derive --watch` derives, then derives again whenever a file a run reads changes, until Ctrl-C, so derived files follow templates and code as you edit them. It watches `adder.yaml`, the templates, partials, and scanned directories, and the outputs, putting back an output edited by hand. A problem is printed and watching goes on, and with directory patterns, a change runs only the configurations that read it. It polls, so it works the same on every operating system, on network file systems, and in containers.

### Changed

- Help shows `[=true|false]` after each bool flag, such as `--json[=true|false]`, as pflag 1.1.0 prints it, since a bool flag takes a value too: `--verbose=false`.

## [1.6.0] - 2026-12-05

### Added

- A generator can run other generators with `run`, so a component made of several, such as a resource with its handler and model, is one `adder new`, and a repository can build on a pack's generator without copying it. Each runs with the inputs given to it, which are templates of the running generator's data, and everything is planned and written at once. `adder describe` lists the runs, `adder new --format json` names the generator of each file, generator tests compare every file, and `adder graph` shows which generators run which.
- `adder graph` shows generators too: what each generator's templates read and include, and the scans its inputs check names against, so `--from` also tells which generators, and which generator tests, a change to a template, partial, or scanned code reaches. In `--format json`, they are nodes of the kind `generator`.

## [1.5.0] - 2026-12-04

### Added

- `adder graph` prints a Mermaid flowchart of what each derived output depends on: the scans its template reads, the template, and the partials it includes, ready to render on GitHub or GitLab. `--from <path>` shows only what a file or directory reaches, so a reviewer or an agent sees which outputs a change can affect before making it, even for a file not created yet. `--format json` gives the nodes and edges, and directory patterns draw each configuration as a subgraph.
- `adder mcp` offers `graph` as a tool, with the paths to start from as `from`, and tells agents to use it before changing templates or scanned code.

## [1.4.0] - 2026-11-03

### Added

- `adder derive --stdout <file>` prints the content `derive` would write to one output file, and writes nothing, for piping to `diff`, a formatter, or an editor. Shell completion offers the output files.
- For contributors: `AGENTS.md`, for coding agents working on adder, and the checks to run after a release, in `CONTRIBUTING.md`.

### Fixed

- With `adder mcp`, a reading tool such as `check` or `explain` could run while `derive` or a generator's tool was writing, and report a half-written repository. Reading tools now wait for writing ones.

## [1.3.0] - 2026-11-03

### Added

- `adder mcp`, an MCP server that offers adder's commands to coding agents as tools: `list`, `describe`, `explain`, `check`, `test`, and `preview`, and with `--write`, `derive` and a tool for each generator. Each returns what its command prints with `--format json`, and the server follows `adder.yaml` as it changes. An agent starts it as `go tool adder mcp`; the [agents guide](docs/agents.md#mcp) has the setup for Claude Code and `.mcp.json`.

## [1.2.0] - 2026-11-01

### Added

- `--format` chooses how every command reports: `text`, `json`, `github` for GitHub Actions annotations on the pull request, or `gitlab` for a GitLab Code Quality report. Both CI formats show problems, warnings, and the outputs `adder check` finds out of date at their files, and replace the `jq` the integration guide used. `--json` is short for `--format json`, which the documentation now uses.
- A GitHub Action, `uses: typhonhilldev/adder@v1.2.0`, that runs `adder check` with annotations. It runs the adder `go.mod` declares as a tool, or downloads a release and checks its checksum and attestation.
- A GitLab CI job, `ci/gitlab/adder.yml`, to include from a release with its integrity hash. It runs `adder check` in the release's image and reports in the merge request's Code Quality report.
- Each release carries its build attestation as `adder_<version>.intoto.jsonl`, for checking offline.
- For contributors: a code of conduct, with reports to conduct@typhonhill.dev, forms for bug reports and feature requests, questions in GitHub Discussions, and an OpenSSF Scorecard badge.

### Changed

- `golang.org/x/text`, which only adder's tests use, is updated to v0.43.0, past two advisories that `govulncheck` finds unreachable from adder.

## [1.1.3] - 2026-11-01

### Fixed

- Releases were published without their notes, since disabling GoReleaser's changelog also dropped the notes taken from this file. The release job now checks that the notes are there; v1.1.0's and v1.1.1's were added by hand.
- The Homebrew cask could not be read by Homebrew 7, since its install step used Ruby where Homebrew now takes its own install steps. The 1.1.1 cask in the tap was corrected by hand.

## [1.1.2] - 2026-11-01

v1.1.2 was tagged before its changelog section existed, so its release job stopped before publishing anything. It is a Go module version with the same code as v1.1.3; use v1.1.3, which has binaries, the image, and the cask.

## [1.1.1] - 2026-11-01

### Fixed

- v1.1.0's release job stopped before publishing the Homebrew cask and the build attestations, on a template function GoReleaser does not have. The release job now checks that it can publish before it starts, and attests the archives even when a later step fails.
- Release archives recorded the owner of the machine that built them, so rebuilding a tag elsewhere gave the same binaries in different archives. They now record `root`, with fixed modes, so the archives are identical wherever they are built.

## [1.1.0] - 2026-11-01

### Added

- Releases with binaries for Linux, macOS, and Windows on amd64 and arm64, built reproducibly by GoReleaser from the tag, with a signed `checksums.txt`, an SBOM and a build attestation for each archive. `SECURITY.md` shows how to verify them.
- A Homebrew cask: `brew install typhonhilldev/tap/adder`.
- An image, `ghcr.io/typhonhilldev/adder`, with Go included, so scans with `typeCheck` work in CI systems without Go.
- `adder describe` names the pack that holds each file's template, as `pack` in its JSON.

### Fixed

- In a file that starts with a UTF-8 byte order mark, adder wrote its header before the mark, which then sat inside the file, and did not see another tool's generated-code comment after it. The header now goes after the mark, and after a `#!` line that follows it. `adder check` reports such outputs as out of date until `adder derive` rewrites them.

## [1.0.0] - 2026-11-01

The first stable release. From here, the configuration, template data and functions, the generated-code header, commands, diagnostic codes, exit codes, JSON output, and the Go API follow semantic versioning, as [docs/compatibility.md](docs/compatibility.md) describes.

### Added

- `examples/`: ten small repositories, each showing one thing adder does and named after it, from `registry-from-functions` and `enum-strings` to `scaffold-with-generator`, `shared-pack`, `custom-scanner`, and `monorepo`. Each README says what the example shows and how, and adder's tests check and build every example with adder from the same commit.
- `docs/`: the reference, moved from the README into one file per topic: getting started, configuration, templates, extending adder, and commands. `docs/migrating.md` explains how to move to adder from a generator of your own.
- `docs/compatibility.md`: what v1.0 promises and what it does not, and the deprecation and Go version policies. Tests pin the lists it freezes: the file types that get a header, the initialisms, the template functions, and the reserved template fields.
- Deprecation warnings: adder warns, at its place, wherever something deprecated is used, and says what to use instead, without failing the command or changing its exit code. Generators, inputs, and pack options take `deprecated`, and `adder.Pack` takes `DeprecatedFuncs` and `DeprecatedScanners` for a pack's functions and scanners, so repositories and packs can retire what they define the same way. `--help`, `adder list`, and `adder describe` mark what is deprecated. A deprecated input or option needs a default.
- JSON Schemas for `adder.yaml` and `pack.yaml`, in `schema/`, for completion and checking in editors. `adder init` and the examples point editors at them with a `yaml-language-server` line.
- The roadmap's launch milestone: what adder needs before it is published as a public tool, after v1.0.
- Integrations: `.pre-commit-hooks.yaml` with `adder-check` and `adder-derive`, and `docs/integrations.md` with `go generate`, pre-commit, and CI jobs for GitHub Actions and GitLab CI that show problems on the pull request. `docs/agents.md` describes how coding agents run generators, with an `AGENTS.md` section to copy.

### Changed

- Generator inputs are arguments, `adder new driver name=gcs cache`, instead of flags: a string input is `name=value`, and a bool input's bare name means true. Flags belong to adder alone, so an input can have any name, even one adder uses for a flag such as `json`, and later flags never clash with a generator's inputs. Arguments, `--inputs` JSON, and templates name an input the same way. Messages name an input as `input name`, and `adder describe --json` no longer has a `flag` field.
- The README is a short introduction: what adder does, one example, its features, and links to `docs/` and `examples/`.
- When `file-exists` blocks a file that another tool generated, its hint says so, and that deleting the file once lets adder generate it.
- The `adder.yaml` that `adder init` writes links to `docs/configuration.md`.
- Every JSON report has a `warnings` list beside `problems`, empty when there are none.
- Two new diagnostic codes: `duplicate-name`, for a repeated generator test name, a generator name a pack use takes, and two partials defining one template, which were `invalid-name` or `template-syntax`; and `interrupted`, which was `error`.
- `adder explain --json` always has `source`, `scans`, and `status`, empty or null when they do not apply.
- `.Vars` and `.Options` are present in every template, empty where they do not apply.

These changes settle names before v1.0 freezes them. Configurations that use an old name fail to load with `unknown-field` or `invalid-value`, naming the new one.

- `funcs.firstParam` is now `funcs.firstParamName`, to tell it apart from `firstParamType`.
- The type kind `type` is now `other`, in `types.kind` and in `.Kind`.
- A pack use renames its generators with `rename`, which was `generators`.
- `.Module` is always present, empty when the repository has no `go.mod`, as `.ImportPath` already was.
- `adder explain --json` names the header's text `source`, which was `template`, since it names the pack and the use too and `output.template` is the template's path.
- The Go case functions use staticcheck's ST1003 list of initialisms instead of golint's, so `toGoPascalCase "user_db"` is `UserDB`. It adds `DB`, `GID`, `SIP`, `RTP`, `AMQP`, and `TS`, and drops `LHS` and `RHS`. The list is frozen from v1.0.

### Fixed

- A `go.mod` or `adder.yaml` that is a symbolic link counts as the file it leads to, as `go` treats a linked `go.mod`. Wildcards stop at it, `.ImportPath` uses a linked `go.mod`'s module path instead of the root's, and `./...` finds a linked `adder.yaml`; before, only the stale-file search and finding the nearest `adder.yaml` followed the link.
- `ScanInput.Decode` panicked on a `ScanInput` built by hand, as a scanner's tests build one. It now leaves the value as it is.
- The help of a generator's command showed `--json`, `--quiet`, and `--verbose` with a default of `true` when they were given.
- Positions in templates were one column to the left of the problem, since text/template counts columns from 0. They now count from 1, as every other position does.

## [0.6.0] - 2026-10-30

### Changed

- The module path is now `typhonhill.dev/adder`, and the repository lives at `github.com/typhonhilldev/adder`. Install adder with `go get -tool typhonhill.dev/adder/cmd/adder`, and change imports of `github.com/TyphonHill/adder` to `typhonhill.dev/adder`. Versions up to v0.5.1 stay available under the old path, which is deprecated, and are retracted under the new one, where they cannot be used.

## [0.5.1] - 2026-10-30

### Deprecated

- The module path `github.com/TyphonHill/adder`. adder moved to `typhonhill.dev/adder`, where new versions are released: install it with `go get -tool typhonhill.dev/adder/cmd/adder`, and change imports of `github.com/TyphonHill/adder` to `typhonhill.dev/adder`. Nothing else changes.

## [0.5.0] - 2026-10-30

### Added

- Packs: a Go package can share derive outputs, generators, and their templates, embedded with a `pack.yaml` that declares typed `options`. A repository uses a pack under `packs` in `adder.yaml`, once or several times, giving its options under `with`, and builds its own adder with the pack. Problems in a pack's files carry the pack's name, as `pack` in JSON, and a new diagnostic code `unknown-pack` reports a configuration that uses a pack adder was not built with. A use's generators become `adder new` commands, which a use can rename, and a use tests them with golden files in the repository. The repository's own outputs and generator files can render a pack's template with `pack`.
- Custom template functions: a repository builds its own adder from a small `main` package that calls `adder.Main` with an `adder.Pack` of functions, and runs it with `go tool adder`. The root package `github.com/TyphonHill/adder` is the first public Go API, experimental until v1.0. A new diagnostic code `invalid-pack` reports a pack that cannot be registered, such as a function named like a built-in one.
- Custom scanners: a pack's `Scanners` are Go functions that a scan runs with `scanner: {name, with}`, reading the repository and returning structs or maps, which templates and generator inputs read by field name. A returned `adder.Problem` is reported at its file. New diagnostic codes `scanner` and `unknown-scanner` report a failing scanner and one adder was not built with.

### Changed

- Function names in output and generator paths are checked when the path renders rather than when `adder.yaml` loads, so paths can use a repository's own functions.
- `Options` is reserved and can no longer be used as a scan name.
- A scan directory containing `{{` is rejected, since directories are not templates.
- `fieldValues`, `sortBy`, and `groupBy` also read the keys of maps, as custom scanners may return.

## [0.4.0] - 2026-10-30

### Added

- Constant and variable scans, with a `values` block filtering by `kind`, `exported`, `name`, `type`, and `directive`. Items gain `.Type`, `.Value`, and `.Iota`, and a `const` group's type carries to the names that repeat it, so `iota` enums work.
- Monorepos: `derive`, `check`, `list`, and `test` take directory patterns such as `./...` and run every `adder.yaml` they match, with paths shown from the current directory and the most serious exit status. Wildcards and the search for stale files stop at nested `adder.yaml` and `go.mod` files, and `.ImportPath` follows the nearest `go.mod`.
- Type-aware scans with `typeCheck: true`, which load types with the Go toolchain, offline and for one platform, `linux/amd64` unless `platform` sets another. `implements` selects every type that implements an interface, with `.Pointer` when only its pointer does, and `firstParamType` and the `values` `type` filter compare types instead of spelling. A new diagnostic code `type-check` reports code that does not type check and missing dependencies.
- File scans, with a `files` block that lists files that are not Go source, such as SQL migrations, by a `name` pattern. With `each`, an output can render one file per listed file.
- Template function `sortBy`, which sorts items by a string or number field, such as `sortBy "Iota" .Colors` for declaration order.

### Changed

- Wildcards in scan directories no longer descend into a directory with its own `adder.yaml` or `go.mod`; name it outright to scan it.
- `adder explain <file>` uses the `adder.yaml` nearest the file rather than the current directory, and names the file as it was given.
- `derive`, `check`, and `list` reject arguments that are not directories, with a clearer message than before.

## [0.3.0] - 2026-10-30

### Added

- Scans skip files that no platform can build, such as `//go:build ignore`, evaluated the same way on every machine, and `buildTags` on a scan sets custom tags such as `integration`.
- Template functions `join`, `trimPrefix`, `trimSuffix`, `replace`, `quote`, `indent`, `nindent`, and `plural`, with Sprout's names and argument order, and `groupBy`.
- `adder new` asks for missing required inputs when run in a terminal, listing allowed values and asking again until an answer is valid.
- Generator `tests` and `adder test`, which compares the files a generator creates from sample inputs with golden files, and `adder test --update` to rewrite them. A new diagnostic code `golden-mismatch` reports failures.
- `--quiet` prints only problems, and `--verbose` also prints unchanged files and how many items each scan found.
- Statuses and problem codes are in color in a terminal, unless `NO_COLOR` is set or `TERM` is `dumb`.
- Shell completion for generator names, their flags, input values from `values` and `valuesFrom`, and generated files for `adder explain`, through `adder completion`.
- `adder list` shows the generators and derived outputs, `adder describe <generator>` shows a generator's inputs with the values its scans allow now and, with `--json`, a JSON Schema of its inputs, and `adder explain <file>` shows which output and template produced a file and whether it is up to date.
- `each` on an output renders it once per scan item, as `.Item`, with a templated path. Files it generated that it no longer produces are removed, and `adder check` reports them as stale. Changes gain a `removed` status.
- Generated-file headers for other languages, in each one's comment syntax: YAML, TOML, shell, Python, TypeScript, SQL, CSS, Markdown, HTML, and more.
- `--json` on every command prints the result and any problems as one JSON object on standard output, with a `usage` code for invocation mistakes. Exit codes are unchanged.

### Changed

- Outputs in languages other than Go now get adder's generated-code header.
- adder's header is added even when a template writes another tool's generated-code comment, which used to suppress it. Only adder's own header is kept as is.
- `adder derive` no longer replaces a file without adder's header with an output that has one, and reports `file-exists` instead. Non-Go outputs written by earlier versions have no header, so delete them once and run `adder derive` to regenerate them.
- `Item` is reserved and can no longer be used as a scan name.
- `adder derive` no longer lists unchanged outputs unless `--verbose` is given, so a run that changes nothing prints nothing.
- `-v` is now `--verbose`. Use `--version` to print the version.
- Scans skip files that no platform can build, such as `//go:build ignore` or a custom tag `buildTags` does not list, so derived outputs that included them change.
- adder refuses to write or remove a file through a symbolic link, with an `unsafe-path` problem.
- Scans no longer follow a symbolic link named directly in `dirs`, matching how wildcards already skipped them.

### Fixed

- A Go output whose template wrote another tool's generated-code comment was scanned on the next run, so it could feed back into its own scans.

- An unused import on the same line as the end of a block comment is removed without breaking the comment.

## [0.2.0] - 2026-10-29

### Added

- Directory patterns with `**`, which skip `testdata`, `vendor`, and hidden directories like `./...`, and `exclude` patterns.
- Function filters `kind`, `receiver`, and `firstParamType`, which matches the first parameter's type through the file's imports.
- Scan item fields `.Kind`, `.ImportPath`, `.Line`, `.Doc`, `.Signature`, `.Params`, and `.Results`.
- `//adder:` directives in doc comments, a `directive` filter, and `.Directives` on items.
- Type declaration scans with a `types` block, filtering by export, name, kind, and directive, with `.Fields` for structs.
- Top-level `vars`, available to every template as `.Vars`, and `partials`, templates whose `{{ define }}` blocks every template can use.
- `adder new <generator>` creates files from generators declared in `adder.yaml`, with string and bool inputs as flags, from a JSON file, or from standard input. Inputs can be restricted with `pattern`, `values`, `valuesFrom`, and `unique`; files have templated paths, `when` and `unless` conditions, and an `ifExists` policy that never overwrites. Derived outputs are updated in the same run, and `--dry-run` previews everything.
- `adder init` writes a starter `adder.yaml` with commented examples, never overwriting an existing one.
- Commands find `adder.yaml` by walking up from the current directory, like `go` finds `go.mod`, so they work from anywhere in the repository.
- Go files adder renders, both derived outputs and files from generators, lose the imports they never use, so templates can import everything a file might need.
- `--diff` on `adder new`, `adder derive`, and `adder check` shows every change as a unified diff that `git apply` accepts, using a copy of the Go toolchain's diff code. On `new` and `derive` it implies `--dry-run`.
- Diagnostic codes `unknown-generator`, `missing-input`, `invalid-input`, and `file-exists`, and a `skipped` change status.
- Hints for missing fields in nested maps, such as `.Vars.Licence`, and for undefined templates, listing the names that exist.

### Changed

- `Vars` and `Inputs` are reserved and can no longer be used as scan names.
- `--root` defaults to the directory holding `adder.yaml` instead of the current directory, and `--config` alone makes its directory the root.
- Usage errors point at the help of the command that was run, such as `adder derive --help`.
- Files that did not exist when the plan was made are created exclusively, so one that appears before writing is never overwritten.

## [0.1.0] - 2026-10-29

### Added

- `adder derive` rebuilds files from scans of the repository's Go source, with `--dry-run` to preview and `--out` to write elsewhere.
- `adder check` reports derived files that are out of date and exits with status 3, for CI.
- Scans by directory glob, exported names, first parameter name, and name pattern, with optional test files. Files adder generated are skipped, so outputs never feed back into scans.
- Scan items with `.Name`, `.Receiver`, `.Package`, `.Dir`, and `.File`, plus `.Module` from `go.mod`.
- Go outputs formatted with `gofmt` and marked with Go's standard generated-code header.
- Template functions with Sprout's names, including case conversion that understands acronyms and Go-style variants such as `toGoPascalCase`.
- Diagnostics with stable codes, file positions, and hints; every problem is reported at once.
- Exit codes: 0 for success, 1 for problems, 2 for usage mistakes, and 3 for stale outputs.

[Unreleased]: https://github.com/typhonhilldev/adder/compare/v1.7.1...HEAD
[1.7.1]: https://github.com/typhonhilldev/adder/compare/v1.7.0..v1.7.1
[1.7.0]: https://github.com/typhonhilldev/adder/compare/v1.6.0...v1.7.0
[1.6.0]: https://github.com/typhonhilldev/adder/compare/v1.5.0...v1.6.0
[1.5.0]: https://github.com/typhonhilldev/adder/compare/v1.4.0...v1.5.0
[1.4.0]: https://github.com/typhonhilldev/adder/compare/v1.3.0...v1.4.0
[1.3.0]: https://github.com/typhonhilldev/adder/compare/v1.2.0...v1.3.0
[1.2.0]: https://github.com/typhonhilldev/adder/compare/v1.1.3...v1.2.0
[1.1.3]: https://github.com/typhonhilldev/adder/compare/v1.1.1...v1.1.3
[1.1.2]: https://github.com/typhonhilldev/adder/compare/v1.1.1...v1.1.2
[1.1.1]: https://github.com/typhonhilldev/adder/compare/v1.1.0...v1.1.1
[1.1.0]: https://github.com/typhonhilldev/adder/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/typhonhilldev/adder/compare/v0.6.0...v1.0.0
[0.6.0]: https://github.com/typhonhilldev/adder/compare/v0.5.1...v0.6.0
[0.5.1]: https://github.com/typhonhilldev/adder/compare/v0.5.0...v0.5.1
[0.5.0]: https://github.com/typhonhilldev/adder/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/typhonhilldev/adder/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/typhonhilldev/adder/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/typhonhilldev/adder/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/typhonhilldev/adder/releases/tag/v0.1.0
