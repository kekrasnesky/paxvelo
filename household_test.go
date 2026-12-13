package main

import (
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The other adults on a Family plan each get a link, by email, to sign their
// own waiver. They're listed on the join form or the member's page, and the
// admin's record counts them until they sign.
func TestHouseholdAdults(t *testing.T) {
	a, h, admin := testApp(t)
	year := a.cfg.ThisYear()
	var mu sync.Mutex
	sent := map[string]string{} // to: body
	a.mailer.onSend = func(to, subject, body string) {
		mu.Lock()
		defer mu.Unlock()
		sent[to] = body
	}
	link := func(to string) string { // waits for the email the join form sends in the background
		for range 100 {
			mu.Lock()
			body, ok := sent[to]
			mu.Unlock()
			if ok {
				_, rest, _ := strings.Cut(body, "/membership?t=")
				tok, _, _ := strings.Cut(rest, ")")
				return "/membership?t=" + tok
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("no email to %s", to)
		return ""
	}
	join := func(plan string, extra url.Values) (int, string) {
		v := url.Values{"plan": {plan}, "first": {"Pat"}, "last": {"Rider"}, "email": {"pat@example.com"},
			"phone": {"301-555-0123"}, "emergency_name": {"Lee Rider"}, "emergency_phone": {"240-555-0199"}, "level": {"some"}}
		for k, vs := range extra {
			v[k] = vs
		}
		ct, body := joinForm(a, v)
		w := do(t, h, nil, "POST", "/join", ct, body)
		return w.Code, w.Body.String()
	}

	if page := do(t, h, nil, "GET", "/join", "", nil).Body.String(); strings.Count(page, `name="adult_email"`) != maxHousehold {
		t.Error("the join form should have room for the other adults")
	}
	for problem, adults := range map[string]url.Values{
		"adult-name":  {"adult_name": {"Jo"}, "adult_email": {"jo@example.com"}},
		"adult-email": {"adult_name": {"Jo Rider"}, "adult_email": {"jo@"}},
		"adult-self":  {"adult_name": {"Jo Rider"}, "adult_email": {"PAT@example.com"}},
	} {
		if code, body := join("family", adults); code != http.StatusBadRequest || !strings.Contains(body, template.HTMLEscapeString(joinProblems[problem])) || !strings.Contains(body, `value="Jo Rider"`) && problem != "adult-name" {
			t.Errorf("%s: should be refused, keeping what was typed: %d", problem, code)
		}
	}

	code, body := join("family", url.Values{"adult_name": {"Jo Rider", "", "Max Rider"}, "adult_email": {"jo@example.com", "", "Max@Example.com"}})
	if code != http.StatusOK || !strings.Contains(body, "Jo and Max get a waiver link once dues are paid.") {
		t.Fatalf("joining with adults: %d", code)
	}
	m, _ := a.store.MemberByEmail("pat@example.com")
	if len(m.Household) != 2 || m.Household[1].Email != "max@example.com" || m.Household[0].Token == "" {
		t.Fatalf("household %+v", m.Household)
	}

	// Nothing goes to them until an admin marks Pat's dues paid: not from
	// the join form, "Send me my link", or Pat's page.
	ct, fbody := form(url.Values{"email": {"jo@example.com"}, "ft": {oldToken(a)}})
	do(t, h, nil, "POST", "/membership/link", ct, fbody)
	ct, fbody = form(url.Values{"t": {m.Token}, "do": {"send"}, "email": {"jo@example.com"}})
	if w := do(t, h, nil, "POST", "/membership/household", ct, fbody); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "once your "+strconv.Itoa(year)+" dues are paid") {
		t.Errorf("sending a link before the dues are paid: %d", w.Code)
	}
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	_, early := sent["jo@example.com"]
	mu.Unlock()
	if early {
		t.Fatal("an adult's link waits until the dues are paid")
	}
	if unsigned := do(t, h, admin, "GET", "/admin/waivers?show=unsigned", "", nil).Body.String(); !strings.Contains(unsigned, "’s family membership") {
		t.Error("Not signed should list the adult on the family membership")
	}
	if needsWaivers(a) {
		t.Error("an unpaid membership doesn't need attention yet")
	}
	ct, fbody = form(url.Values{"paid": {"1"}})
	if w := do(t, h, admin, "POST", "/admin/members/"+strconv.Itoa(m.ID)+"/paid", ct, fbody); !strings.Contains(w.Header().Get("Location"), "-links") {
		t.Errorf("marking paid should email the adults: %s", w.Header().Get("Location"))
	}
	if !needsWaivers(a) {
		t.Error("Jo and Max ride on paid dues without a waiver")
	}
	jo := link("jo@example.com")
	link("max@example.com")
	mu.Lock()
	joEmail := sent["jo@example.com"]
	mu.Unlock()
	if !strings.Contains(joEmail, "Pat Rider’s PaxVelo family membership") {
		t.Error("the email should say whose membership they're on")
	}

	// Their own page: just their waiver, signed with their own name.
	page := do(t, h, nil, "GET", jo, "", nil).Body.String()
	if !strings.Contains(page, "My Waiver") || !strings.Contains(page, "on Pat Rider’s family membership") || !strings.Contains(page, "IN CONSIDERATION") || strings.Contains(page, "Your details") {
		t.Error("an adult's link should open their own waiver, and nothing of the member's")
	}
	tok := strings.TrimPrefix(jo, "/membership?t=")
	ct, fbody = form(url.Values{"t": {tok}, "waiver": {"yes"}, "signature": {"Pat Rider"}})
	if w := do(t, h, nil, "POST", "/membership/waiver", ct, fbody); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "as the club has it: Jo Rider") {
		t.Errorf("an adult signs with their own name: %d", w.Code)
	}
	ct, fbody = form(url.Values{"t": {tok}, "waiver": {"yes"}, "signature": {"Jo Rider"}})
	w := do(t, h, nil, "POST", "/membership/waiver", ct, fbody)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("signing: %d", w.Code)
	}
	if page := do(t, h, nil, "GET", strings.TrimSuffix(w.Header().Get("Location"), "#waiver"), "", nil).Body.String(); !strings.Contains(page, "waiver is signed.") || !strings.Contains(page, `class="page page-narrow mm-page"`) {
		t.Error("once signed, their link opens their whole My Membership, saying it's signed")
	}
	if s, ok := a.store.HouseholdWaiver(m.ID, year, "jo@example.com"); !ok || s.Rider != "Jo Rider" || s.Name != "Pat Rider" || !s.Household {
		t.Errorf("Jo's waiver %+v", s)
	}
	if _, ok := a.store.WaiverFor(m.ID, year); !ok {
		t.Error("Pat signed their own on the join form")
	}

	// The record: Max still hasn't signed.
	unsigned := do(t, h, admin, "GET", "/admin/waivers?show=unsigned", "", nil).Body.String()
	if !strings.Contains(unsigned, "max@example.com") || strings.Contains(unsigned, "jo@example.com") || !strings.Contains(unsigned, "On Pat Rider’s family membership") {
		t.Error("Not signed should list Max, on Pat's membership")
	}
	if !needsWaivers(a) {
		t.Error("Max rides on paid dues without a waiver")
	}
	if signed := do(t, h, admin, "GET", "/admin/waivers", "", nil).Body.String(); !strings.Contains(signed, "jo@example.com") {
		t.Error("Signed should list Jo with her own email")
	}

	// Pat's page lists them, and can send Max's link again, add one more, and remove one.
	mine := do(t, h, nil, "GET", "/membership?t="+m.Token, "", nil).Body.String()
	if !strings.Contains(mine, "Other adults") || !strings.Contains(mine, "waiver not signed") || !strings.Contains(mine, "Add an adult") {
		t.Error("the member's page should list the adults")
	}
	mu.Lock()
	delete(sent, "max@example.com")
	mu.Unlock()
	ct, fbody = form(url.Values{"t": {m.Token}, "do": {"send"}, "email": {"max@example.com"}})
	if w := do(t, h, nil, "POST", "/membership/household", ct, fbody); w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "household=sent") {
		t.Errorf("sending again: %d", w.Code)
	}
	link("max@example.com")
	for _, bad := range []url.Values{
		{"adult_name": {"Jo Rider"}, "adult_email": {"jo@example.com"}},
		{"adult_name": {"Kim"}, "adult_email": {"kim@example.com"}},
	} {
		bad.Set("t", m.Token)
		ct, fbody = form(bad)
		if w := do(t, h, nil, "POST", "/membership/household", ct, fbody); w.Code != http.StatusBadRequest {
			t.Errorf("%v should be refused: %d", bad, w.Code)
		}
	}
	ct, fbody = form(url.Values{"t": {m.Token}, "do": {"add"}, "adult_name": {"Kim Rider"}, "adult_email": {"kim@example.com"}})
	if w := do(t, h, nil, "POST", "/membership/household", ct, fbody); w.Code != http.StatusSeeOther {
		t.Errorf("adding: %d", w.Code)
	}
	link("kim@example.com")
	if page := do(t, h, nil, "GET", "/membership?t="+m.Token, "", nil).Body.String(); strings.Contains(page, "Add an adult") {
		t.Errorf("a family membership has room for %d more adults", maxHousehold)
	}
	ct, fbody = form(url.Values{"t": {m.Token}, "do": {"remove"}, "email": {"jo@example.com"}})
	do(t, h, nil, "POST", "/membership/household", ct, fbody)
	if m, _ = a.store.MemberByEmail("pat@example.com"); len(m.Household) != 2 {
		t.Errorf("household after removing Jo %+v", m.Household)
	}
	if w := do(t, h, nil, "GET", jo, "", nil); !strings.Contains(w.Body.String(), "isn’t valid") {
		t.Error("a removed adult's link stops working")
	}
	if _, ok := a.store.HouseholdWaiver(m.ID, year, "jo@example.com"); !ok {
		t.Error("the waiver Jo signed stays on record")
	}

	// "Send me my link" finds an adult by their email too.
	mu.Lock()
	delete(sent, "kim@example.com")
	mu.Unlock()
	ct, fbody = form(url.Values{"email": {"kim@example.com"}, "ft": {oldToken(a)}})
	do(t, h, nil, "POST", "/membership/link", ct, fbody)
	link("kim@example.com")
}

