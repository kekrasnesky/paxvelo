package main

import (
	"bytes"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"
)

// The next ride card: a signed-in member opening the home page gets a small
// card offering the next club ride with a one-tap I'm in. The home page is
// the same cached page for everyone, so site.js asks GET /calendar/next for
// it and slides it up from the bottom (docs/rides.md, Next ride card).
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

// nextRideView is what the next-ride template draws.
type nextRideView struct {
	Ride     RideOcc
	Badge    dateBadge
	When     string // "Sat 8:00 AM · Start place"
	Faces    []RideRider
	Going    int
	Level    string // "B · 18–20 mph"
	LvName   string // "B", shown from 430px (the pace alone on narrower phones)
	LvMPH    string // "18–20 mph"
	Group    string // the pace group the I'm in form sends
	Token    string
	In       bool         // the member is on it
	InAs     string       // their group, once in
	Waiver   bool         // asks for the ride waiver, and they haven't one for the year
	Comments int          // the ride's comments, on the Comment button (ridecomments.go)
	Weather  *RideWeather // the forecast over the ride, when there is one (the Weather button)
}

// nextRide is GET /calendar/next: the card for this signed-in member's next
// ride, or 204 when there's nothing to show. ?after=<key> draws that ride's
// card, green once they're on it (site.js asks right after I'm in).
func (a *App) nextRide(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	m, in := a.signedIn(r)
	if !in || !a.nextRideFor(m) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	device := a.riderDevice(r)
	want := rideLevelsFor[m.Level]
	var o RideOcc
	var ok bool
	if key := r.URL.Query().Get("after"); key != "" {
		o, ok = a.store.Ride(key)
		ok = ok && a.takesImIn(o)
	} else {
		o, ok = a.pickNextRide(device, m.ID, want)
	}
	if !ok {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	v := nextRideView{Ride: o, Badge: o.Badge(), Going: o.AllGoing(), Token: a.formToken(), Comments: o.CommentCount()}
	var when []string
	if s := strings.TrimSpace(v.Badge.Wday + " " + timeLabel(o.Time)); s != "" {
		when = append(when, s)
	}
	if o.Place != "" {
		when = append(when, o.Place)
	}
	v.When = strings.Join(when, " · ")
	if f, ok := a.forecastFor(o); ok {
		v.Weather = &f
	}
	v.Faces = a.ridersWithPhotos(r, o.Riders)
	v.Faces = v.Faces[:min(len(v.Faces), 4)]
	if me := riderOf(o.CalRide, device, m.ID); me != nil {
		v.In, v.InAs = true, me.Group
	}
	v.Group = pickGroup(o, want)
	if v.In {
		v.Group = v.InAs
	}
	v.Level = rideLevelTag(o, v.Group, want)
	if name, mph, ok := strings.Cut(v.Level, " · "); ok {
		v.LvName, v.LvMPH = name, mph
	}
	if !v.In && o.AsksWaiver() {
		v.Waiver = !a.waiverCounts(m.ID, o.Date)
	}
	var buf bytes.Buffer
	if err := a.site.dynamic["nextride"].ExecuteTemplate(&buf, "next-ride", v); err != nil {
		log.Printf("next ride card: %v", err)
		http.Error(w, "Something went wrong.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(buf.Bytes())
}

// pickNextRide is the soonest ride in the coming week the member can still
// join and isn't on (community rides too), not one that has rolled out.
// When several fall on that day, one at a level that suits their answer on
// the join form comes first.
func (a *App) pickNextRide(device string, member int, want []string) (RideOcc, bool) {
	today := a.today()
	todayS, clock := a.clock()
	var day []RideOcc
	for _, o := range a.store.Rides(today, today.AddDate(0, 0, nextRideDays)) {
		if len(day) > 0 && o.Date != day[0].Date {
			break
		}
		if !a.takesImIn(o) || rolledOut(o.Date, o.Time, todayS, clock) || riderOf(o.CalRide, device, member) != nil {
			continue
		}
		day = append(day, o)
	}
	if len(day) == 0 {
		return RideOcc{}, false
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
