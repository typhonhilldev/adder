package derive

import (
	"cmp"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"typhonhill.dev/adder/internal/config"
	"typhonhill.dev/adder/internal/plan"
	"typhonhill.dev/adder/internal/scan"
)

// Stamp is what watching compares of a file: its size and modification time. A directory's is zero, so only
// whether it exists counts.
type Stamp struct {
	Size    int64
	ModTime int64 // in nanoseconds since the Unix epoch
}

// Snapshot holds the stamp of every watched file and directory that exists, by its path from the current
// directory.
type Snapshot map[string]Stamp

// Watched is what the runs of derive read for one configuration, and the outputs they write, for watching for
// changes.
type Watched struct {
	files        []string // paths from the current directory
	templatesDir string
	partials     []string // patterns relative to templatesDir
	repo         string
	scans        []config.Scan
	outDir       string
}

// Watch returns what a run of derive with opts reads for cfg, loaded from file, and the outputs
// of p, the plan of the last run without problems. cfg is nil when the configuration has never loaded, and p when
// no run has planned, so only the configuration file is watched, with go.mod. A pack's templates are built into
// adder, so they are not watched.
func Watch(cfg *config.Config, file string, opts Options, p *plan.Plan) Watched {
	w := Watched{files: []string{file, filepath.Join(opts.Root, "go.mod")}, repo: opts.Root, outDir: cmp.Or(opts.OutDir, opts.Root)}
	if p != nil {
		for _, c := range p.Changes {
			if c.Status != plan.Removed {
				w.files = append(w.files, filepath.Join(w.outDir, filepath.FromSlash(c.Path)))
			}
		}
	}
	if cfg == nil {
		return w
	}
	w.templatesDir = cfg.Dir
	for _, partial := range cfg.Partials {
		w.partials = append(w.partials, partial.Pattern)
	}
	for _, out := range cfg.Derive.Outputs {
		if out.Pack == "" {
			w.files = append(w.files, filepath.Join(cfg.Dir, filepath.FromSlash(out.Template)))
		}
	}
	all := []config.Derive{cfg.Derive}
	for _, name := range slices.Sorted(maps.Keys(cfg.Packs)) {
		all = append(all, cfg.Packs[name].Config.Derive)
	}
	typed := false
	for _, d := range all {
		for _, name := range slices.Sorted(maps.Keys(d.Scans)) {
			w.scans = append(w.scans, d.Scans[name])
			typed = typed || d.Scans[name].TypeCheck
		}
	}
	if typed {
		w.files = append(w.files, filepath.Join(opts.Root, "go.sum"), filepath.Join(opts.Root, "go.work"))
	}
	return w
}

// Snapshot returns the stamps of what w watches as it is now.
func (w Watched) Snapshot() Snapshot {
	snap := make(Snapshot)
	add := func(name string, info fs.FileInfo) {
		if info.IsDir() {
			snap[name] = Stamp{}
			return
		}
		snap[name] = Stamp{Size: info.Size(), ModTime: info.ModTime().UnixNano()}
	}
	for _, name := range w.files {
		if info, err := os.Stat(name); err == nil {
			add(name, info)
		}
	}
	templates := os.DirFS(w.templatesDir)
	for _, pattern := range w.partials {
		matches, _ := fs.Glob(templates, pattern)
		for _, name := range matches {
			if info, err := fs.Stat(templates, name); err == nil {
				add(filepath.Join(w.templatesDir, filepath.FromSlash(name)), info)
			}
		}
	}
	repo := os.DirFS(w.repo)
	for _, s := range w.scans {
		scan.Inputs(repo, s, func(name string, file fs.DirEntry) {
			name = filepath.Join(w.repo, filepath.FromSlash(name))
			if file == nil {
				snap[name] = Stamp{}
			} else if info, err := file.Info(); err == nil {
				add(name, info)
			}
		})
	}
	return snap
}

// ChangedDuring reports whether something w watches changed during a run that started at start and wrote the
// pending changes of p, which may be nil: before is the snapshot that started the run, of what was watched then,
// and after a snapshot of w once it finished. A file that changed between them did, unless the run wrote it, and
// so did a file first watched now that was modified after the run started. A file that is gone counts too, as
// the run may have read it, unless the run removed it.
func (w Watched) ChangedDuring(before, after Snapshot, start time.Time, p *plan.Plan) bool {
	written := make(map[string]bool)
	if p != nil {
		for _, c := range p.Pending() {
			written[filepath.Join(w.outDir, filepath.FromSlash(c.Path))] = true
		}
	}
	for name, stamp := range after {
		old, ok := before[name]
		switch {
		case written[name]:
		case ok && old != stamp, !ok && stamp.ModTime >= start.UnixNano():
			return true
		}
	}
	for name := range before {
		if _, ok := after[name]; !ok && !written[name] {
			return true
		}
	}
	return false
}
