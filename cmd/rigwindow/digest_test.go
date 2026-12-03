package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// stubDigest points the renderer at a temporary script and page.
func stubDigest(t *testing.T, run func(ctx context.Context, script string) error) string {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "tools", "local-view.py")
	page := filepath.Join(dir, "status", "local-view.html")
	for _, p := range []string{script, page} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(script, []byte("#"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldPaths, oldRun := digestPaths, digestRun
	digestPaths = func() (string, string, error) { return script, page, nil }
	digestRun = run
	t.Cleanup(func() { digestPaths, digestRun = oldPaths, oldRun })
	return page
}

func TestDigestServesTheFreshRender(t *testing.T) {
	var page string
	page = stubDigest(t, func(context.Context, string) error {
		return os.WriteFile(page, []byte("<p>fresh</p>"), 0o644)
	})
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("asset")) })
	h := withDigest(next)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/digest/?g=3", nil))
	if got := rec.Body.String(); got != "<p>fresh</p>" {
		t.Fatalf("body %q, want the rendered page", got)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("CSP %q does not forbid script", csp)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/index.html", nil))
	if rec.Body.String() != "asset" {
		t.Fatal("a path that is not the digest did not reach the asset server")
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/digest/", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST answered %d", rec.Code)
	}
}

func TestDigestFailureIsSaidAndEscaped(t *testing.T) {
	stubDigest(t, func(context.Context, string) error { return errors.New("<b>broken</b>") })
	rec := httptest.NewRecorder()
	withDigest(http.NotFoundHandler()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/digest/", nil))
	body := rec.Body.String()
	if !strings.Contains(body, "could not be rendered") || strings.Contains(body, "<b>broken") {
		t.Fatalf("failure page %q", body)
	}
}
