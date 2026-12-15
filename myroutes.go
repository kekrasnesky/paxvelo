package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// My routes: a signed-in member's own shelf of Strava and Ride with GPS
// routes (signin.go). They paste a route link on /my-routes, or just use one on
// a ride (Add to the Calendar, or the Route box when leading), and it stays
// on their shelf. The ride forms' Route box has a picker (site.js, fed by
// /my-routes/pick) showing their routes, most recently used first, each with its shape (routeshape.go), name, distance and climbing.
// The routes' details live with every other route in Store.Routes and are
// read again with the calendar's (rideRouteIDs).

const maxSavedRoutes = 200 // a member's; the least recently used goes first

// SavedRoute is one route on a member's shelf.
type SavedRoute struct {
	Member int       `json:"member"`
	Route  string    `json:"route"` // a Route ID: Strava's number, or rwgps-…
	Added  time.Time `json:"added"`
	Used   time.Time `json:"used,omitzero"`    // last put on a ride
	From   string    `json:"from,omitempty"`   // "rwgps": came in from their connected account (rwgpsconnect.go)
	Hidden bool      `json:"hidden,omitempty"` // an imported route they removed: it stays removed
}

const fromRWGPS = "rwgps"

// last is when it was last added or used, for "most recent first".
func (s SavedRoute) last() time.Time {
	if s.Used.After(s.Added) {
		return s.Used
	}
	return s.Added
}

// ---- Store ----

// SaveRoute puts a route on a member's shelf, or, when used is set, marks it
// used now (adding it if it isn't there).
func (s *Store) SaveRoute(member int, id string, used bool) error {
	if member == 0 || id == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	for i := range s.d.SavedRoutes {
		if sr := &s.d.SavedRoutes[i]; sr.Member == member && sr.Route == id {
			if !used && !sr.Hidden {
				return nil
			}
			sr.Hidden = false // added again by hand, or used
			if used {
				sr.Used = now
			}
			return s.save()
		}
	}
	sr := SavedRoute{Member: member, Route: id, Added: now}
	if used {
		sr.Used = now
	}
	s.d.SavedRoutes = append(s.d.SavedRoutes, sr)
	var mine []int
	for i, x := range s.d.SavedRoutes {
		if x.Member == member && !x.Hidden {
			mine = append(mine, i)
		}
	}
	if len(mine) > maxSavedRoutes {
		oldest := mine[0]
		for _, i := range mine {
			if s.d.SavedRoutes[i].last().Before(s.d.SavedRoutes[oldest].last()) {
				oldest = i
			}
		}
		s.d.SavedRoutes = append(s.d.SavedRoutes[:oldest], s.d.SavedRoutes[oldest+1:]...)
	}
	return s.save()
}

// Older uploads have no recorded owner. Only allow edits when there is
// one unambiguous shelf. New uploads record their uploader explicitly.
// Caller holds s.mu and has checked the member's shelf.
func (s *Store) canRenameGPX(member int, rt *Route) bool {
	if member == 0 || rt == nil || !isGPX(rt.ID) {
		return false
	}
	if rt.Uploader != 0 {
		return rt.Uploader == member
	}
	for _, sr := range s.d.SavedRoutes {
		if sr.Member != member && sr.Route == rt.ID {
			return false
		}
	}
	return true
}

// RemoveSavedRoute takes a route off a member's shelf.
func (s *Store) RemoveSavedRoute(member int, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, sr := range s.d.SavedRoutes {
		if sr.Member == member && sr.Route == id {
			if sr.From == fromRWGPS { // or the next import brings it back
				s.d.SavedRoutes[i].Hidden = true
			} else {
				s.d.SavedRoutes = append(s.d.SavedRoutes[:i], s.d.SavedRoutes[i+1:]...)
			}
			return s.save()
		}
	}
	return nil
}

// SavedRoutes is a member's shelf, most recently used or added first, with
// what the site knows of each route.
func (s *Store) SavedRoutes(member int) []routeChoice {
	s.mu.Lock()
	defer s.mu.Unlock()
	var mine []SavedRoute
	for _, sr := range s.d.SavedRoutes {
		if sr.Member == member && !sr.Hidden {
			mine = append(mine, sr)
		}
	}
	sort.SliceStable(mine, func(i, j int) bool { return mine[i].last().After(mine[j].last()) })
	out := make([]routeChoice, 0, len(mine))
	for _, sr := range mine {
		r := Route{ID: sr.Route}
		if k := s.d.Routes[sr.Route]; k != nil {
			r = *k
		}
		c := choiceOf(r)
		c.CanRename = s.canRenameGPX(member, s.d.Routes[sr.Route])
		out = append(out, c)
	}
	return out
}

// savedRouteIDs are every member's saved routes, to read with the
// calendar's.
func (s *Store) savedRouteIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, sr := range s.d.SavedRoutes {
		if !sr.Hidden {
			out = append(out, sr.Route)
		}
	}
	return out
}

// ---- Showing a route to pick ----

