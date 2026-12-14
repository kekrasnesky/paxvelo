package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeRWGPSOAuth is Ride with GPS for one connected user: their routes,
// and what the site sent it.
type fakeRWGPSOAuth struct {
	mu       sync.Mutex
	routes   string // the routes.json list
	refuse   bool   // answer 401, like a revoked token
	revoked  string
	exchange map[string]string
}

func newFakeRWGPSOAuth(t *testing.T) *fakeRWGPSOAuth {
	f := &fakeRWGPSOAuth{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.URL.Path == "/oauth/token.json":
			json.NewDecoder(r.Body).Decode(&f.exchange)
			if f.exchange["code"] != "good-code" || f.exchange["client_secret"] != "s3cret" || f.exchange["grant_type"] != "authorization_code" {
				http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
				return
			}
			fmt.Fprint(w, `{"access_token":"member-token","token_type":"Bearer","scope":"user","created_at":946728000,"user_id":77}`)
		case r.URL.Path == "/oauth/revoke.json":
			var b map[string]string
			json.NewDecoder(r.Body).Decode(&b)
			f.revoked = b["token"]
			fmt.Fprint(w, `{}`)
		case r.Header.Get("Authorization") != "Bearer member-token" || f.refuse:
			http.Error(w, `{}`, http.StatusUnauthorized)
		case r.URL.Path == "/api/v1/routes.json":
			if r.URL.Query().Get("visibility") != "public" {
				http.Error(w, "only public", http.StatusBadRequest)
				return
			}
			fmt.Fprint(w, f.routes)
		case strings.HasSuffix(r.URL.Path, "/polyline.json"):
			fmt.Fprint(w, `{"polyline":{"parent_type":"route","parent_id":1,"data":"_p~iF~ps|U_ulLnnqC_mqNvxq`+"`"+`@"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	old := rwgpsBase
	rwgpsBase = srv.URL
	t.Cleanup(func() { rwgpsBase = old; srv.Close() })
	f.routes = `{"routes":[
		{"id":501,"name":"Older Loop","distance":30000,"elevation_gain":200,"visibility":"public","updated_at":"2026-01-02T10:00:00Z"},
		{"id":502,"name":"Newest Hills","distance":60000,"elevation_gain":900,"visibility":"public","updated_at":"2026-11-30T10:00:00Z"},
		{"id":503,"name":"Secret","distance":1000,"elevation_gain":0,"visibility":"private","updated_at":"2026-12-01T10:00:00Z"}
	],"meta":{"pagination":{"next_page_url":null}}}`
	return f
}

// waitFor waits for the background route read.
func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func TestConnectRWGPS(t *testing.T) {
	f := newFakeRWGPSOAuth(t)
	a, h, _ := rideApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, 2026)
	c := signIn(t, a, h, m, "")

	if p := do(t, h, c, "GET", "/my-routes", "", nil).Body.String(); strings.Contains(p, "Connect Ride with GPS") {
		t.Error("no Connect button until the club's app is set up")
	}
	a.store.SetRWGPSApp(RWGPSApp{ClientID: "cid", Secret: "s3cret"})
	if p := do(t, h, c, "GET", "/my-routes", "", nil).Body.String(); !strings.Contains(p, "Connect Ride with GPS") {
		t.Fatal("Connect Ride with GPS should show")
	}

	// Connect: off to Ride with GPS, with a cookie to check the way back.
	w := do(t, h, c, "POST", "/my-routes/rwgps", "", nil)
	to, _ := url.Parse(w.Header().Get("Location"))
	q := to.Query()
	state := cookieNamed(w, rwgpsStateCookie)
	if to.Path != "/oauth/authorize" || q.Get("client_id") != "cid" || q.Get("response_type") != "code" ||
		q.Get("redirect_uri") != a.cfg.SiteURL+"/my-routes/rwgps/back" || state == nil || !state.HttpOnly {
		t.Fatalf("connect: %s %+v", to, state)
	}
	back := func(query string, cookies ...*http.Cookie) string {
		r := httptest.NewRequest("GET", "/my-routes/rwgps/back?"+query, nil)
		for _, k := range append([]*http.Cookie{c}, cookies...) {
			r.AddCookie(k)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Header().Get("Location")
	}
	if loc := back("code=good-code&state=" + q.Get("state")); loc != "/my-routes?err=rwgps-failed" {
		t.Errorf("without this browser's cookie: %q", loc)
	}
	if loc := back("code=good-code", state); loc != "/my-routes?err=rwgps-failed" {
		t.Fatalf("missing state: %q", loc)
	}
	if loc := back("code=good-code&state=wrong", state); loc != "/my-routes?err=rwgps-failed" {
		t.Errorf("wrong state: %q", loc)
	}
	if loc := back("error=access_denied", state); loc != "/my-routes?err=rwgps-no" {
		t.Errorf("said no: %q", loc)
	}
	if _, ok := a.store.RWGPSMember(m.ID); ok {
		t.Fatal("nothing should connect yet")
	}
	if loc := back("code=good-code&state="+q.Get("state"), state); loc != "/my-routes?ok=rwgps" {
		t.Fatalf("back: %q", loc)
	}
	if f.exchange["redirect_uri"] != a.cfg.SiteURL+"/my-routes/rwgps/back" || f.exchange["client_id"] != "cid" {
		t.Errorf("token exchange sent %+v", f.exchange)
	}
	waitFor(t, func() bool { l, _ := a.store.RWGPSMember(m.ID); return !l.Read.IsZero() })
	waitFor(t, func() bool { r := a.store.route("rwgps-501"); return r != nil && r.Line != "" })

	// Their public routes, newest first, with shapes; not the private one.
	got := a.store.SavedRoutes(m.ID)
	if len(got) != 2 || got[0].Name != "Newest Hills" || got[1].Name != "Older Loop" || got[0].Path == "" {
		t.Fatalf("imported: %+v", got)
	}
	page := do(t, h, c, "GET", "/my-routes", "", nil).Body.String()
	if !strings.Contains(page, "<small>2 public routes</small>") || !strings.Contains(page, "Disconnect") {
		t.Error("My routes should show the connection")
	}
	if l, _ := a.store.RWGPSMember(m.ID); l.Token != "member-token" || l.User != 77 {
		t.Errorf("connection: %+v", l)
	}

	// Removed stays removed; gone from Ride with GPS leaves, unless it's on a ride.
	ct, body := form(url.Values{"id": {"rwgps-501"}})
	do(t, h, c, "POST", "/my-routes/remove", ct, body)
	a.store.SaveRoute(m.ID, "rwgps-502", true) // put on a ride
	f.mu.Lock()
	f.routes = `{"routes":[{"id":501,"name":"Older Loop","distance":30000,"visibility":"public","updated_at":"2026-01-02T10:00:00Z"},
		{"id":504,"name":"Brand New","distance":20000,"visibility":"public","updated_at":"2026-12-04T10:00:00Z"}],"meta":{"pagination":{}}}`
	f.mu.Unlock()
	l, _ := a.store.RWGPSMember(m.ID)
	if err := a.syncRWGPSMember(t.Context(), l); err != nil {
		t.Fatal(err)
	}
	names := func() string {
		var n []string
		for _, r := range a.store.SavedRoutes(m.ID) {
			n = append(n, r.Name)
		}
		return strings.Join(n, ", ")
	}
	if got := names(); got != "Newest Hills, Brand New" {
		t.Errorf("after a second read: %s", got)
	}

	// A refused token: reconnect.
	f.mu.Lock()
	f.refuse = true
	f.mu.Unlock()
	l, _ = a.store.RWGPSMember(m.ID)
	a.syncRWGPSMember(t.Context(), l)
	if p := do(t, h, c, "GET", "/my-routes", "", nil).Body.String(); !strings.Contains(p, "Reconnect Ride with GPS") {
		t.Error("a refused token should ask to reconnect")
	}

	// Disconnect: the token is revoked, imported routes leave except the one on a ride.
	do(t, h, c, "POST", "/my-routes/rwgps/disconnect", "", nil)
	if _, ok := a.store.RWGPSMember(m.ID); ok || f.revoked != "member-token" {
		t.Errorf("disconnect: revoked %q", f.revoked)
	}
	if got := names(); got != "Newest Hills" {
		t.Errorf("after disconnect: %s", got)
	}
	ct, body = form(url.Values{"id": {"rwgps-502"}})
	do(t, h, c, "POST", "/my-routes/remove", ct, body)
	if len(a.store.SavedRoutes(m.ID)) != 0 {
		t.Error("a route kept after disconnecting is theirs to remove for good")
	}
}

// Leaders set it up where they pick a route: the picker offers Sign in, then
// Connect Ride with GPS, and the way back is the form they were on.
func TestConnectRWGPSFromRideForm(t *testing.T) {
	newFakeRWGPSOAuth(t)
	a, h, _ := rideApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, 2026)
	a.store.SetRWGPSApp(RWGPSApp{ClientID: "cid", Secret: "s3cret"})

	if p := do(t, h, nil, "GET", "/calendar/new", "", nil).Body.String(); !strings.Contains(p, `href="/signin?next=%2fcalendar%2fnew"`) || strings.Contains(p, "Connect Ride with GPS") {
		t.Error("not signed in, the picker offers Sign in, back to this form")
	}
	c := signIn(t, a, h, m, "")
	if p := do(t, h, c, "GET", "/calendar/new", "", nil).Body.String(); !strings.Contains(p, `formaction="/my-routes/rwgps?return=%2fcalendar%2fnew"`) || !strings.Contains(p, "formnovalidate") {
		t.Fatal("signed in, the picker offers Connect Ride with GPS")
	}
	w := do(t, h, c, "POST", "/my-routes/rwgps?return=/calendar/new", "", nil)
	to, _ := url.Parse(w.Header().Get("Location"))
	r := httptest.NewRequest("GET", "/my-routes/rwgps/back?code=good-code&state="+to.Query().Get("state"), nil)
	r.AddCookie(c)
	r.AddCookie(cookieNamed(w, rwgpsStateCookie))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if loc := rec.Header().Get("Location"); loc != "/calendar/new?ok=rwgps" {
		t.Fatalf("back to the form: %q", loc)
	}
	waitFor(t, func() bool { l, _ := a.store.RWGPSMember(m.ID); return !l.Read.IsZero() })
	if p := do(t, h, c, "GET", "/calendar/new?ok=rwgps", "", nil).Body.String(); strings.Contains(p, "Connect Ride with GPS") || !strings.Contains(p, "Ride with GPS connected") {
		t.Error("once connected, the form says so and stops offering Connect")
	}
	if p := do(t, h, c, "POST", "/my-routes/rwgps?return=https://evil.example", "", nil); cookieNamed(p, rwgpsStateCookie) == nil {
		t.Error("connect should still work with a bad return")
	}
}
