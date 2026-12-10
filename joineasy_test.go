package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// The join form asks for a phone only with riders under 18 (it's the
// guardian's, for their waivers); everyone else adds it on My Membership.
func TestJoinWithoutPhone(t *testing.T) {
	a, h, _ := testApp(t)
	if page := do(t, h, nil, "GET", "/join", "", nil).Body.String(); strings.Contains(page, `name="phone" required`) {
		t.Error("the join form shouldn't require a phone")
	}
	post := func(v url.Values) *httptest.ResponseRecorder {
		ct, body := joinForm(a, v)
		r := httptest.NewRequest("POST", "/join", body)
		r.Header.Set("Content-Type", ct)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	base := func(email string) url.Values {
		return url.Values{"plan": {"individual"}, "first": {"Pat"}, "last": {"Rider"}, "email": {email},
			"level": {"some"}, "emergency_name": {"Sam Rider"}, "emergency_phone": {"240-555-0199"}}
	}
	post(base("pat@example.com"))
	if m, ok := a.store.MemberByEmail("pat@example.com"); !ok || m.Phone != "" {
		t.Fatalf("joining without a phone should work: %+v %v", m, ok)
	}
	if page := do(t, h, nil, "GET", "/membership?t="+mustMember(t, a, "pat@example.com").Token, "", nil).Body.String(); !strings.Contains(page, "Not given") {
		t.Error("My Membership should show the phone as still to add")
	}

	v := base("kim@example.com")
	v.Set("rider_name", "Jo Rider")
	v.Set("rider_age", "12")
	v.Set("guardian", "yes")
	if w := post(v); !strings.Contains(w.Body.String(), "Enter a 10-digit phone number") {
		t.Error("signing for a rider under 18 needs the guardian’s phone")
	}
	v.Set("phone", "301-555-0123")
	post(v)
	if m, ok := a.store.MemberByEmail("kim@example.com"); !ok || m.Phone != "301-555-0123" {
		t.Errorf("with the phone it should work: %+v %v", m, ok)
	}
}

func mustMember(t *testing.T, a *App, email string) Member {
	t.Helper()
	m, ok := a.store.MemberByEmail(email)
	if !ok {
		t.Fatalf("no member %s", email)
	}
	return m
}

// Newcomers see a Join button where they already are: after saying it's
// their first club ride, and after answering a public RSVP.
func TestJoinButtons(t *testing.T) {
	a, h, admin := testApp(t)
	day := a.today().AddDate(0, 0, 3).Format("2006-01-02")
	ride, _ := a.store.AddRide(CalRide{Date: day, Time: "08:00", Name: "Cafe Ride"})
	ct, body := form(url.Values{"rider_name": {"Robin New"}, "first": {"1"}, "ft": {oldToken(a)}})
	res := do(t, h, nil, "POST", "/calendar/ride/"+ride.Key+"/in", ct, body).Result()
	if len(res.Cookies()) == 0 {
		t.Fatal("no rider cookie")
	}
	if page := do(t, h, res.Cookies()[0], "GET", "/calendar/ride/"+ride.Key, "", nil).Body.String(); !strings.Contains(page, `href="/join">Join PaxVelo`) {
		t.Error("a first ride should offer Join")
	}

	ev, _ := a.store.AddRide(CalRide{Date: day, Time: "18:00", Name: "Club Meeting", Kind: "meeting"})
	ct, body = form(url.Values{"title": {"Club Meeting"}, "ride": {ev.Key}, "public": {"1"}, "show_guests": {"1"}})
	do(t, h, admin, "POST", "/admin/rsvp", ct, body)
	ct, body = form(url.Values{"name": {"Robin New"}, "answer": {"yes"}, "ft": {oldToken(a)}})
	res = do(t, h, nil, "POST", "/calendar/ride/"+ev.Key+"/rsvp", ct, body).Result()
	if page := do(t, h, res.Cookies()[0], "GET", "/calendar/ride/"+ev.Key+"?saved=1", "", nil).Body.String(); !strings.Contains(page, `href="/join">Join PaxVelo`) {
		t.Error("a visitor's RSVP thanks should offer Join")
	}
}

// Card payments only: joiners mark themselves paid, so Home and the app
// stop asking for Mark paid (Members keeps it for cash and checks).
func TestCardOnlyNoMarkPaid(t *testing.T) {
	a, h, admin := testApp(t)
	a.cfg.PayPalIndividual, a.cfg.PayPalFamily = "https://paypal.example/i", "https://paypal.example/f"
	ct, body := joinForm(a, url.Values{"plan": {"individual"}, "first": {"Pat"}, "last": {"Rider"}, "email": {"pat@example.com"},
		"level": {"some"}, "emergency_name": {"Sam Rider"}, "emergency_phone": {"240-555-0199"}})
	do(t, h, nil, "POST", "/join", ct, body)
	m := mustMember(t, a, "pat@example.com")
	if home := do(t, h, admin, "GET", "/admin", "", nil).Body.String(); !strings.Contains(home, "not marked paid yet") || !strings.Contains(home, "/admin/members/"+itoa(m.ID)+"/paid") {
		t.Fatal("with PayPal, Home asks for Mark paid")
	}
	newFakeStripe(t, a)
	a.store.SetPayWith("card")
	home := do(t, h, admin, "GET", "/admin", "", nil).Body.String()
	if strings.Contains(home, "/admin/members/"+itoa(m.ID)+"/paid") || strings.Contains(home, `dues=unpaid">`+"\n") || !strings.Contains(home, "Signed up, not paid yet") {
		t.Error("card only: Home lists the signup without Mark paid")
	}
	if page := do(t, h, admin, "GET", "/admin/members/"+itoa(m.ID), "", nil).Body.String(); !strings.Contains(page, "Mark paid") {
		t.Error("the member page keeps Mark paid for cash and checks")
	}
	if app := do(t, h, admin, "GET", "/admin/app", "", nil).Body.String(); strings.Contains(app, `href="`+appPaidPath+`"`) || !strings.Contains(app, `href="/admin/rides/new"`) {
		t.Error("card only: the app's Jobs row has Add a ride in place of Mark paid")
	}
	if w := do(t, h, admin, "GET", appPaidPath, "", nil); w.Code != http.StatusOK {
		t.Errorf("the app's Mark paid page still opens: %d", w.Code)
	}
}

// The plan is two buttons side by side, each with its price on its own line.
func TestJoinPlanButtons(t *testing.T) {
	_, h, _ := testApp(t)
	page := do(t, h, nil, "GET", "/join", "", nil).Body.String()
	for _, want := range []string{`<fieldset class="pick plan-pick">`, `<strong>Individual</strong><span class="plan-price"><sup>$</sup>`, `<strong>Family</strong><span class="plan-price"><sup>$</sup>`, `<span class="plan-note">a year, for your whole household</span>`} {
		if !strings.Contains(page, want) {
			t.Errorf("join page is missing %q", want)
		}
	}
}