// routeChoice is one route on My routes or in the picker.
type routeChoice struct {
	CanRename bool    `json:"-"`
	ID        string  `json:"-"`
	URL       string  `json:"url"`
	Name      string  `json:"name"`
	Stats     string  `json:"stats,omitempty"` // "21 mi · 400 ft"
	Site      string  `json:"site"`
	Problem   string  `json:"-"`           // why it can't show on a ride, on My routes
	Path      string  `json:"d,omitempty"` // its shape (routeshape.go)
	SX        float64 `json:"x,omitempty"`
	SY        float64 `json:"y,omitempty"`
}

func choiceOf(r Route) routeChoice {
	c := routeChoice{ID: r.ID, URL: routeURL(r.ID), Name: r.Name, Site: routeSite(r.ID)}
	switch {
	case r.Private:
		c.Problem = "Private on " + c.Site
	case r.Missing:
		c.Problem = "Not found on " + c.Site
	case r.Shown():
		c.Stats = r.Miles() + " · " + r.Feet()
		if r.Line != "" {
			c.Path, c.SX, c.SY, _ = shapePath(r.Line)
		}
	}
	if c.Name == "" {
		c.Name = c.Site + " route " + routeNumber(r.ID)
	}
	return c
}

// routeNumber is the route's number on its site.
func routeNumber(id string) string {
	if isRWGPS(id) {
		_, n, _ := rwgpsParts(id)
		return n
	}
	return id
}

// Shape is the route drawn small, like on ride cards.
func (c routeChoice) Shape() template.HTML {
	if c.Path == "" {
		return ""
	}
	return template.HTML(fmt.Sprintf(`<svg class="rc-shape" viewBox="0 0 64 64" aria-hidden="true"><path d="%s"/><circle cx="%.1f" cy="%.1f" r="3.4"/></svg>`, template.HTMLEscapeString(c.Path), c.SX, c.SY))
}

// ---- Pages ----

type myRoutesData struct {
	ChangedID string
	Name      string
	RWGPSOn   bool          // the club's Ride with GPS app is set up: Connect shows
	RWGPS     *RWGPSMember  // their connection
	GarminOn  bool          // the club's Garmin app is set up (garmin.go)
	Garmin    *GarminMember // their Garmin connection
	Flash     string
	Error     string
	Routes    []routeChoice
	Link      string // the box, typed again after a problem
	Message   string
	Added     bool
	Removed   bool
	Back      string // the form that sent them here (the Route box's My routes link), to go back to
}

// myRoutesBack is the page My routes was opened from, when it's one of
// this site's, so it can link back; "" otherwise.
func myRoutesBack(r *http.Request) string { return safeNext(r.FormValue("back")) }

// BackName names the page Back goes to.
func (d myRoutesData) BackName() string {
	switch {
	case strings.HasPrefix(d.Back, "/calendar/new"):
		return "Add to the Calendar"
	case strings.HasPrefix(d.Back, "/calendar/ride/"):
		return "Back to the ride"
	case d.Back == "/membership":
		return "My Membership"
	}
	return "Back"
}

func (d myRoutesData) UseRoute(id string) string {
	if strings.HasPrefix(d.Back, "/calendar/new") || strings.HasPrefix(d.Back, "/calendar/ride/") {
		return formWithRoute(d.Back, id)
	}
	return ""
}

// myRoutesHere is My routes' own address, keeping where it was opened from.
func myRoutesHere(back, ok string) string {
	q := url.Values{}
	if ok != "" {
		q.Set("ok", ok)
	}
	if back != "" {
		q.Set("back", back)
	}
	if len(q) == 0 {
		return "/my-routes"
	}
	return "/my-routes?" + q.Encode()
}

// formWithRoute is a form's address with a route to put in its Route box.
func formWithRoute(back, id string) string {
	sep := "?"
	if strings.Contains(back, "?") {
		sep = "&"
	}
	return back + sep + "route=" + url.QueryEscape(routeURL(id))
}

// myRoutesPage is /my-routes: a member's saved routes, with a box to add one.
func (a *App) myRoutesPage(w http.ResponseWriter, r *http.Request) {
	m, ok := a.signedIn(r)
	if !ok {
		next := "/my-routes"
		if back := myRoutesBack(r); back != "" {
			next = url.QueryEscape(myRoutesHere(back, ""))
		}
		http.Redirect(w, r, "/signin?next="+next, http.StatusSeeOther)
		return
	}
	q := r.URL.Query()
	d := myRoutesData{Name: m.Name, Added: q.Get("ok") == "added", Removed: q.Get("ok") == "removed",
		Flash: myRoutesFlash[q.Get("ok")], Error: myRoutesError[q.Get("err")], Back: myRoutesBack(r)}
	a.rwgpsView(&d, m)
	d.Routes = a.store.SavedRoutes(m.ID)
	a.renderMyRoutes(w, http.StatusOK, d)
}

