package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// What the calendar learns from the club's Strava events beyond the date and
// title: the route (with its map, distance and climbing), the pace, who
// posted it, how many riders have joined, the start's map pin, and the
// ride notes.
//
// Most PaxVelo events are private to the Strava club, and some start at a
// member's house. For those the public site leaves out the ride notes, a
// start that's a street address, and its map pin. Riders signed in with
// Strava (who are club members) and admins see everything.

// StravaInfo is what Strava says about an imported ride's event.
type StravaInfo struct {
	Description string   `json:"description,omitempty"`
	Organizer   string   `json:"organizer,omitempty"` // "Patrick O."
	OrganizerID int64    `json:"organizer_id,omitempty"`
	Pace        int      `json:"pace,omitempty"`  // Strava's skill level: 1 casual, 2 tempo, 4 hammerfest
	Going       int      `json:"going,omitempty"` // riders who joined the event on Strava
	Names       []string `json:"names,omitempty"` // their short names, only to count someone who also joined once (AllGoing); never shown
	Lat         float64  `json:"lat,omitempty"`
	Lng         float64  `json:"lng,omitempty"`
	Private     bool     `json:"private,omitempty"` // only club members can see the event on Strava
	RouteID     string   `json:"route_id,omitempty"`
}

// Route is a Strava route the club rides.
type Route struct {
	Uploader   int       `json:"uploader,omitempty"` // GPX uploads only
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Distance   float64   `json:"distance"`       // meters
	Elevation  float64   `json:"elevation"`      // meters climbed
	MovingTime int       `json:"moving_time"`    // Strava's estimate, in seconds
	Map        string    `json:"map,omitempty"`  // a picture of the route on a map
	Line       string    `json:"line,omitempty"` // the route's line, encoded like Strava sends it, for its shape on the ride page and My routes (routeshape.go)
	Private    bool      `json:"private,omitempty"`
	Missing    bool      `json:"missing,omitempty"` // Strava wouldn't share it (deleted, or someone's private route)
	Rides      int       `json:"rides,omitempty"`   // club events that used it
	Usual      string    `json:"usual,omitempty"`   // the event name that uses it most
	Checked    time.Time `json:"checked"`
}

var paceNames = map[int]string{1: "Casual", 2: "Tempo", 4: "Hammerfest"}

// PaceLabel is the event's pace, as Strava names it.
func (s *StravaInfo) PaceLabel() string {
	if s == nil {
		return ""
	}
	return paceNames[s.Pace]
}

// Shown reports whether the route can be shown on the public site: Strava has
// sent its details, and it isn't private.
func (r *Route) Shown() bool {
	return r != nil && !r.Checked.IsZero() && !r.Private && !r.Missing && r.Name != ""
}

func (r *Route) URL() string { return routeURL(r.ID) }

// Site is where the route lives: Strava or Ride with GPS (rwgps.go).
func (r *Route) Site() string { return routeSite(r.ID) }

func (r *Route) Miles() string { return fmt.Sprintf("%.0f mi", r.Distance/1609.344) }

func (r *Route) Feet() string {
	return fmt.Sprintf("%s ft", thousands(int(math.Round(r.Elevation*3.28084/10)*10)))
}

// TimeLabel is Strava's estimate of the riding time, like "1 hr 5 min".
func (r *Route) TimeLabel() string {
	if r.MovingTime <= 0 {
		return ""
	}
	m := (r.MovingTime + 299) / 300 * 5 // to the next 5 minutes
	switch {
	case m < 60:
		return fmt.Sprintf("%d min", m)
	case m%60 == 0:
		return fmt.Sprintf("%d hr", m/60)
	}
	return fmt.Sprintf("%d hr %d min", m/60, m%60)
}

// Stats is the route in one line: "21 mi · 400 ft of climbing".
func (r *Route) Stats() string { return r.Miles() + " · " + r.Feet() + " of climbing" }

// Notes is the ride notes from the Strava event. The club's Strava events
// are private only to keep bots out, so their notes and starts are public.
func (o RideOcc) Notes() string {
	if o.Strava == nil {
		return ""
	}
	return o.Strava.Description
}

