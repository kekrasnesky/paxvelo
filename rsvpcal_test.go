package main

import (
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// An invitation tied to a calendar event: the calendar shows the head count
// and, on hover, who's coming (short names) and what they're bringing; the
// event's page takes RSVPs from a member's link, offers anyone else their
// link by email, and has Directions, Add to calendar and Share.
func TestRSVPOnCalendar(t *testing.T) {
	a, h, admin := testApp(t)
	var mu sync.Mutex
	var mails []string
	a.mailer.onSend = func(to, subject, body string) { mu.Lock(); mails = append(mails, to+"|"+subject+"|"+body); mu.Unlock() }

	year := a.cfg.ThisYear()
	a.store.Import([]Member{
		{Name: "Pat Rider", Email: "pat@example.com", PaidYears: []int{year}, Joined: time.Now().AddDate(-1, 0, -1)},
		{Name: "Sam Spoke", Email: "sam@example.com", PaidYears: []int{year}, Joined: time.Now().AddDate(-1, 0, -1)},
	})
	pat, _ := a.store.MemberByEmail("pat@example.com")
	sam, _ := a.store.MemberByEmail("sam@example.com")

	day := a.today().AddDate(0, 0, 10).Format("2006-01-02")
	ev, err := a.store.AddRide(CalRide{Date: day, Time: "18:00", Name: "PaxVelo Club Meeting", Place: "Leonardtown Library", Kind: "meeting"})
	if err != nil {
		t.Fatal(err)
	}
	a.store.AddRide(CalRide{Date: day, Time: "08:00", Name: "Morning Ride"}) // a ride that day isn't offered

	// The new-invitation form offers the event; one with only a day picks it.
	if page := do(t, h, admin, "GET", "/admin/rsvp", "", nil).Body.String(); !strings.Contains(page, `value="`+ev.Key+`"`) || strings.Contains(page, "Morning Ride") {
		t.Errorf("the form should offer the meeting, not the ride")
	}
	ct, body := form(url.Values{"title": {"December Meeting"}, "ride": {ev.Key}, "ask_bringing": {"1"}, "show_guests": {"1"}, "remind": {"1"}})
	do(t, h, admin, "POST", "/admin/rsvp", ct, body)
	e, _ := a.store.RSVPEvent(1)
	if e.Ride != ev.Key || e.Date != day || e.Time != "18:00" {
		t.Fatalf("tied to the calendar: %+v", e)
	}
	if page := do(t, h, admin, "GET", "/admin/rsvp/1", "", nil).Body.String(); !strings.Contains(page, `/calendar/ride/`+ev.Key+`#rsvp`) {
		t.Error("the admin page should link to the event")
	}

	a.store.AnswerRSVP(1, pat, RSVPReply{Name: "Pat Rider", Answer: rsvpYes, Guests: 2, Who: "Alex and Jo", Bringing: "Chili"}, time.Now())
	a.store.AnswerRSVP(1, sam, RSVPReply{Name: "Sam Spoke", Answer: rsvpMaybe}, time.Now())

	// The month: the count on the event; the hover card lists who and what.
	cal := do(t, h, nil, "GET", "/calendar?m="+day[:7], "", nil).Body.String()
	for _, want := range []string{"3 coming · 1 maybe", "Pat R.", "+2", "Chili", "Sam S.", "View event or RSVP"} {
		if !strings.Contains(cal, want) {
			t.Errorf("the calendar should show %q", want)
		}
	}
	if strings.Contains(cal, "Pat Rider") || strings.Contains(cal, "Alex and Jo") {
		t.Error("the public calendar shows short names, not who's coming with them")
	}

	// The event page for anyone: who's coming, the buttons, a link by email.
	page := do(t, h, nil, "GET", "/calendar/ride/"+ev.Key, "", nil).Body.String()
	for _, want := range []string{`id="rsvp"`, "Pat R.", "bringing Chili", ">Directions</a>", "Add to calendar", "ride-share", `action="/rsvp/1/link"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the event page should have %q", want)
		}
	}
	if strings.Contains(page, "Send my RSVP") {
		t.Error("without a member's link there's no answer form")
	}

	// Asking for the link: the same answer for anyone, an email for a member.
	for _, v := range []url.Values{{"email": {"pat@example.com"}}, {"email": {"pat@example.com"}, "ft": {oldToken(a)}, "website": {"filled"}}} {
		ct, b := form(v)
		if w := do(t, h, nil, "POST", "/rsvp/1/link", ct, b); !strings.Contains(w.Header().Get("Location"), "err=rsvpexpired") {
			t.Error("missing RSVP link form check")
		}
	}
	pending, _, _ := a.store.Join(memberDetails{Name: "Guest", Email: "pending@example.com", Plan: "individual"}, year)
	a.store.mu.Lock()
	a.store.byID(pending.ID).Unconfirmed = true
	a.store.mu.Unlock()
	ct, body = form(url.Values{"email": {pending.Email}, "ft": {oldToken(a)}})
	do(t, h, nil, "POST", "/rsvp/1/link", ct, body)
	ct, body = form(url.Values{"email": {"pat@example.com"}, "back": {ev.Key}, "ft": {oldToken(a)}})
	w := do(t, h, nil, "POST", "/rsvp/1/link", ct, body)
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "/calendar/ride/"+ev.Key+"?ok=rsvplink") {
		t.Fatalf("asking for the link: %d %s", w.Code, w.Header().Get("Location"))
	}
	ct, body = form(url.Values{"email": {"nobody@example.com"}, "back": {ev.Key}, "ft": {oldToken(a)}})
	if loc := do(t, h, nil, "POST", "/rsvp/1/link", ct, body).Header().Get("Location"); !strings.Contains(loc, "ok=rsvplink") {
		t.Errorf("an address not on the list gets the same answer: %s", loc)
	}
	mu.Lock()
	got := mails
	mu.Unlock()
	if len(got) != 1 || !strings.HasPrefix(got[0], "pat@example.com|Your RSVP link: December Meeting|") || !strings.Contains(got[0], "/calendar/ride/"+ev.Key+"?t="+pat.Token) {
		t.Fatalf("the link email: %q", got)
	}

	// From Pat's link: the form, full names, and answering comes back here.
	page = do(t, h, nil, "GET", "/calendar/ride/"+ev.Key+"?t="+pat.Token, "", nil).Body.String()
	if !strings.Contains(page, "Save my answer") || !strings.Contains(page, "Pat Rider") || !strings.Contains(page, "with Alex and Jo") || !strings.Contains(page, `name="back" value="`+ev.Key+`"`) {
		t.Errorf("Pat's event page: %s", page)
	}
	ct, body = form(url.Values{"t": {pat.Token}, "back": {ev.Key}, "name": {"Pat Rider"}, "answer": {"yes"}, "bringing": {"Cornbread"}})
	if loc := do(t, h, nil, "POST", "/rsvp/1", ct, body).Header().Get("Location"); !strings.HasPrefix(loc, "/calendar/ride/"+ev.Key+"?t="+pat.Token+"&saved=1") {
		t.Errorf("after answering on the calendar: %s", loc)
	}
	// The RSVP page links to the event.
	if page := do(t, h, nil, "GET", "/rsvp/1?t="+pat.Token, "", nil).Body.String(); !strings.Contains(page, "On the club calendar") {
		t.Error("the RSVP page should link to the calendar")
	}

	// Guest list kept to admins: only the counts.
	e, _ = a.store.RSVPEvent(1)
	e.HideGuests = true
	a.store.SaveRSVPEvent(e)
	if cal := do(t, h, nil, "GET", "/calendar?m="+day[:7], "", nil).Body.String(); strings.Contains(cal, "Pat R.") || !strings.Contains(cal, "coming") {
		t.Error("a hidden guest list shows counts only")
	}
}

// "Anyone can RSVP": the event's page takes answers from anyone with a name,
// the same browser can change its answer, and the answers count with the
// members' (no email, no reminder).
func TestPublicRSVPOnCalendar(t *testing.T) {
	a, h, admin := testApp(t)
	day := a.today().AddDate(0, 0, 10).Format("2006-01-02")
	ev, _ := a.store.AddRide(CalRide{Date: day, Time: "18:00", Name: "Club Meeting", Kind: "meeting"})
	ct, body := form(url.Values{"title": {"Club Meeting"}, "ride": {ev.Key}, "show_guests": {"1"}})
	do(t, h, admin, "POST", "/admin/rsvp", ct, body)
	path := "/calendar/ride/" + ev.Key

	// Members-only: no form for anyone, and posting is refused.
	if page := do(t, h, nil, "GET", path, "", nil).Body.String(); strings.Contains(page, `action="`+path+`/rsvp"`) {
		t.Error("a members-only invitation shouldn't take answers from anyone")
	}
	answer := func(c *http.Cookie, v url.Values) *http.Response {
		v.Set("ft", oldToken(a))
		ct, body := form(v)
		return do(t, h, c, "POST", path+"/rsvp", ct, body).Result()
	}
	if res := answer(nil, url.Values{"name": {"Robin Guest"}, "answer": {"yes"}}); !strings.Contains(res.Header.Get("Location"), "err=rsvpclosed") {
		t.Errorf("members-only: %s", res.Header.Get("Location"))
	}

	ct, body = form(url.Values{"title": {"Club Meeting"}, "ride": {ev.Key}, "show_guests": {"1"}, "public": {"1"}})
	do(t, h, admin, "POST", "/admin/rsvp/1", ct, body)
	if page := do(t, h, nil, "GET", path, "", nil).Body.String(); !strings.Contains(page, `action="`+path+`/rsvp"`) || strings.Contains(page, `action="/rsvp/1/link"`) {
		t.Error("a public invitation's event page should have the answer form")
	}
	if res := answer(nil, url.Values{"name": {"Robin Guest"}, "answer": {"yes"}, "website": {"spam"}}); !strings.Contains(res.Header.Get("Location"), "err=rsvpexpired") {
		t.Error("the honeypot should stop it")
	}
	res := answer(nil, url.Values{"name": {"Robin Guest"}, "answer": {"yes"}, "guests": {"1"}})
	if !strings.Contains(res.Header.Get("Location"), "saved=1") || len(res.Cookies()) == 0 {
		t.Fatalf("answer: %s", res.Header.Get("Location"))
	}
	cookie := res.Cookies()[0]
	page := do(t, h, cookie, "GET", path+"?saved=1", "", nil).Body.String()
	for _, want := range []string{"Thanks, Robin! See you there.", "Robin G.", "+1"} {
		if !strings.Contains(page, want) {
			t.Errorf("after answering the page should show %q", want)
		}
	}
	answer(cookie, url.Values{"name": {"Robin Guest"}, "answer": {"maybe"}}) // the same browser changes it
	answer(nil, url.Values{"name": {"Kim Other"}, "answer": {"no"}})
	e, _ := a.store.RSVPEvent(1)
	if c := e.Count(); len(e.Replies) != 2 || c.Maybe != 1 || c.No != 1 || c.Coming != 0 {
		t.Errorf("want Robin's answer changed and Kim's added: %+v", e.Replies)
	}
	for _, r := range e.Replies {
		if !r.Public() || r.Email != "" || r.Device == "" {
			t.Errorf("a calendar answer: %+v", r)
		}
	}
	if page := do(t, h, admin, "GET", "/admin/rsvp/1", "", nil).Body.String(); !strings.Contains(page, "From the calendar") {
		t.Error("the admin page should say where the answer came from")
	}
}
