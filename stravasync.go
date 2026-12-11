package main

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Importing the club's Strava events. An admin connects a Strava account
// that belongs to the club once (Rides tab → Connect Strava); the site then
// reads the club's upcoming events every hour and puts them on the calendar.
// An event that matches a weekly ride (same day and the same name or start
// time) is linked to it instead of being added twice, and so is one that
// matches a one-off ride or event made on the website (see sameOneOff).
// Leaders signed up on the website are kept when an event is updated.
//
// Strava's public API documents club members and activities but not club
// events; this uses the clubs/{id}/group_events address its own apps use.
// If Strava ever turns that off, the Rides tab shows the error and the
// calendar keeps working without the import.

// StravaLink is the connected Strava account used for importing.
type StravaLink struct {
	Athlete      string     `json:"athlete"`
	RefreshToken string     `json:"refresh_token"`
	AccessToken  string     `json:"access_token,omitempty"`
	Expires      int64      `json:"expires,omitempty"`
	LastSync     *time.Time `json:"last_sync,omitempty"`
	LastError    string     `json:"last_error,omitempty"`
	LastResult   string     `json:"last_result,omitempty"`
}

// importWindow is how far ahead events are imported.
const importWindow = 120 * 24 * time.Hour

// ---- Store ----

func (s *Store) StravaLink() (StravaLink, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.d.StravaLink == nil {
		return StravaLink{}, false
	}
	return *s.d.StravaLink, true
}

func (s *Store) SetStravaLink(l *StravaLink) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.StravaLink = l
	return s.save()
}

func (s *Store) updateStravaLink(change func(l *StravaLink)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.d.StravaLink != nil {
		change(s.d.StravaLink)
		s.saveOrLog()
	}
}

// ExternalRide is a ride from outside the website: a Strava event, or
// anything sent through the calendar API. External is its lasting ID.
type ExternalRide struct {
	External  string   `json:"id"`
	Date      string   `json:"date"`
	Time      string   `json:"time,omitempty"`
	Name      string   `json:"name"`
	Place     string   `json:"place,omitempty"`
	Details   string   `json:"details,omitempty"`
	StravaURL string   `json:"strava_url,omitempty"`
	Groups    []string `json:"groups,omitempty"`
	Cancelled bool     `json:"cancelled,omitempty"`
	// Strava is the event's details, for rides imported from Strava.
	Strava *StravaInfo `json:"-"`
}

type importResult struct{ Added, Updated, Linked, Removed int }

func (r importResult) String() string {
	return fmt.Sprintf("%d added, %d updated, %d matched to weekly rides, %d removed", r.Added, r.Updated, r.Linked, r.Removed)
}

// UpsertExternal adds or updates one outside ride, keeping its leaders. When
// matchSeries is set, a ride on the same day as a weekly ride, with the same
// name or start time, is merged into that weekly ride's date, and one that
// matches a one-off made on the website is merged into it (sameOneOff).
func (s *Store) UpsertExternal(x ExternalRide, matchSeries bool) (RideOcc, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, how := s.upsertExternal(x, matchSeries)
	return o, how, s.save()
}

