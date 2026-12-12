package main

import (
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

// feedPath finds a My rides address on a page.
var feedPathRe = regexp.MustCompile(`value="https?://[^/"]+(/calendar/my/[^"]+\.ics)"`)

// My rides lists only the rides a member joined or leads signed in and the
// invitations they said yes to, keeps a cancelled one as cancelled, needs
// the right code, and New link turns the old address off. The club feed
// still has every ride.
func TestMyRidesFeed(t *testing.T) {
	a, h, _ := rideApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Karl Rider", Email: "karl@example.com", Plan: "individual"}, 2026)
	day := func(n int) string { return a.today().AddDate(0, 0, n).Format("2006-01-02") }
	joined, _ := a.store.AddRide(CalRide{Date: day(2), Time: "08:00", Name: "Coffee Spin",
		Riders: []RideRider{{ID: "a", Name: "Karl Rider", Member: m.ID, Added: time.Now()}}})
	a.store.AddRide(CalRide{Date: day(3), Time: "09:00", Name: "Hill Repeats",
		Riders: []RideRider{{ID: "b", Name: "Karl Rider", Device: "d1", Added: time.Now()}}}) // signed out: not tied to him
	a.store.AddRide(CalRide{Date: day(4), Time: "09:00", Name: "Rainy Loop", Cancelled: true,
		Riders: []RideRider{{ID: "c", Name: "Karl Rider", Member: m.ID, Added: time.Now()}}})
	a.store.AddRide(CalRide{Date: day(5), Time: "07:00", Name: "Someone Else's Ride",
		Riders: []RideRider{{ID: "d", Name: "Ann Lee", Member: m.ID + 1, Added: time.Now()}}})
	a.store.AddRide(CalRide{Date: day(8), Time: "08:00", Name: "Led Loop",
		Leaders: []Leader{{Name: "Karl Rider", Member: m.ID, Since: time.Now()}}})
	a.store.AddRide(CalRide{Date: day(9), Time: "08:00", Name: "Typed-in Leader",
		Leaders: []Leader{{Name: "Karl Rider", Since: time.Now()}}}) // name only: not tied to him
	meeting, _ := a.store.AddRide(CalRide{Date: day(6), Time: "19:00", Name: "December Meeting", Kind: "meeting"})
	party, _ := a.store.AddRide(CalRide{Date: day(7), Time: "19:00", Name: "Holiday Party", Kind: "social"})
	id, _ := a.store.SaveRSVPEvent(RSVPEvent{Title: "December Meeting", Date: day(6), Ride: meeting.Key})
	if err := a.store.AnswerRSVP(id, m, RSVPReply{Answer: rsvpYes}, time.Now()); err != nil {
		t.Fatal(err)
	}
	id2, _ := a.store.SaveRSVPEvent(RSVPEvent{Title: "Holiday Party", Date: day(7), Ride: party.Key})
	a.store.AnswerRSVP(id2, m, RSVPReply{Answer: rsvpMaybe}, time.Now())

	if loc := do(t, h, nil, "GET", "/my-calendar", "", nil).Header().Get("Location"); loc != "/signin?next=/my-calendar" {
		t.Fatalf("signed out, My rides should ask to sign in: %q", loc)
	}
	c := signIn(t, a, h, m, "")
	page := do(t, h, c, "GET", "/my-calendar", "", nil).Body.String()
	found := feedPathRe.FindStringSubmatch(page)
	if found == nil || !strings.Contains(page, `href="webcal://`+a.siteHost()+found[1]+`"`) || !strings.Contains(page, `content="noindex"`) {
		t.Fatalf("My rides page should have the address and an Apple button:\n%s", page)
	}
	if !strings.Contains(page, `value="`+a.feedURL()+`"`) || strings.Count(page, `action="/my-calendar/new-link"`) != 1 {
		t.Error("My Calendar should also have the club calendar, with no New link")
	}
	if strings.Count(page, `class="link-button my-feed-share"`) != 1 || !strings.Contains(page, `data-url="`+a.cfg.SiteURL+found[1]+`"`) {
		t.Error("My rides should have one Share link with the member's address")
	}
	path := found[1]
	w := do(t, h, nil, "GET", path, "", nil)
	ics := w.Body.String()
	if ct := w.Header().Get("Content-Type"); w.Code != 200 || !strings.HasPrefix(ct, "text/calendar") || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("feed = %d, %q, %q", w.Code, ct, w.Header().Get("Cache-Control"))
	}
	for _, want := range []string{"X-WR-CALNAME:PaxVelo: Karl’s rides\r\n", "SUMMARY:Coffee Spin\r\n", "UID:" + joined.Key + "@",
		"SUMMARY:Cancelled: Rainy Loop\r\n", "SUMMARY:December Meeting\r\n", "SUMMARY:Led Loop\r\n", "END:VCALENDAR\r\n"} {
		if !strings.Contains(ics, want) {
			t.Errorf("My rides is missing %q", want)
		}
	}
	for _, not := range []string{"Hill Repeats", "Someone Else", "Holiday Party", "Typed-in Leader", "STATUS:CANCELLED"} {
		if strings.Contains(ics, not) {
			t.Errorf("My rides shouldn't have %q", not)
		}
	}
	if club := do(t, h, nil, "GET", "/calendar/feed.ics", "", nil).Body.String(); !strings.Contains(club, "Hill Repeats") || !strings.Contains(club, "Someone Else") {
		t.Error("the club feed should still have every ride")
	}

	// Can't make it takes the ride off.
	do(t, h, c, "POST", "/calendar/ride/"+joined.Key+"/out", "", nil)
	if ics := do(t, h, nil, "GET", path, "", nil).Body.String(); strings.Contains(ics, "Coffee Spin") {
		t.Error("a ride they left should leave My rides")
	}

	// A made-up or altered code finds nothing.
	for _, bad := range []string{myFeedPath + "1.abc.ics", strings.TrimSuffix(path, ".ics"), myFeedPath + "x.ics", strings.Replace(path, "/my/", "/my/9", 1)} {
		if code := do(t, h, nil, "GET", bad, "", nil).Code; code != 404 {
			t.Errorf("%s = %d, want 404", bad, code)
		}
	}

	// New link: the old address stops working, the new one works.
	req := httptest.NewRequest("POST", "/my-calendar/new-link", nil)
	req.Header.Set("Origin", "https://evil.example")
	req.AddCookie(c)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Errorf("New link from another website = %d", rec.Code)
	}
	if loc := do(t, h, nil, "POST", "/my-calendar/new-link", "", nil).Header().Get("Location"); !strings.HasPrefix(loc, "/signin") {
		t.Errorf("New link signed out: %q", loc)
	}
	if loc := do(t, h, c, "POST", "/my-calendar/new-link", "", nil).Header().Get("Location"); loc != "/my-calendar?ok=new" {
		t.Fatalf("New link: %q", loc)
	}
	if code := do(t, h, nil, "GET", path, "", nil).Code; code != 404 {
		t.Errorf("the old address should stop working, got %d", code)
	}
	page = do(t, h, c, "GET", "/my-calendar?ok=new", "", nil).Body.String()
	found = feedPathRe.FindStringSubmatch(page)
	if found == nil || found[1] == path || !strings.Contains(page, "New link made.") {
		t.Fatal("the page should show the new address")
	}
	if code := do(t, h, nil, "GET", found[1], "", nil).Code; code != 200 {
		t.Errorf("the new address = %d", code)
	}
}

