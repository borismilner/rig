package main

// The digest GUI's pages (plan/11, Boris 2026-12-03: "Lets have the default
// view of `rig` to show my digest and not the dashboard", then "I should be
// able to switch among the different digests available"). The window's asset
// server answers /digest/<person>/ with d2d's local view of that person,
// rendered fresh by d2d's own script into rig's runtime directory, so the
// tracked files under d2d/status are never written by the window.
//
// /digest/<person>/stamp answers the modification times of the files the
// page is made from. The view polls it and re-renders when it moves
// (requirement 5): it is a poll, and named one, not an event.
//
// The script, the sources and the person are fixed or picked from a closed
// set, and the script runs from an argument list with no shell: nothing the
// page or a caller sends reaches a path or a command.

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	digestPrefix = "/digest/"
	// digestMax bounds the page read back; today's is about 16 KB.
	digestMax = 8 << 20
	// digestRender bounds the script; it reads small JSON files.
	digestRender = 20 * time.Second
)

// digestSources is each person's page and what it is made from, relative to
// the d2d root. The set is closed: a person not here is a 404.
var digestSources = map[string][]string{
	"owner": {"status/digest.json", "status/space.json"},
	"mom":   {"status/space-mom.json"},
}

// digestPaths are d2d's root and the directory the window renders into. A
// test replaces it.
var digestPaths = func() (root, out string, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}
	run := os.Getenv("XDG_RUNTIME_DIR")
	if run == "" {
		run = os.TempDir()
	}
	return filepath.Join(home, "me", "d2d"), filepath.Join(run, "rig", "digest"), nil
}

// digestRun runs d2d's renderer for one person. A test replaces it.
var digestRun = func(ctx context.Context, root, person, out string) error {
	script := filepath.Join(root, "tools", "local-view.py")
	if st, err := os.Stat(script); err != nil || st.IsDir() {
		return fmt.Errorf("d2d's renderer is not at %s", script)
	}
	cmd := exec.CommandContext(ctx, "python3", script, "--person", person, "--out", out)
	cmd.Dir = root
	b, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("local-view.py --person %s: %w: %s", person, err, truncate(string(b), 400))
	}
	return nil
}

// digestMu keeps two renders of one page from interleaving.
var digestMu sync.Mutex

// renderDigest renders one person's page and reads it back.
func renderDigest(ctx context.Context, person string) ([]byte, error) {
	root, outDir, err := digestPaths()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return nil, err
	}
	out := filepath.Join(outDir, person+".html")
	digestMu.Lock()
	defer digestMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, digestRender)
	defer cancel()
	if err := digestRun(ctx, root, person, out); err != nil {
		return nil, err
	}
	f, err := os.Open(out)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, digestMax+1))
	if err != nil {
		return nil, err
	}
	if len(b) > digestMax {
		return nil, errors.New("the digest page is larger than 8 MiB")
	}
	return b, nil
}

// digestStamp is the newest modification time of a person's sources, in
// nanoseconds, or 0 when none can be read.
func digestStamp(person string) int64 {
	root, _, err := digestPaths()
	if err != nil {
		return 0
	}
	var newest int64
	for _, rel := range digestSources[person] {
		if st, err := os.Stat(filepath.Join(root, rel)); err == nil && st.ModTime().UnixNano() > newest {
			newest = st.ModTime().UnixNano()
		}
	}
	return newest
}

// withDigest serves /digest/<person>/ and /digest/<person>/stamp, and hands
// every other path to next.
func withDigest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest, ok := strings.CutPrefix(r.URL.Path, digestPrefix)
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		person, tail, _ := strings.Cut(rest, "/")
		if _, known := digestSources[person]; !known || (tail != "" && tail != "stamp") {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "the digest is GET", http.StatusMethodNotAllowed)
			return
		}
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		if tail == "stamp" {
			h.Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, strconv.FormatInt(digestStamp(person), 10))
			return
		}
		h.Set("Content-Type", "text/html; charset=utf-8")
		// The page is d2d's: inline styles, no script, no fetch.
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:")
		b, err := renderDigest(r.Context(), person)
		if err != nil {
			_, _ = fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><body style="font:15px/1.5 system-ui,sans-serif;padding:24px">`+
				`<h1 style="font-size:18px">The digest could not be rendered</h1><p>%s</p></body>`, html.EscapeString(err.Error()))
			return
		}
		_, _ = w.Write(b) //nolint:gosec // d2d's own page, under a CSP that forbids script, in a frame sandboxed with no permissions
	})
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
