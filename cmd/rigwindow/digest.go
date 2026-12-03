package main

// The digest GUI's page (plan/11, Boris 2026-12-03: "Lets have the default
// view of `rig` to show my digest and not the dashboard"). The window's asset
// server answers digestRoute with d2d's local view, rendered fresh by d2d's
// own script, so the window shows the same page the tray row opens in the
// browser. The script and the page are fixed paths under the home directory
// and the script runs from an argument list with no shell: nothing the page
// or a caller sends reaches either.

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
	"sync"
	"time"
)

const (
	digestRoute = "/digest/"
	// digestMax bounds the page read back; today's is about 16 KB.
	digestMax = 8 << 20
	// digestRender bounds the script; it reads two small JSON files.
	digestRender = 20 * time.Second
)

// digestPaths are d2d's renderer and the page it writes. A test replaces it.
var digestPaths = func() (script, page string, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}
	root := filepath.Join(home, "me", "d2d")
	return filepath.Join(root, "tools", "local-view.py"), filepath.Join(root, "status", "local-view.html"), nil
}

// digestRun runs the renderer. A test replaces it.
var digestRun = func(ctx context.Context, script string) error {
	cmd := exec.CommandContext(ctx, "python3", script, "--html")
	cmd.Dir = filepath.Dir(filepath.Dir(script))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s --html: %w: %s", filepath.Base(script), err, truncate(string(out), 400))
	}
	return nil
}

// digestMu keeps two renders from writing the page at once.
var digestMu sync.Mutex

// renderDigest renders the page and reads it back.
func renderDigest(ctx context.Context) ([]byte, error) {
	script, page, err := digestPaths()
	if err != nil {
		return nil, err
	}
	if st, err := os.Stat(script); err != nil || st.IsDir() {
		return nil, fmt.Errorf("d2d's renderer is not at %s", script)
	}
	digestMu.Lock()
	defer digestMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, digestRender)
	defer cancel()
	if err := digestRun(ctx, script); err != nil {
		return nil, err
	}
	f, err := os.Open(page) //nolint:gosec // a fixed path under the home directory, never a caller's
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

// withDigest serves digestRoute and hands every other path to next.
func withDigest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != digestRoute {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "the digest is GET", http.StatusMethodNotAllowed)
			return
		}
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		// The page is d2d's: inline styles, no script, no fetch.
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:")
		b, err := renderDigest(r.Context())
		if err != nil {
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><body style="font:15px/1.5 system-ui,sans-serif;padding:24px">`+
				`<h1 style="font-size:18px">The digest could not be rendered</h1><p>%s</p></body>`, html.EscapeString(err.Error()))
			return
		}
		_, _ = w.Write(b)
	})
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
