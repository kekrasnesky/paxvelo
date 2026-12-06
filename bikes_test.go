package main

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

// A ride's bike: the admin's pick, else a guess from its words, else road;
// events and virtual rides have none.
func TestRideBike(t *testing.T) {
	bike := func(c CalRide) string {
		if b := (RideOcc{CalRide: c}).BikeType(); b != nil {
			return b.Key
		}
		return ""
	}
	for _, c := range []struct {
		ride CalRide
		want string
	}{
		{CalRide{Name: "Saturday Social"}, "road"},
		{CalRide{Name: "Gravel Explorer"}, "gravel"},
		{CalRide{Name: "Mountain bike at Myrtle Point"}, "mtb"},
		{CalRide{Name: "MoNR"}, "mtb"},
		{CalRide{Name: "ThoNR"}, "mtb"},
		{CalRide{Name: "Night ride", Details: "MTB trails at St. Mary's River"}, "mtb"},
		{CalRide{Name: "Gravel Explorer", Bike: "road"}, "road"},
		{CalRide{Name: "Club meeting", Kind: "meeting"}, ""},
		{CalRide{Name: "Zwift Spin", Virtual: "yes"}, ""},
	} {
		if got := bike(c.ride); got != c.want {
			t.Errorf("%q: %q, want %q", c.ride.Name, got, c.want)
		}
	}
	if cleanBike("gravel") != "gravel" || cleanBike("unicycle") != "" {
		t.Error("only the known bikes are kept")
	}
	card := string(rideCard(RideOcc{Key: "r1", CalRide: CalRide{Date: "2026-12-05", Name: "Gravel Explorer"}}))
	if !strings.Contains(card, `<span class="rc-mark rc-mark-bike" title="Gravel"><svg class="ic"`) {
		t.Errorf("the card's square shows the bike: %s", card)
	}
}

// The ride page shows the bike as a chip, and the admin's pick is saved.
func TestRideBikeChip(t *testing.T) {
	a, h, _ := rideApp(t)
	r, _ := a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, 2).Format("2006-01-02"), Time: "08:00", Name: "Trail Night", Bike: "mtb"})
	if cal := do(t, h, nil, "GET", "/calendar?m="+r.Date[:7], "", nil).Body.String(); !strings.Contains(cal, `<span class="cal-bike" title="Mountain bike">`) {
		t.Error("the calendar shows the bike before the time")
	}
	if s := (RideSeries{Name: "ThoNR"}).BikeType(); s == nil || s.Key != "mtb" {
		t.Error("a weekly ride gets its bike too")
	}
	p := do(t, h, nil, "GET", "/calendar/ride/"+r.Key, "", nil).Body.String()
	if !strings.Contains(p, `<span class="ride-chip bike"><svg class="ic"`) || !strings.Contains(p, "</svg>Mountain bike</span>") {
		t.Error("the ride page shows a Mountain bike chip")
	}
}

// Someone adding a ride picks its bike; an event drops it; the form shows
// the three bikes.
func TestAddRideBike(t *testing.T) {
	a, h, _ := testApp(t)
	a.store.SetClubPIN("8356")
	date := a.today().AddDate(0, 0, 3).Format(time.DateOnly)
	if page := do(t, h, nil, "GET", "/calendar/new", "", nil).Body.String(); strings.Count(page, `name="bike"`) != 3 || !strings.Contains(page, "</svg>Gravel</span>") {
		t.Error("the form offers Road, Gravel and Mountain bike")
	}
	post := func(name, kind, bike string) {
		v := url.Values{"date": {date}, "time": {"09:00"}, "name": {name}, "kind": {kind}, "bike": {bike}, "official": {"yes"},
			"leader_name": {"Pat Rider"}, "pin": {"8356"}, "ft": {oldToken(a)}}
		ct, body := form(v)
		do(t, h, nil, "POST", "/calendar/new", ct, body)
	}
	post("Sunday Spin", "", "gravel")
	post("Holiday Party", "social", "mtb")
	post("Wednesday Ride", "", "unicycle")
	got := map[string]string{}
	for _, o := range a.store.Rides(a.today(), a.today().AddDate(0, 0, 7)) {
		got[o.Name] = o.Bike
	}
	if got["Sunday Spin"] != "gravel" || got["Holiday Party"] != "" || got["Wednesday Ride"] != "" {
		t.Errorf("bikes saved: %v", got)
	}
}