// Directions links to directions to the start: to the exact spot when the
// start place has a map pin or the Strava event one (startpin.go), or else a
// map search for the start's name, in Maryland unless it says where.
func (o RideOcc) Directions() string {
	if lat, lng, ok := o.Spot(); ok {
		return fmt.Sprintf("https://www.google.com/maps/dir/?api=1&destination=%.6f,%.6f", lat, lng)
	}
	place := strings.TrimSpace(o.Place)
	if place == "" {
		return ""
	}
	if !inStateRE.MatchString(place) {
		place += ", Maryland"
	}
	return "https://www.google.com/maps/search/?api=1&query=" + url.QueryEscape(place)
}

var inStateRE = regexp.MustCompile(`(?i)\b(MD|Maryland|VA|Virginia|DC|DE|Delaware|PA)\b`)

// Meta is the short line of facts under a ride in calendar lists.
func (o RideOcc) Meta() string {
	var parts []string
	if o.Route.Shown() {
		parts = append(parts, o.Route.Miles())
	}
	switch { // who tapped Join ride here (imin.go) and on Strava, else who joined on Strava
	case o.Cancelled:
	case len(o.Riders) > 0:
		parts = append(parts, fmt.Sprintf("%d going", o.AllGoing()))
	case o.Strava != nil && o.Strava.Going > 0:
		parts = append(parts, fmt.Sprintf("%d going on Strava", o.Strava.Going))
	}
	return strings.Join(parts, " · ")
}

// ---- Store ----

// withRoute adds the ride's route to it. Callers must hold s.mu.
func (s *Store) withRoute(o *RideOcc) {
	id := o.routeIDOf() // the ride's own route, else its Strava event's (rideroute.go)
	if id == "" {
		return
	}
	if r := s.d.Routes[id]; r != nil {
		c := *r
		o.Route = &c
	}
}

// needsLine is a route read before the site kept route lines (or a Ride
// with GPS one before it kept their map picture): read it again (once a day
// at most) so its card gets a shape and its page the map. A private or
// missing Ride with GPS one is read again hourly, in case it's been made public.
func (r *Route) needsLine() bool {
	if isRWGPS(r.ID) && (r.Private || r.Missing) { // made public since? (an hour, not a week)
		return time.Since(r.Checked) > time.Hour
	}
	return (r.Line == "" || (isRWGPS(r.ID) && r.Map == "")) && !r.Missing && !r.Private && time.Since(r.Checked) > 24*time.Hour
}

// staleRoutes lists routes that haven't been read from Strava in a week, or
// ever, the ones the calendar uses first.
func (s *Store) staleRoutes(first []string, limit int) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	add := func(id string) {
		r := s.d.Routes[id]
		if id == "" || isGPX(id) || seen[id] || len(out) >= limit || (r != nil && time.Since(r.Checked) < 7*24*time.Hour && !r.needsLine()) {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	for _, id := range first {
		add(id)
	}
	ids := make([]string, 0, len(s.d.Routes))
	for id := range s.d.Routes {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return s.d.Routes[ids[i]].Rides > s.d.Routes[ids[j]].Rides })
	for _, id := range ids {
		add(id)
	}
	return out
}

// saveRoute keeps what Strava says about a route, and keeps its club history.
func (s *Store) saveRoute(r Route) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.d.Routes == nil {
		s.d.Routes = map[string]*Route{}
	}
	if old := s.d.Routes[r.ID]; old != nil {
		r.Rides, r.Usual = old.Rides, old.Usual
		if r.Missing && old.Name != "" { // keep what we knew, but stop showing it
			old.Missing, old.Checked = true, r.Checked
			s.saveOrLog()
			return
		}
	}
	s.d.Routes[r.ID] = &r
	s.saveOrLog()
}

// routeHistory is how often the club's events used each route, and the event
// name that used it most.
type routeHistory struct {
	Rides int
	Usual string
	Name  string
}

