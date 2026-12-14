package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// fakeRWGPS answers like Ride with GPS's public route pages: 45 and 47 are
// public, 46 private.
func fakeRWGPS(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/routes/45.json":
			fmt.Fprint(w, `{"name":"Leonardtown Loop","distance":48280,"elevation_gain":350,"track_points":[{"x":-76.6,"y":38.2},{"x":-76.5,"y":38.3},{"x":-76.4,"y":38.2}]}`)
		case "/routes/47.json":
			fmt.Fprint(w, `{"name":"Point Lookout","distance":160934,"elevation_gain":700,"track_points":[{"x":-76.4,"y":38.1},{"x":-76.3,"y":38.0}]}`)
		case "/routes/46.json":
			http.Error(w, `{"errors":[{"error_code":"not_public"}]}`, http.StatusForbidden)
		default:
			http.NotFound(w, r)
		}
	}))
	old := rwgpsBase
	rwgpsBase = srv.URL
	t.Cleanup(func() { rwgpsBase = old; srv.Close() })
}

func TestMyRoutes(t *testing.T) {
	fakeRWGPS(t)
	a, h, _ := rideApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, 2026)

	if loc := do(t, h, nil, "GET", "/my-routes", "", nil).Header().Get("Location"); loc != "/signin?next=/my-routes" {
		t.Errorf("not signed in: %q", loc)
	}
	c := signIn(t, a, h, m, "")
	add := func(link string) *httptest.ResponseRecorder {
		ct, body := form(url.Values{"route": {link}})
		return do(t, h, c, "POST", "/my-routes", ct, body)
	}
	if w := add("https://ridewithgps.com/routes/45"); w.Header().Get("Location") != "/my-routes?ok=added" {
		t.Fatalf("add: %d %s", w.Code, w.Body.String())
	}
	page := do(t, h, c, "GET", "/my-routes", "", nil).Body.String()
	for _, want := range []string{"Leonardtown Loop", "30 mi", `class="rc-shape"`, "Ride with GPS", `class="rwgps-logo"`, "Route added."} {
		if !strings.Contains(page+do(t, h, c, "GET", "/my-routes?ok=added", "", nil).Body.String(), want) {
			t.Errorf("My routes is missing %q", want)
		}
	}
	if p := add("https://ridewithgps.com/routes/46").Body.String(); !strings.Contains(p, "Private on Ride with GPS") {
		t.Error("a private route should say so and not be added")
	}
	if p := add("hello").Body.String(); !strings.Contains(p, "Paste a Strava route link") {
		t.Error("something that isn't a route link")
	}
	if got := a.store.SavedRoutes(m.ID); len(got) != 1 {
		t.Fatalf("saved: %+v", got)
	}
	if ids := a.store.rideRouteIDs(); !strings.Contains(strings.Join(ids, " "), "rwgps-45") {
		t.Error("saved routes should be read again with the calendar's")
	}

	// Putting a route on a ride they lead saves it, as the most recent.
	day := a.today().AddDate(0, 0, 2).Format("2006-01-02")
	o, _ := a.store.AddRide(CalRide{Date: day, Time: "08:00", Name: "Coffee Spin", Leaders: []Leader{{Name: "Pat Rider", Member: m.ID}}})
	time.Sleep(2 * time.Millisecond)
	ct, body := form(url.Values{"route": {"https://ridewithgps.com/routes/47"}})
	if loc := do(t, h, c, "POST", "/calendar/ride/"+o.Key+"/route", ct, body).Header().Get("Location"); !strings.Contains(loc, "ok=route") {
		t.Fatalf("route on ride: %q", loc)
	}
	a.readRouteNow("rwgps-47")
	got := a.store.SavedRoutes(m.ID)
	if len(got) != 2 || got[0].ID != "rwgps-47" || got[0].Name != "Point Lookout" {
		t.Errorf("most recent first: %+v", got)
	}
	if p := do(t, h, c, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String(); !strings.Contains(p, "data-route-pick") || !strings.Contains(p, "Pick a route") {
		t.Error("the leader's Route box should have the picker")
	}

	// The picker's list: only their own routes, none for someone not
	// signed in, and never the club's.
	var pick struct{ Mine, Club []routeChoice }
	json.Unmarshal(do(t, h, c, "GET", "/my-routes/pick", "", nil).Body.Bytes(), &pick)
	if len(pick.Mine) != 2 || pick.Mine[0].Name != "Point Lookout" || pick.Mine[1].Path == "" {
		t.Errorf("picker, signed in: %+v", pick.Mine)
	}
	pick.Mine = nil
	json.Unmarshal(do(t, h, nil, "GET", "/my-routes/pick", "", nil).Body.Bytes(), &pick)
	if len(pick.Mine) != 0 || len(pick.Club) != 0 {
		t.Error("not signed in, the picker has no routes")
	}

	// Removing one.
	ct, body = form(url.Values{"id": {"rwgps-45"}})
	do(t, h, c, "POST", "/my-routes/remove", ct, body)
	if got := a.store.SavedRoutes(m.ID); len(got) != 1 || got[0].ID != "rwgps-47" {
		t.Errorf("after remove: %+v", got)
	}
	// Another member's shelf is their own.
	other, _, _ := a.store.Join(memberDetails{Name: "Sam Ritter", Email: "sam@example.com", Plan: "individual"}, 2026)
	if len(a.store.SavedRoutes(other.ID)) != 0 {
		t.Error("each member has their own routes")
	}
}

