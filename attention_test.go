package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Admins land on Needs attention: rides waiting for approval, rides this week
// without a leader, and unpublished newsletter drafts, each with a link, and a
// count on Home in the bar.
func TestNeedsAttention(t *testing.T) {
	a, h, admin := testApp(t)
	page := do(t, h, admin, "GET", "/admin", "", nil).Body.String()
	if !strings.Contains(page, "Needs attention") || !strings.Contains(page, `href="/admin/members?dues=unpaid"`) {
		t.Fatal("/admin should be the Needs attention page")
	}

	day := a.today().AddDate(0, 0, 2).Format("2006-01-02")
	a.store.AddRide(CalRide{Name: "Sunday Spin", Date: day, Time: "08:00", Held: true})
	a.store.AddRide(CalRide{Name: "Coffee Ride", Date: day, Time: "09:00", Groups: []string{"A group", "B group"},
		Leaders: []Leader{{Group: "A group", Name: "Ann"}}})
	now := time.Now().In(a.cfg.Location)
	a.store.SaveIssue(Issue{Month: int(now.Month()), Year: now.Year()})

	page = do(t, h, admin, "GET", "/admin", "", nil).Body.String()
	for _, want := range []string{
		"Sunday Spin, ", "is waiting for approval.", "/approve\"><input type=\"hidden\" name=\"return\" value=\"/admin\">",
		"Coffee Ride", "needs a leader for the B group",
		"newsletter is a draft, not published yet",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("Needs attention should say %q", want)
		}
	}
	a.store.AddRide(CalRide{Name: "Trail Day", Date: day, Time: "10:00", Unofficial: true})
	for _, it := range a.attention() {
		if strings.HasPrefix(it.Text, "Trail Day") {
			t.Error("a community ride isn't the club's to lead, so it shouldn't ask for a leader")
		}
		if strings.HasPrefix(it.Text, "Sunday Spin") && strings.Contains(it.Text, "needs a leader") {
			t.Error("a ride waiting for approval isn't on the calendar yet, so it shouldn't ask for a leader")
		}
	}
	if !strings.Contains(page, `<span class="badge">`) {
		t.Error("Home should show how many things need attention")
	}

	// The members list moved to /admin/members, and the bar groups the screens.
	members := do(t, h, admin, "GET", "/admin/members", "", nil).Body.String()
	if !strings.Contains(members, `action="/admin/members"`) {
		t.Error("the members list should live at /admin/members")
	}
	if !strings.Contains(members, `class="corner" href="/admin/admins" aria-label="Security"`) {
		t.Error("Security should sit in the corner of the bar")
	}
	cal := do(t, h, admin, "GET", "/admin/calendar", "", nil).Body.String()
	if !strings.Contains(cal, `<nav class="sub"`) || !strings.Contains(cal, `href="/admin/rides">Weekly rides</a>`) {
		t.Error("the Rides group should list its screens under the bar")
	}
}

// How the site works is under Home, shows the four sketches with the club's
// own dues and inbox, and needs an admin login.
func TestGuidePage(t *testing.T) {
	a, h, admin := testApp(t)
	if w := do(t, h, nil, "GET", "/admin/guide", "", nil); w.Code == http.StatusOK {
		t.Error("the guide should need a login")
	}
	page := do(t, h, admin, "GET", "/admin/guide", "", nil).Body.String()
	for _, want := range []string{
		`href="/admin/guide" aria-current="page">How the site works`,
		"A new member signs up", "Every email the site sends", "Where the rides come from", `id="g-photos"`, "The club PIN",
		"pays $" + strconv.Itoa(a.cfg.DuesIndividual) + " or $" + strconv.Itoa(a.cfg.DuesFamily),
		"Club inbox (" + a.cfg.RidesEmail + ")",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("guide missing %q", want)
		}
	}
	if got := strings.Count(page, `<figure class="board">`); got != 4 {
		t.Errorf("want 4 sketches, got %d", got)
	}
	if !strings.Contains(do(t, h, admin, "GET", "/admin", "", nil).Body.String(), `href="/admin/guide"`) {
		t.Error("Needs attention should link to the guide under Home")
	}
}