// SetRouteHistory records how the club's past events used each route.
func (s *Store) SetRouteHistory(h map[string]routeHistory) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.d.Routes == nil {
		s.d.Routes = map[string]*Route{}
	}
	for id, r := range s.d.Routes {
		r.Rides, r.Usual = h[id].Rides, h[id].Usual
	}
	for id, x := range h {
		if s.d.Routes[id] == nil {
			s.d.Routes[id] = &Route{ID: id, Name: x.Name, Rides: x.Rides, Usual: x.Usual}
		}
	}
	now := time.Now().UTC()
	s.d.RoutesChecked = &now
	s.saveOrLog()
}

func (s *Store) routeHistoryDue() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.RoutesChecked == nil || time.Since(*s.d.RoutesChecked) > 24*time.Hour || s.d.History == nil
}

// ClubRoutes returns the routes the club rides that anyone can see, and the
// public routes on the club's Ride with GPS account (rwgpslibrary.go): the
// Route box's list on ride forms, by name.
func (s *Store) ClubRoutes() []Route {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Route
	seen := map[string]bool{}
	for _, r := range s.d.Routes {
		if r.Shown() && r.Rides > 0 {
			out = append(out, *r)
			seen[r.ID] = true
		}
	}
	for _, r := range s.d.RWGPSLibrary.Routes {
		if !seen[r.ID] {
			if k := s.d.Routes[r.ID]; k != nil && (k.Private || k.Missing) {
				continue
			}
			out = append(out, r)
			seen[r.ID] = true
		}
	}
	sortRoutes(out)
	return out
}

// ---- Reading from Strava ----

type stravaMapURLs struct {
	URL   string `json:"url"`
	Light string `json:"light_url"` // sharper, for high-resolution screens
}

type stravaRoute struct {
	ID            json.Number   `json:"id"`
	Name          string        `json:"name"`
	Distance      float64       `json:"distance"`
	ElevationGain float64       `json:"elevation_gain"`
	MovingTime    int           `json:"estimated_moving_time"`
	Private       bool          `json:"private"`
	MapURLs       stravaMapURLs `json:"map_urls"`
	Map           struct {
		Line string `json:"summary_polyline"`
	} `json:"map"`
}

// stravaGetter returns a function that reads from Strava's API with the
// connected account, renewing its key first if it's about to run out.
func (a *App) stravaGetter(ctx context.Context) (func(path string, out any) error, error) {
	link, ok := a.store.StravaLink()
	if !ok || !a.stravaReady() {
		return nil, errNotConnected
	}
	if link.AccessToken == "" || time.Now().Unix() > link.Expires-300 {
		tok, err := a.stravaToken(ctx, map[string][]string{"refresh_token": {link.RefreshToken}, "grant_type": {"refresh_token"}})
		if err != nil {
			return nil, fmt.Errorf("Strava didn’t accept the connection (%v). Connect again", err)
		}
		link.AccessToken, link.Expires = tok.AccessToken, tok.ExpiresAt
		if tok.RefreshToken != "" {
			link.RefreshToken = tok.RefreshToken
		}
		a.store.updateStravaLink(func(l *StravaLink) {
			l.AccessToken, l.Expires, l.RefreshToken = link.AccessToken, link.Expires, link.RefreshToken
		})
	}
	return func(path string, out any) error {
		req, _ := http.NewRequestWithContext(ctx, "GET", a.cfg.StravaAPI+"/api/v3"+path, nil)
		req.Header.Set("Authorization", "Bearer "+link.AccessToken)
		return stravaDo(req, out)
	}, nil
}

// Strava allows 100 requests every 15 minutes. An hourly import reads the
// events, who's going to each (up to maxRSVPReads), and a few routes.
const (
	maxRSVPReads  = 30
	maxRouteReads = 25
)

// readGoing reads who joined each event on Strava, as short names.
func readGoing(get func(string, any) error, ids []string) map[string][]string {
	going := map[string][]string{}
	for i, id := range ids {
		if i >= maxRSVPReads {
			break
		}
		var athletes []stravaAthlete
		if err := get("/group_events/"+id+"/athletes?per_page=200", &athletes); err == nil {
			names := make([]string, 0, len(athletes))
			for _, at := range athletes {
				names = append(names, at.shortName())
			}
			going[id] = names
		}
	}
	return going
}

