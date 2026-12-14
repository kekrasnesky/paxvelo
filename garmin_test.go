package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeGarmin is Garmin's sign-in, token endpoint and API, as the OAuth2.0
// PKCE Specification and the Courses API describe them.
type fakeGarmin struct {
	sync.Mutex
	srv       *httptest.Server
	challenge string // the last code_challenge sent to the sign-in page
	tokens    int    // tokens handed out
	refreshed int
	perms     string // the permissions JSON
	courses   map[int64]garminCourse
	next      int64
	deleted   []int64
	courseErr int // a status to answer course posts with, once
	deregs    int
	once      bool // a code works once
	used      bool
}

func newFakeGarmin(t *testing.T) *fakeGarmin {
	f := &fakeGarmin{perms: `["COURSE_IMPORT"]`, courses: map[int64]garminCourse{}, next: 900}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.Lock()
		defer f.Unlock()
		auth := r.Header.Get("Authorization")
		live := strings.HasPrefix(auth, "Bearer access-")
		switch {
		case r.URL.Path == "/token":
			r.ParseForm()
			if r.Form.Get("client_id") != "garmin-id" || r.Form.Get("client_secret") != "garmin-secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			switch r.Form.Get("grant_type") {
			case "authorization_code":
				sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
				if r.Form.Get("code") != "code-1" || base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge ||
					r.Form.Get("redirect_uri") != "https://paxvelo.test/my-routes/garmin/back" || (f.once && f.used) {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				f.used = true
			case "refresh_token":
				if !strings.HasPrefix(r.Form.Get("refresh_token"), "refresh-") {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				f.refreshed++
			default:
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			f.tokens++
			fmt.Fprintf(w, `{"access_token":"access-%d","expires_in":86400,"token_type":"bearer","refresh_token":"refresh-%d","refresh_token_expires_in":7775998}`, f.tokens, f.tokens)
		case !live:
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/wellness-api/rest/user/id":
			fmt.Fprint(w, `{"userId":"g-user-1"}`)
		case r.URL.Path == "/wellness-api/rest/user/permissions":
			fmt.Fprint(w, f.perms)
		case r.URL.Path == "/wellness-api/rest/user/registration" && r.Method == "DELETE":
			f.deregs++
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/training-api/courses/v1/course" && r.Method == "POST":
			if f.courseErr != 0 {
				w.WriteHeader(f.courseErr)
				f.courseErr = 0
				return
			}
			var c garminCourse
			if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			f.next++
			f.courses[f.next] = c
			fmt.Fprintf(w, `{"courseId":%d}`, f.next)
		case strings.HasPrefix(r.URL.Path, "/training-api/courses/v1/course/") && r.Method == "DELETE":
			var id int64
			fmt.Sscan(strings.TrimPrefix(r.URL.Path, "/training-api/courses/v1/course/"), &id)
			if _, ok := f.courses[id]; !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			delete(f.courses, id)
			f.deleted = append(f.deleted, id)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	oldAuth, oldToken, oldAPI := garminAuthURL, garminTokenURL, garminAPI
	garminAuthURL, garminTokenURL, garminAPI = f.srv.URL+"/oauth2Confirm", f.srv.URL+"/token", f.srv.URL
	t.Cleanup(func() { garminAuthURL, garminTokenURL, garminAPI = oldAuth, oldToken, oldAPI })
	return f
}

// testGPX is a track heading north, a point every ~250 m, climbing 5 m each.
func testGPX(n int) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0"?><gpx version="1.1" xmlns="http://www.topografix.com/GPX/1/1"><trk><name>Loop</name><trkseg>`)
	for i := range n {
		fmt.Fprintf(&b, `<trkpt lat="%.6f" lon="-76.55"><ele>%d</ele></trkpt>`, 38.28+float64(i)*0.00225, 10+5*i)
	}
	b.WriteString(`</trkseg></trk></gpx>`)
	return []byte(b.String())
}

// reqWith makes a request carrying several cookies.
func reqWith(t *testing.T, h http.Handler, method, path string, body io.Reader, header http.Header, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, body)
	for k, v := range header {
		r.Header[k] = v
	}
	for _, c := range cookies {
		if c != nil {
			r.AddCookie(c)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// Send to Garmin: the button shows once the app is saved, signed out goes
// to Sign in, not connected goes to Garmin (PKCE) and the course goes once
// back; sending again replaces it; tokens refresh; a refused course
// reconnects; Disconnect deletes the registration.
func TestSendToGarmin(t *testing.T) {
	g := newFakeGarmin(t)
	a, h, _ := rideApp(t)
	a.cfg.SiteURL = "https://paxvelo.test"
	clear(gpxCache.m)
	now := time.Now().UTC()
	a.store.saveRoute(Route{ID: "rwgps-45", Name: "Cafe Loop", Distance: 2500, Elevation: 50, Checked: now})
	gpxCache.m["rwgps-45"] = gpxFile{testGPX(11), now}
	o, _ := a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, 3).Format(time.DateOnly), Time: "08:00", Name: "Cafe Ride", RouteID: "rwgps-45", Bike: "gravel"})
	page := func(c *http.Cookie) string {
		return reqWith(t, h, "GET", "/calendar/ride/"+o.Key, nil, nil, c).Body.String()
	}
	if strings.Contains(page(nil), `class="garmin-send"`) {
		t.Error("no Send to Garmin before the app is saved")
	}
	a.store.SetGarminApp(GarminApp{ClientID: "garmin-id", Secret: "garmin-secret"})
	if !strings.Contains(page(nil), `<form class="garmin-send" method="post" action="/calendar/ride/`+o.Key+`/garmin">`) {
		t.Error("the route should have Send to Garmin")
	}
	asJSON := http.Header{"Accept": {"application/json"}}
	send := func(c *http.Cookie) map[string]any {
		t.Helper()
		w := reqWith(t, h, "POST", "/calendar/ride/"+o.Key+"/garmin", nil, asJSON, c)
		var v map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		return v
	}

	// Signed out: Sign in, back to the ride.
	if v := send(nil); v["go"] != "/signin?next=%2Fcalendar%2Fride%2F"+url.QueryEscape(o.Key) {
		t.Errorf("signed out: %v", v)
	}

	// Signed in, not connected: Garmin's page, with PKCE.
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, 2026)
	me := signIn(t, a, h, m, "/")
	a.store.SetNextRideCard(nextRideAll)
	if card := reqWith(t, h, "GET", "/calendar/next?after="+o.Key, nil, nil, me).Body.String(); !strings.Contains(card, `<button class="mr-pill mr-garmin"`) {
		t.Errorf("the card should have Send to Garmin: %.600s", card)
	}
	v := send(me)
	to, _ := url.Parse(fmt.Sprint(v["go"]))
	q := to.Query()
	if to.Path != "/oauth2Confirm" || q.Get("client_id") != "garmin-id" || q.Get("code_challenge_method") != "S256" || q.Get("response_type") != "code" ||
		q.Get("redirect_uri") != "https://paxvelo.test/my-routes/garmin/back" || q.Get("state") == "" || len(q.Get("code_challenge")) != 43 {
		t.Fatalf("connect: %v", v["go"])
	}
	g.challenge = q.Get("code_challenge")

	// Someone else's answer, or a wrong state, connects nothing.
	if w := reqWith(t, h, "GET", "/my-routes/garmin/back?code=code-1&state=wrong", nil, nil, me); !strings.Contains(w.Header().Get("Location"), "err=garmin-failed") {
		t.Errorf("wrong state: %s", w.Header().Get("Location"))
	}
	sam, _, _ := a.store.Join(memberDetails{Name: "Sam Rider", Email: "sam@example.com", Plan: "individual"}, 2026)
	if w := reqWith(t, h, "GET", "/my-routes/garmin/back?code=code-1&state="+q.Get("state"), nil, nil, signIn(t, a, h, sam, "/")); !strings.Contains(w.Header().Get("Location"), "/my-routes?err=garmin-failed") {
		t.Errorf("another member: %s", w.Header().Get("Location"))
	}
	if _, ok := a.store.GarminMember(m.ID); ok {
		t.Fatal("a wrong state shouldn't connect")
	}

	// Back from Garmin, in a browser with no cookie of the Connect's (the
	// home screen app answered in Safari): connected, and the course is on
	// their Garmin.
	g.once = true
	w := reqWith(t, h, "GET", "/my-routes/garmin/back?code=code-1&state="+q.Get("state"), nil, nil, me)
	if loc := w.Header().Get("Location"); loc != "/calendar/ride/"+url.PathEscape(o.Key)+"?ok=garmin#route" {
		t.Fatalf("back: %d %s", w.Code, loc)
	}
	// The same answer loaded twice (a phone app does): Garmin's code is used
	// up, but they're connected, so it's not an error.
	if w := reqWith(t, h, "GET", "/my-routes/garmin/back?code=code-1&state="+q.Get("state"), nil, nil, me); strings.Contains(w.Header().Get("Location"), "err=") {
		t.Errorf("the same answer twice: %s", w.Header().Get("Location"))
	}
	g.once = false
	l, ok := a.store.GarminMember(m.ID)
	if !ok || l.User != "g-user-1" || l.Access != "access-1" || l.Refresh != "refresh-1" || len(l.Sent) != 1 || l.Sent[0].Ride != o.Key {
		t.Fatalf("connection: %+v", l)
	}
	c := g.courses[l.Sent[0].Course]
	if c.ActivityType != "GRAVEL_CYCLING" || c.CoordinateSystem != "WGS84" || !strings.HasPrefix(c.Name, "Cafe Ride · ") || c.ElevationGain != 50 ||
		c.Distance < 2400 || c.Distance > 2600 || !strings.HasSuffix(c.Description, "/calendar/ride/"+o.Key) {
		t.Errorf("course: %+v", c)
	}
	for i := 1; i < len(c.Points); i++ {
		if d := meters(c.Points[i-1], c.Points[i]); d > garminGap+0.5 {
			t.Fatalf("points %d and %d are %.0f m apart", i-1, i, d)
		}
	}
	if len(c.Points) < 26 || c.Points[0].Ele == nil {
		t.Errorf("points: %d", len(c.Points))
	}

	// Again: the old course goes, the new one comes; one on their Garmin.
	if v := send(me); v["msg"] != calFlash["garmin"] {
		t.Errorf("again: %v", v)
	}
	if l, _ = a.store.GarminMember(m.ID); len(g.courses) != 1 || len(g.deleted) != 1 || len(l.Sent) != 1 {
		t.Errorf("one course: %d courses, %d deleted, %+v", len(g.courses), len(g.deleted), l.Sent)
	}

	// An access token about to run out is refreshed first.
	l.Expires = time.Now().Add(-time.Minute)
	a.store.SetGarminMember(l)
	if v := send(me); v["msg"] != calFlash["garmin"] || g.refreshed != 1 {
		t.Errorf("refresh: %v, %d", v, g.refreshed)
	}
	if l, _ = a.store.GarminMember(m.ID); l.Refresh != "refresh-2" || l.Access != "access-2" {
		t.Errorf("refreshed tokens: %+v", l)
	}

	// Garmin refuses the course (Courses not allowed): back to Garmin's page.
	g.courseErr = http.StatusForbidden
	if v := send(me); !strings.Contains(fmt.Sprint(v["go"]), "/oauth2Confirm?") {
		t.Errorf("refused: %v", v)
	}
	if l, _ = a.store.GarminMember(m.ID); !l.NoCourses {
		t.Error("a refused course should mark Courses as not allowed")
	}
	// Connecting again without Courses ticked says so.
	g.perms = `["ACTIVITY_EXPORT"]`
	v = send(me)
	to, _ = url.Parse(fmt.Sprint(v["go"]))
	g.challenge = to.Query().Get("code_challenge")
	w = reqWith(t, h, "GET", "/my-routes/garmin/back?code=code-1&state="+to.Query().Get("state"), nil, nil, me)
	if !strings.Contains(w.Header().Get("Location"), "err=garmin-perm") {
		t.Errorf("no courses: %s", w.Header().Get("Location"))
	}

	// Without JavaScript: a redirect, with the message on the ride page.
	g.perms = `["COURSE_IMPORT"]`
	l, _ = a.store.GarminMember(m.ID)
	l.NoCourses = false
	a.store.SetGarminMember(l)
	if w := reqWith(t, h, "POST", "/calendar/ride/"+o.Key+"/garmin", nil, nil, me); w.Header().Get("Location") != "/calendar/ride/"+url.PathEscape(o.Key)+"?ok=garmin#route" {
		t.Errorf("no script: %d %s", w.Code, w.Header().Get("Location"))
	}

	// My routes shows the connection; Disconnect deletes the registration.
	if mr := reqWith(t, h, "GET", "/my-routes", nil, nil, me).Body.String(); !strings.Contains(mr, `action="/my-routes/garmin/disconnect"`) {
		t.Error("My routes should show the Garmin connection")
	}
	reqWith(t, h, "POST", "/my-routes/garmin/disconnect", nil, nil, me)
	if _, ok := a.store.GarminMember(m.ID); ok || g.deregs != 1 {
		t.Errorf("disconnect: still there %v, %d deregistrations", ok, g.deregs)
	}
	if mr := reqWith(t, h, "GET", "/my-routes", nil, nil, me).Body.String(); !strings.Contains(mr, `action="/my-routes/garmin"`) {
		t.Error("My routes should offer Connect Garmin")
	}

	// A deleted member's connection goes with them.
	a.store.SetGarminMember(GarminMember{Member: m.ID, Access: "access-9"})
	a.store.DeleteMember(m.ID)
	if _, ok := a.store.GarminMember(m.ID); ok {
		t.Error("deleting a member should drop their Garmin connection")
	}
}

