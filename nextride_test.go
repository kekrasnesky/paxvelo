package main

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// nextRideApp is a club with no weekly rides, the card on for everyone and
// a signed-in member who answered "new" on the join form.
func nextRideApp(t *testing.T) (*App, http.Handler, Member, *http.Cookie, func(int) string) {
	t.Helper()
	a, h, _ := testApp(t)
	a.store.mu.Lock()
	a.store.d.Series = nil
	a.store.mu.Unlock()
	a.store.SetNextRideCard(nextRideAll)
	m, _, err := a.store.Join(memberDetails{Name: "Nora Newcomb", Email: "nora@example.com", Plan: "individual", Level: "new"}, time.Now().Year())
	if err != nil {
		t.Fatal(err)
	}
	day := func(n int) string { return a.today().AddDate(0, 0, n).Format("2006-01-02") }
	return a, h, m, signIn(t, a, h, m, ""), day
}

// signedWaiver gives a member their yearly waiver for the year of date.
func signedWaiver(a *App, m Member, date string) {
	y, _ := strconv.Atoi(date[:4])
	a.store.mu.Lock()
	a.store.d.Waivers = append(a.store.d.Waivers, &Waiver{ID: len(a.store.d.Waivers) + 1, MemberID: m.ID, Year: y, Name: m.Name, Email: m.Email})
	a.store.mu.Unlock()
}

