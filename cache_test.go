package main

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// Files whose address never shows other bytes (versioned, uploads, minutes,
// Instagram copies) are kept a year; the site's own unversioned files a week;
// a missing file is a page-not-found nobody keeps.
func TestStaticCacheTimes(t *testing.T) {
	a, h, _ := testApp(t)
	for dir, name := range map[string]string{a.mediaDir(): "abc123.jpg", a.instaDir(): "1801.jpg", a.filesDir(): "f00d.pdf"} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	year, week := "public, max-age=31536000, immutable", "public, max-age=604800"
	for path, want := range map[string]string{
		"/media/abc123.jpg":                year,
		"/instagram/1801.jpg":              year,
		"/files/f00d.pdf":                  year,
		"/static/img/favicon.svg?v=1":      year,
		"/static/img/apple-touch-icon.png": week,
		"/photos/club-kit.webp":            week,
	} {
		w := do(t, h, nil, "GET", path, "", nil)
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != want {
			t.Errorf("%s: %d %q, want %q", path, w.Code, w.Header().Get("Cache-Control"), want)
		}
	}
	for _, path := range []string{"/media/gone.jpg", "/media/", "/instagram/nope.jpg", "/static/img"} {
		w := do(t, h, nil, "GET", path, "", nil)
		if w.Code != http.StatusNotFound || w.Header().Get("Cache-Control") != "" {
			t.Errorf("%s: %d %q", path, w.Code, w.Header().Get("Cache-Control"))
		}
	}
}