// A ride with no route that shows has no Send to Garmin, and says so if
// asked anyway; the card has the button for a route.
func TestSendToGarminNoRoute(t *testing.T) {
	newFakeGarmin(t)
	a, h, _ := rideApp(t)
	a.store.SetGarminApp(GarminApp{ClientID: "garmin-id", Secret: "garmin-secret"})
	o, _ := a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, 3).Format(time.DateOnly), Time: "08:00", Name: "No Route Ride"})
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, 2026)
	me := signIn(t, a, h, m, "/")
	a.store.SetGarminMember(GarminMember{Member: m.ID, Access: "access-1", Refresh: "refresh-1", Expires: time.Now().Add(time.Hour)})
	if strings.Contains(reqWith(t, h, "GET", "/calendar/ride/"+o.Key, nil, nil, me).Body.String(), `class="garmin-send"`) {
		t.Error("no route, no button")
	}
	w := reqWith(t, h, "POST", "/calendar/ride/"+o.Key+"/garmin", nil, http.Header{"Accept": {"application/json"}}, me)
	if !strings.Contains(w.Body.String(), `"err":true`) || !strings.Contains(w.Body.String(), "no route") {
		t.Errorf("no route: %s", w.Body.String())
	}
}

// Courses fit Garmin's limits: points at most 100 m apart, at most 10,000,
// a GPX file's route points when it has no track.
func TestCoursePoints(t *testing.T) {
	pts, err := gpxPoints([]byte(`<gpx><rte><rtept lat="38.1" lon="-76.1"/><rtept lat="38.2" lon="-76.1"/></rte></gpx>`))
	if err != nil || len(pts) != 2 || pts[0].Ele != nil {
		t.Fatalf("route points: %v %v", pts, err)
	}
	out := coursePoints(pts) // 11 km: filled in every 100 m or less
	if len(out) < 112 || len(out) > 114 {
		t.Errorf("filled in: %d", len(out))
	}
	if _, err := gpxPoints([]byte(`<gpx><trk><trkseg><trkpt lat="x" lon="1"/></trkseg></trk></gpx>`)); err == nil {
		t.Error("no good points should be an error")
	}
	// A dense 300 km track (a point every 5 m) thins to fit.
	long := make([]garminPoint, 60001)
	for i := range long {
		long[i] = garminPoint{Lat: 38 + float64(i)*0.000045, Lng: -76.5}
	}
	if fit := coursePoints(long); fit == nil || len(fit) > garminMaxPoints {
		t.Errorf("300 km: %d points", len(fit))
	}
	// 1,500 km can't be one course.
	far := []garminPoint{{Lat: 30, Lng: -76}, {Lat: 43.5, Lng: -76}}
	if coursePoints(far) != nil {
		t.Error("too long for a course")
	}
}

func TestGPXLimits(t *testing.T) {
	track := "<trkpt lat='38' lon='-76'><ele>NaN</ele></trkpt><trkpt lat='39' lon='-76'/>"
	if _, err := gpxPoints([]byte(strings.Repeat("<g>", 100) + track + strings.Repeat("</g>", 100))); err == nil {
		t.Error("excessive nesting accepted")
	}
	if pts, err := gpxPoints([]byte("<gpx>" + track + "</gpx>")); err != nil || len(pts) != 2 || pts[0].Ele != nil {
		t.Error("invalid elevation not dropped")
	}
}