func TestNextRideCard(t *testing.T) {
	a, h, m, in, day := nextRideApp(t)
	get := func(c *http.Cookie, q string) (int, string) {
		w := do(t, h, c, "GET", "/calendar/next"+q, "", nil)
		if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
			t.Errorf("Cache-Control %q", cc)
		}
		return w.Code, w.Body.String()
	}
	if code, _ := get(nil, ""); code != http.StatusNoContent {
		t.Fatalf("signed out: %d", code)
	}
	strip := func(what string) { // no ride: the card is the strip, with what's left to do
		t.Helper()
		code, body := get(in, "")
		if code != http.StatusOK || strings.Contains(body, `<section class="mm-ride`) || !strings.Contains(body, `<span class="mm-due">3 to do</span>`) ||
			!strings.Contains(body, `<button type="button" class="mm-tap" aria-expanded="false">My Membership`) || strings.Contains(body, `id="waiver"`) || !strings.Contains(body, `href="/membership#waiver" data-open`) {
			t.Errorf("%s: %d\n%s", what, code, body)
		}
	}
	strip("no rides")

	// One beyond the week is skipped.
	a.store.AddRide(CalRide{Date: day(9), Time: "08:00", Name: "Far Away"})
	strip("too far")

	o, _ := a.store.AddRide(CalRide{Date: day(3), Time: "08:00", Name: "Coffee Spin", Place: "Leonardtown Square", Level: "social"})
	signedWaiver(a, m, o.Date)
	code, body := get(in, "")
	if code != http.StatusOK {
		t.Fatalf("a ride in the week: %d", code)
	}
	for _, want := range []string{`class="mm"`, `data-key="` + o.Key + `"`, `class="mr-join"`, `action="/calendar/ride/` + o.Key + `/in"`,
		`name="from" value="card"`, `name="website"`, "Coffee Spin", "Leonardtown Square", `title="Social · 16–18 mph"`, `class="mm-x"`,
		`class="mr-pill mr-cbtn"`, `<form class="mr-cform" method="post" action="/calendar/ride/` + o.Key + `/comment">`} {
		if !strings.Contains(body, want) {
			t.Errorf("card is missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "mr-count") {
		t.Error("nobody going: no count")
	}

	// Join ride from the card, at once (a 0-second token): counted, and the card turns green.
	ft := regexp.MustCompile(`name="ft" value="([^"]+)"`).FindStringSubmatch(body)[1]
	ct, b := form(url.Values{"ft": {ft}, "from": {"card"}})
	w := do(t, h, in, "POST", "/calendar/ride/"+o.Key+"/in", ct, b)
	if loc := w.Header().Get("Location"); !strings.Contains(loc, "ok=in") {
		t.Fatalf("signed-in Join ride with a fresh token: %q", loc)
	}
	if got, _ := a.store.Ride(o.Key); len(got.Riders) != 1 || got.Riders[0].Member != m.ID {
		t.Fatalf("riders: %+v", got.Riders)
	}
	if wk := a.stats.Weeks()[a.stats.weekOf(time.Now())]; wk.CardIns != 1 {
		t.Errorf("card Join rides: %d", wk.CardIns)
	}
	// Opened again later, the card keeps the ride they're on, green, and a
	// later ride doesn't take its place.
	later, _ := a.store.AddRide(CalRide{Date: day(4), Time: "08:00", Name: "Later Spin"})
	if _, body := get(in, ""); !strings.Contains(body, `class="mm-ride is-in"`) || !strings.Contains(body, `data-key="`+o.Key+`"`) || strings.Contains(body, "Later Spin") {
		t.Errorf("already in: %s", body)
	}
	a.store.DeleteRide(later.Key)
	code, body = get(in, "?after="+o.Key)
	if code != http.StatusOK || !strings.Contains(body, `class="mm-ride is-in"`) || !strings.Contains(body, "You’re in") ||
		!strings.Contains(body, `<form class="mr-out" method="post" action="/calendar/ride/`+o.Key+`/out"><button class="mr-going"`) || strings.Contains(body, "mr-join") || !strings.Contains(body, "1 going") || !strings.Contains(body, `class="mr-cform"`) {
		t.Errorf("after Join ride: %d\n%s", code, body)
	}

	// You're in, tapped: off the ride, and the card offers Join ride again.
	ct, b = form(url.Values{})
	if loc := do(t, h, in, "POST", "/calendar/ride/"+o.Key+"/out", ct, b).Header().Get("Location"); !strings.Contains(loc, "ok=out") {
		t.Fatalf("You're in from the card: %q", loc)
	}
	if got, _ := a.store.Ride(o.Key); len(got.Riders) != 0 {
		t.Fatalf("still on it: %+v", got.Riders)
	}
	if code, body = get(in, "?after="+o.Key); code != http.StatusOK || !strings.Contains(body, `class="mr-join"`) || strings.Contains(body, "mr-going") {
		t.Errorf("after You're in: %d\n%s", code, body)
	}

	// A signed-out visitor's fresh token is still refused.
	ct, b = form(url.Values{"ft": {a.formToken()}, "rider_name": {"Bot Rider"}})
	if loc := do(t, h, nil, "POST", "/calendar/ride/"+o.Key+"/in", ct, b).Header().Get("Location"); !strings.Contains(loc, "err=expired") {
		t.Errorf("signed out with a 0-second token: %q", loc)
	}

	// The switch.
	a.store.SetNextRideCard(nextRideOff)
	if code, _ := get(in, "?after="+o.Key); code != http.StatusNoContent {
		t.Errorf("switched off: %d", code)
	}
	a.store.SetNextRideCard(nextRideBoard)
	a.store.AddAdmin("Nora Newcomb", "nora@example.com", "")
	if code, _ := get(in, "?after="+o.Key); code != http.StatusNoContent {
		t.Errorf("board only, Nora is an admin but not on the board: %d", code)
	}
	a.store.SetBoard([]BoardMember{{Name: "Nora Newcomb", Role: "Secretary", Member: m.ID}})
	if code, _ := get(in, "?after="+o.Key); code != http.StatusOK {
		t.Errorf("board only, Nora on the board: %d", code)
	}
}

// A ride that asks for the waiver offers it instead of Join ride, until the
// member has one for the year.
func TestNextRideWaiver(t *testing.T) {
	a, h, m, in, day := nextRideApp(t)
	o, _ := a.store.AddRide(CalRide{Date: day(2), Time: "09:00", Name: "Hills"})
	body := do(t, h, in, "GET", "/calendar/next", "", nil).Body.String()
	if !strings.Contains(body, "Sign the ride waiver") || !strings.Contains(body, `href="/ride-waiver"`) || strings.Contains(body, "mr-join") || !strings.Contains(body, `class="mr-pill mr-cbtn"`) || !strings.Contains(body, `class="mr-cform"`) {
		t.Errorf("no waiver yet:\n%s", body)
	}
	signedWaiver(a, m, o.Date)
	body = do(t, h, in, "GET", "/calendar/next", "", nil).Body.String()
	if strings.Contains(body, "Sign the ride waiver") || !strings.Contains(body, "mr-join") {
		t.Errorf("waiver signed:\n%s", body)
	}
	// A virtual ride never asks.
	a.store.AddRide(CalRide{Date: day(1), Time: "18:00", Name: "Zwift Social", Virtual: "yes"})
	if body := do(t, h, in, "GET", "/calendar/next", "", nil).Body.String(); !strings.Contains(body, "Zwift Social") || strings.Contains(body, "Sign the ride waiver") {
		t.Errorf("virtual ride:\n%s", body)
	}
}

// On the soonest day, a ride at the member's level comes first, and its
// pace group that suits them is the one Join ride sends.
func TestNextRideLevelPreference(t *testing.T) {
	a, h, m, in, day := nextRideApp(t)
	signedWaiver(a, m, day(2))
	race, _ := a.store.AddRide(CalRide{Date: day(2), Time: "07:00", Name: "Race Pace", Level: "elite"})
	a.store.AddRide(CalRide{Date: day(2), Time: "09:00", Name: "Easy Spin", Level: "social"})
	a.store.AddRide(CalRide{Date: day(4), Time: "07:00", Name: "Later Social", Level: "social"})
	if body := do(t, h, in, "GET", "/calendar/next", "", nil).Body.String(); !strings.Contains(body, "Easy Spin") {
		t.Errorf("Nora (new) should get the social ride that day:\n%s", body)
	}
	// The ride she's on that day beats the one at her level.
	a.store.UpdateRide(race.Key, func(r *CalRide) error { r.Riders = append(r.Riders, RideRider{Name: m.Name, Member: m.ID}); return nil })
	if body := do(t, h, in, "GET", "/calendar/next", "", nil).Body.String(); !strings.Contains(body, "Race Pace") || !strings.Contains(body, "is-in") {
		t.Errorf("Nora is on Race Pace:\n%s", body)
	}

	// Pace groups: a member who answered "experienced" gets the B group.
	a2, h2, _, _, day2 := nextRideApp(t)
	pro, _, _ := a2.store.Join(memberDetails{Name: "Ed Expert", Email: "ed@example.com", Plan: "individual", Level: "experienced"}, time.Now().Year())
	signedWaiver(a2, pro, day2(1))
	a2.store.AddRide(CalRide{Date: day2(1), Time: "08:00", Name: "Saturday Group Ride", Level: "intermediate elite", Groups: []string{"A group", "B group"}})
	body := do(t, h2, signIn(t, a2, h2, pro, ""), "GET", "/calendar/next", "", nil).Body.String()
	if !strings.Contains(body, `name="group" value="B group"`) || !strings.Contains(body, `title="B · 18–20 mph"`) {
		t.Errorf("pace group:\n%s", body)
	}
}

// A community ride is offered like a club ride, labelled Community ride, and
// never asks for the club's waiver.
func TestNextRideCommunity(t *testing.T) {
	a, h, _, in, day := nextRideApp(t)
	trail, _ := a.store.AddRide(CalRide{Date: day(1), Time: "18:30", Name: "Trail Night", Unofficial: true})
	w := do(t, h, in, "GET", "/calendar/next", "", nil)
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, "Trail Night") || !strings.Contains(body, `class="mr-label"><span class="mr-kind">Community ride<`) || !strings.Contains(body, `<h2 class="mm-h mr-h">Next ride</h2>`) || !strings.Contains(body, `class="mr-join"`) || strings.Contains(body, "Sign the ride waiver") {
		t.Errorf("community ride card: %d %s", w.Code, body)
	}
	a.store.AddRide(CalRide{Date: day(2), Time: "08:00", Name: "Club Spin"})
	a.store.UpdateRide(trail.Key, func(c *CalRide) error { c.Date = day(3); return nil })
	if body := do(t, h, in, "GET", "/calendar/next", "", nil).Body.String(); !strings.Contains(body, `class="mr-label"><span class="mr-kind same">Next ride<`) {
		t.Errorf("a club ride's label: %s", body)
	}
}

