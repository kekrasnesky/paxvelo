package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Send to Garmin: a signed-in member puts a ride's route on their Garmin as
// a course (Garmin Connect Developer Program, Courses API), and Garmin
// Connect syncs it to their bike computer or watch. The button is on the
// ride page's Route section and the My Membership card, for a route that
// shows (RideOcc.RouteGPX): the course is made from the same GPX file the
// GPX button serves (routegpx.go), so it follows the road, not the ride
// page's thinned line.
//
// Connecting is Garmin's OAuth 2.0 with PKCE (their "OAuth2.0 PKCE
// Specification"): the president saves the app's Client ID and Secret on
// Security → Connections, and adds the redirect address shown there to the
// app. The member approves on connect.garmin.com, ticking Courses; the
// code comes back to /my-routes/garmin/back. Access tokens last a day and
// are refreshed with the refresh token (which Garmin replaces each time);
// Disconnect on My routes deletes the registration at Garmin, as Garmin
// requires. Nothing is read from their Garmin: the site only writes courses.

var (
	garminAuthURL  = "https://connect.garmin.com/oauth2Confirm"
	garminTokenURL = "https://connectapi.garmin.com/di-oauth2-service/oauth/token"
	garminAPI      = "https://apis.garmin.com"
)

const (
	garminGap       = 100.0  // meters: the most apart a course's points may be
	garminMaxPoints = 10_000 // about the most points a course may have
	garminSentKept  = 20     // the latest sends a member's record keeps
)

var errGarminOff = errors.New("garmin refused the connection")

// GarminApp is the Garmin Connect Developer Program app, typed on Connections.
type GarminApp struct {
	ClientID string    `json:"client_id,omitempty"`
	Secret   string    `json:"secret,omitempty"`
	By       string    `json:"by,omitempty"`
	At       time.Time `json:"at,omitzero"`
}

// GarminMember is a member's connected Garmin account.
type GarminMember struct {
	Member    int          `json:"member"`
	User      string       `json:"user,omitempty"` // their Garmin API user ID
	Access    string       `json:"access"`
	Refresh   string       `json:"refresh"`
	Expires   time.Time    `json:"expires"`
	Connected time.Time    `json:"connected"`
	NoCourses bool         `json:"no_courses,omitempty"` // Courses wasn't ticked on Garmin's page
	Broken    bool         `json:"broken,omitempty"`     // Garmin refused the tokens
	Sent      []GarminSent `json:"sent,omitempty"`       // the latest courses sent, newest last
}

// GarminSent is a course the site put on a member's Garmin, so sending the
// same ride again replaces it instead of adding a second.
type GarminSent struct {
	Ride   string    `json:"ride"`  // the ride occurrence's key
	Route  string    `json:"route"` // the route it was made from
	Course int64     `json:"course"`
	At     time.Time `json:"at"`
}

// ---- Store ----

func (s *Store) GarminApp() GarminApp {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.GarminApp
}

func (s *Store) SetGarminApp(p GarminApp) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.GarminApp = p
	return s.save()
}

// GarminMember is a member's connection, if they have one.
func (s *Store) GarminMember(member int) (GarminMember, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.d.GarminMembers {
		if l.Member == member {
			l.Sent = slices.Clone(l.Sent)
			return l, true
		}
	}
	return GarminMember{}, false
}

// GarminCount is how many members are connected, for Connections.
func (s *Store) GarminCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.d.GarminMembers)
}

// SetGarminMember adds or replaces a member's connection.
func (s *Store) SetGarminMember(l GarminMember) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(l.Sent) > garminSentKept {
		l.Sent = l.Sent[len(l.Sent)-garminSentKept:]
	}
	for i := range s.d.GarminMembers {
		if s.d.GarminMembers[i].Member == l.Member {
			s.d.GarminMembers[i] = l
			return s.save()
		}
	}
	s.d.GarminMembers = append(s.d.GarminMembers, l)
	return s.save()
}

// DropGarminMember ends a member's connection.
func (s *Store) DropGarminMember(member int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropGarmin([]int{member})
	return s.save()
}

// dropGarmin forgets the connections of members (deleted ones too). Callers
// hold s.mu.
func (s *Store) dropGarmin(ids []int) {
	s.d.GarminMembers = slices.DeleteFunc(s.d.GarminMembers, func(l GarminMember) bool { return slices.Contains(ids, l.Member) })
}

// ---- Garmin ----

// garminOn says the president has saved the app.
func (a *App) garminOn() bool {
	p := a.store.GarminApp()
	return p.ClientID != "" && p.Secret != ""
}