// readRoutes updates the routes the calendar uses, then the club's other
// routes a few at a time.
func (a *App) readRoutes(get func(string, any) error, first []string) {
	for _, id := range a.store.staleRoutes(first, maxRouteReads) {
		a.readRoute(get, id)
	}
}

// readRoute reads one route from Strava and keeps it.
func (a *App) readRoute(get func(string, any) error, id string) Route {
	if isGPX(id) { // an uploaded file, never read (routefile.go)
		if r := a.store.route(id); r != nil {
			return *r
		}
		return Route{ID: id}
	}
	if isRWGPS(id) { // not Strava's (rwgps.go)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return a.readRWGPS(ctx, id)
	}
	var sr stravaRoute
	r := Route{ID: id, Checked: time.Now().UTC()}
	if err := get("/routes/"+id, &sr); err != nil {
		r.Missing = true
	} else {
		r.Name, r.Distance, r.Elevation, r.MovingTime, r.Private = cleanName(sr.Name), sr.Distance, sr.ElevationGain, sr.MovingTime, sr.Private
		r.Map = or(sr.MapURLs.Light, sr.MapURLs.URL)
		r.Line = sr.Map.Line
	}
	a.store.saveRoute(r)
	return r
}

// ---- The route preview on the admin's ride page ----

// stravaPreview is what the ride page shows under a pasted Strava event link.
type stravaPreview struct {
	Title string `json:"title,omitempty"` // the event's name
	Route string `json:"route,omitempty"`
	Stats string `json:"stats,omitempty"` // "21 mi · 400 ft of climbing"
	Map   string `json:"map,omitempty"`
	URL   string `json:"url,omitempty"`  // the route on Strava
	Note  string `json:"note,omitempty"` // why there's no map
}

var eventIDRE = regexp.MustCompile(`/group_events/(\d+)`)

// stravaPreviewJSON answers the ride page as an admin types or pastes a
// Strava event link.
func (a *App) stravaPreviewJSON(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(a.previewEvent(ctx, strings.TrimSpace(r.URL.Query().Get("url"))))
}

// previewEvent finds a Strava event's route: from what the calendar already
// has, or from Strava with the connected account (a request or two, well
// inside Strava's limit of 100 every 15 minutes).
func (a *App) previewEvent(ctx context.Context, u string) stravaPreview {
	m := eventIDRE.FindStringSubmatch(u)
	switch {
	case strings.HasPrefix(u, "https://strava.app.link/"):
		return stravaPreview{Note: "Strava’s short share links can’t show the route here. Open the link, then copy the address from the browser."}
	case !stravaLink(u) || m == nil:
		return stravaPreview{Note: "That isn’t a Strava event link. It looks like https://www.strava.com/clubs/10197/group_events/1234."}
	}
	id := m[1]
	title, routeID, known := a.store.knownEvent(id)
	route := a.store.route(routeID)
	stale := routeID != "" && (route == nil || (route.Map == "" && time.Since(route.Checked) > time.Hour))
	var get func(string, any) error
	if !known || stale {
		g, err := a.stravaGetter(ctx)
		if err != nil {
			if known {
				return stravaPreview{Title: title, Note: "Connect Strava on the Rides tab to see the route here."}
			}
			return stravaPreview{Note: "Connect Strava on the Rides tab to see the event’s route here."}
		}
		get = g
	}
	if !known {
		ev, ok := a.readEvent(get, id)
		if !ok {
			return stravaPreview{Note: "Strava wouldn’t show that event. Check the link: it has to be one of the club’s events."}
		}
		title = cleanName(ev.Title)
		if rid := ev.RouteID.String(); rid != "" && rid != "0" {
			routeID, route = rid, a.store.route(rid)
			stale = route == nil || (route.Map == "" && time.Since(route.Checked) > time.Hour)
		}
	}
	p := stravaPreview{Title: title}
	if routeID == "" {
		p.Note = "This event doesn’t have a route on Strava."
		return p
	}
	if stale {
		r := a.readRoute(get, routeID)
		route = &r
	}
	if route.Missing || route.Map == "" {
		p.Note = "Strava won’t share this event’s route. It may be someone’s private route."
		return p
	}
	p.Route, p.Stats, p.Map, p.URL = route.Name, route.Stats(), route.Map, route.URL()
	return p
}

