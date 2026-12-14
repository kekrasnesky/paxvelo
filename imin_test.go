package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// Anyone says "Join ride" with a name; the page shows who's going (short
// names, never emails), knows it's them by a cookie, lets them say "Can't
// make it", and tells the club inbox about a first club ride. Cancelling
// the ride or putting it back on emails the riders who left an email.
func TestImIn(t *testing.T) {
	a, h, notices := rideApp(t)
	var mu sync.Mutex
	var mails []string
	a.mailer.onSend = func(to, subject, body string) {
		if to == a.cfg.RidesEmail {
			return // the club inbox's notices are in notices
		}
		mu.Lock()
		mails = append(mails, to+"|"+subject+"|"+body)
		mu.Unlock()
	}
	day := func(n int) string { return a.today().AddDate(0, 0, n).Format("2006-01-02") }
	o, err := a.store.AddRide(CalRide{Date: day(2), Time: "08:00", Name: "Coffee Spin", Groups: []string{"A group", "B group"}})
	if err != nil {
		t.Fatal(err)
	}
	key := o.Key
	in := func(c *http.Cookie, v url.Values) *httptest.ResponseRecorder {
		v.Set("ft", oldToken(a))
		ct, body := form(v)
		return do(t, h, c, "POST", "/calendar/ride/"+key+"/in", ct, body)
	}
	page := func(c *http.Cookie) string { return do(t, h, c, "GET", "/calendar/ride/"+key, "", nil).Body.String() }

	if p := page(nil); !strings.Contains(p, `action="/calendar/ride/`+key+`/in"`) || !strings.Contains(p, `name="group"`) {
		t.Fatal("the ride page should have the Join ride form, with the pace groups")
	}
	// Sam: first ride, with an email and a group.
	w := in(nil, url.Values{"rider_name": {"Sam Rider"}, "email": {"Sam@Example.com"}, "group": {"B group"}, "first": {"1"}})
	if loc := w.Header().Get("Location"); !strings.Contains(loc, "ok=infirst") {
		t.Fatalf("Join ride: %q", loc)
	}
	var sam *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == riderCookie {
			sam = c
		}
	}
	if sam == nil || !sam.HttpOnly || sam.Path != "/calendar" {
		t.Fatalf("rider cookie: %+v", sam)
	}
	got, _ := a.store.Ride(key)
	if len(got.Riders) != 1 || got.Riders[0].Email != "sam@example.com" || got.Riders[0].Group != "B group" || !got.Riders[0].First {
		t.Fatalf("riders: %+v", got.Riders)
	}
	if d := got.Riders[0].Device; d == "" || d == sam.Value {
		t.Error("the data file should keep a hash of the cookie, not the cookie")
	}
	if n := clubNotices(a, notices); len(n) != 1 || !strings.Contains(n[0].subject, "First ride: Sam Rider") {
		t.Errorf("first-ride notice: %+v", n)
	}
	mine := page(sam)
	for _, want := range []string{"Can’t make it", `href="/ride-waiver"`, "Sam R."} {
		if !strings.Contains(mine, want) {
			t.Errorf("Sam's page is missing %q", want)
		}
	}
	if strings.Count(mine, `class="btn in-toggle" aria-pressed="true"`) != 2 {
		t.Error("a first ride can still be taken back, beside the waiver and in the bar")
	}
	other := page(nil)
	if !strings.Contains(other, "Sam R.") || strings.Contains(other, "You’re in") || strings.Contains(other, "sam@example.com") || strings.Contains(other, "Sam Rider") {
		t.Error("others see Sam's short name only")
	}

	// The same phone again updates its entry; no second notice.
	in(sam, url.Values{"rider_name": {"Samantha Rider"}})
	if got, _ := a.store.Ride(key); len(got.Riders) != 1 || got.Riders[0].Name != "Samantha Rider" || got.Riders[0].Email != "" {
		t.Errorf("update: %+v", got.Riders)
	}
	a.mailer.bg.Wait()
	mails = nil
	in(sam, url.Values{"rider_name": {"Sam Rider"}, "email": {"sam@example.com"}})
	a.mailer.bg.Wait()
	if len(mails) != 1 {
		t.Fatalf("expected address check: %v", mails)
	}
	confirmRideEmail(t, h, rideEmailToken(mails[0]))
	mails = nil
	if n := clubNotices(a, notices); len(n) != 1 {
		t.Errorf("notices after updating: %d", len(n))
	}
	// The form remembers the name on this phone for the next ride.
	o2, _ := a.store.AddRide(CalRide{Date: day(4), Name: "Hills"})
	if p := do(t, h, sam, "GET", "/calendar/ride/"+o2.Key, "", nil).Body.String(); !strings.Contains(p, `value="Sam Rider"`) {
		t.Error("the form should fill in the name used last time")
	}

	// Ann, on another phone, no email.
	in(nil, url.Values{"rider_name": {"Ann Lee"}})
	got, _ = a.store.Ride(key)
	if len(got.Riders) != 2 || got.Meta() != "2 going" {
		t.Errorf("two riders: %d, meta %q", len(got.Riders), got.Meta())
	}

	// Bad input.
	for v, code := range map[string]string{"": "err=ridername", "bad-email": "err=email"} {
		vals := url.Values{"rider_name": {"Bo"}}
		if v == "" {
			vals.Set("rider_name", "")
		} else {
			vals.Set("email", "not an email")
		}
		if loc := in(nil, vals).Header().Get("Location"); !strings.Contains(loc, code) {
			t.Errorf("%q: %q", v, loc)
		}
	}

	// Cancelling emails Sam (who left an email), not Ann; putting it back too.
	a.applyStatus(key, statusCancel, "Rain", "Jane", nil)
	a.mailer.bg.Wait()
	mu.Lock()
	if len(mails) != 1 || !strings.HasPrefix(mails[0], "sam@example.com|Cancelled: Coffee Spin") || !strings.Contains(mails[0], "Rain") {
		t.Errorf("cancel emails: %q", mails)
	}
	mails = nil
	mu.Unlock()
	if p := page(nil); strings.Contains(p, `/in"`) {
		t.Error("a cancelled ride shouldn't take Join ride")
	}
	a.applyStatus(key, statusOpen, "", "Jane", nil)
	a.mailer.bg.Wait()
	mu.Lock()
	if len(mails) != 1 || !strings.Contains(mails[0], "|Back on: Coffee Spin") {
		t.Errorf("put-back emails: %q", mails)
	}
	mu.Unlock()

	// Can't make it.
	ct, body := form(url.Values{})
	if loc := do(t, h, sam, "POST", "/calendar/ride/"+key+"/out", ct, body).Header().Get("Location"); !strings.Contains(loc, "ok=out") {
		t.Errorf("out: %q", loc)
	}
	if got, _ := a.store.Ride(key); len(got.Riders) != 1 || got.Riders[0].Name != "Ann Lee" {
		t.Errorf("after Sam's out: %+v", got.Riders)
	}
	// In, out and in again: back on the list, but the admins and the club
	// inbox heard about Sam once.
	for range 2 {
		in(sam, url.Values{"rider_name": {"Sam Rider"}, "first": {"1"}})
		if got, _ := a.store.Ride(key); len(got.Riders) != 2 {
			t.Fatalf("Sam back in: %+v", got.Riders)
		}
		do(t, h, sam, "POST", "/calendar/ride/"+key+"/out", ct, body)
	}
	firsts := 0
	for _, n := range clubNotices(a, notices) {
		if strings.Contains(n.subject, "First ride: Sam") {
			firsts++
		}
	}
	if firsts != 1 {
		t.Errorf("changing their mind shouldn't tell the club inbox again: %d first-ride notices", firsts)
	}
	if got, _ := a.store.Ride(key); len(got.Told) != 2 || got.Told[0] == sam.Value {
		t.Errorf("told: Sam and Ann, by device hash: %q", got.Told)
	}

	// An admin sees names and emails, and removes someone.
	rec := httptest.NewRecorder()
	a.setSession(rec, "Board Member", 3600)
	admin := rec.Result().Cookies()[0]
	if p := do(t, h, admin, "GET", "/admin/rides/"+key, "", nil).Body.String(); !strings.Contains(p, "Ann Lee") || !strings.Contains(p, `id="riders"`) {
		t.Error("the admin ride page should list who's going")
	}
	got, _ = a.store.Ride(key)
	do(t, h, admin, "POST", "/admin/rides/"+key+"/riders/"+got.Riders[0].ID+"/remove", ct, body)
	if got, _ := a.store.Ride(key); len(got.Riders) != 0 {
		t.Errorf("after the admin removed Ann: %+v", got.Riders)
	}

	// A past ride doesn't take riders.
	past, _ := a.store.AddRide(CalRide{Date: day(-1), Name: "Yesterday"})
	key = past.Key
	if loc := in(nil, url.Values{"rider_name": {"Late Larry"}}).Header().Get("Location"); !strings.Contains(loc, "err=noride") {
		t.Errorf("past ride: %q", loc)
	}
}

