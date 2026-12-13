package main

import (
	"bytes"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// The My Membership card: a signed-in member opening the home page gets the
// top of their My Membership page as a card along the bottom (all set or
// what's left to do, and their next club ride with a one-tap Join ride);
// tapped, it grows into the whole page. The home page is the same cached
// page for everyone, so site.js asks GET /calendar/next for it (docs/rides.md,
// Next ride card; docs/members.md, Member page).
//
// Admins switch it on at Rides: Off, Board only (members whose email is an
// admin login on the board, or the president's) or Everyone.

const (
	nextRideOff   = ""
	nextRideBoard = "board"
	nextRideAll   = "all"

	nextRideDays = 7 // how far ahead the card looks
)

// nextRideChoices are the switch's values, for the admin's select.
var nextRideChoices = []paceChoice{{nextRideOff, "Off"}, {nextRideBoard, "Board only"}, {nextRideAll, "Everyone"}}

// NextRideCard is who gets the card: nextRideOff, nextRideBoard or nextRideAll.
func (s *Store) NextRideCard() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.NextRideCard
}

func (s *Store) SetNextRideCard(v string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.NextRideCard = v
	return s.save()
}

// nextRideFor says whether a signed-in member gets the card.
func (a *App) nextRideFor(m Member) bool {
	switch a.store.NextRideCard() {
	case nextRideAll:
		return true
	case nextRideBoard:
		if m.Email == "" {
			return false
		}
		for _, u := range a.store.Admins() {
			if strings.EqualFold(u.Email, m.Email) && a.levelOf(u) >= levelBoard {
				return true
			}
		}
	}
	return false
}

// nextRideView is what the card's ride part draws (membership.html,
// "mm-ride"): the closed card shows its top and foot; the open card and the
// page show the rest too (start map, weather hours, comments).
type nextRideView struct {
	Ride       RideOcc
	Badge      dateBadge
	Label      string // "Next ride", "Community ride", "Next event"…
	When       string // "8:30 am, Start place"
	Faces      []RideRider
	More       int // going beyond the faces shown: the "+3" face
	Going      int
	Level      string   // "B · 18–20 mph": the pace's tooltip
	PaceName   string   // "B", "Social": beside the pace bar
	Pace       []string // the bar's three parts, social to elite: the level's key when lit, else ""
	Group      string   // the pace group Join ride sends
	Token      string
	In         bool          // the member is on it
	InAs       string        // their group, once in
	Waiver     bool          // asks for the ride waiver, and they haven't one for the year
	Comments   int           // the ride's comments, on the Comment pill (ridecomments.go)
	Recent     []commentView // the last few, on the open card
	CanComment bool
	Weather    *RideWeather // the forecast over the ride, when there is one (the Weather pill)
	Map        string       // the start's map picture (startpin.go), once drawn
	Directions string
	Garmin     string // Send to Garmin's address, for a route that shows (garmin.go)
}

// recentComments is how many of a ride's comments the open card shows.
const recentComments = 3

