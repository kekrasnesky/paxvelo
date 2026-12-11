package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestEventLink(t *testing.T) {
	for in, want := range map[string]string{
		"":                            "",
		"  smgranfondo.com/register ": "https://smgranfondo.com/register",
		"https://www.bikereg.com/x":   "https://www.bikereg.com/x",
		"http://example.org":          "http://example.org",
	} {
		if got, ok := eventLink(in); !ok || got != want {
			t.Errorf("eventLink(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"javascript:alert(1)", "ftp://example.com", "not a link", "localhost", "https://exa mple.com"} {
		if _, ok := eventLink(bad); ok {
			t.Errorf("eventLink(%q) should be refused", bad)
		}
	}
}

// Someone else's event: Hosted by and its own website, from the public form
// and the admin forms, on the ride page, the calendar and the feed.
func TestHostedByEvent(t *testing.T) {
	a, h, _ := testApp(t)
	a.store.SetClubPIN("8356")
	date := a.today().AddDate(0, 0, 5).Format(time.DateOnly)
	post := func(link string) *http.Response {
		ct, body := form(url.Values{"date": {date}, "time": {"07:30"}, "name": {"Gran Fondo"}, "leader_name": {"Pat Rider"}, "official": {"no"},
			"hosted_by": {"Southern Maryland Gran Fondo"}, "event_url": {link}, "pin": {"8356"}, "ft": {oldToken(a)}})
		return do(t, h, nil, "POST", "/calendar/new", ct, body).Result()
	}
	if w := post("not a link"); w.StatusCode != http.StatusBadRequest {
		t.Errorf("a bad event link: %d", w.StatusCode)
	}
	post("smgranfondo.com/register")
	var o RideOcc
	for _, r := range a.store.Rides(a.today(), a.today().AddDate(0, 0, 7)) {
		if r.Name == "Gran Fondo" {
			o = r
		}
	}
	if o.HostedBy != "Southern Maryland Gran Fondo" || o.EventURL != "https://smgranfondo.com/register" || !o.Unofficial {
		t.Fatalf("the event: %+v", o.CalRide)
	}
	page := do(t, h, nil, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String()
	if !strings.Contains(page, "Hosted by Southern Maryland Gran Fondo") || !strings.Contains(page, `<a href="https://smgranfondo.com/register" target="_blank" rel="noopener">Event website</a>`) || !strings.Contains(page, "smgranfondo.com</span>") {
		t.Errorf("the ride page should show the host and the event website")
	}
	if cal := do(t, h, nil, "GET", "/calendar?m="+date[:7], "", nil).Body.String(); !strings.Contains(cal, "Hosted by Southern Maryland Gran Fondo") {
		t.Error("the calendar's hover card should name the host")
	}
	if feed := strings.ReplaceAll(do(t, h, nil, "GET", "/calendar/feed.ics", "", nil).Body.String(), "\r\n ", ""); !strings.Contains(feed, "Hosted by Southern Maryland Gran Fondo") || !strings.Contains(feed, "smgranfondo.com/register") {
		t.Error("the calendar feed should carry the host and link")
	}

	// Admins change it on the ride's form; an empty box clears it.
	rec := httptest.NewRecorder()
	a.setSession(rec, "Board Member", 3600)
	admin := rec.Result().Cookies()[0]
	if p := do(t, h, admin, "GET", "/admin/rides/"+o.Key, "", nil).Body.String(); !strings.Contains(p, `name="hosted_by" value="Southern Maryland Gran Fondo"`) || !strings.Contains(p, `name="event_url" value="https://smgranfondo.com/register"`) {
		t.Error("the admin ride form should have the boxes filled in")
	}
	vals := url.Values{"name": {"Gran Fondo"}, "date": {date}, "time": {"07:30"}, "pace": {""}, "unofficial": {"1"}, "hosted_by": {"Tri-County Cyclists"}, "event_url": {"ftp://x.com"}}
	ct, body := form(vals)
	if w := do(t, h, admin, "POST", "/admin/rides/"+o.Key, ct, body); w.Code != 400 {
		t.Errorf("admin bad link: %d", w.Code)
	}
	vals.Set("event_url", "")
	ct, body = form(vals)
	do(t, h, admin, "POST", "/admin/rides/"+o.Key, ct, body)
	if got, _ := a.store.Ride(o.Key); got.HostedBy != "Tri-County Cyclists" || got.EventURL != "" {
		t.Errorf("after the admin's change: %q %q", got.HostedBy, got.EventURL)
	}

	// A weekly ride's dates follow its host and link.
	ct, body = form(url.Values{"name": {"Tuesday Shop Ride"}, "weekday": {"2"}, "time": {"18:00"}, "pace": {""}, "hosted_by": {"Bike Shop"}, "event_url": {"bikeshop.com"}})
	do(t, h, admin, "POST", "/admin/weekly", ct, body)
	found := false
	for _, r := range a.store.Rides(a.today(), a.today().AddDate(0, 0, 8)) {
		if r.Name == "Tuesday Shop Ride" {
			found = true
			if r.HostedBy != "Bike Shop" || r.EventURL != "https://bikeshop.com" {
				t.Errorf("weekly date: %q %q", r.HostedBy, r.EventURL)
			}
		}
	}
	if !found {
		t.Error("the weekly ride should be on the calendar")
	}
}

// Add to the Calendar hides Hosted by and Event website for a PaxVelo
// event, and Start and Route for a virtual one, so what was typed there
// before is dropped too.
func TestAddRideDropsHiddenBoxes(t *testing.T) {
	a, h, _ := testApp(t)
	a.store.SetClubPIN("8356")
	date := a.today().AddDate(0, 0, 5).Format(time.DateOnly)
	add := func(name string, v url.Values) CalRide {
		v.Set("date", date)
		v.Set("time", "07:30")
		v.Set("name", name)
		v.Set("leader_name", "Pat Rider")
		v.Set("pin", "8356")
		v.Set("ft", oldToken(a))
		v.Set("hosted_by", "Bike Shop")
		v.Set("event_url", "bikeshop.com")
		v.Set("place", "Leonardtown Square")
		v.Set("route", "https://www.strava.com/routes/123")
		ct, body := form(v)
		if w := do(t, h, nil, "POST", "/calendar/new", ct, body); w.Code != http.StatusSeeOther {
			t.Fatalf("%s: %d", name, w.Code)
		}
		for _, r := range a.store.Rides(a.today(), a.today().AddDate(0, 0, 7)) {
			if r.Name == name {
				return r.CalRide
			}
		}
		t.Fatalf("%s wasn't added", name)
		return CalRide{}
	}
	if c := add("Club Ride", url.Values{"official": {"yes"}}); c.HostedBy != "" || c.EventURL != "" || c.Place == "" || c.RouteID == "" {
		t.Errorf("a PaxVelo event has no host or website: %+v", c)
	}
	if c := add("Shop Ride", url.Values{"official": {"no"}}); c.HostedBy != "Bike Shop" || c.EventURL != "https://bikeshop.com" {
		t.Errorf("a community ride keeps them: %+v", c)
	}
	if c := add("Zwift Night", url.Values{"official": {"yes"}, "virtual": {"on"}, "virtual_was": {"0"}}); c.Place != "" || c.RouteID != "" || !c.IsVirtual() {
		t.Errorf("a virtual ride has no start or route: %+v", c)
	}
}

// Add to the Calendar has no Strava event box (it made leaders post on Strava
// first; the hourly import links a matching event), and a strava_url sent
// anyway is ignored.
func TestAddRideNoStravaEvent(t *testing.T) {
	a, h, _ := testApp(t)
	a.store.SetClubPIN("8356")
	if body := do(t, h, nil, "GET", "/calendar/new", "", nil).Body.String(); strings.Contains(body, "strava_url") || strings.Contains(body, "Strava event") {
		t.Error("the form still asks for a Strava event")
	}
	v := url.Values{"date": {a.today().AddDate(0, 0, 5).Format(time.DateOnly)}, "time": {"07:30"}, "name": {"Coffee Spin"}, "official": {"yes"},
		"leader_name": {"Pat Rider"}, "pin": {"8356"}, "ft": {oldToken(a)}, "place": {"Leonardtown Square"},
		"strava_url": {"https://www.strava.com/clubs/10197/group_events/9"}}
	ct, body := form(v)
	if w := do(t, h, nil, "POST", "/calendar/new", ct, body); w.Code != http.StatusSeeOther {
		t.Fatalf("add: %d", w.Code)
	}
	found := false
	for _, r := range a.store.Rides(a.today(), a.today().AddDate(0, 0, 7)) {
		if r.Name == "Coffee Spin" {
			found = true
			if r.StravaURL != "" {
				t.Errorf("strava_url kept: %q", r.StravaURL)
			}
		}
	}
	if !found {
		t.Error("the ride wasn't added")
	}
}
