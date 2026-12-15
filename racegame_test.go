package main

import (
	"strings"
	"testing"
)

func TestRaceGameByLink(t *testing.T) {
	_, h, _ := testApp(t)
	for _, path := range []string{"/tnr/", "/tnr/play.js", "/tnr/three.min.js", "/tnr/campus.js"} {
		w := do(t, h, nil, "GET", path, "", nil)
		if w.Code != 200 || !strings.Contains(w.Header().Get("X-Robots-Tag"), "noindex") || w.Body.Len() < 1000 {
			t.Errorf("%s returned %d, %d bytes", path, w.Code, w.Body.Len())
		}
	}
	for _, path := range []string{"/", "/sitemap.xml"} {
		if strings.Contains(do(t, h, nil, "GET", path, "", nil).Body.String(), "/tnr/") {
			t.Errorf("game listed on %s", path)
		}
	}
}