// Riders' emails and device codes go 30 days after the ride; names stay.
func TestTidyRiders(t *testing.T) {
	a, _, _ := rideApp(t)
	now := time.Now()
	oldR, _ := a.store.AddRide(CalRide{Date: now.AddDate(0, 0, -40).Format("2006-01-02"), Name: "Old",
		Riders: []RideRider{{ID: "a", Name: "Sam Rider", Email: "sam@example.com", Device: "d1"}}, Told: []string{"d1", "m3"}})
	newR, _ := a.store.AddRide(CalRide{Date: now.AddDate(0, 0, -5).Format("2006-01-02"), Name: "Recent",
		Riders: []RideRider{{ID: "b", Name: "Ann Lee", Email: "ann@example.com", Device: "d2"}}})
	a.store.mu.Lock()
	a.store.tidyRiders(now)
	a.store.mu.Unlock()
	if o, _ := a.store.Ride(oldR.Key); o.Riders[0].Email != "" || o.Riders[0].Device != "" || o.Riders[0].Name != "Sam Rider" || o.Told != nil {
		t.Errorf("old ride: %+v", o.Riders)
	}
	if o, _ := a.store.Ride(newR.Key); o.Riders[0].Email == "" {
		t.Error("a recent ride keeps its riders' emails")
	}
}

