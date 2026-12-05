package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// syncBuffer is a buffer a command writes to while a test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// watching is adder derive --watch running in the background.
type watching struct {
	t              *testing.T
	stdout, stderr *syncBuffer
	stop           context.CancelFunc
	done           chan struct{} // closed once Main returns, with its exit code in code
	code           int
}

// startWatch runs adder with args, which include derive --watch, until stopped.
func startWatch(t *testing.T, args ...string) *watching {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	w := &watching{t: t, stdout: &syncBuffer{}, stderr: &syncBuffer{}, stop: stop, done: make(chan struct{})}
	go func() {
		defer close(w.done)
		w.code = Main(ctx, "v0.0.0-test", nil, args, strings.NewReader(""), w.stdout, w.stderr)
	}()
	t.Cleanup(func() {
		stop()
		<-w.done
	})
	return w
}

// await waits until out holds text n times, failing after a while.
func (w *watching) await(name string, out *syncBuffer, text string, n int) {
	w.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); strings.Count(out.String(), text) < n; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			w.t.Fatalf("%s does not hold %q %d times:\n%s", name, text, n, out.String())
		}
	}
}

// awaitFile waits until the file name exists, failing after a while.
func (w *watching) awaitFile(name string) {
	w.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !exists(w.t, name); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			w.t.Fatalf("%s was not written; stderr:\n%s", name, w.stderr.String())
		}
	}
}

// end stops watching, as Ctrl-C does, and returns the exit code.
func (w *watching) end() int {
	w.stop()
	<-w.done
	return w.code
}

// gcsDriver is a driver the fixture's scan finds in a directory of its own.
const gcsDriver = "package gcs\n\nimport \"example.com/storage/driver\"\n\nfunc New(config map[string]string) (driver.Driver, error) { return nil, nil }\n"

func TestWatch(t *testing.T) {
	t.Run("keeps the outputs current", func(t *testing.T) {
		root := copyFixture(t)
		output := filepath.Join(root, "drivers", "drivers.gen.go")
		tmpl := filepath.Join(root, "templates", "drivers.go.tmpl")
		w := startWatch(t, "--root", root, "derive", "--watch")
		w.await("stderr", w.stderr, "watching for changes", 1)
		if got, want := w.stdout.String(), "created    drivers/drivers.gen.go\n"; got != want {
			t.Errorf("the first run printed %q, want %q", got, want)
		}

		// A directory the scan's wildcard adds.
		writeFile(t, filepath.Join(root, "drivers", "gcs", "gcs.go"), gcsDriver)
		w.await("stdout", w.stdout, "updated    drivers/drivers.gen.go", 1)
		if content, err := os.ReadFile(output); err != nil || !strings.Contains(string(content), "gcs.New") {
			t.Errorf("the output does not hold the new driver: %s, %v", content, err)
		}

		// A broken template is printed, and watching goes on.
		original, err := os.ReadFile(tmpl)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, tmpl, strings.Replace(string(original), "{{ .Module }}", "{{ toSnak .Module }}", 1))
		w.await("stderr", w.stderr, `function "toSnak" not defined [template-syntax]`, 1)
		writeFile(t, tmpl, string(original)+"\n// Edited.\n")
		w.await("stdout", w.stdout, "updated    drivers/drivers.gen.go", 2)

		// An output edited by hand is put back.
		content, err := os.ReadFile(output)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, output, string(content)+"\nvar edited = true\n")
		w.await("stdout", w.stdout, "updated    drivers/drivers.gen.go", 3)

		if code := w.end(); code != ExitOK {
			t.Errorf("exit code = %d, want %d", code, ExitOK)
		}
		if strings.Contains(w.stderr.String(), "interrupted") {
			t.Errorf("stopping printed %q", w.stderr.String())
		}
		if got := strings.Count(w.stdout.String(), "\n"); got != 4 {
			t.Errorf("printed %d lines, want 4:\n%s", got, w.stdout.String())
		}
	})

	t.Run("loads the configuration again", func(t *testing.T) {
		root := copyFixture(t)
		cfg := filepath.Join(root, "adder.yaml")
		original, err := os.ReadFile(cfg)
		if err != nil {
			t.Fatal(err)
		}
		w := startWatch(t, "--root", root, "derive", "--watch", "-q")
		w.awaitFile(filepath.Join(root, "drivers", "drivers.gen.go"))
		writeFile(t, cfg, "version: [\n")
		w.await("stderr", w.stderr, "adder.yaml", 1)
		writeFile(t, cfg, strings.Replace(string(original), "drivers/drivers.gen.go", "drivers/all.gen.go", 1))
		w.awaitFile(filepath.Join(root, "drivers", "all.gen.go"))
		if code := w.end(); code != ExitOK {
			t.Errorf("exit code = %d, want %d", code, ExitOK)
		}
		if got := w.stdout.String(); got != "" {
			t.Errorf("--quiet printed %q", got)
		}
		if strings.Contains(w.stderr.String(), "watching") {
			t.Errorf("--quiet printed %q", w.stderr.String())
		}
	})

	t.Run("runs only the configurations a change concerns", func(t *testing.T) {
		root := t.TempDir()
		fixture := filepath.Join("..", "derive", "testdata", "basic", "repo")
		for _, dir := range []string{"api", "web"} {
			if err := os.CopyFS(filepath.Join(root, dir), os.DirFS(fixture)); err != nil {
				t.Fatal(err)
			}
		}
		t.Chdir(root)
		w := startWatch(t, "derive", "--watch", "./...")
		w.await("stderr", w.stderr, "watching for changes", 1)
		if got, want := w.stdout.String(), "created    api/drivers/drivers.gen.go\ncreated    web/drivers/drivers.gen.go\n"; got != want {
			t.Errorf("the first run printed %q, want %q", got, want)
		}
		writeFile(t, filepath.Join(root, "web", "drivers", "gcs", "gcs.go"), gcsDriver)
		w.await("stdout", w.stdout, "updated    web/drivers/drivers.gen.go", 1)
		if err := os.Remove(filepath.Join(root, "api", "adder.yaml")); err != nil {
			t.Fatal(err)
		}
		w.await("stderr", w.stderr, filepath.Join("api", "adder.yaml")+" was deleted and is no longer watched", 1)
		if code := w.end(); code != ExitOK {
			t.Errorf("exit code = %d, want %d", code, ExitOK)
		}
		if strings.Contains(w.stdout.String(), "updated    api") {
			t.Errorf("a change in web ran api:\n%s", w.stdout.String())
		}
	})
}