// upsertExternal does UpsertExternal's work; callers must hold s.mu and save.
func (s *Store) upsertExternal(x ExternalRide, matchSeries bool) (RideOcc, string) {
	// Strava events are never marked cancelled, so the import leaves a ride
	// cancelled on the website (by a leader or an admin) as it is; the
	// calendar API says either way.
	fromStrava := strings.HasPrefix(x.External, "strava:")
	apply := func(r *CalRide) {
		r.External, r.Date, r.Name = x.External, x.Date, x.Name
		if !fromStrava {
			r.Cancelled = x.Cancelled
		}
		if x.Time != "" {
			r.Time = x.Time
		}
		if x.Place != "" {
			r.Place = x.Place
		}
		if x.Details != "" {
			r.Details = x.Details
		}
		if x.StravaURL != "" {
			r.StravaURL = x.StravaURL
		}
		if len(x.Groups) > 0 && r.SeriesID == 0 {
			r.Groups = x.Groups
		}
		r.withStrava(x.Strava)
	}
	link := func(r *CalRide) {
		r.External, r.StravaURL = x.External, x.StravaURL
		if !fromStrava {
			r.Cancelled = x.Cancelled
		}
		r.withStrava(x.Strava)
	}
	for i, r := range s.d.CalRides {
		if r.External == x.External {
			// Added from Strava before the same event was made on the website
			// (the website one usually has an RSVP): fold this copy into it,
			// riders who joined the copy moving over, unless leaders signed up
			// on it or it has comments.
			if matchSeries && r.AddedBy == "Strava" && r.SeriesID == 0 && !r.hasOwnLeaders() && len(r.Comments) == 0 {
				for _, w := range s.d.CalRides {
					if w != r && sameOneOff(w, x) {
						s.d.CalRides = slices.Delete(s.d.CalRides, i, i+1)
						w.takeRiders(r)
						link(w)
						w.Linked = true
						return occOf(w), "linked"
					}
				}
			}
			switch {
			case r.Linked:
				link(r) // made on the website: it keeps its own name, time and details
			case r.SeriesID != 0:
				name := r.Name
				apply(r)
				r.Name = name // a weekly ride keeps its own name
			default:
				apply(r)
			}
			return occOf(r), "updated"
		}
	}
	if matchSeries {
		if d, err := time.Parse("2006-01-02", x.Date); err == nil {
			for _, se := range s.d.Series {
				if !se.runsOn(d) || !(strings.EqualFold(se.Name, x.Name) || (x.Time != "" && se.Time == x.Time)) {
					continue
				}
				r, err := s.ride(seriesKey(se.ID, x.Date), true)
				if err != nil || r.External != "" {
					continue
				}
				link(r)
				return occOf(r), "linked"
			}
		}
		for _, r := range s.d.CalRides {
			if sameOneOff(r, x) {
				link(r)
				r.Linked = true
				return occOf(r), "linked"
			}
		}
	}
	s.d.NextRide = max(s.d.NextRide, 1)
	r := &CalRide{ID: s.d.NextRide, Added: time.Now().UTC(), AddedBy: "Strava"}
	if !strings.HasPrefix(x.External, "strava:") {
		r.AddedBy = "the calendar API"
	}
	s.d.NextRide++
	apply(r)
	// A meeting or party posted on Strava isn't a ride. Only new ones are
	// guessed, so an admin's change to the kind sticks.
	r.Kind = guessKind(x.Name)
	if !r.IsRide() {
		r.Groups = nil
	}
	s.d.CalRides = append(s.d.CalRides, r)
	return occOf(r), "added"
}

// sameOneOff reports whether outside event x is the same as r, a one-off ride
// or event made on the website and not linked to anything yet: the same day,
// and the same name, or an event of the kind x's name sounds like (a club
// meeting posted on Strava under another name, or at the wrong hour), or a
// ride at the same start time.
func sameOneOff(r *CalRide, x ExternalRide) bool {
	if r.Date != x.Date || r.SeriesID != 0 || r.External != "" || r.AddedBy == "Strava" || r.AddedBy == "the calendar API" {
		return false
	}
	kind := guessKind(x.Name)
	switch {
	case strings.EqualFold(strings.TrimSpace(r.Name), strings.TrimSpace(x.Name)):
		return true
	case !r.IsRide():
		return kind == r.Kind
	default:
		return kind == "" && x.Time != "" && r.Time == x.Time
	}
}

// takeRiders moves the riders on a copy of r (a Strava import folded into
// it) onto r, each once: someone already on r by the same device or member
// stays as they are. A pace group r doesn't have becomes "Not sure"; who was
// already announced isn't announced again (Told).
func (r *CalRide) takeRiders(dup *CalRide) {
	for _, x := range dup.Riders {
		if slices.ContainsFunc(r.Riders, func(y RideRider) bool { return x.isMe(y.Device, y.Member) }) {
			continue
		}
		if !slices.Contains(r.Groups, x.Group) {
			x.Group = ""
		}
		r.Riders = append(r.Riders, x)
	}
	for _, t := range dup.Told {
		if !slices.Contains(r.Told, t) {
			r.Told = append(r.Told, t)
		}
	}
}

// hasOwnLeaders reports whether anyone but the Strava organizer leads r.
func (r *CalRide) hasOwnLeaders() bool {
	return slices.ContainsFunc(r.Leaders, func(l Leader) bool { return l.SetBy != "Strava" })
}

// withStrava keeps the event's details. Whoever posted the event leads a ride
// that has one leader and nobody signed up yet.
func (r *CalRide) withStrava(st *StravaInfo) {
	if st == nil {
		return
	}
	r.Strava = st
	if st.Organizer != "" && len(r.Groups) == 0 && r.leaderFor("") == nil {
		r.setLeader("", &Leader{Name: st.Organizer, StravaID: st.OrganizerID, SetBy: "Strava", Since: time.Now().UTC()})
	}
}

// RemoveExternal takes an outside ride off the calendar. A weekly ride's date
// just loses its link (the weekly ride still runs). A one-off ride with
// leaders signed up is marked cancelled instead, so nobody's sign-up vanishes.
func (s *Store) RemoveExternal(external string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := s.removeExternal(external)
	return found, s.save()
}