var myRoutesFlash = map[string]string{
	"rwgps":      "Ride with GPS connected. Your public routes are coming in.",
	"rwgps-off":  "Ride with GPS disconnected.",
	"garmin":     "Garmin connected.",
	"garmin-off": "Garmin disconnected.",
	"renamed":    "Route renamed.",
}

var myRoutesError = map[string]string{
	"rwgps-no":      "Not connected.",
	"rwgps-failed":  "Ride with GPS didn’t connect. Try again.",
	"garmin-no":     "Not connected to Garmin.",
	"garmin-failed": "Garmin didn’t connect. Try again.",
}

// rwgpsView adds the member's Ride with GPS connection, and reads their
// routes again in the background when it's been a while.
func (a *App) rwgpsView(d *myRoutesData, m Member) {
	id, _ := a.rwgpsOAuth()
	d.RWGPSOn = id != ""
	if d.GarminOn = a.garminOn(); d.GarminOn {
		if l, ok := a.store.GarminMember(m.ID); ok {
			d.Garmin = &l
		}
	}
	if l, ok := a.store.RWGPSMember(m.ID); ok {
		d.RWGPS = &l
		if !l.Broken && time.Since(l.Read) > rwgpsResync {
			a.syncRWGPSSoon(l)
		}
	}
}

func (a *App) renderMyRoutes(w http.ResponseWriter, status int, d myRoutesData) {
	a.site.render(w, status, "myroutes", "/my-routes", "My routes — "+siteName, d)
}

// addMyRoute saves a pasted route link to the member's shelf, reading it
// first so its name and shape show at once.
func (a *App) addMyRoute(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	m, ok := a.signedIn(r)
	switch {
	case !sameOrigin(r):
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	case !ok:
		http.Redirect(w, r, "/signin?next=/my-routes", http.StatusSeeOther)
		return
	}
	typed := strings.TrimSpace(r.PostFormValue("route"))
	d := myRoutesData{Name: m.Name, Link: typed, Back: myRoutesBack(r)}
	a.rwgpsView(&d, m)
	id, good := parseRoute(typed)
	switch {
	case id == "" || !good:
		d.Message = routeProblem
	case !a.limit.Allow("myroutes:"+strconv.Itoa(m.ID), 60, time.Hour):
		d.Message = "Too many routes added. Try again in an hour."
	default:
		a.readRouteNow(id)
		if rt := a.store.route(id); rt != nil && (rt.Private || rt.Missing) {
			d.Message = choiceOf(*rt).Problem + ". Make it public there, or paste its share link."
			break
		}
		if err := a.store.SaveRoute(m.ID, id, false); err != nil {
			d.Message = "Couldn’t save it. Try again."
			break
		}
		if d.Back != "" { // came from a ride form: back to it, with this route in its Route box
			http.Redirect(w, r, formWithRoute(d.Back, id), http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, "/my-routes?ok=added", http.StatusSeeOther)
		return
	}
	d.Routes = a.store.SavedRoutes(m.ID)
	a.renderMyRoutes(w, http.StatusBadRequest, d)
}

// removeMyRoute takes a route off the member's shelf. Rides using it keep it.
func (a *App) removeMyRoute(w http.ResponseWriter, r *http.Request) {
	m, ok := a.signedIn(r)
	switch {
	case !sameOrigin(r):
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	case !ok:
		http.Redirect(w, r, "/signin?next=/my-routes", http.StatusSeeOther)
		return
	}
	a.store.RemoveSavedRoute(m.ID, r.PostFormValue("id"))
	http.Redirect(w, r, myRoutesHere(myRoutesBack(r), "removed"), http.StatusSeeOther)
}

// routePick is the picker's list: the signed-in member's own routes, as
// JSON. The club's routes aren't in it (too many, most never ridden); they
// stay in the Route box's type-ahead list.
func (a *App) routePick(w http.ResponseWriter, r *http.Request) {
	out := struct {
		Mine []routeChoice `json:"mine"`
	}{Mine: []routeChoice{}}
	if m, ok := a.signedIn(r); ok {
		for _, c := range a.store.SavedRoutes(m.ID) {
			if c.Problem == "" {
				out.Mine = append(out.Mine, c)
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(out)
}

// readRouteNow reads a route that isn't known yet, waiting for it (up to
// 20 seconds), so My routes shows it right away.
func (a *App) readRouteNow(id string) {
	if id == "" || a.store.routeKnown(id) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if isRWGPS(id) {
		a.readRWGPS(ctx, id)
		return
	}
	if _, ok := a.store.StravaLink(); !ok || !a.stravaReady() {
		return
	}
	if get, err := a.stravaGetter(ctx); err == nil {
		a.readRoute(get, id)
	}
}

// useRoute keeps a route a signed-in member put on a ride on their shelf, as
// just used.
func (a *App) useRoute(r *http.Request, id string) {
	if id == "" {
		return
	}
	if m, ok := a.signedIn(r); ok {
		a.store.SaveRoute(m.ID, id, true)
	}
}