// A virtual ride asks for no waiver: no First club ride tick, no Waiver
// code button, and a "first" sent anyway is dropped (no club notice).
func TestVirtualRideNoWaiver(t *testing.T) {
	a, h, notices := rideApp(t)
	day := a.today().AddDate(0, 0, 2).Format("2006-01-02")
	o, err := a.store.AddRide(CalRide{Date: day, Time: "18:00", Name: "Zwift Group Ride"})
	if err != nil {
		t.Fatal(err)
	}
	p := do(t, h, nil, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String()
	if !strings.Contains(p, `/in"`) {
		t.Fatal("a virtual ride still takes Join ride")
	}
	if strings.Contains(p, `name="first"`) || strings.Contains(p, "/qr/ride-waiver") {
		t.Error("a virtual ride shouldn't ask about the waiver")
	}
	v := url.Values{"rider_name": {"Sam Rider"}, "first": {"1"}, "ft": {oldToken(a)}}
	ct, body := form(v)
	w := do(t, h, nil, "POST", "/calendar/ride/"+o.Key+"/in", ct, body)
	if loc := w.Header().Get("Location"); !strings.Contains(loc, "ok=in#") {
		t.Errorf("Join ride: %q", loc)
	}
	if got, _ := a.store.Ride(o.Key); len(got.Riders) != 1 || got.Riders[0].First {
		t.Errorf("riders: %+v", got.Riders)
	}
	if len(*notices) != 0 {
		t.Errorf("no first-ride notice for a virtual ride: %+v", *notices)
	}
}

// On phones Join ride sits in a bar along the bottom of a ride's page (its form
// becomes a sheet, site.js): who's going and Join ride, then "You're in" with
// Join ride pressed (tap again for out), or the waiver for a first ride beside
// it. Pace groups are buttons.
func TestImInBar(t *testing.T) {
	a, h, _ := rideApp(t)
	day := func(n int) string { return a.today().AddDate(0, 0, n).Format("2006-01-02") }
	o, err := a.store.AddRide(CalRide{Date: day(2), Time: "08:00", Name: "Coffee Spin", Groups: []string{"A group", "B group"}})
	if err != nil {
		t.Fatal(err)
	}
	page := func(c *http.Cookie) string { return do(t, h, c, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String() }
	p := page(nil)
	for _, want := range []string{`<div class="in-dock">`, `href="#going" data-sheet`, `id="in-form"`, `class="in-head"`,
		`<input type="radio" name="group" value="A group">`, `<input type="radio" name="group" value="" checked><span>Not sure</span>`} {
		if !strings.Contains(p, want) {
			t.Errorf("ride page is missing %q", want)
		}
	}
	if strings.Contains(p, "<select") {
		t.Error("pace groups are buttons now, not a dropdown")
	}

	v := url.Values{"rider_name": {"Pat Rivera"}, "group": {"B group"}, "ft": {oldToken(a)}}
	ct, body := form(v)
	w := do(t, h, nil, "POST", "/calendar/ride/"+o.Key+"/in", ct, body)
	var pat *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == riderCookie {
			pat = c
		}
	}
	if pat == nil {
		t.Fatal("no rider cookie")
	}
	mine := page(pat)
	if !strings.Contains(mine, `<div class="in-dock is-in">`) || !strings.Contains(mine, "<b>You’re in · B group</b><span>1 going</span>") || strings.Count(mine, `class="btn in-toggle" aria-pressed="true"`) != 2 {
		t.Errorf("Pat's bar:\n%s", mine)
	}
	if other := page(nil); !strings.Contains(other, "<b>1 going</b>") || !strings.Contains(other, "<span>PR</span>") {
		t.Error("others see the count and initials")
	}

	a.store.UpdateRide(o.Key, func(c *CalRide) error { c.Cancelled = true; return nil })
	if strings.Contains(page(nil), `class="in-dock`) {
		t.Error("a cancelled ride has no Join ride bar")
	}
	if (RideRider{Name: "Theodora Montgomery Fitzwilliam"}).Initials() != "TF" || (RideRider{Name: "Cher"}).Initials() != "C" {
		t.Error("initials")
	}
}

// Every calendar item gets a ride's layout and Join ride (Karl, 2026-12-10): a
// community party has the side column with Who's going and Hosted by (its
// host there, not in Details), the phone bar, and no waiver: no First club
// ride tick, and a "first" posted anyway is dropped. An event with an
// invitation keeps its RSVP instead.
func TestEventImIn(t *testing.T) {
	a, h, notices := rideApp(t)
	day := a.today().AddDate(0, 0, 3).Format("2006-01-02")
	o, err := a.store.AddRide(CalRide{Date: day, Time: "18:00", Name: "Ugly Sweater Ride", Kind: "social", Unofficial: true,
		HostedBy: "SMMB", Leaders: []Leader{{Name: "Andrew Gardner"}}})
	if err != nil {
		t.Fatal(err)
	}
	p := do(t, h, nil, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String()
	for _, want := range []string{`class="ride-side"`, `class="cal-act going-act" id="going"`, `action="/calendar/ride/` + o.Key + `/in"`, `class="in-dock`, `class="ride-going"`, "<h2>Hosted by</h2>", "<strong>SMMB</strong>", "<strong>Andrew Gardner</strong>", "Social or party"} {
		if !strings.Contains(p, want) {
			t.Errorf("the event page is missing %q", want)
		}
	}
	for _, not := range []string{`name="first"`, "Sign the ride waiver", "/qr/ride-waiver", "Host: Andrew Gardner", "Hosted by SMMB", "I’ll lead", "Leading this ride?", "<strong>PaxVelo</strong>"} {
		if strings.Contains(p, not) {
			t.Errorf("the event page shouldn't have %q", not)
		}
	}
	ct, body := form(url.Values{"rider_name": {"Sam Rider"}, "first": {"1"}, "ft": {oldToken(a)}})
	w := do(t, h, nil, "POST", "/calendar/ride/"+o.Key+"/in", ct, body)
	if loc := w.Header().Get("Location"); !strings.Contains(loc, "ok=in#") {
		t.Errorf("Join ride: %q", loc)
	}
	if got, _ := a.store.Ride(o.Key); len(got.Riders) != 1 || got.Riders[0].First || got.AllGoing() != 1 {
		t.Errorf("riders: %+v", got.Riders)
	}
	if len(clubNotices(a, notices)) != 0 {
		t.Errorf("no first-ride notice for an event: %+v", *notices)
	}

	// A club meeting: PaxVelo hosts it, with its host's name.
	m, _ := a.store.AddRide(CalRide{Date: day, Time: "19:00", Name: "Board Meeting", Kind: "meeting", Leaders: []Leader{{Name: "Karl K."}}})
	p = do(t, h, nil, "GET", "/calendar/ride/"+m.Key, "", nil).Body.String()
	if !strings.Contains(p, "<strong>PaxVelo</strong>") || !strings.Contains(p, `<strong>Karl K.</strong><span class="spot-role">Host</span>`) || strings.Contains(p, "Host: Karl K.") || strings.Contains(p, `name="first"`) {
		t.Error("a club meeting's Hosted by: PaxVelo and its host, no waiver")
	}

	// With an invitation, the RSVP takes the place of Join ride.
	if _, err := a.store.SaveRSVPEvent(RSVPEvent{Title: "Board Meeting", Date: day, Ride: m.Key, Public: true}); err != nil {
		t.Fatal(err)
	}
	p = do(t, h, nil, "GET", "/calendar/ride/"+m.Key, "", nil).Body.String()
	if strings.Contains(p, `/in"`) || strings.Contains(p, `class="in-dock`) || !strings.Contains(p, `id="rsvp"`) {
		t.Error("an event with an invitation has the RSVP, not Join ride")
	}
	ct, body = form(url.Values{"rider_name": {"Sam Rider"}, "ft": {oldToken(a)}})
	if loc := do(t, h, nil, "POST", "/calendar/ride/"+m.Key+"/in", ct, body).Header().Get("Location"); !strings.Contains(loc, "err=noride") {
		t.Errorf("Join ride on an event with an invitation: %q", loc)
	}
}

func TestMemberRideIsNotOwnedByGuestDevice(t *testing.T) {
	r := RideRider{Member: 9, Device: "shared"}
	if r.isMe("shared", 0) || r.isMe("shared", 12) || !r.isMe("", 9) {
		t.Error("member entry belongs only to the signed-in owner")
	}
	a, h, _ := rideApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	o, err := a.store.AddRide(CalRide{Name: "Spin", Date: a.today().AddDate(0, 0, 1).Format("2006-01-02")})
	if err != nil {
		t.Fatal(err)
	}
	c := signIn(t, a, h, m, "")
	ct, body := form(url.Values{"ft": {oldToken(a)}})
	w := do(t, h, c, "POST", "/calendar/ride/"+o.Key+"/in", ct, body)
	got, _ := a.store.Ride(o.Key)
	if len(got.Riders) != 1 || got.Riders[0].Device != "" || cookieNamed(w, riderCookie) != nil {
		t.Error("member signup must not create a guest identity")
	}
}

// Someone who joined as a guest and then signed in on the same phone is
// still one rider: Join ride claims the guest entry, I'm out removes it.
func TestSignedInClaimsGuestEntry(t *testing.T) {
	a, h, _ := rideApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	o, _ := a.store.AddRide(CalRide{Name: "Spin", Date: a.today().AddDate(0, 0, 1).Format("2006-01-02"), Time: "08:00"})
	ct, body := form(url.Values{"rider_name": {"Pat Rider"}, "ft": {oldToken(a)}})
	dev := cookieNamed(do(t, h, nil, "POST", "/calendar/ride/"+o.Key+"/in", ct, body), riderCookie)
	if dev == nil {
		t.Fatal("a guest gets a rider cookie")
	}
	sess := signIn(t, a, h, m, "")
	post := func(path string) {
		ct, body := form(url.Values{"ft": {oldToken(a)}})
		r := httptest.NewRequest("POST", path, body)
		r.Header.Set("Content-Type", ct)
		r.AddCookie(dev)
		r.AddCookie(sess)
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	post("/calendar/ride/" + o.Key + "/in")
	got, _ := a.store.Ride(o.Key)
	if len(got.Riders) != 1 || got.Riders[0].Member != m.ID || got.Riders[0].Device != "" {
		t.Fatalf("one claimed rider: %+v", got.Riders)
	}
	if r := got.Riders[0]; r.isMe(a.deviceHash(dev.Value), 0) {
		t.Error("the phone signed out no longer owns the claimed entry")
	}
	post("/calendar/ride/" + o.Key + "/out")
	if got, _ := a.store.Ride(o.Key); len(got.Riders) != 0 {
		t.Errorf("I'm out: %+v", got.Riders)
	}
}

func rideEmailToken(body string) string {
	_, rest, _ := strings.Cut(body, "/alerts/email?ride=")
	token, _, _ := strings.Cut(rest, ")")
	return token
}

func confirmRideEmail(t *testing.T, h http.Handler, token string) {
	t.Helper()
	if token == "" {
		t.Fatal("missing address check")
	}
	ct, b := form(url.Values{"ride": {token}})
	if w := do(t, h, nil, "POST", "/alerts/email", ct, b); !strings.Contains(w.Body.String(), "Email confirmed") {
		t.Error("confirmation failed")
	}
}

// A guest who sends Join ride again with an address still waiting gets the
// confirmation again (the email went astray), as often as the mail guard
// lets one through; a held one leaves the link they have working. Once
// it's confirmed, none.
func TestGuestEmailConfirmationResent(t *testing.T) {
	a, h, _ := rideApp(t)
	o, _ := a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, 2).Format(time.DateOnly), Name: "Coffee Spin", Time: "09:00"})
	var tokens []string
	a.mailer.onSend = func(to, _, body string) {
		if to == "guest@example.com" {
			tokens = append(tokens, rideEmailToken(body))
		}
	}
	var dev *http.Cookie
	join := func() {
		ct, b := form(url.Values{"ft": {oldToken(a)}, "rider_name": {"Guest Rider"}, "email": {"guest@example.com"}})
		w := do(t, h, dev, "POST", "/calendar/ride/"+o.Key+"/in", ct, b)
		if c := cookieNamed(w, riderCookie); c != nil {
			dev = c
		}
		a.mailer.bg.Wait()
	}
	for range 5 {
		join()
	}
	if len(tokens) != unverifiedPerInbox {
		t.Fatalf("the first confirmation and one more, then the mail guard: %d sent", len(tokens))
	}
	confirmRideEmail(t, h, tokens[len(tokens)-1]) // still good after held resends
	join()
	if ride, _ := a.store.Ride(o.Key); len(tokens) != unverifiedPerInbox || len(ride.Riders) != 1 || len(a.commentRecipients(ride)) != 1 {
		t.Errorf("confirmed: no more emails, one rider (%d sent)", len(tokens))
	}
}

func TestGuestEmailNeedsConfirmation(t *testing.T) {
	a, h, _ := rideApp(t)
	o, _ := a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, 2).Format(time.DateOnly), Name: "Coffee Spin", Time: "09:00"})
	var token string
	a.mailer.onSend = func(to, _, body string) {
		if to == "guest@example.com" {
			token = rideEmailToken(body)
		}
	}
	ct, b := form(url.Values{"ft": {oldToken(a)}, "rider_name": {"Guest Rider"}, "email": {"guest@example.com"}})
	do(t, h, nil, "POST", "/calendar/ride/"+o.Key+"/in", ct, b)
	a.mailer.bg.Wait()
	do(t, h, nil, "GET", "/alerts/email?ride="+token, "", nil)
	ride, _ := a.store.Ride(o.Key)
	if len(ride.Riders) != 1 || len(a.commentRecipients(ride)) != 0 {
		t.Fatal("comment email before confirmation")
	}
	confirmRideEmail(t, h, token)
	ride, _ = a.store.Ride(o.Key)
	if len(a.commentRecipients(ride)) != 1 || len(a.store.AlertEmails()) != 0 {
		t.Error("confirmation must cover just this ride")
	}
}
