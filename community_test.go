package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Someone adding to the calendar says whether it's a PaxVelo event. A "No"
// shows it as a community ride: labelled, with no loaner bikes, waiver code
// or first-ride waiver.
func TestCommunityRide(t *testing.T) {
	a, h, _ := testApp(t)
	a.store.SetClubPIN("8356")
	date := a.today().AddDate(0, 0, 3).Format(time.DateOnly)
	post := func(name, official string) *http.Response {
		v := url.Values{"date": {date}, "time": {"09:00"}, "name": {name}, "pace": {"1"}, "leader_name": {"Pat Rider"},
			"pin": {"8356"}, "ft": {oldToken(a)}}
		if official != "" {
			v.Set("official", official)
		}
		ct, body := form(v)
		return do(t, h, nil, "POST", "/calendar/new", ct, body).Result()
	}
	if w := post("Unanswered", ""); w.StatusCode != http.StatusBadRequest {
		t.Errorf("no answer to the PaxVelo question: %d", w.StatusCode)
	}
	post("Club Ride", "yes")
	post("Trail Ride", "no")
	var club, mtb RideOcc
	for _, o := range a.store.Rides(a.today(), a.today().AddDate(0, 0, 7)) {
		switch o.Name {
		case "Club Ride":
			club = o
		case "Trail Ride":
			mtb = o
		}
	}
	if club.Key == "" || mtb.Key == "" || club.Unofficial || !mtb.Unofficial {
		t.Fatalf("club %+v\nmtb %+v", club, mtb)
	}
	if !a.loanerOpen(club) || a.loanerOpen(mtb) {
		t.Error("loaner bikes are for club rides only")
	}
	page := do(t, h, nil, "GET", "/calendar/ride/"+mtb.Key, "", nil).Body.String()
	for _, bad := range []string{"Borrow a club bike", "/qr/ride-waiver", "First club ride", "<h2>Ride leader"} {
		if strings.Contains(page, bad) {
			t.Errorf("community ride page has %q", bad)
		}
	}
	if strings.Contains(page, "the club waiver and insurance don’t cover it") {
		t.Error("community ride page has no notice")
	}
	if page := do(t, h, nil, "GET", "/calendar/ride/"+club.Key, "", nil).Body.String(); strings.Contains(page, "Community ride") || !strings.Contains(page, "Borrow a club bike") {
		t.Error("club ride page")
	}
	if cal := do(t, h, nil, "GET", "/calendar?m="+date[:7], "", nil).Body.String(); !strings.Contains(cal, "community-tag") {
		t.Error("the calendar labels the community ride")
	}
	ct, body := form(loanerForm(a, a.store.LoanerBikes()[3].ID, nil))
	if w := do(t, h, nil, "POST", loanerPath(mtb.Key), ct, body); w.Code != http.StatusBadRequest {
		t.Errorf("asking for a loaner on a community ride: %d", w.Code)
	}
}

// A bike marked Not available leaves the public pages; with none available,
// the ride waiver and home page stop offering loaner bikes.
func TestLoanerNotAvailable(t *testing.T) {
	a, h, admin := testApp(t)
	ride, _ := a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, 4).Format(time.DateOnly), Name: "Shop Ride"})
	bikes := a.store.LoanerBikes()
	xs, xl := bikes[0], bikes[3]
	off := func(b LoanerBike) string {
		ct, body := form(url.Values{"id": {strconv.Itoa(b.ID)}, "size": {b.Size}, "fits": {b.Fits}, "bike": {b.Bike}, "ready": {""}})
		return do(t, h, admin, "POST", "/admin/loaners/bikes", ct, body).Header().Get("Location")
	}
	off(xs)
	page := do(t, h, nil, "GET", "/calendar/ride/"+ride.Key, "", nil).Body.String()
	if strings.Contains(page, "Trek Domane") || !strings.Contains(page, "Synapse") {
		t.Error("a bike that's not available leaves the ride page")
	}
	// A rider holding the XL: marking it off says so.
	if _, err := a.store.RequestLoaner(LoanerRequest{Bike: xl.ID, RideKey: ride.Key, RideDate: ride.Date, Name: "Sam", Email: "sam@example.com"}); err != nil {
		t.Fatal(err)
	}
	if loc := off(xl); !strings.Contains(loc, "err=bike-held-off") {
		t.Errorf("marking a reserved bike off: %s", loc)
	}
	if page := do(t, h, nil, "GET", "/calendar/ride/"+ride.Key, "", nil).Body.String(); strings.Contains(page, "Borrow a club bike") {
		t.Error("no bikes available: no loaner section")
	}
	waiver := do(t, h, nil, "GET", "/ride-waiver?bike=loaner", "", nil).Body.String()
	if strings.Contains(waiver, `value="loaner"`) || !strings.Contains(waiver, `name="bike" value="own"`) {
		t.Error("the ride waiver stops offering a loaner bike")
	}
	if a.store.AnyLoanerReady() {
		t.Error("none ready")
	}
}