func (s *Store) removeExternal(external string) bool {
	for i, r := range s.d.CalRides {
		if r.External != external {
			continue
		}
		switch {
		case r.SeriesID != 0 || r.Linked:
			r.External, r.StravaURL, r.Linked = "", "", false
		case len(r.Leaders) > 0:
			r.Cancelled = true
		default:
			s.d.CalRides = append(s.d.CalRides[:i], s.d.CalRides[i+1:]...)
		}
		return true
	}
	return false
}

// ImportStrava replaces the calendar's Strava events between from and to
// with the ones just read from Strava. Events on from (today) that Strava no
// longer lists are left alone: Strava stops listing an event as upcoming once
// it has started, which doesn't mean it was called off.
func (s *Store) ImportStrava(rides []ExternalRide, from, to string) (importResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var res importResult
	seen := map[string]bool{}
	for _, x := range rides {
		seen[x.External] = true
		switch _, how := s.upsertExternal(x, true); how {
		case "added":
			res.Added++
		case "updated":
			res.Updated++
		case "linked":
			res.Linked++
		}
	}
	var gone []string
	for _, r := range s.d.CalRides {
		if strings.HasPrefix(r.External, "strava:") && !seen[r.External] && r.Date > from && r.Date <= to {
			gone = append(gone, r.External)
		}
	}
	for _, ext := range gone {
		if s.removeExternal(ext) {
			res.Removed++
		}
	}
	return res, s.save()
}

// ---- Connecting ----

