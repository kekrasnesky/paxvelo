package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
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
		"https://ridewithgps.com/trips/300000000":           "rwgpstrip-300000000",
		"ridewithgps.com/trips/31?privacy_code=Qq1":         "rwgpstrip-31-Qq1",
		"https://www.strava.com/routes/3550943418851772710": "3550943418851772710",
		"": "",
	} {
		if got, ok := parseRoute(in); !ok || got != want {
			t.Errorf("parseRoute(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"https://ridewithgps.com/users/123", "https://evil.com/ridewithgps.com/routes/1"} {
		if _, ok := parseRoute(bad); ok {
			t.Errorf("parseRoute(%q) should be refused", bad)
		}
	}
	if u := routeURL("rwgps-77"); u != "https://ridewithgps.com/routes/77" {
		t.Errorf("routeURL = %q", u)
	}
	if u := routeURL("rwgpstrip-31-Qq1"); u != "https://ridewithgps.com/trips/31?privacy_code=Qq1" {
		t.Errorf("routeURL for a trip = %q", u)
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
		case "/trips/300.json":
			fmt.Fprint(w, `{"name":"Saturday Ride","distance":80467.2,"elevation_gain":400,"track_points":[{"x":-76.6,"y":38.2},{"x":-76.5,"y":38.3},{"x":-76.4,"y":38.2}]}`)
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
	if r.Map != "https://ridewithgps.com/routes/45/hover_preview@2x.png" {
		t.Errorf("the map picture: %q", r.Map)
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
	if tr := a.readRWGPS(ctx, "rwgpstrip-300"); tr.Map != "https://ridewithgps.com/trips/300/hover_preview@2x.png" || !tr.Shown() || tr.Name != "Saturday Ride" || tr.Miles() != "50 mi" || tr.URL() != "https://ridewithgps.com/trips/300" || tr.Site() != "Ride with GPS" {
		t.Errorf("a trip: %+v", tr)
	}
	if u := a.readRWGPS(ctx, "rwgps-48-Zz9"); !u.Shown() || u.Name != "Unlisted Loop" || u.Map != "https://ridewithgps.com/routes/48/hover_preview@2x.png?privacy_code=Zz9" {
		t.Errorf("an unlisted route with its privacy code: %+v", u)
	}

	o, err := a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, 3).Format(time.DateOnly), Time: "08:00", Name: "Loop Ride", RouteID: "rwgps-45"})
	if err != nil {
		t.Fatal(err)
	}
	page := do(t, h, nil, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String()
	for _, want := range []string{`<img src="https://ridewithgps.com/routes/45/hover_preview@2x.png"`, `href="https://ridewithgps.com/routes/45"`, "Leonardtown Loop", "30 mi", "Map of the Leonardtown Loop route"} {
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

// An event (a race, a gran fondo) takes a route on the public form too, and
// its admin form says when the route can't show.
func TestEventRouteAndProblem(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"This resource is private. Login or contact the owner about making it public."}`, http.StatusForbidden)
	}))
	defer srv.Close()
	old := rwgpsBase
	rwgpsBase = srv.URL
	defer func() { rwgpsBase = old }()

	a, h, _ := testApp(t)
	a.store.SetClubPIN("8356")
	if page := do(t, h, nil, "GET", "/calendar/new", "", nil).Body.String(); strings.Contains(page, `class="ride-only"><span>Route`) {
		t.Error("the Route box should show for events too")
	}
	date := a.today().AddDate(0, 0, 6).Format(time.DateOnly)
	ct, body := form(url.Values{"date": {date}, "time": {"09:00"}, "name": {"Monster Cross"}, "kind": {"other"}, "leader_name": {"Pat Rider"}, "official": {"no"},
		"route": {"https://ridewithgps.com/routes/555"}, "pin": {"8356"}, "ft": {oldToken(a)}})
	do(t, h, nil, "POST", "/calendar/new", ct, body)
	var o RideOcc
	for _, r := range a.store.Rides(a.today(), a.today().AddDate(0, 0, 7)) {
		if r.Name == "Monster Cross" {
			o = r
		}
	}
	if o.RouteID != "rwgps-555" || o.IsRide() {
		t.Fatalf("the event's route: %q (kind %q)", o.RouteID, o.Kind)
	}
	a.readRWGPS(context.Background(), "rwgps-555")
	rec := httptest.NewRecorder()
	a.setSession(rec, "Board Member", 3600)
	admin := rec.Result().Cookies()[0]
	if p := do(t, h, admin, "GET", "/admin/rides/"+o.Key, "", nil).Body.String(); !strings.Contains(p, "Ride with GPS keeps this route private") {
		t.Error("the admin form should say the route is private")
	}
}

// A trip that was private when it was linked shows once its owner makes it
// public: saving the ride asks again, and so does the hourly read.
func TestPrivateTripMadePublic(t *testing.T) {
	public := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !public {
			http.Error(w, `{"error":"This resource is private. Login or contact the owner about making it public."}`, http.StatusForbidden)
			return
		}
		fmt.Fprint(w, `{"name":"Monster Cross","distance":80467.2,"elevation_gain":400,"track_points":[{"x":-76.6,"y":38.2},{"x":-76.5,"y":38.3}]}`)
	}))
	defer srv.Close()
	old := rwgpsBase
	rwgpsBase = srv.URL
	defer func() { rwgpsBase = old }()

	a, _, _ := testApp(t)
	id := "rwgpstrip-777"
	if r := a.readRWGPS(context.Background(), id); !r.Private {
		t.Fatalf("first read: %+v", r)
	}
	if a.store.routeKnown(id) {
		t.Error("a private trip should be asked again when a form saves it")
	}
	public = true
	if r := a.readRWGPS(context.Background(), id); !r.Shown() || r.Map != "https://ridewithgps.com/trips/777/hover_preview@2x.png" {
		t.Errorf("once public: %+v", r)
	}
	if !a.store.routeKnown(id) {
		t.Error("a shown trip is known")
	}
	stale := Route{ID: id, Private: true, Checked: time.Now().Add(-2 * time.Hour)}
	if !stale.needsLine() {
		t.Error("the hourly read should ask about a private trip again")
	}
	if (&Route{ID: "123", Private: true, Checked: time.Now().Add(-2 * time.Hour)}).needsLine() {
		t.Error("a private Strava route waits the week")
	}
}

// Ride with GPS turning the site away (a block page, a rate limit) isn't
// "private": the ride page still shows the trip's map picture, loaded by the
// visitor's browser, and a link to it, and the email has the map.
func TestRideWithGPSRefusesTheSite(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(418) // what it sends the club's server
		fmt.Fprint(w, "<html>Attention required</html>")
	}))
	defer srv.Close()
	old := rwgpsBase
	rwgpsBase = srv.URL
	defer func() { rwgpsBase = old }()

	a, h, _ := testApp(t)
	id := "rwgpstrip-7929529"
	if r := a.readRWGPS(context.Background(), id); r.Private || r.Missing || r.Map == "" {
		t.Fatalf("a refusal isn't an answer about the trip: %+v", r)
	}
	o, _ := a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, 4).Format(time.DateOnly), Time: "08:00", Name: "Monster Cross", Kind: "other", RouteID: id})
	page := do(t, h, nil, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String()
	for _, want := range []string{`<img src="https://ridewithgps.com/trips/7929529/hover_preview@2x.png" alt="Map of the Monster Cross route"`, `>The route on Ride with GPS</a>`} {
		if !strings.Contains(page, want) {
			t.Errorf("the ride page should have %q", want)
		}
	}
	if !a.store.routeKnown(id) {
		t.Error("it waits a day before asking again, not every save")
	}
}

// With the club's Ride with GPS API key and token, routes and trips are read
// through their API (which answers the server), not the public pages.
func TestRideWithGPSAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-rwgps-api-key") != "k1" || r.Header.Get("x-rwgps-auth-token") != "t1" {
			w.WriteHeader(418)
			return
		}
		switch r.URL.Path {
		case "/api/v1/trips/7929529.json":
			fmt.Fprint(w, `{"trip":{"id":7929529,"name":"Monster Cross 2016","distance":80524.7,"elevation_gain":986.678,"track_points":[{"x":-77.6,"y":37.4},{"x":-77.5,"y":37.5}]}}`)
		case "/api/v1/routes/5.json":
			if r.URL.Query().Get("privacy_code") == "Ab1" {
				fmt.Fprint(w, `{"route":{"name":"Unlisted","distance":1609.3,"elevation_gain":0,"track_points":[{"x":-77.6,"y":37.4},{"x":-77.5,"y":37.5}]}}`)
				return
			}
			http.Error(w, `{"errors":[{"message":"Forbidden"}]}`, http.StatusForbidden)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := rwgpsBase
	rwgpsBase = srv.URL
	defer func() { rwgpsBase = old }()

	a, _, _ := testApp(t)
	a.cfg.RWGPSKey, a.cfg.RWGPSToken = "k1", "t1"
	ctx := context.Background()
	if r := a.readRWGPS(ctx, "rwgpstrip-7929529"); !r.Shown() || r.Name != "Monster Cross 2016" || r.Miles() != "50 mi" || r.Feet() != "3,240 ft" || r.Line == "" || r.Map != "https://ridewithgps.com/trips/7929529/hover_preview@2x.png" {
		t.Errorf("a trip through the API: %+v", r)
	}
	if r := a.readRWGPS(ctx, "rwgps-5"); !r.Private {
		t.Errorf("a route the API won't show: %+v", r)
	}
	if r := a.readRWGPS(ctx, "rwgps-5-Ab1"); !r.Shown() || r.Name != "Unlisted" {
		t.Errorf("an unlisted route with its code: %+v", r)
	}
	if r := a.readRWGPS(ctx, "rwgps-6"); !r.Missing {
		t.Errorf("a route that isn't there: %+v", r)
	}
}

// The API key, email and password typed on Security → Connections: traded
// on Ride with GPS for a token, the password never kept, the keys kept out
// of the page, used for reading routes, and removable.
func TestRideWithGPSKeysInAdmin(t *testing.T) {
	answer := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/auth_tokens.json" && r.Method == "POST" {
			var b struct {
				User struct{ Email, Password string }
			}
			json.NewDecoder(r.Body).Decode(&b)
			if r.Header.Get("x-rwgps-api-key") != "key12345" || b.User.Email != "karl@example.com" || b.User.Password != "pw-secret-1" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.WriteHeader(answer)
			fmt.Fprint(w, `{"auth_token":{"auth_token":"token6789","api_key":"key12345"}}`)
			return
		}
		if r.URL.Path == "/api/v1/trips/7929529.json" && r.Header.Get("x-rwgps-api-key") == "key12345" {
			fmt.Fprint(w, `{"trip":{"name":"Monster Cross 2016","distance":80524.7,"elevation_gain":986.678,"track_points":[{"x":-77.6,"y":37.4},{"x":-77.5,"y":37.5}]}}`)
			return
		}
		w.WriteHeader(418)
	}))
	defer srv.Close()
	old := rwgpsBase
	rwgpsBase = srv.URL
	defer func() { rwgpsBase = old }()

	a, h, admin := testApp(t)
	post := func(v url.Values) string {
		ct, body := form(v)
		return do(t, h, admin, "POST", "/admin/rwgps", ct, body).Header().Get("Location")
	}
	if loc := post(url.Values{"key": {"key12345"}, "email": {"karl@example.com"}, "password": {"nope"}}); !strings.Contains(loc, "err=rwgps-no") {
		t.Errorf("a wrong password: %s", loc)
	}
	if loc := post(url.Values{"key": {"key12345"}, "email": {"karl@example.com"}}); !strings.Contains(loc, "err=rwgps-both") {
		t.Errorf("no password: %s", loc)
	}
	answer = 418
	if loc := post(url.Values{"key": {"key12345"}, "email": {"karl@example.com"}, "password": {"pw-secret-1"}}); !strings.Contains(loc, "err=rwgps-blocked") {
		t.Errorf("turned away: %s", loc)
	}
	answer = http.StatusOK
	if loc := post(url.Values{"key": {"key12345"}, "email": {"karl@example.com"}, "password": {"pw-secret-1"}}); !strings.Contains(loc, "ok=rwgps") {
		t.Fatalf("good keys: %s", loc)
	}
	if k, tok := a.rwgpsCreds(); k != "key12345" || tok != "token6789" {
		t.Errorf("kept %q %q", k, tok)
	}
	page := do(t, h, admin, "GET", "/admin/connections", "", nil).Body.String()
	if strings.Contains(page, "key12345") || strings.Contains(page, "token6789") || !strings.Contains(page, `id="rwgps"`) {
		t.Error("the page should have the box and never show the keys")
	}
	if raw, _ := json.Marshal(a.store.RWGPSKeys()); strings.Contains(string(raw), "pw-secret-1") || strings.Contains(string(raw), "karl@example.com") {
		t.Error("the password and email are never kept")
	}
	if r := a.readRWGPS(context.Background(), "rwgpstrip-7929529"); !r.Shown() || r.Feet() != "3,240 ft" {
		t.Errorf("read with the saved keys: %+v", r)
	}
	post(url.Values{"remove": {"1"}})
	if k, _ := a.rwgpsCreds(); k != "" {
		t.Error("Remove should clear the keys")
	}
}

// Security → Connections has every outside service; the Strava app typed
// there replaces paxvelo.conf's.
func TestConnectionsPage(t *testing.T) {
	a, h, admin := testApp(t)
	a.cfg.StravaClientID, a.cfg.StravaClientSecret, a.cfg.StravaClubID = "111", "confsecret999", "10197"
	page := do(t, h, admin, "GET", "/admin/connections", "", nil).Body.String()
	for _, want := range []string{`id="strava"`, `id="rwgps"`, `id="instagram"`, `id="email"`, `id="api"`, `name="client_id" value="111"`, "Connect Strava"} {
		if !strings.Contains(page, want) {
			t.Errorf("Connections should have %q", want)
		}
	}
	if strings.Contains(page, "confsecret999") {
		t.Error("the Strava secret never goes back to the browser")
	}
	ct, body := form(url.Values{"client_id": {"abc"}, "secret": {"s"}})
	if loc := do(t, h, admin, "POST", "/admin/strava/app", ct, body).Header().Get("Location"); !strings.Contains(loc, "err=strava-app") {
		t.Errorf("a Client ID is a number: %s", loc)
	}
	ct, body = form(url.Values{"client_id": {"222"}, "secret": {"newsecret"}})
	do(t, h, admin, "POST", "/admin/strava/app", ct, body)
	if id, s := a.stravaApp(); id != "222" || s != "newsecret" {
		t.Errorf("the saved app: %s %s", id, s)
	}
	ct, body = form(url.Values{"client_id": {"333"}}) // a blank secret keeps the one there
	do(t, h, admin, "POST", "/admin/strava/app", ct, body)
	if id, s := a.stravaApp(); id != "333" || s != "newsecret" {
		t.Errorf("a blank secret: %s %s", id, s)
	}
	ct, body = form(url.Values{"remove": {"1"}})
	do(t, h, admin, "POST", "/admin/strava/app", ct, body)
	if id, _ := a.stravaApp(); id != "111" {
		t.Errorf("removed: back to the conf's, got %s", id)
	}
}
