package main

import (
	"encoding/json"
	"net/http"
)

// Join ride on ride cards: the home page's Coming up, the calendar's Coming
// up and its pop-up card each carry a Join ride button (ridecard.go,
// calendar.html) on rides that take it ("in" in the data and routes). Those
// pages are the same cached HTML for everyone, so the button is drawn the
// same for all; site.js asks
// GET /calendar/mine which of the rides this device or signed-in member is
// on, and a signed-in member's tap posts Join ride (or Can't make it) without
// leaving the page. Anyone else's tap opens the ride page's form.

// mineDays is how far ahead /calendar/mine looks, as far as the lists go.
const mineDays = 120

// withJoin marks the rides that take Join ride, for their cards' button: not
// an event tied to an invitation, which takes RSVPs instead (like
// takesImIn; withRSVPs has already added those).
func (a *App) withJoin(rides []RideOcc) {
	for i := range rides {
		rides[i].Joinable = a.canJoin(rides[i].CalRide) && rides[i].RSVP == nil
	}
}

// withJoinMonth marks a month's rides, for the pop-up card's button.
func (a *App) withJoinMonth(m *calMonth) {
	for _, wk := range m.Weeks {
		for _, d := range wk {
			a.withJoin(d.Rides)
		}
	}
	for _, d := range m.Days {
		a.withJoin(d.Rides)
	}
}

// myRides is GET /calendar/mine: the keys of the coming rides this device
// (its pv_rider code) or the signed-in member is on, and nothing else
// about them. Signed in, also a form token for the cards' Join ride, and the
// rides that ask for the ride waiver when they have none for that year
// (their tap opens the ride page instead).
func (a *App) myRides(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	out := struct {
		Token  string   `json:"ft,omitempty"`
		In     []string `json:"in"`
		Waiver []string `json:"waiver,omitempty"`
		Signed bool     `json:"signed"`
	}{In: []string{}}
	device := a.riderDevice(r)
	m, signed := a.signedIn(r)
	if !signed {
		m = Member{}
	}
	if device != "" || signed {
		today := a.today()
		waiver := map[string]bool{} // by year
		for _, o := range a.store.Rides(today, today.AddDate(0, 0, mineDays)) {
			if !a.takesImIn(o) {
				continue
			}
			if riderOf(o.CalRide, device, m.ID) != nil {
				out.In = append(out.In, o.Key)
				continue
			}
			if !signed || !o.AsksWaiver() {
				continue
			}
			y := o.Date
			if len(y) > 4 {
				y = y[:4]
			}
			has, ok := waiver[y]
			if !ok {
				has = a.waiverCounts(m.ID, o.Date)
				waiver[y] = has
			}
			if !has {
				out.Waiver = append(out.Waiver, o.Key)
			}
		}
	}
	if signed {
		out.Token, out.Signed = a.formToken(), true
	}
	json.NewEncoder(w).Encode(out)
}