func (a *App) stravaConnect(w http.ResponseWriter, r *http.Request) {
	if !a.stravaReady() {
		back(w, r, connectionsPage+"?err=nostrava")
		return
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	state := ts + "." + sign(a.stravaKey(), "import|"+ts)
	stravaID, _ := a.stravaApp()
	q := url.Values{
		"client_id": {stravaID}, "response_type": {"code"}, "approval_prompt": {"force"},
		"redirect_uri": {a.cfg.SiteURL + "/admin/strava/callback"}, "scope": {"read"}, "state": {state},
	}
	http.Redirect(w, r, a.cfg.StravaAPI+"/oauth/authorize?"+q.Encode(), http.StatusSeeOther)
}

func (a *App) stravaConnectCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ts, sig, _ := strings.Cut(q.Get("state"), ".")
	n, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || !hmac.Equal([]byte(sig), []byte(sign(a.stravaKey(), "import|"+ts))) || time.Since(time.Unix(n, 0)) > 15*time.Minute {
		back(w, r, connectionsPage+"?err=connect")
		return
	}
	if q.Get("code") == "" {
		back(w, r, connectionsPage+"?err=connect")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	tok, err := a.stravaToken(ctx, url.Values{"code": {q.Get("code")}, "grant_type": {"authorization_code"}})
	if err != nil {
		log.Printf("strava connect: %v", err)
		back(w, r, connectionsPage+"?err=connect")
		return
	}
	link := &StravaLink{Athlete: tok.Athlete.shortName(), RefreshToken: tok.RefreshToken, AccessToken: tok.AccessToken, Expires: tok.ExpiresAt}
	if err := a.store.SetStravaLink(link); err != nil {
		back(w, r, connectionsPage+"?err=save")
		return
	}
	if _, err := a.syncStrava(ctx); err != nil {
		back(w, r, connectionsPage+"?ok=connected-error")
		return
	}
	back(w, r, connectionsPage+"?ok=connected")
}

func (a *App) stravaDisconnect(w http.ResponseWriter, r *http.Request) {
	a.store.SetStravaLink(nil)
	back(w, r, connectionsPage+"?ok=disconnected")
}

func (a *App) stravaSyncNow(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	if _, err := a.syncStrava(ctx); err != nil {
		back(w, r, connectionsPage+"?err=sync")
		return
	}
	back(w, r, connectionsPage+"?ok=synced")
}

type stravaTokenReply struct {
	AccessToken  string        `json:"access_token"`
	RefreshToken string        `json:"refresh_token"`
	ExpiresAt    int64         `json:"expires_at"`
	Athlete      stravaAthlete `json:"athlete"`
}

func (a *App) stravaToken(ctx context.Context, form url.Values) (stravaTokenReply, error) {
	id, secret := a.stravaApp()
	form.Set("client_id", id)
	form.Set("client_secret", secret)
	req, _ := http.NewRequestWithContext(ctx, "POST", a.cfg.StravaAPI+"/oauth/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var tok stravaTokenReply
	err := stravaDo(req, &tok)
	return tok, err
}

// ---- Syncing ----

var errNotConnected = errors.New("no Strava account is connected for importing events")

type stravaEvent struct {
	ID                  json.Number    `json:"id"`
	Title               string         `json:"title"`
	Description         string         `json:"description"`
	Address             string         `json:"address"`
	UpcomingOccurrences []string       `json:"upcoming_occurrences"`
	Private             bool           `json:"private"`
	SkillLevels         *int           `json:"skill_levels"`
	StartLatLng         []float64      `json:"start_latlng"`
	RouteID             json.Number    `json:"route_id"`
	Organizer           *stravaAthlete `json:"organizing_athlete"`
}

// info is what the calendar keeps from the event.
func (ev stravaEvent) info(going []string) *StravaInfo {
	st := &StravaInfo{Description: cleanNotes(ev.Description), Private: ev.Private, Going: len(going), Names: going}
	if ev.SkillLevels != nil {
		st.Pace = *ev.SkillLevels
	}
	if len(ev.StartLatLng) == 2 {
		st.Lat, st.Lng = ev.StartLatLng[0], ev.StartLatLng[1]
	}
	if id := ev.RouteID.String(); id != "0" {
		st.RouteID = id
	}
	if ev.Organizer != nil {
		st.Organizer, st.OrganizerID = ev.Organizer.shortName(), ev.Organizer.ID
	}
	return st
}

// cleanNotes tidies an event's notes: plain text, at most 2,000 characters.
func cleanNotes(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if r := []rune(s); len(r) > 2000 {
		s = string(r[:2000]) + "…"
	}
	return s
}

// syncStrava reads the club's upcoming events from Strava and updates the calendar.
func (a *App) syncStrava(ctx context.Context) (importResult, error) {
	res, err := a.readStrava(ctx)
	now := time.Now().UTC()
	a.store.updateStravaLink(func(l *StravaLink) {
		l.LastSync, l.LastError, l.LastResult = &now, "", res.String()
		if err != nil {
			l.LastError, l.LastResult = err.Error(), ""
		}
	})
	if err != nil {
		log.Printf("strava sync: %v", err)
	}
	return res, err
}

func (a *App) readStrava(ctx context.Context) (importResult, error) {
	get, err := a.stravaGetter(ctx)
	if err != nil {
		return importResult{}, err
	}
	var events []stravaEvent
	if err := get("/clubs/"+a.cfg.StravaClubID+"/group_events?upcoming=true&per_page=200", &events); err != nil {
		return importResult{}, fmt.Errorf("reading the club’s events: %w", err)
	}
	from := a.today()
	to := from.Add(importWindow)
	type occ struct {
		ev  stravaEvent
		day time.Time
		at  time.Time
	}
	var occs []occ
	var ids, routes []string
	for _, ev := range events {
		for _, o := range ev.UpcomingOccurrences {
			t, err := time.Parse(time.RFC3339, o)
			if err != nil {
				continue
			}
			t = t.In(a.cfg.Location)
			day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
			if day.Before(from) || day.After(to) {
				continue
			}
			if len(occs) == 0 || occs[len(occs)-1].ev.ID != ev.ID {
				ids = append(ids, ev.ID.String())
				if id := ev.RouteID.String(); id != "" && id != "0" {
					routes = append(routes, id)
				}
			}
			occs = append(occs, occ{ev, day, t})
		}
	}
	// The details are extras: if Strava won't give them, the rides still import.
	going := readGoing(get, ids)
	if err := a.readHistory(get); err != nil {
		log.Printf("strava routes: %v", err)
	}
	a.readRoutes(get, append(a.store.rideRouteIDs(), routes...)) // routes set on rides first (rideroute.go)
	a.archiveGoing(get)
	var rides []ExternalRide
	for _, o := range occs {
		ev := o.ev
		rides = append(rides, ExternalRide{
			External: "strava:" + ev.ID.String() + ":" + o.day.Format("2006-01-02"),
			Date:     o.day.Format("2006-01-02"), Time: o.at.Format("15:04"), Name: cleanName(ev.Title), Place: cleanName(ev.Address),
			StravaURL: strings.TrimRight(a.cfg.StravaURL, "/") + "/group_events/" + ev.ID.String(),
			Strava:    ev.info(going[ev.ID.String()]),
		})
	}
	return a.store.ImportStrava(rides, from.Format("2006-01-02"), to.Format("2006-01-02"))
}

// stravaSyncLoop imports the club's events every hour while connected.
func (a *App) stravaSyncLoop(ctx context.Context) {
	for {
		if _, ok := a.store.StravaLink(); ok {
			c, cancel := context.WithTimeout(ctx, time.Minute)
			a.syncStrava(c)
			cancel()
		}
		select {
		case <-time.After(time.Hour):
		case <-ctx.Done():
			return
		}
	}
}