// A community ride is never flagged as needing a leader: its line names
// whoever leads it, or is blank (its Community tag says the rest), never red.
func TestCommunityRideLeaderLine(t *testing.T) {
	o := RideOcc{Key: "r1", CalRide: CalRide{Name: "Trail Day", Date: "2026-12-05", Unofficial: true, Groups: []string{"Fast", "Social"}}}
	if got := o.LeaderSummary(); got != "" {
		t.Errorf("no leaders: %q", got)
	}
	if o.Status() != "community" {
		t.Errorf("status %q should not be open or partial", o.Status())
	}
	o.Leaders = []Leader{{Group: "Fast", Name: "Sam R."}}
	if got := o.LeaderSummary(); got != "Sam R." {
		t.Errorf("with a leader: %q", got)
	}
	o.Unofficial = false
	if got := o.LeaderSummary(); got != "Needs 1 more leader" {
		t.Errorf("a club ride still asks for leaders: %q", got)
	}
}

// Nor anywhere else: the calendar's pop-up card, the admin ride list and the
// newsletter's rides block leave the empty leader spots out.
func TestCommunityRideNeverNeedsALeader(t *testing.T) {
	a, h, _ := testApp(t)
	date := a.today().AddDate(0, 0, 3).Format(time.DateOnly)
	a.store.AddRide(CalRide{Date: date, Time: "18:00", Name: "ThONR", Place: "Salem lot 1", Unofficial: true, Groups: []string{"Fast", "Social"}})
	cal := do(t, h, nil, "GET", "/calendar?m="+date[:7], "", nil).Body.String()
	_, pop, _ := strings.Cut(cal, `<strong class="cal-pop-name">ThONR`)
	pop, _, _ = strings.Cut(pop, "cal-pop-go")
	if pop == "" || strings.Contains(pop, "Needs") {
		t.Errorf("the pop-up card asks for a leader: %s", pop)
	}
	_, row, _ := strings.Cut(do(t, h, adminCookie(a), "GET", "/admin/rides", "", nil).Body.String(), ">ThONR</a>")
	row, _, _ = strings.Cut(row, "</tr>")
	if strings.Contains(row, "needs a leader") {
		t.Errorf("the admin list asks for a leader: %s", row)
	}
	found := false
	for _, r := range a.issueRides(Issue{}).Rides {
		if r.Name == "ThONR" {
			found = true
			if r.Open != 0 || len(r.Slots) != 0 {
				t.Errorf("the newsletter asks for a leader: %+v", r)
			}
		}
	}
	if !found {
		t.Error("the newsletter should still list it")
	}
}

