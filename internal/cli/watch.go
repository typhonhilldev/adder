package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"typhonhill.dev/adder/internal/config"
	"typhonhill.dev/adder/internal/derive"
	"typhonhill.dev/adder/internal/diag"
	"typhonhill.dev/adder/internal/plan"
)

// pollInterval is how often derive --watch compares the files it watches.
const pollInterval = 250 * time.Millisecond

// watchedConfig is a configuration derive --watch keeps current.
type watchedConfig struct {
	file, root, prefix string
	gone               bool       // the configuration file was deleted, so it is no longer watched
	plan               *plan.Plan // of the last run without problems
	watched            derive.Watched
	last               derive.Snapshot // of what is watched, when last compared
	pending            bool            // something changed since the last run
}

// watcher runs derive over configurations whenever what they read changes.
type watcher struct {
	cmd      *cobra.Command
	opts     *globalOptions
	options  derive.Options
	patterns bool
	warnings *diag.Warnings // every warning printed so far, so each is printed once
}

// watchDerive derives the nearest configuration, or with directory patterns every configuration they match, then
// derives each again whenever something it reads changes, until the command's context ends. A run's problems are
// printed and watching goes on; it fails only when there is nothing to watch.
func watchDerive(cmd *cobra.Command, opts *globalOptions, patterns []string, options derive.Options) error {
	var configs []*watchedConfig
	if len(patterns) == 0 {
		root, file, err := opts.configFile(".")
		if err != nil {
			return err
		}
		if _, err := os.Stat(file); err != nil {
			return diag.Wrap(diag.IO, diag.Pos{File: file}, err)
		}
		configs = append(configs, &watchedConfig{file: file, root: root})
	} else {
		if opts.root != "" || opts.config != "" {
			return &usageError{errors.New("--root and --config cannot be combined with directory patterns"), cmd.CommandPath()}
		}
		files, err := findConfigs(patterns)
		if err != nil {
			return err
		}
		for _, file := range files {
			prefix := filepath.ToSlash(filepath.Dir(file))
			if prefix == "." {
				prefix = ""
			}
			configs = append(configs, &watchedConfig{file: file, root: filepath.Dir(file), prefix: prefix})
		}
	}

	w := &watcher{cmd: cmd, opts: opts, options: options, patterns: len(patterns) > 0, warnings: &diag.Warnings{}}
	ctx := cmd.Context()
	for _, c := range configs {
		if w.run(c); ctx.Err() != nil {
			return nil
		}
	}
	if !opts.quiet {
		fmt.Fprintln(cmd.ErrOrStderr(), "adder: watching for changes; press Ctrl-C to stop")
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		// A run waits for a poll that finds nothing new, so a save of many files makes one.
		found := false
		for _, c := range configs {
			if c.gone {
				continue
			}
			if snap := c.watched.Snapshot(); !maps.Equal(snap, c.last) {
				c.last, c.pending, found = snap, true, true
			}
		}
		if found {
			continue
		}
		for _, c := range configs {
			if !c.pending || c.gone {
				continue
			}
			if w.run(c); ctx.Err() != nil {
				return nil
			}
		}
	}
}

// run derives one configuration, loading it again, prints what the run changed and its problems, and works out
// what to watch for the next.
func (w *watcher) run(c *watchedConfig) {
	stderr := w.cmd.ErrOrStderr()
	if _, err := os.Stat(c.file); w.patterns && errors.Is(err, fs.ErrNotExist) {
		c.gone = true
		fmt.Fprintf(stderr, "adder: %s was deleted and is no longer watched\n", c.file)
		return
	}
	start := time.Now()
	warnings := &diag.Warnings{}
	ctx := diag.WithWarnings(w.cmd.Context(), warnings)
	options := w.options
	options.Root, options.Packs = c.root, w.opts.packs

	cfg, err := config.Load(c.file, w.opts.packs)
	if cfg != nil {
		warnings.Add(cfg.Warnings...)
	}
	var p *plan.Plan
	if err == nil {
		p, err = derive.Run(ctx, cfg, options)
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	if err == nil {
		c.plan = p
		out := w.opts.printer(w.cmd.OutOrStdout())
		out.prefix = c.prefix
		err = out.scans(ctx, cfg, c.root)
		for _, change := range p.Changes {
			out.change(change, false)
		}
	}
	printed := len(w.warnings.List())
	w.warnings.Add(warnings.List()...)
	printWarnings(stderr, w.warnings.List()[printed:], useColor(stderr))
	if err != nil && !errors.Is(err, context.Canceled) {
		printError(stderr, err, useColor(stderr))
	}

	if cfg != nil || c.last == nil {
		c.watched = derive.Watch(cfg, c.file, options, c.plan)
	}
	after := c.watched.Snapshot()
	c.pending = c.watched.ChangedDuring(c.last, after, start, p)
	c.last = after
}