func (a *App) garminRedirect() string {
	return strings.TrimRight(a.cfg.SiteURL, "/") + "/my-routes/garmin/back"
}

type garminTokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
}

// garminTokenPost asks Garmin's token endpoint for tokens (a code, or a
// refresh), with the app's ID and secret.
func (a *App) garminTokenPost(ctx context.Context, form url.Values) (garminTokens, int, error) {
	p := a.store.GarminApp()
	form.Set("client_id", p.ClientID)
	form.Set("client_secret", p.Secret)
	var t garminTokens
	req, err := http.NewRequestWithContext(ctx, "POST", garminTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return t, 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return t, 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return t, res.StatusCode, fmt.Errorf("garmin answered %s", res.Status)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&t); err != nil {
		return t, res.StatusCode, err
	}
	if t.AccessToken == "" {
		return t, res.StatusCode, errors.New("garmin sent no token")
	}
	return t, res.StatusCode, nil
}

// take keeps new tokens. Garmin asks for a refresh 600 s or more before the
// access token runs out.
func (l *GarminMember) take(t garminTokens, now time.Time) {
	l.Access = t.AccessToken
	if t.RefreshToken != "" {
		l.Refresh = t.RefreshToken
	}
	if t.ExpiresIn <= 0 {
		t.ExpiresIn = 86400
	}
	l.Expires = now.Add(time.Duration(t.ExpiresIn)*time.Second - 10*time.Minute).UTC()
	l.Broken = false
}

// garminAccess is a working access token for a member, refreshed when it's
// about to run out. A refused refresh marks the connection to reconnect.
func (a *App) garminAccess(ctx context.Context, l *GarminMember) (string, error) {
	if l.Broken {
		return "", errGarminOff
	}
	if time.Now().Before(l.Expires) {
		return l.Access, nil
	}
	t, code, err := a.garminTokenPost(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {l.Refresh}})
	if err != nil {
		if code == http.StatusBadRequest || code == http.StatusUnauthorized {
			l.Broken = true
			a.store.SetGarminMember(*l)
			return "", errGarminOff
		}
		return "", err
	}
	l.take(t, time.Now())
	if err := a.store.SetGarminMember(*l); err != nil {
		return "", err
	}
	return l.Access, nil
}

// garminDo calls Garmin's API as a member: JSON in and out. It answers the
// status code, and an error for anything but 2xx.
func garminDo(ctx context.Context, token, method, path string, body, out any) (int, error) {
	var in io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		in = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, garminAPI+path, in)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return res.StatusCode, fmt.Errorf("garmin answered %s: %s", res.Status, strings.TrimSpace(string(msg)))
	}
	if out == nil {
		return res.StatusCode, nil
	}
	return res.StatusCode, json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
}

// garminCanCourse asks Garmin whether the member ticked Courses.
func garminCanCourse(ctx context.Context, token string) bool {
	var raw json.RawMessage
	if _, err := garminDo(ctx, token, "GET", "/wellness-api/rest/user/permissions", nil, &raw); err != nil {
		log.Printf("garmin: permissions: %v", err)
		return true // unknown: let the send find out
	}
	return bytes.Contains(raw, []byte(`"COURSE_IMPORT"`))
}

// ---- Courses ----

// garminCourse is the Courses API's course.
type garminCourse struct {
	Name             string        `json:"courseName"`
	Description      string        `json:"description,omitempty"`
	Distance         float64       `json:"distance"`      // meters
	ElevationGain    float64       `json:"elevationGain"` // meters
	ElevationLoss    float64       `json:"elevationLoss"`
	Points           []garminPoint `json:"geoPoints"`
	ActivityType     string        `json:"activityType"`
	CoordinateSystem string        `json:"coordinateSystem"`
}

type garminPoint struct {
	Lat float64  `json:"latitude"`
	Lng float64  `json:"longitude"`
	Ele *float64 `json:"elevation,omitempty"`
}