// With a forecast, the card has a Weather button (the start's temperature)
// and the ride page's hours, hidden until it's pressed; without one, neither.
func TestNextRideWeather(t *testing.T) {
	a, h, m, in, day := nextRideApp(t)
	o, _ := a.store.AddRide(CalRide{Date: day(2), Time: "08:00", Name: "Coffee Spin"})
	signedWaiver(a, m, o.Date)
	card := func() string { return do(t, h, in, "GET", "/calendar/next", "", nil).Body.String() }
	if c := card(); strings.Contains(c, "mr-wbtn") || strings.Contains(c, "mr-weather") {
		t.Errorf("no forecast, no weather: %s", c)
	}
	srv, _ := fakeNWS(t)
	a.weather = newWeather(a.cfg.SiteURL)
	a.weather.Base = srv.URL
	a.readWeather(context.Background())
	c := card()
	if !strings.Contains(c, `class="mr-pill mr-wbtn`) || !strings.Contains(c, `<span>61°</span>`) || !strings.Contains(c, `<div class="mr-sec" id="mr-weather">`) || !strings.Contains(c, `<span class="wx-at">8 AM</span>`) {
		t.Errorf("weather button and hours: %s", c)
	}
}

// An event can be the next ride card too, labelled Next event (or Community
// event), and never asks for the waiver.
func TestNextRideEvent(t *testing.T) {
	a, h, _, in, day := nextRideApp(t)
	party, _ := a.store.AddRide(CalRide{Date: day(1), Time: "18:00", Name: "Holiday Party", Kind: "social"})
	body := do(t, h, in, "GET", "/calendar/next", "", nil).Body.String()
	if !strings.Contains(body, "Holiday Party") || !strings.Contains(body, `class="mr-label"><span class="mr-kind same">Next event<`) || !strings.Contains(body, `<h2 class="mm-h mr-h">Next event</h2>`) || !strings.Contains(body, `class="mr-join"`) || strings.Contains(body, "Sign the ride waiver") {
		t.Errorf("event card:\n%s", body)
	}
	a.store.UpdateRide(party.Key, func(c *CalRide) error { c.Unofficial = true; return nil })
	if body := do(t, h, in, "GET", "/calendar/next", "", nil).Body.String(); !strings.Contains(body, `class="mr-label"><span class="mr-kind">Community event<`) || strings.Contains(body, "Sign the ride waiver") {
		t.Errorf("community event card:\n%s", body)
	}
}

