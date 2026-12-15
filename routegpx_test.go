package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The ride page's GPX button: Ride with GPS's file through its API, Strava's
// through the connected account, only for routes that show, and the route's
// page when the site can't get the file.
func TestRouteGPX(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-rwgps-api-key") != "k1" || r.Header.Get("x-rwgps-auth-token") != "t1" {
			w.WriteHeader(418)
			return
		}
		switch r.URL.Path {
		case "/api/v1/routes/45.gpx":
			fmt.Fprint(w, `<?xml version="1.0"?><gpx version="1.1"><trk><name>Loop</name></trk></gpx>`)
		case "/api/v1/routes/46.gpx":
			fmt.Fprint(w, `<html>sign in</html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := rwgpsBase
	rwgpsBase = srv.URL
	defer func() { rwgpsBase = old }()
	clear(gpxCache.m)

	a, h, _ := rideApp(t)
	now := time.Now().UTC()
	a.store.saveRoute(Route{ID: "rwgps-45", Name: "St Mary’s Cafe Loop", Distance: 32000, Checked: now})
	a.store.saveRoute(Route{ID: "rwgps-46", Name: "Odd", Checked: now})
	a.store.saveRoute(Route{ID: "rwgps-47", Name: "Hidden", Private: true, Checked: now})
	a.store.saveRoute(Route{ID: "3344", Name: "Cafe Loop", Checked: now})

	o, _ := a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, 3).Format(time.DateOnly), Time: "08:00", Name: "Loop Ride", RouteID: "rwgps-45"})
	if page := do(t, h, nil, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String(); !strings.Contains(page, `href="/calendar/route/rwgps-45/gpx" download`) {
		t.Error("the ride page should have the GPX button")
	}
	p, _ := a.store.AddRide(CalRide{Date: o.Date, Time: "09:00", Name: "Hidden Ride", RouteID: "rwgps-47"})
	if page := do(t, h, nil, "GET", "/calendar/ride/"+p.Key, "", nil).Body.String(); strings.Contains(page, "/calendar/route/rwgps-47/gpx") {
		t.Error("no GPX for a private route")
	}

	// No keys: the route's own page.
	if w := do(t, h, nil, "GET", "/calendar/route/rwgps-45/gpx", "", nil); w.Code != http.StatusFound || w.Header().Get("Location") != "https://ridewithgps.com/routes/45" {
		t.Errorf("without keys: %d %s", w.Code, w.Header().Get("Location"))
	}
	a.cfg.RWGPSKey, a.cfg.RWGPSToken = "k1", "t1"
	w := do(t, h, nil, "GET", "/calendar/route/rwgps-45/gpx", "", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "<gpx") || w.Header().Get("Content-Disposition") != `attachment; filename="St-Mary-s-Cafe-Loop.gpx"` {
		t.Errorf("with keys: %d %q %s", w.Code, w.Header().Get("Content-Disposition"), w.Body.String())
	}
	if w := do(t, h, nil, "GET", "/calendar/route/rwgps-46/gpx", "", nil); w.Code != http.StatusFound {
		t.Errorf("not a GPX file: %d", w.Code)
	}
	for _, id := range []string{"rwgps-47", "rwgps-99", "..%2f"} {
		if w := do(t, h, nil, "GET", "/calendar/route/"+id+"/gpx", "", nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", id, w.Code)
		}
	}

	// Strava: not connected, then connected.
	if w := do(t, h, nil, "GET", "/calendar/route/3344/gpx", "", nil); w.Code != http.StatusFound {
		t.Errorf("strava not connected: %d", w.Code)
	}
	a.store.SetStravaLink(&StravaLink{Athlete: "Ann A.", RefreshToken: "refresh-1"})
	if w := do(t, h, nil, "GET", "/calendar/route/3344/gpx", "", nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "<name>Cafe Loop</name>") {
		t.Errorf("strava: %d %s", w.Code, w.Body.String())
	}
}

// The public routes on the club's Ride with GPS account join the Route
// box's list; private ones and a route the site found private don't.
func TestRWGPSLibrary(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/routes.json" || r.Header.Get("x-rwgps-auth-token") != "t1" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("visibility") != "public" {
			t.Error("asks only for public routes")
		}
		if r.URL.Query().Get("page") == "1" {
			fmt.Fprint(w, `{"routes":[{"id":11,"name":"Zion Loop","distance":40000,"elevation_gain":300,"visibility":"public"},{"id":12,"name":"Karl's commute","visibility":"private"}],"meta":{"pagination":{"next_page_url":"x"}}}`)
			return
		}
		fmt.Fprint(w, `{"routes":[{"id":13,"name":"Avenue Loop","distance":30000,"visibility":"public"},{"id":14,"name":"Was private","visibility":"public"}],"meta":{"pagination":{"next_page_url":null}}}`)
	}))
	defer srv.Close()
	old := rwgpsBase
	rwgpsBase = srv.URL
	defer func() { rwgpsBase = old }()

	a, _, _ := testApp(t)
	a.store.saveRoute(Route{ID: "rwgps-14", Name: "Was private", Private: true, Checked: time.Now()})
	if err := a.readRWGPSLibrary(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(a.store.ClubRoutes()) != 0 {
		t.Error("no keys, no list")
	}
	a.cfg.RWGPSKey, a.cfg.RWGPSToken = "k1", "t1"
	if err := a.readRWGPSLibrary(context.Background()); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range a.store.ClubRoutes() {
		names = append(names, r.Name+" "+r.URL())
	}
	if got := strings.Join(names, ", "); got != "Avenue Loop https://ridewithgps.com/routes/13, Zion Loop https://ridewithgps.com/routes/11" {
		t.Errorf("the list: %s", got)
	}
	a.cfg.RWGPSKey, a.cfg.RWGPSToken = "", ""
	a.readRWGPSLibrary(context.Background())
	if len(a.store.ClubRoutes()) != 0 {
		t.Error("keys removed, list emptied")
	}
}
