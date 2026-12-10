package main

import (
	"strings"
	"testing"
)

// The going count adds who tapped Join ride to who joined on Strava, counting
// someone who did both once, on the ride page, its phone bar, the cards and
// the calendar lists; the Details row still says how many joined on Strava.
func TestAllGoing(t *testing.T) {
	strava := &StravaInfo{Going: 5, Names: []string{"Karl K.", "Pat R.", "Sam T.", "Jo B.", "Pat L."}}
	for _, c := range []struct {
		riders []string
		want   int
	}{
		{nil, 5},
		{[]string{"Karl Krasnesky"}, 5},
		{[]string{"karl k"}, 5},
		{[]string{"Karl"}, 5},
		{[]string{"Karl Smith"}, 6},
		{[]string{"Pat Rivera", "Pat Lee", "Pat Rivera"}, 6},
		{[]string{"Dana Newcomb"}, 6},
	} {
		o := RideOcc{CalRide: CalRide{Strava: strava}}
		for _, n := range c.riders {
			o.Riders = append(o.Riders, RideRider{Name: n})
		}
		if got := o.AllGoing(); got != c.want {
			t.Errorf("%v: %d, want %d", c.riders, got, c.want)
		}
	}
	if got := (RideOcc{CalRide: CalRide{Riders: []RideRider{{Name: "A B"}}}}).AllGoing(); got != 1 {
		t.Errorf("no Strava: %d", got)
	}
	// Older data has the count without names: nobody can be matched.
	if got := (RideOcc{CalRide: CalRide{Strava: &StravaInfo{Going: 3}, Riders: []RideRider{{Name: "A B"}}}}).AllGoing(); got != 4 {
		t.Errorf("no names: %d", got)
	}

	a, h, _ := rideApp(t)
	day := a.today().AddDate(0, 0, 2).Format("2006-01-02")
	o, err := a.store.AddRide(CalRide{Date: day, Time: "08:30", Name: "SaMR", Place: "Beanery",
		StravaURL: "https://www.strava.com/clubs/10197/group_events/1", Strava: strava,
		Riders: []RideRider{{ID: "a", Name: "Karl Krasnesky"}, {ID: "b", Name: "Dana Newcomb"}}})
	if err != nil {
		t.Fatal(err)
	}
	page := do(t, h, nil, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String()
	for _, want := range []string{"6 people are going", "<b>6 going</b>", "5 going on Strava"} {
		if !strings.Contains(page, want) {
			t.Errorf("ride page is missing %q", want)
		}
	}
	if got, _ := a.store.Ride(o.Key); got.GoingCount() != 6 || !strings.Contains(got.Meta(), "6 going") {
		t.Errorf("cards and lists: %d %q", got.GoingCount(), got.Meta())
	}
}