// A member with nothing left to do gets the card only with a ride (All set
// on the strip); /membership shows the same ride to them signed in, and not
// to their link opened without signing in.
func TestMembershipCardAllSet(t *testing.T) {
	a, h, _ := testApp(t)
	a.store.mu.Lock()
	a.store.d.Series = nil
	a.store.mu.Unlock()
	a.store.SetNextRideCard(nextRideAll)
	year := a.cfg.ThisYear()
	m, _, _ := a.store.Join(memberDetails{Name: "Ada Allset", Email: "ada@example.com", Plan: "family", Phone: "301-555-0100", EmergencyName: "Bo Allset", EmergencyPhone: "301-555-0101", Level: "some"}, year)
	a.store.SetPaid(m.ID, year, true)
	signedWaiver(a, m, strconv.Itoa(year))
	in := signIn(t, a, h, m, "")
	if w := do(t, h, in, "GET", "/calendar/next", "", nil); w.Code != http.StatusNoContent {
		t.Fatalf("all set, no ride: %d\n%s", w.Code, w.Body.String())
	}
	o, _ := a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, 1).Format("2006-01-02"), Time: "08:30", Name: "Saturday Social", Place: "Salem Lot 1", Level: "social"})
	signedWaiver(a, m, o.Date)
	card := do(t, h, in, "GET", "/calendar/next", "", nil).Body.String()
	for _, want := range []string{`data-key="` + o.Key + `|0"`, `All set</span>`, "Ada A., Family plan", "8:30 am, Salem Lot 1", `<i class="social"></i><i></i><i></i>`, "Join ride", "All set for "} {
		if !strings.Contains(card, want) {
			t.Errorf("card is missing %q:\n%s", want, card)
		}
	}
	if page := do(t, h, in, "GET", "/membership", "", nil).Body.String(); !strings.Contains(page, `<section class="mm-ride"`) || !strings.Contains(page, "<h1>My Membership</h1>") || strings.Contains(page, `class="mm-tap"`) {
		t.Errorf("signed in, the page has the ride:\n%s", page)
	}
	if page := do(t, h, nil, "GET", "/membership?t="+m.Token, "", nil).Body.String(); strings.Contains(page, `<section class="mm-ride`) || !strings.Contains(page, "All set for ") {
		t.Error("their link without signing in: no ride")
	}
}
