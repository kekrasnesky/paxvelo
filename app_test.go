package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// The site can be added to a phone's home screen: pages link the manifest
// and icon, the manifest names the app and its icons (which exist), the
// service worker is served from the top of the site with this version, and
// the offline page is there for it.
func TestHomeScreenApp(t *testing.T) {
	a, h, _ := testApp(t)
	home := do(t, h, nil, "GET", "/", "", nil).Body.String()
	for _, want := range []string{`<link rel="manifest" href="/manifest.webmanifest">`, `rel="apple-touch-icon" href="/static/img/apple-touch-icon.png"`, `apple-mobile-web-app-title`} {
		if !strings.Contains(home, want) {
			t.Errorf("home page is missing %q", want)
		}
	}

	w := do(t, h, nil, "GET", "/manifest.webmanifest", "", nil)
	if ct := w.Header().Get("Content-Type"); ct != "application/manifest+json" {
		t.Errorf("manifest type = %q", ct)
	}
	var m struct {
		Name, StartURL, Display string
		Icons                   []struct{ Src, Sizes, Purpose string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if m.Name != "PaxVelo" || m.Display != "standalone" || len(m.Icons) < 2 {
		t.Errorf("manifest = %+v", m)
	}
	icons := []string{"/static/img/apple-touch-icon.png", "/apple-touch-icon.png", "/apple-touch-icon-precomposed.png"}
	for _, i := range m.Icons {
		icons = append(icons, i.Src)
	}
	for _, src := range icons {
		if w := do(t, h, nil, "GET", src, "", nil); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" {
			t.Errorf("icon %s = %d %q", src, w.Code, w.Header().Get("Content-Type"))
		}
	}

	w = do(t, h, nil, "GET", "/sw.js", "", nil)
	sw := w.Body.String()
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") || w.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("sw.js headers = %v", w.Header())
	}
	if !strings.Contains(sw, "var V='"+a.site.version+"'") || strings.Contains(sw, "__V__") {
		t.Error("sw.js should carry the site's version")
	}
	for _, private := range []string{"admin", "membership", "rsvp", "kit", "unsubscribe", "request-answer", "join"} {
		if !strings.Contains(sw, "|"+private) && !strings.Contains(sw, "("+private) {
			t.Errorf("sw.js should never save /%s pages", private)
		}
	}

	off := do(t, h, nil, "GET", "/offline", "", nil)
	if off.Code != 200 || !strings.Contains(off.Body.String(), "No connection") || !strings.Contains(off.Body.String(), `content="noindex"`) {
		t.Errorf("offline page = %d", off.Code)
	}
	if !strings.Contains(string(a.site.js), "serviceWorker.register('/sw.js')") {
		t.Error("site.js should register the service worker")
	}
}

func TestWorkerExcludesPrivateResponses(t *testing.T) {
	a, _, _ := testApp(t)
	for _, s := range []string{"|survey|", `|calendar\/ride\/[^/]+\/loaner|`, "res.headers.get('Cache-Control')", "no-store|private"} {
		if !strings.Contains(a.site.sw, s) {
			t.Errorf("missing private page rule %q", s)
		}
	}
}

// A ride page or the calendar is kept for offline only when it's the same
// for everyone: a visitor with a Join ride entry or signed in gets no-store.
func TestRidePagesKeptOnlyWhenSameForAll(t *testing.T) {
	a, h, _ := rideApp(t)
	o, _ := a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, 2).Format(time.DateOnly), Name: "Coffee Spin", Time: "09:00"})
	for _, path := range []string{"/calendar", "/calendar/ride/" + o.Key} {
		if cc := do(t, h, nil, "GET", path, "", nil).Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("%s, anyone: %q", path, cc)
		}
		for _, name := range personalCookies {
			if cc := do(t, h, &http.Cookie{Name: name, Value: "x"}, "GET", path, "", nil).Header().Get("Cache-Control"); cc != "no-store" {
				t.Errorf("%s with %s: %q", path, name, cc)
			}
		}
	}
}