// An adult on a Family plan sees the plan holder's rides on their own My
// rides page, at the same address the plan holder has; My Membership links
// to it.
func TestMyRidesFamily(t *testing.T) {
	a, h, _ := testApp(t)
	pat, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "family"}, a.cfg.ThisYear())
	if _, err := a.store.AddHousehold(pat.ID, []HouseholdAdult{{Name: "Jo Rider", Email: "jo@example.com"}}, false); err != nil {
		t.Fatal(err)
	}
	jo, _ := a.store.MemberByEmail("jo@example.com")
	pc := signIn(t, a, h, pat, "")
	if mm := do(t, h, pc, "GET", "/membership", "", nil).Body.String(); !strings.Contains(mm, `href="/my-calendar"`) || strings.Contains(mm, "/calendar/subscribe?from=membership") {
		t.Error("My Membership should have one My Calendar tile, not a separate Calendar one")
	}
	patPage := do(t, h, pc, "GET", "/my-calendar", "", nil).Body.String()
	patFeed := feedPathRe.FindStringSubmatch(patPage)
	if patFeed == nil || strings.Contains(patPage, "<h2>Pat’s rides</h2>") {
		t.Fatal("the plan holder sees only their own rides")
	}
	jc := signIn(t, a, h, jo, "")
	if mm := do(t, h, jc, "GET", "/membership", "", nil).Body.String(); !strings.Contains(mm, `href="/my-calendar"`) {
		t.Error("a family rider's My Waiver page should link to My Calendar")
	}
	joPage := do(t, h, jc, "GET", "/my-calendar", "", nil).Body.String()
	all := feedPathRe.FindAllStringSubmatch(joPage, -1)
	if len(all) != 2 || all[0][1] == patFeed[1] || all[1][1] != patFeed[1] || !strings.Contains(joPage, "<h2>Pat’s rides</h2>") || strings.Count(joPage, `action="/my-calendar/new-link"`) != 1 {
		t.Fatalf("a family rider should see their own address, then Pat's: %v", all)
	}
}
