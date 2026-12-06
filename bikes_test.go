package main

import (
	"strings"
	"testing"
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
	if !strings.Contains(card, `<span class="rc-bike"><svg class="ic"`) || !strings.Contains(card, "</svg>Gravel</span>") {
		t.Errorf("the card shows the bike: %s", card)
	}
}

// The ride page shows the bike as a chip, and the admin's pick is saved.
func TestRideBikeChip(t *testing.T) {
	a, h, _ := rideApp(t)
	r, _ := a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, 2).Format("2006-01-02"), Time: "08:00", Name: "Trail Night", Bike: "mtb"})
	p := do(t, h, nil, "GET", "/calendar/ride/"+r.Key, "", nil).Body.String()
	if !strings.Contains(p, `<span class="ride-chip bike"><svg class="ic"`) || !strings.Contains(p, "</svg>Mountain bike</span>") {
		t.Error("the ride page shows a Mountain bike chip")
	}
}