// Security, in the corner of the bar, holds the Admins screen and Club PIN &
// access: the club PIN, every other way in, and the backup.
func TestSecurityTab(t *testing.T) {
	a, h, admin := testApp(t)
	if w := do(t, h, nil, "GET", "/admin/security", "", nil); w.Code == http.StatusOK {
		t.Error("the Security screen should need a login")
	}
	page := do(t, h, admin, "GET", "/admin/security", "", nil).Body.String()
	for _, want := range []string{
		`href="/admin/admins" aria-current="page"`, `<nav class="sub"`, `href="/admin/security" aria-current="page">Club PIN &amp; access`,
		`name="pin"`, "Setup password", `href="/admin/connections">Connections`, `href="/admin/backup"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("Club PIN & access missing %q", want)
		}
	}
	if page := do(t, h, admin, "GET", "/admin/admins", "", nil).Body.String(); !strings.Contains(page, `href="/admin/security">Club PIN &amp; access`) {
		t.Error("the Admins screen should link to Club PIN & access under the bar")
	}
	if page := do(t, h, admin, "GET", "/admin/gallery", "", nil).Body.String(); strings.Contains(page, `name="pin"`) {
		t.Error("the PIN moved off the Gallery screen")
	}
	ct, body := form(url.Values{"pin": {"8356"}})
	if to := do(t, h, admin, "POST", "/admin/security", ct, body).Header().Get("Location"); !strings.Contains(to, "/admin/security?ok=pin-saved") || a.store.ClubPIN() != "8356" {
		t.Errorf("saving the PIN: %s", to)
	}
}

// Groups from Strava or the calendar API can be called anything, and the
// line still reads as a sentence.
func TestAttentionGroupWording(t *testing.T) {
	a, h, admin := testApp(t)
	day := a.today().AddDate(0, 0, 1).Format("2006-01-02")
	if _, err := a.store.AddRide(CalRide{Date: day, Time: "18:00", Name: "Fast Spin", Groups: []string{"Fast", "Tempo"}}); err != nil {
		t.Fatal(err)
	}
	if page := do(t, h, admin, "GET", "/admin", "", nil).Body.String(); !strings.Contains(page, "needs a leader for the Fast and Tempo groups.") {
		t.Error("group names without the word should get it")
	}
}

// Needs you buttons do the job in place and come back to the list they were
// pressed on, with the action's message; anywhere else is ignored.
func TestNeedsYouActsReturn(t *testing.T) {
	a, h, admin := testApp(t)
	day := a.today().AddDate(0, 0, 2).Format("2006-01-02")
	o, _ := a.store.AddRide(CalRide{Name: "Sunday Spin", Date: day, Time: "08:00", Held: true})
	app := do(t, h, admin, "GET", "/admin/app", "", nil).Body.String()
	if !strings.Contains(app, `action="/admin/rides/`+o.Key+`/approve"><input type="hidden" name="return" value="/admin/app">`) {
		t.Fatal("the app's Needs you should have an Approve button for the waiting ride")
	}
	ct, body := form(url.Values{"return": {"/admin/app"}})
	if loc := do(t, h, admin, "POST", "/admin/rides/"+o.Key+"/approve", ct, body).Header().Get("Location"); loc != "/admin/app?ok=ride-approved" {
		t.Errorf("approve from the app went to %q", loc)
	}
	if got, _ := a.store.Ride(o.Key); got.Held {
		t.Error("the ride should be approved")
	}
	o2, _ := a.store.AddRide(CalRide{Name: "Monday Spin", Date: day, Time: "08:00", Held: true})
	ct, body = form(url.Values{"return": {"https://elsewhere.example/"}})
	if loc := do(t, h, admin, "POST", "/admin/rides/"+o2.Key+"/approve", ct, body).Header().Get("Location"); loc != "/admin/calendar?ok=ride-approved" {
		t.Errorf("a return outside the Needs you lists should be ignored: %q", loc)
	}
}

// A ride that has already left today doesn't ask for a leader, count on
// Rides today or show as one of Home's next rides; one later today does.
func TestRolledOutRideNoAlert(t *testing.T) {
	a, _, _ := testApp(t)
	today := a.today().Format(time.DateOnly)
	a.store.AddRide(CalRide{Name: "Dawn Patrol", Date: today, Time: "00:00"})
	a.store.AddRide(CalRide{Name: "All Day Tour", Date: today})
	for _, it := range a.attention() {
		if strings.HasPrefix(it.Text, "Dawn Patrol") {
			t.Error("a ride that has left shouldn't ask for a leader")
		}
	}
	found := false
	for _, it := range a.attention() {
		found = found || strings.HasPrefix(it.Text, "All Day Tour")
	}
	if !found {
		t.Error("a ride with no time lasts all day, so it still asks for a leader")
	}
	next, _ := a.weekRides()
	for _, o := range next {
		if o.Name == "Dawn Patrol" {
			t.Error("Home's next rides shouldn't list a ride that has left")
		}
	}
	if !rolledOut("2026-01-01", "", "2026-01-02", "08:00") || rolledOut("2026-01-02", "", "2026-01-02", "23:00") ||
		!rolledOut("2026-01-02", "08:00", "2026-01-02", "08:00") || rolledOut("2026-01-02", "09:00", "2026-01-02", "08:00") {
		t.Error("rolledOut: earlier days and earlier today are behind us; no time lasts the day")
	}
}