// A club member can lead a community ride: someone with the club PIN, or a
// paid-up member signed in, takes its empty spot, and can then cancel it.
// Without the PIN, nobody can.
func TestLeadCommunityRide(t *testing.T) {
	a, h, _ := testApp(t)
	date := a.today().AddDate(0, 0, 2).Format(time.DateOnly)
	ride, _ := a.store.AddRide(CalRide{Date: date, Time: "18:00", Name: "Thursday Night MTB", Unofficial: true})
	post := func(c *http.Cookie, path string, v url.Values) string {
		v.Set("ft", oldToken(a))
		ct, body := form(v)
		return do(t, h, c, "POST", "/calendar/ride/"+ride.Key+path, ct, body).Header().Get("Location")
	}
	page := func(c *http.Cookie) string {
		return do(t, h, c, "GET", "/calendar/ride/"+ride.Key, "", nil).Body.String()
	}

	if strings.Contains(page(nil), `/lead"`) {
		t.Error("with no club PIN, a visitor can't lead a community ride")
	}
	if loc := post(nil, "/lead", url.Values{"leader_name": {"Mike O'Grady"}}); !strings.Contains(loc, "err=pinneeded") {
		t.Errorf("no PIN set: %q", loc)
	}

	a.store.SetClubPIN("1144")
	if p := page(nil); !strings.Contains(p, `/lead"`) || !strings.Contains(p, `placeholder="Club PIN"`) {
		t.Error("with the PIN on, the page offers I'll lead with a PIN box")
	}
	if loc := post(nil, "/lead", url.Values{"leader_name": {"Mike O'Grady"}}); !strings.Contains(loc, "err=pinneeded") {
		t.Errorf("no PIN typed: %q", loc)
	}
	if loc := post(nil, "/lead", url.Values{"leader_name": {"Mike O'Grady"}, "pin": {"9999"}}); !strings.Contains(loc, "err=pin") {
		t.Errorf("wrong PIN: %q", loc)
	}
	if loc := post(nil, "/lead", url.Values{"leader_name": {"Mike O'Grady"}, "pin": {"1144"}}); !strings.Contains(loc, "ok=led") {
		t.Fatalf("leading with the PIN: %q", loc)
	}
	if o, _ := a.store.Ride(ride.Key); o.LeaderSummary() != "Mike O'Grady" || o.Status() != "community" {
		t.Errorf("after leading: %q %q", o.LeaderSummary(), o.Status())
	}
	if p := page(nil); strings.Contains(p, `/lead"`) || !strings.Contains(p, "Leading this ride?") {
		t.Error("once led, no I'll lead, and the leader can manage it")
	}
	if loc := post(nil, "/status", url.Values{"leader_name": {"mike o'grady"}, "pin": {"1144"}, "status": {"cancel"}}); !strings.Contains(loc, "ok=cancelled") {
		t.Errorf("the new leader cancels: %q", loc)
	}
	if o, _ := a.store.Ride(ride.Key); !o.Cancelled {
		t.Error("the ride should be cancelled")
	}

	// A paid-up member signed in needs no PIN; one whose dues lapsed does.
	other, _ := a.store.AddRide(CalRide{Date: date, Time: "09:00", Name: "Saturday Trails", Unofficial: true})
	ride = other
	year := a.cfg.ThisYear()
	lapsed, _, _ := a.store.Join(memberDetails{Name: "Lee Lapsed", Email: "lee@example.com", Plan: "individual"}, year)
	paid, _, _ := a.store.Join(memberDetails{Name: "Pat Paid", Email: "pat@example.com", Plan: "individual"}, year)
	a.store.SetPaid(paid.ID, year, true)
	lc, pc := signIn(t, a, h, lapsed, "/calendar"), signIn(t, a, h, paid, "/calendar")
	if !strings.Contains(page(lc), `placeholder="Club PIN"`) || strings.Contains(page(pc), `placeholder="Club PIN"`) {
		t.Error("the PIN box is for anyone not signed in with dues paid")
	}
	if loc := post(lc, "/lead", url.Values{}); !strings.Contains(loc, "err=pinneeded") {
		t.Errorf("lapsed member without the PIN: %q", loc)
	}
	if loc := post(pc, "/lead", url.Values{}); !strings.Contains(loc, "ok=led") {
		t.Errorf("paid-up member: %q", loc)
	}
	if o, _ := a.store.Ride(ride.Key); o.LeaderSummary() != "Pat Paid" {
		t.Errorf("leader %q", o.LeaderSummary())
	}
}