// gpxPoints reads a GPX file's track points (or route points, when it has
// no track), with their elevation when it has one.
func gpxPoints(b []byte) ([]garminPoint, error) {
	dec := xml.NewDecoder(bytes.NewReader(b))
	var trk, rte []garminPoint
	var cur *garminPoint
	var inEle bool
	depth := 0
	var list *[]garminPoint
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth > 64 {
				return nil, fmt.Errorf("GPX nesting exceeds 64 levels")
			}
			switch t.Name.Local {
			case "trkpt", "rtept":
				var p garminPoint
				var okLat, okLng bool
				for _, at := range t.Attr {
					v, err := strconv.ParseFloat(strings.TrimSpace(at.Value), 64)
					switch {
					case err != nil:
					case at.Name.Local == "lat" && v >= -90 && v <= 90:
						p.Lat, okLat = v, true
					case at.Name.Local == "lon" && v >= -180 && v <= 180:
						p.Lng, okLng = v, true
					}
				}
				if okLat && okLng {
					cur, list = &p, &trk
					if t.Name.Local == "rtept" {
						list = &rte
					}
				}
			case "ele":
				inEle = cur != nil
			}
		case xml.CharData:
			if inEle && cur != nil {
				if v, err := strconv.ParseFloat(strings.TrimSpace(string(t)), 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
					cur.Ele = &v
				}
			}
		case xml.EndElement:
			depth--
			switch t.Name.Local {
			case "ele":
				inEle = false
			case "trkpt", "rtept":
				if cur != nil {
					*list = append(*list, *cur)
					cur = nil
				}
			}
		}
	}
	if len(trk) >= 2 {
		return trk, nil
	}
	if len(rte) >= 2 {
		return rte, nil
	}
	return nil, errors.New("no points in the GPX file")
}

// meters is the distance between two points (haversine).
func meters(a, b garminPoint) float64 {
	const r = 6371008.8
	la1, la2 := a.Lat*math.Pi/180, b.Lat*math.Pi/180
	dla, dlo := la2-la1, (b.Lng-a.Lng)*math.Pi/180
	h := math.Sin(dla/2)*math.Sin(dla/2) + math.Cos(la1)*math.Cos(la2)*math.Sin(dlo/2)*math.Sin(dlo/2)
	return 2 * r * math.Asin(math.Min(1, math.Sqrt(h)))
}

// coursePoints fits a route's points to a course: points closer than
// `step` to the last one kept are dropped (a GPX file has one every few
// meters), then gaps over garminGap are filled in a straight line. Wider
// steps are tried until it fits in garminMaxPoints; nil when it never does.
func coursePoints(pts []garminPoint) []garminPoint {
	for _, step := range []float64{15, 25, 40, 60, 90} {
		var out []garminPoint
		last := pts[0]
		out = append(out, last)
		for i, p := range pts[1:] {
			d := meters(last, p)
			if d < step && i < len(pts)-2 { // always keep the finish
				continue
			}
			if n := int(math.Ceil(d / garminGap)); n > 1 {
				for k := 1; k < n; k++ {
					f := float64(k) / float64(n)
					q := garminPoint{Lat: last.Lat + (p.Lat-last.Lat)*f, Lng: last.Lng + (p.Lng-last.Lng)*f}
					if last.Ele != nil && p.Ele != nil {
						e := *last.Ele + (*p.Ele-*last.Ele)*f
						q.Ele = &e
					}
					out = append(out, q)
				}
			}
			out = append(out, p)
			last = p
			if len(out) > garminMaxPoints {
				break
			}
		}
		if len(out) <= garminMaxPoints {
			return out
		}
	}
	return nil
}

// courseFor makes a ride's course from its route's GPX file.
func courseFor(o RideOcc, gpx []byte, site string) (garminCourse, error) {
	pts, err := gpxPoints(gpx)
	if err != nil {
		return garminCourse{}, err
	}
	pts = coursePoints(pts)
	if pts == nil {
		return garminCourse{}, errGarminLong
	}
	c := garminCourse{Points: pts, CoordinateSystem: "WGS84", ActivityType: "ROAD_CYCLING",
		Description: strings.TrimRight(site, "/") + "/calendar/ride/" + url.PathEscape(o.Key)}
	if b := o.BikeType(); b != nil {
		switch b.Key {
		case "gravel":
			c.ActivityType = "GRAVEL_CYCLING"
		case "mtb":
			c.ActivityType = "MOUNTAIN_BIKING"
		}
	}
	name := o.Name
	if t, err := time.Parse(time.DateOnly, o.Date); err == nil {
		name += " · " + t.Format("Mon Jan 2")
	}
	if r := []rune(name); len(r) > 100 {
		name = string(r[:100])
	}
	c.Name = name
	for i := 1; i < len(pts); i++ {
		c.Distance += meters(pts[i-1], pts[i])
		if pts[i-1].Ele != nil && pts[i].Ele != nil {
			if d := *pts[i].Ele - *pts[i-1].Ele; d > 0 {
				c.ElevationGain += d
			} else {
				c.ElevationLoss -= d
			}
		}
	}
	if o.Route != nil && o.Route.Elevation > 0 { // the route site's own figure
		c.ElevationGain = o.Route.Elevation
	}
	c.Distance = math.Round(c.Distance)
	c.ElevationGain, c.ElevationLoss = math.Round(c.ElevationGain), math.Round(c.ElevationLoss)
	return c, nil
}