// nextRide is GET /calendar/next: the My Membership card for this signed-in
// member (membership.html "mm-card"), or 204 when there's nothing to show
// (no ride in the week and nothing to do). ?after=<key> draws that ride,
// green once they're on it (site.js asks right after Join ride or a comment).
func (a *App) nextRide(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	m, in := a.signedIn(r)
	if !in || !a.nextRideFor(m) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	d := a.membershipView(m, m.Token)
	d.Card = true
	d.Next = a.nextRideOf(r, m, r.URL.Query().Get("after"))
	if d.Next == nil && d.TodoCount == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var buf bytes.Buffer
	if err := a.site.dynamic["membership"].ExecuteTemplate(&buf, "mm-card", d); err != nil {
		log.Printf("my membership card: %v", err)
		http.Error(w, "Something went wrong.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(buf.Bytes())
}

// nextRideOf is a signed-in member's next ride, for the card and their page,
// or nil: the one pickNextRide picks or, with after, that ride while it
// still takes Join ride.
func (a *App) nextRideOf(r *http.Request, m Member, after string) *nextRideView {
	device := a.riderDevice(r)
	want := rideLevelsFor[m.Level]
	var o RideOcc
	var ok bool
	if after != "" {
		o, ok = a.store.Ride(after)
		ok = ok && a.takesImIn(o)
	} else {
		o, ok = a.pickNextRide(device, m.ID, want)
	}
	if !ok {
		return nil
	}
	v := &nextRideView{Ride: o, Badge: o.Badge(), Going: o.AllGoing(), Token: a.formToken(), Comments: o.CommentCount(), Directions: o.Directions()}
	if o.Unofficial {
		v.Label = "Community " + o.Noun()
	} else {
		v.Label = "Next " + o.Noun()
	}
	var when []string
	if o.Time != "" {
		when = append(when, strings.ToLower(timeLabel(o.Time)))
	}
	if o.Place != "" {
		when = append(when, o.Place)
	}
	v.When = strings.Join(when, ", ")
	if f, ok := a.forecastFor(o); ok {
		v.Weather = &f
	}
	if lat, lng, spot := o.Spot(); spot && !o.IsVirtual() && a.startMapReady(lat, lng) {
		v.Map = "/calendar/ride/" + url.PathEscape(o.Key) + "/map"
	}
	if a.garminOn() && o.RouteGPX() != "" {
		v.Garmin = "/calendar/ride/" + url.PathEscape(o.Key) + "/garmin"
	}
	v.Faces = a.ridersWithPhotos(r, o.Riders)
	v.Faces = v.Faces[:min(len(v.Faces), 3)]
	v.More = max(0, v.Going-len(v.Faces))
	if me := riderOf(o.CalRide, device, m.ID); me != nil {
		v.In, v.InAs = true, me.Group
	}
	v.Group = pickGroup(o, want)
	if v.In {
		v.Group = v.InAs
	}
	v.Level = rideLevelTag(o, v.Group, want)
	v.PaceName, _, _ = strings.Cut(v.Level, " · ")
	v.Pace = paceParts(o, v.Group)
	if !v.In && o.AsksWaiver() {
		v.Waiver = !a.waiverCounts(m.ID, o.Date)
	}
	v.Recent = a.commentViews(r, o)
	v.Comments = max(v.Comments, len(v.Recent)) // with their own shadowbanned ones, so nothing looks off to them
	v.Recent = v.Recent[max(0, len(v.Recent)-recentComments):]
	v.CanComment = a.commentsOpen(o.CalRide)
	return v
}

// paceParts is the card's pace bar: the picked group's level lit, else each
// of the ride's levels; nil for one with none (an event).
func paceParts(o RideOcc, group string) []string {
	on := map[string]bool{}
	if group != "" {
		on[groupLevel[group]] = true
	} else {
		for _, l := range o.Levels() {
			on[l.Key] = true
		}
	}
	if len(on) == 0 {
		return nil
	}
	out := make([]string, len(rideLevels))
	for i, l := range rideLevels {
		if on[l.Key] {
			out[i] = l.Key
		}
	}
	return out
}

// pickNextRide is the soonest ride in the coming week that takes Join ride
// (community rides too), not one that has rolled out; one the member is on
// stays (the card shows You're in), so a later ride never takes its place.
// When several fall on that day, the one they're on comes first, then one at
// a level that suits their answer on the join form.
func (a *App) pickNextRide(device string, member int, want []string) (RideOcc, bool) {
	today := a.today()
	todayS, clock := a.clock()
	var day []RideOcc
	for _, o := range a.store.Rides(today, today.AddDate(0, 0, nextRideDays)) {
		if len(day) > 0 && o.Date != day[0].Date {
			break
		}
		if !a.takesImIn(o) || rolledOut(o.Date, o.Time, todayS, clock) {
			continue
		}
		day = append(day, o)
	}
	if len(day) == 0 {
		return RideOcc{}, false
	}
	for _, o := range day {
		if riderOf(o.CalRide, device, member) != nil {
			return o, true
		}
	}
	for _, o := range day {
		if suits(o, want) {
			return o, true
		}
	}
	return day[0], true
}

// suits says whether any of a ride's levels is one the member wants (any,
// with no answer).
func suits(o RideOcc, want []string) bool {
	return len(want) > 0 && slices.ContainsFunc(o.Levels(), func(l rideLevel) bool { return slices.Contains(want, l.Key) })
}

// groupLevel is the level each pace group from the menu rides at: A is the
// fastest.
var groupLevel = map[string]string{"A group": "elite", "B group": "intermediate", "C group": "social"}

// pickGroup is the pace group that suits the member, for a ride with
// several; "" when none does.
func pickGroup(o RideOcc, want []string) string {
	if len(o.Groups) < 2 {
		return ""
	}
	for _, lv := range want { // their answer's levels, gentlest first
		for _, g := range o.Groups {
			if groupLevel[g] == lv {
				return g
			}
		}
	}
	return ""
}

// rideLevelTag is the card's level and pace: the picked group's ("B · 18–20
// mph"), else the ride's single level, else the one of its levels that
// suits the member.
func rideLevelTag(o RideOcc, group string, want []string) string {
	levelOf := func(key string) (rideLevel, bool) {
		i := slices.IndexFunc(rideLevels, func(l rideLevel) bool { return l.Key == key })
		if i < 0 {
			return rideLevel{}, false
		}
		return rideLevels[i], true
	}
	if group != "" {
		if l, ok := levelOf(groupLevel[group]); ok {
			return strings.TrimSuffix(group, " group") + " · " + l.MPH
		}
		return ""
	}
	levels := o.Levels()
	if len(levels) == 1 {
		return levels[0].Name + " · " + levels[0].MPH
	}
	for _, lv := range want {
		for _, l := range levels {
			if l.Key == lv {
				return l.Name + " · " + l.MPH
			}
		}
	}
	return ""
}

// waiverCounts says whether a member has a waiver for the year of a ride's
// date: their yearly one (a Family plan's counts for its riders), or a ride
// waiver tied to them that year.
func (a *App) waiverCounts(member int, date string) bool {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return false
	}
	if a.store.SignedWaivers(t.Year())[member] {
		return true
	}
	for _, w := range a.store.RideWaiversOf(member) {
		if w.Year() == t.Year() {
			return true
		}
	}
	return false
}

// saveNextRideCard is the Rides screen's switch.
func (a *App) saveNextRideCard(w http.ResponseWriter, r *http.Request) {
	v := r.FormValue("next_ride")
	if !slices.ContainsFunc(nextRideChoices, func(c paceChoice) bool { return c.Value == v }) {
		v = nextRideOff
	}
	if err := a.store.SetNextRideCard(v); err != nil {
		back(w, r, "/admin/rides?err=save#next-ride")
		return
	}
	back(w, r, "/admin/rides?ok=next-ride-saved#next-ride")
}
