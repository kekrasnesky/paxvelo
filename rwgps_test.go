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

func TestParseRouteRideWithGPS(t *testing.T) {
	for in, want := range map[string]string{
		"https://ridewithgps.com/routes/45000000":           "rwgps-45000000",
		"ridewithgps.com/routes/123?privacy_code=Ab9x":      "rwgps-123-Ab9x",
		"ridewithgps.com/routes/124?privacy_code=<b>":       "rwgps-124",
		"https://www.ridewithgps.com/routes/77/":            "rwgps-77",
		"https://www.strava.com/routes/3550943418851772710": "3550943418851772710",
		"": "",
	} {
		if got, ok := parseRoute(in); !ok || got != want {
			t.Errorf("parseRoute(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"https://ridewithgps.com/trips/123", "https://evil.com/ridewithgps.com/routes/1"} {
		if _, ok := parseRoute(bad); ok {
			t.Errorf("parseRoute(%q) should be refused", bad)
		}
	}
	if u := routeURL("rwgps-77"); u != "https://ridewithgps.com/routes/77" {
		t.Errorf("routeURL = %q", u)
	}
	if u := routeURL("rwgps-123-Ab9x"); u != "https://ridewithgps.com/routes/123?privacy_code=Ab9x" {
		t.Errorf("routeURL with a privacy code = %q", u)
	}
}

// A Ride with GPS route is read without Strava, and the ride page shows it
// like a Strava route: name, distance, climbing, the banner from its line.
func TestRideWithGPSRoute(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		switch r.URL.Path {
		case "/routes/45.json":
			var pts []string
			for i := 0; i < 1000; i++ {
				pts = append(pts, fmt.Sprintf(`{"x":%f,"y":%f,"e":10}`, -76.63+float64(i)*0.0001, 38.29+float64(i%50)*0.0002))
			}
			fmt.Fprintf(w, `{"id":45,"name":"Leonardtown Loop","distance":48280.3,"elevation_gain":350.5,"track_points":[%s]}`, strings.Join(pts, ","))
		case "/routes/48.json":
			if r.URL.Query().Get("privacy_code") != "Zz9" {
				http.Error(w, "{}", http.StatusForbidden)
				return
			}
			fmt.Fprint(w, `{"name":"Unlisted Loop","distance":16093.4,"elevation_gain":30,"track_points":[{"x":-76.6,"y":38.2},{"x":-76.5,"y":38.3}]}`)
		case "/routes/46.json":
			http.Error(w, `{"errors":[{"error_code":"not_public"}]}`, http.StatusForbidden)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := rwgpsBase
	rwgpsBase = srv.URL
	defer func() { rwgpsBase = old }()

	a, h, _ := testApp(t)
	ctx := context.Background()
	r := a.readRWGPS(ctx, "rwgps-45")
	if !r.Shown() || r.Name != "Leonardtown Loop" || r.Miles() != "30 mi" || r.Feet() != "1,150 ft" || r.Site() != "Ride with GPS" || r.URL() != "https://ridewithgps.com/routes/45" {
		t.Fatalf("the route: %+v (%s, %s)", r, r.Miles(), r.Feet())
	}
	if n := len(decodePolyline(r.Line)); n != maxLinePoints {
		t.Errorf("the line should be thinned to %d points, has %d", maxLinePoints, n)
	}
	if p := a.readRWGPS(ctx, "rwgps-46"); !p.Private || p.Shown() {
		t.Errorf("a private route: %+v", p)
	}
	if m := a.readRWGPS(ctx, "rwgps-47"); !m.Missing {
		t.Errorf("a missing route: %+v", m)
	}
	if u := a.readRWGPS(ctx, "rwgps-48-Zz9"); !u.Shown() || u.Name != "Unlisted Loop" {
		t.Errorf("an unlisted route with its privacy code: %+v", u)
	}

	o, err := a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, 3).Format(time.DateOnly), Time: "08:00", Name: "Loop Ride", RouteID: "rwgps-45"})
	if err != nil {
		t.Fatal(err)
	}
	page := do(t, h, nil, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String()
	for _, want := range []string{`href="https://ridewithgps.com/routes/45"`, "Leonardtown Loop", "30 mi", "route on Ride with GPS"} {
		if !strings.Contains(page, want) {
			t.Errorf("the ride page should have %q", want)
		}
	}

	// Before it's read: a plain link to it on Ride with GPS.
	o2, _ := a.store.AddRide(CalRide{Date: o.Date, Time: "10:00", Name: "Other Ride", RouteID: "rwgps-99"})
	if page := do(t, h, nil, "GET", "/calendar/ride/"+o2.Key, "", nil).Body.String(); !strings.Contains(page, `<a href="https://ridewithgps.com/routes/99" target="_blank" rel="noopener">The route on Ride with GPS</a>`) {
		t.Error("an unread route should link to Ride with GPS")
	}

	// The Strava import's reader hands these to Ride with GPS, not Strava.
	strava := func(string, any) error { t.Error("asked Strava for a Ride with GPS route"); return nil }
	before := len(asked)
	a.readRoute(strava, "rwgps-45")
	if len(asked) != before+1 {
		t.Error("readRoute should read a Ride with GPS route from Ride with GPS")
	}
}