// An Individual plan has no other adults: the join form's boxes for them are
// hidden, and anything left in them is ignored.
func TestIndividualIgnoresAdults(t *testing.T) {
	a, h, _ := testApp(t)
	ct, body := joinForm(a, url.Values{"plan": {"individual"}, "first": {"Pat"}, "last": {"Rider"}, "email": {"pat@example.com"},
		"phone": {"301-555-0123"}, "emergency_name": {"Lee Rider"}, "emergency_phone": {"240-555-0199"}, "level": {"some"},
		"adult_name": {"Jo"}, "adult_email": {"jo@"}})
	if w := do(t, h, nil, "POST", "/join", ct, body); w.Code != http.StatusOK {
		t.Fatalf("join: %d", w.Code)
	}
	if m, _ := a.store.MemberByEmail("pat@example.com"); len(m.Household) != 0 {
		t.Errorf("household %+v", m.Household)
	}
}

// An adult added to a Family plan who already had their own record keeps
// it, without FamilyOf. The waiver they sign from the plan's link still
// counts for that record: My Membership shows it signed, the card asks for
// no waiver, and they get no reminder to sign.
func TestPlanWaiverCountsForTheirOwnRecord(t *testing.T) {
	a, h, _ := testApp(t)
	day := a.today().AddDate(0, 0, 1)
	year := day.Year()
	karl, _, _ := a.store.Join(memberDetails{Name: "Karl Krasnesky", Email: "karl@example.com", Plan: "family"}, year)
	wife, _, _ := a.store.Join(memberDetails{Name: "Jo Krasnesky", Email: "jo@example.com", Plan: "individual"}, year)
	if _, err := a.store.AddHousehold(karl.ID, []HouseholdAdult{{Name: "Jo Krasnesky", Email: "Jo@Example.com"}}, false); err != nil {
		t.Fatal(err)
	}
	if w, _ := a.store.MemberByID(wife.ID); w.FamilyOf != 0 {
		t.Fatalf("her own record became a rider: %+v", w)
	}
	if a.store.SignedWaivers(year)[wife.ID] {
		t.Fatal("signed before signing")
	}
	a.store.mu.Lock()
	a.store.d.Waivers = append(a.store.d.Waivers, &Waiver{ID: 900, MemberID: karl.ID, Year: year, Household: true, Rider: "Jo Krasnesky", RiderEmail: "jo@example.com", Signature: "Jo Krasnesky", Signed: time.Now()})
	a.store.mu.Unlock()

	if !a.store.SignedWaivers(year)[wife.ID] {
		t.Error("SignedWaivers leaves her out")
	}
	if _, ok := a.store.MemberWaiver(wife.ID, year); !ok {
		t.Error("MemberWaiver finds nothing")
	}
	if a.store.SignedWaivers(year)[karl.ID] {
		t.Error("her waiver counted for Karl")
	}
	o, err := a.store.AddRide(CalRide{Date: day.Format("2006-01-02"), Time: "23:00", Name: "Coffee Spin"})
	if err != nil {
		t.Fatal(err)
	}
	if !a.waiverCounts(wife.ID, o.Date) {
		t.Error("the card would ask her to sign")
	}
	a.store.SetNextRideCard(nextRideAll)
	in := signIn(t, a, h, wife, "")
	if card := do(t, h, in, "GET", "/calendar/next?after="+o.Key, "", nil).Body.String(); strings.Contains(card, "mr-waiver") {
		t.Errorf("card asks for a waiver:\n%s", card)
	}
	if page := do(t, h, in, "GET", "/membership", "", nil).Body.String(); !strings.Contains(page, `<span class="ok">`+strconv.Itoa(year)+` signed</span>`) {
		t.Errorf("My Membership doesn't show it signed:\n%s", page)
	}
	// An adult added as a rider (FamilyOf), like Karl's wife: their card is
	// their My Membership. Before the fix it listed "Sign your waiver" even
	// with the plan's waiver signed, and Sign led to their My Waiver page,
	// which said signed.
	if _, err := a.store.AddHousehold(karl.ID, []HouseholdAdult{{Name: "Max Krasnesky", Email: "max@example.com"}}, false); err != nil {
		t.Fatal(err)
	}
	max, _ := a.store.MemberByEmail("max@example.com")
	if max.FamilyOf != karl.ID {
		t.Fatalf("not a rider: %+v", max)
	}
	maxIn := signIn(t, a, h, max, "")
	if card := do(t, h, maxIn, "GET", "/calendar/next?after="+o.Key, "", nil).Body.String(); !strings.Contains(card, `data-todo="waiver"`) {
		t.Fatalf("before signing, Max's card has no waiver to-do:\n%s", card)
	}
	a.store.mu.Lock()
	a.store.d.Waivers = append(a.store.d.Waivers, &Waiver{ID: 901, MemberID: karl.ID, Year: year, Household: true, Rider: "Max Krasnesky", RiderEmail: "max@example.com", Signature: "Max Krasnesky", Signed: time.Now()})
	a.store.mu.Unlock()
	if card := do(t, h, maxIn, "GET", "/calendar/next?after="+o.Key, "", nil).Body.String(); strings.Contains(card, "mr-waiver") || strings.Contains(card, `data-todo="waiver"`) || !strings.Contains(card, `<span class="ok">`+strconv.Itoa(year)+` signed</span>`) {
		t.Errorf("Max's card asks for a waiver:\n%s", card)
	}

	// Signed, their /membership is their whole My Membership (not just the
	// waiver page): no adding adults or paying, which is the plan holder's.
	page := do(t, h, maxIn, "GET", "/membership", "", nil).Body.String()
	if !strings.Contains(page, `class="page page-narrow mm-page"`) || strings.Contains(page, "<h1>My Waiver</h1>") {
		t.Errorf("a signed rider's page is still just the waiver:\n%s", page)
	}
	if strings.Contains(page, "Add an adult") || strings.Contains(page, "/pay/") {
		t.Error("a rider is offered adding adults or paying")
	}

	// The ride waiver page has a way back to My Membership (shown signed in).
	if page := do(t, h, nil, "GET", "/ride-waiver", "", nil).Body.String(); !strings.Contains(page, `<p class="cal-back signed-only"><a href="/membership">`) {
		t.Error("the ride waiver page has no way back")
	}
}