var errGarminLong = errors.New("route too long for a Garmin course")

// sendToGarmin puts a ride's route on a connected member's Garmin. It
// answers a calFlash or calError code; "connect" means the member has to
// connect (again) first.
func (a *App) sendToGarmin(ctx context.Context, l GarminMember, key string) string {
	o, ok := a.store.Ride(key)
	if !ok {
		return "noride"
	}
	route := o.routeIDOf()
	if o.RouteGPX() == "" {
		return "garmin-route"
	}
	gpx, err := a.cachedGPX(ctx, route)
	if err != nil {
		log.Printf("garmin: gpx %s: %v", route, err)
		return "garmin-gpx"
	}
	c, err := courseFor(o, gpx, a.cfg.SiteURL)
	if err == errGarminLong {
		return "garmin-long"
	}
	if err != nil {
		log.Printf("garmin: course from %s: %v", route, err)
		return "garmin-gpx"
	}
	token, err := a.garminAccess(ctx, &l)
	if err == errGarminOff {
		return "connect"
	}
	if err != nil {
		log.Printf("garmin: member %d's token: %v", l.Member, err)
		return "garmin-failed"
	}
	// The same ride sent before: its old course goes, so there's one.
	keep := l.Sent[:0]
	for _, s := range l.Sent {
		if s.Ride == key {
			if code, err := garminDo(ctx, token, "DELETE", "/training-api/courses/v1/course/"+strconv.FormatInt(s.Course, 10), nil, nil); err != nil && code != http.StatusNotFound {
				log.Printf("garmin: member %d, removing course %d: %v", l.Member, s.Course, err)
			}
			continue
		}
		keep = append(keep, s)
	}
	l.Sent = keep
	var out struct {
		CourseID json.Number `json:"courseId"`
	}
	code, err := garminDo(ctx, token, "POST", "/training-api/courses/v1/course", c, &out)
	switch {
	case code == http.StatusUnauthorized:
		l.Broken = true
		a.store.SetGarminMember(l)
		return "connect"
	case code == http.StatusForbidden:
		l.NoCourses = true
		a.store.SetGarminMember(l)
		return "connect"
	case err != nil:
		log.Printf("garmin: member %d, ride %s: %v", l.Member, key, err)
		a.store.SetGarminMember(l)
		return "garmin-failed"
	}
	id, _ := out.CourseID.Int64()
	l.NoCourses = false
	l.Sent = append(l.Sent, GarminSent{Ride: key, Route: route, Course: id, At: time.Now().UTC()})
	if err := a.store.SetGarminMember(l); err != nil {
		log.Printf("garmin: member %d: %v", l.Member, err)
	}
	log.Printf("garmin: member %d sent ride %s (%d points)", l.Member, key, len(c.Points))
	return "garmin"
}

// cachedGPX is a route's GPX file, from the GPX button's cache or the
// route's site.
func (a *App) cachedGPX(ctx context.Context, id string) ([]byte, error) {
	gpxCache.Lock()
	f, ok := gpxCache.m[id]
	gpxCache.Unlock()
	if ok && time.Since(f.at) < 24*time.Hour {
		return f.body, nil
	}
	body, err := a.fetchGPX(ctx, id)
	if err != nil {
		return nil, err
	}
	gpxCache.Lock()
	if len(gpxCache.m) >= 100 {
		clear(gpxCache.m)
	}
	gpxCache.m[id] = gpxFile{body, time.Now()}
	gpxCache.Unlock()
	return body, nil
}

// ---- Pages ----

// wantsJSON says the request came from site.js's Send to Garmin.
func wantsJSON(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "application/json")
}

