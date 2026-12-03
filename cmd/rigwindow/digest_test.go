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

// stubDigest points the digest at a temporary d2d root and output directory.
func stubDigest(t *testing.T, run func(ctx context.Context, root, person, out string) error) string {
	t.Helper()
	root, out := t.TempDir(), t.TempDir()
	oldPaths, oldRun := digestPaths, digestRun
	digestPaths = func() (string, string, error) { return root, out, nil }
	digestRun = run
	t.Cleanup(func() { digestPaths, digestRun = oldPaths, oldRun })
	return root
}

func get(h http.Handler, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestDigestServesEachPersonFresh(t *testing.T) {
	stubDigest(t, func(_ context.Context, _, person, out string) error {
		return os.WriteFile(out, []byte("<p>"+person+"</p>"), 0o600)
	})
	h := withDigest(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("asset")) }))

	for _, p := range []string{"owner", "mom"} {
		rec := get(h, http.MethodGet, "/digest/"+p+"/?g=3")
		if got := rec.Body.String(); got != "<p>"+p+"</p>" {
			t.Fatalf("%s: body %q", p, got)
		}
		if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") {
			t.Fatalf("CSP %q does not forbid script", csp)
		}
	}
	if get(h, http.MethodGet, "/index.html").Body.String() != "asset" {
		t.Fatal("a path that is not the digest did not reach the asset server")
	}
	for _, path := range []string{"/digest/../etc/", "/digest/someone/", "/digest/mom/other", "/digest/"} {
		if rec := get(h, http.MethodGet, path); rec.Code != http.StatusNotFound {
			t.Fatalf("%s answered %d, want 404", path, rec.Code)
		}
	}
	if rec := get(h, http.MethodPost, "/digest/mom/"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST answered %d", rec.Code)
	}
}

func TestDigestStampMovesWithTheSource(t *testing.T) {
	root := stubDigest(t, func(context.Context, string, string, string) error { return nil })
	h := withDigest(http.NotFoundHandler())
	if got := get(h, http.MethodGet, "/digest/mom/stamp").Body.String(); got != "0" {
		t.Fatalf("no source yet: stamp %q, want 0", got)
	}
	src := filepath.Join(root, "status", "space-mom.json")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := get(h, http.MethodGet, "/digest/mom/stamp").Body.String(); got == "0" {
		t.Fatal("the stamp did not move when the source appeared")
	}
}

func TestDigestFailureIsSaidAndEscaped(t *testing.T) {
	stubDigest(t, func(context.Context, string, string, string) error { return errors.New("<b>broken</b>") })
	body := get(withDigest(http.NotFoundHandler()), http.MethodGet, "/digest/owner/").Body.String()
	if !strings.Contains(body, "could not be rendered") || strings.Contains(body, "<b>broken") {
		t.Fatalf("failure page %q", body)
	}
}