// readEvent reads one of the club's events from Strava. If Strava won't give
// it by itself, it looks through the club's upcoming events.
func (a *App) readEvent(get func(string, any) error, id string) (stravaEvent, bool) {
	var ev stravaEvent
	if err := get("/group_events/"+id, &ev); err == nil && ev.ID.String() == id {
		return ev, true
	}
	var events []stravaEvent
	if err := get("/clubs/"+a.cfg.StravaClubID+"/group_events?upcoming=true&per_page=200", &events); err == nil {
		for _, e := range events {
			if e.ID.String() == id {
				return e, true
			}
		}
	}
	return stravaEvent{}, false
}

// knownEvent is what the calendar has from the hourly import about a Strava
// event: its name and its route.
func (s *Store) knownEvent(id string) (title, routeID string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prefix := "strava:" + id + ":"
	for _, r := range s.d.CalRides {
		if strings.HasPrefix(r.External, prefix) && r.Strava != nil {
			return r.Name, r.Strava.RouteID, true
		}
	}
	return "", "", false
}

// route is a route the site has kept, or nil.
func (s *Store) route(id string) *Route {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.d.Routes[id]; r != nil && id != "" {
		c := *r
		return &c
	}
	return nil
}

// readHistory reads every club event Strava still has, for Ride history and
// to count how often each route is ridden. Once a day.
func (a *App) readHistory(get func(string, any) error) error {
	if !a.store.routeHistoryDue() {
		return nil
	}
	type pastEvent struct {
		ID      json.Number `json:"id"`
		Title   string      `json:"title"`
		RouteID json.Number `json:"route_id"`
		Route   *struct {
			Name string `json:"name"`
		} `json:"route"`
		Occurrences []string       `json:"upcoming_occurrences"` // for a past event, the day it was
		Address     string         `json:"address"`
		Private     bool           `json:"private"`
		Organizer   *stravaAthlete `json:"organizing_athlete"`
	}
	var past []PastRide
	seen := map[string]bool{}
	names := map[string]map[string]int{}
	h := map[string]routeHistory{}
	for page := 1; page <= 10; page++ {
		var events []pastEvent
		if err := get(fmt.Sprintf("/clubs/%s/group_events?per_page=200&page=%d", a.cfg.StravaClubID, page), &events); err != nil {
			return fmt.Errorf("reading the club’s past events: %w", err)
		}
		fresh := 0
		for _, ev := range events {
			if seen[ev.ID.String()] {
				continue
			}
			seen[ev.ID.String()], fresh = true, fresh+1
			if pr, ok := a.pastRide(ev.ID.String(), ev.Title, ev.RouteID.String(), ev.Address, ev.Private, ev.Occurrences, ev.Organizer); ok {
				past = append(past, pr)
			}
			id := ev.RouteID.String()
			if id == "" || id == "0" {
				continue
			}
			x := h[id]
			x.Rides++
			if ev.Route != nil && x.Name == "" {
				x.Name = cleanName(ev.Route.Name)
			}
			h[id] = x
			if names[id] == nil {
				names[id] = map[string]int{}
			}
			names[id][cleanName(ev.Title)]++
		}
		if fresh == 0 || len(events) < 200 {
			break
		}
	}
	// A route's usual ride is the event name used most for it, if that's a
	// regular ride ("SuMR") and not one dated event's name.
	for id, x := range h {
		best := 0
		for n, c := range names[id] {
			if c > best || (c == best && n < x.Usual) {
				x.Usual, best = n, c
			}
		}
		if best < 2 || best*4 < x.Rides {
			x.Usual = ""
		}
		h[id] = x
	}
	a.store.SetRouteHistory(h)
	a.store.SaveHistory(past)
	a.importPastRides()
	return nil
}