// garminAnswer answers Send to Garmin: JSON for site.js ({"go"} to go to
// another page, else {"msg"} with "err" for a problem), or a redirect.
func garminAnswer(w http.ResponseWriter, r *http.Request, to, code string) {
	if wantsJSON(r) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		v := map[string]any{}
		switch {
		case to != "":
			v["go"] = to
		case calFlash[code] != "":
			v["msg"] = calFlash[code]
		default:
			v["msg"], v["err"] = or(calError[code], calError["garmin-failed"]), true
		}
		json.NewEncoder(w).Encode(v)
		return
	}
	if to == "" {
		q := "ok=" + code
		if calFlash[code] == "" {
			q = "err=" + code
		}
		to = "/calendar/ride/" + url.PathEscape(r.PathValue("key")) + "?" + q + "#route"
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// sendGarmin is a ride's Send to Garmin button: signed in and connected, it
// sends the course; otherwise it goes on to Sign in, or to Garmin to
// connect, and the course goes once they're back.
func (a *App) sendGarmin(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	m, ok := a.signedIn(r)
	switch {
	case !a.garminOn():
		garminAnswer(w, r, "", "garmin-failed")
		return
	case !ok:
		garminAnswer(w, r, "/signin?next="+url.QueryEscape("/calendar/ride/"+key), "")
		return
	}
	l, ok := a.store.GarminMember(m.ID)
	if !ok || l.Broken || l.NoCourses {
		garminAnswer(w, r, a.garminStart(w, m, key), "")
		return
	}
	if !a.limit.Allow(fmt.Sprintf("garmin:%d", m.ID), 30, time.Hour) {
		garminAnswer(w, r, "", "garmin-limit")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	code := a.sendToGarmin(ctx, l, key)
	if code == "connect" {
		garminAnswer(w, r, a.garminStart(w, m, key), "")
		return
	}
	garminAnswer(w, r, "", code)
}

// garminWaiting holds each Connect until Garmin answers: whose it is, PKCE's
// code verifier and the ride to send, by the state Garmin sends back. Kept
// here, not in a cookie, because a phone often comes back in another browser
// (the home screen app goes to Garmin Connect, which answers in Safari). Ten
// minutes; a restart loses them, and they Connect again.
var garminWaiting = struct {
	sync.Mutex
	m map[string]garminConnect
}{m: map[string]garminConnect{}}

type garminConnect struct {
	Member         int
	Verifier, Ride string
	Until          time.Time
}

// garminStart keeps a Connect for Garmin's answer, and answers Garmin's page
// to send them to.
func (a *App) garminStart(w http.ResponseWriter, m Member, ride string) string {
	p := a.store.GarminApp()
	state, verifier := randHex(16), randHex(32) // 64 characters, within PKCE's 43–128
	sum := sha256.Sum256([]byte(verifier))
	now := time.Now()
	garminWaiting.Lock()
	for k, c := range garminWaiting.m {
		if now.After(c.Until) {
			delete(garminWaiting.m, k)
		}
	}
	garminWaiting.m[state] = garminConnect{m.ID, verifier, ride, now.Add(10 * time.Minute)}
	garminWaiting.Unlock()
	q := url.Values{"response_type": {"code"}, "client_id": {p.ClientID}, "redirect_uri": {a.garminRedirect()}, "state": {state},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}
	return garminAuthURL + "?" + q.Encode()
}

// connectGarmin is My routes' Connect Garmin button.
func (a *App) connectGarmin(w http.ResponseWriter, r *http.Request) {
	m, ok := a.signedIn(r)
	switch {
	case !sameOrigin(r):
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	case !ok:
		http.Redirect(w, r, "/signin?next=/my-routes", http.StatusSeeOther)
		return
	case !a.garminOn():
		http.Redirect(w, r, "/my-routes", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, a.garminStart(w, m, ""), http.StatusSeeOther)
}

// garminBack is where Garmin sends the member back: the code becomes their
// tokens, and a ride they were sending goes to their Garmin.
func (a *App) garminBack(w http.ResponseWriter, r *http.Request) {
	m, ok := a.signedIn(r)
	if !ok {
		http.Redirect(w, r, "/signin?next=/my-routes", http.StatusSeeOther)
		return
	}
	q := r.URL.Query()
	garminWaiting.Lock()
	c, waiting := garminWaiting.m[q.Get("state")]
	garminWaiting.Unlock()
	ride, verifier := c.Ride, c.Verifier
	fail := func(code string) {
		if ride != "" {
			http.Redirect(w, r, "/calendar/ride/"+url.PathEscape(ride)+"?err="+code+"#route", http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, "/my-routes?err="+code, http.StatusSeeOther)
	}
	code := q.Get("code")
	switch {
	case !waiting || time.Now().After(c.Until) || c.Member != m.ID:
		// Only an answer to this member's own Connect, in the last 10
		// minutes, signed in as them wherever it lands.
		log.Printf("garmin: an answer for member %d matches no Connect of theirs (known: %v, theirs: %v)", m.ID, waiting, c.Member == m.ID)
		ride = ""
		fail("garmin-failed")
		return
	case q.Get("error") != "" || code == "":
		fail("garmin-no")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	t, _, err := a.garminTokenPost(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"code_verifier": {verifier}, "redirect_uri": {a.garminRedirect()}})
	l, had := a.store.GarminMember(m.ID)
	again := err != nil
	if again {
		// The same answer can arrive twice (a phone app or browser loading it
		// again): Garmin's code works once, so the second finds it used. When
		// the first has just connected them, that's a success, not a failure.
		if !had || l.Broken || time.Since(l.Connected) > time.Minute {
			log.Printf("garmin: connecting member %d: %v", m.ID, err)
			fail("garmin-failed")
			return
		}
	} else {
		l.Member, l.Connected, l.NoCourses = m.ID, time.Now().UTC(), false
		l.take(t, time.Now())
		var id struct {
			UserID string `json:"userId"`
		}
		if _, err := garminDo(ctx, l.Access, "GET", "/wellness-api/rest/user/id", nil, &id); err == nil {
			l.User = id.UserID
		}
		l.NoCourses = !garminCanCourse(ctx, l.Access)
		if err := a.store.SetGarminMember(l); err != nil {
			fail("garmin-failed")
			return
		}
		log.Printf("garmin: member %d connected Garmin", m.ID)
	}
	switch {
	case ride == "":
		http.Redirect(w, r, "/my-routes?ok=garmin", http.StatusSeeOther)
	case again: // the first answer already sent the ride
		http.Redirect(w, r, "/calendar/ride/"+url.PathEscape(ride)+"?ok=garmin#route", http.StatusSeeOther)
	case l.NoCourses:
		fail("garmin-perm")
	default:
		res := a.sendToGarmin(ctx, l, ride)
		if res == "connect" {
			res = "garmin-perm"
		}
		q := "ok=" + res
		if calFlash[res] == "" {
			q = "err=" + res
		}
		http.Redirect(w, r, "/calendar/ride/"+url.PathEscape(ride)+"?"+q+"#route", http.StatusSeeOther)
	}
}

// disconnectGarmin ends a member's connection, and deletes their
// registration at Garmin, which Garmin asks of a Disconnect button.
func (a *App) disconnectGarmin(w http.ResponseWriter, r *http.Request) {
	m, ok := a.signedIn(r)
	switch {
	case !sameOrigin(r):
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	case !ok:
		http.Redirect(w, r, "/signin?next=/my-routes", http.StatusSeeOther)
		return
	}
	if l, ok := a.store.GarminMember(m.ID); ok {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		if token, err := a.garminAccess(ctx, &l); err == nil {
			if _, err := garminDo(ctx, token, "DELETE", "/wellness-api/rest/user/registration", nil, nil); err != nil {
				log.Printf("garmin: deleting member %d's registration: %v", m.ID, err)
			}
		}
		cancel()
	}
	a.store.DropGarminMember(m.ID)
	http.Redirect(w, r, "/my-routes?ok=garmin-off", http.StatusSeeOther)
}

// saveGarminApp saves the app on Connections. A blank secret keeps the one
// there.
func (a *App) saveGarminApp(w http.ResponseWriter, r *http.Request) {
	const to = connectionsPage
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	p := GarminApp{}
	if r.FormValue("remove") == "" {
		p.ClientID = strings.TrimSpace(r.FormValue("client_id"))
		p.Secret = or(strings.TrimSpace(r.FormValue("secret")), a.store.GarminApp().Secret)
		if p.ClientID == "" || p.Secret == "" {
			back(w, r, to+"?err=garmin-app#garmin")
			return
		}
		p.By, _ = a.adminName(r)
		p.At = time.Now()
	}
	if err := a.store.SetGarminApp(p); err != nil {
		back(w, r, to+"?err=save#garmin")
		return
	}
	back(w, r, to+"?ok=garmin-app#garmin")
}

// garminAdminView is the Garmin card on Connections.
type garminAdminView struct {
	Set              bool
	AppID, AppSecret string
	By               string
	At               time.Time
	Redirect         string
	Members          int
}

func (a *App) garminAdminView() *garminAdminView {
	p := a.store.GarminApp()
	return &garminAdminView{Set: p.ClientID != "" && p.Secret != "", AppID: p.ClientID, AppSecret: maskKey(p.Secret),
		By: p.By, At: p.At, Redirect: a.garminRedirect(), Members: a.store.GarminCount()}
}