// From the Route box's My routes link, My routes links back to the form,
// keeps the way back through removing, and adding a route goes straight
// back to the form with it in the Route box.
func TestMyRoutesBackToForm(t *testing.T) {
	fakeRWGPS(t)
	a, h, _ := rideApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, 2026)
	if loc := do(t, h, nil, "GET", "/my-routes?back=/calendar/new", "", nil).Header().Get("Location"); loc != "/signin?next="+url.QueryEscape("/my-routes?back=%2Fcalendar%2Fnew") {
		t.Errorf("signing in first keeps the way back: %q", loc)
	}
	c := signIn(t, a, h, m, "")
	if p := do(t, h, c, "GET", "/calendar/new", "", nil).Body.String(); !strings.Contains(p, `href="/my-routes?back=%2fcalendar%2fnew"`) {
		t.Error("the picker's My routes link should say where it came from")
	}
	p := do(t, h, c, "GET", "/my-routes?back=/calendar/new", "", nil).Body.String()
	if !strings.Contains(p, `<a href="/calendar/new">← Add to the Calendar</a>`) || !strings.Contains(p, `name="back" value="/calendar/new"`) {
		t.Error("My routes should link back to the form")
	}
	if p := do(t, h, c, "GET", "/my-routes?back=https://evil.example", "", nil).Body.String(); strings.Contains(p, "evil.example") {
		t.Error("only this site's pages are a way back")
	}
	if p := do(t, h, c, "GET", "/my-routes", "", nil).Body.String(); strings.Contains(p, `<p class="cal-back">`) {
		t.Error("opened on its own, My routes has no way back")
	}
	ct, body := form(url.Values{"route": {"https://ridewithgps.com/routes/45"}, "back": {"/calendar/new"}})
	loc := do(t, h, c, "POST", "/my-routes", ct, body).Header().Get("Location")
	if loc != "/calendar/new?route="+url.QueryEscape("https://ridewithgps.com/routes/45") {
		t.Fatalf("adding goes back to the form: %q", loc)
	}
	if p := do(t, h, c, "GET", loc, "", nil).Body.String(); !strings.Contains(p, `name="route" value="https://ridewithgps.com/routes/45"`) {
		t.Error("the form should have the route in its Route box")
	}
	ct, body = form(url.Values{"id": {"rwgps-45"}, "back": {"/calendar/new"}})
	if loc := do(t, h, c, "POST", "/my-routes/remove", ct, body).Header().Get("Location"); loc != "/my-routes?back=%2Fcalendar%2Fnew&ok=removed" {
		t.Errorf("removing keeps the way back: %q", loc)
	}
}
