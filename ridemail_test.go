package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// A ride leader emails the club: with their name and the club PIN, the email
// waits; the browser that started it can change it, preview it, send it at
// once or not send it; it goes once, from "Leader via PaxVelo" with replies
// to the leader when they gave an address.
func TestRideMail(t *testing.T) {
	a, h, _ := rideApp(t)
	a.store.SetClubPIN("8356")
	a.cfg.FromName = "PaxVelo"
	a.mailer.cfg.FromName = "PaxVelo"
	year := a.today().Year()
	pat, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, year)
	a.store.SetPaid(pat.ID, year, true)
	day := a.today().AddDate(0, 0, 2).Format("2006-01-02")
	o, err := a.store.AddRide(CalRide{Date: day, Time: "08:00", Name: "Coffee Spin", Place: "Leonardtown Square",
		Leaders: []Leader{{Name: "Jane Doe"}}})
	if err != nil {
		t.Fatal(err)
	}
	key := o.Key
	base := "/calendar/ride/" + key
	post := func(path string, c *http.Cookie, v url.Values) (string, *http.Cookie) {
		ct, body := form(v)
		w := do(t, h, c, "POST", base+path, ct, body)
		for _, k := range w.Result().Cookies() {
			if k.Name == rideMailCookie {
				return w.Header().Get("Location"), k
			}
		}
		return w.Header().Get("Location"), nil
	}
	page := func(c *http.Cookie) string { return do(t, h, c, "GET", base, "", nil).Body.String() }

	if p := page(nil); !strings.Contains(p, `formaction="`+base+`/mail"`) || !strings.Contains(p, "1 members") {
		t.Error("the leader's tools should have Email the club, with how many it goes to")
	}
	if loc, _ := post("/mail", nil, url.Values{"leader_name": {"Someone Else"}, "pin": {"8356"}}); !strings.Contains(loc, "err=notyours") {
		t.Errorf("not the leader: %q", loc)
	}
	if loc, _ := post("/mail", nil, url.Values{"leader_name": {"Jane Doe"}, "pin": {"0000"}}); !strings.Contains(loc, "err=") {
		t.Errorf("wrong PIN: %q", loc)
	}
	if loc, _ := post("/mail", nil, url.Values{"leader_name": {"Jane Doe"}, "pin": {"8356"}, "reply_to": {"not an email"}}); !strings.Contains(loc, "err=email") {
		t.Errorf("bad reply address: %q", loc)
	}
	loc, holder := post("/mail", nil, url.Values{"leader_name": {"Jane Doe"}, "pin": {"8356"}, "mail_note": {"Coffee after {first}"}, "reply_to": {"jane@example.com"}})
	if !strings.Contains(loc, "ok=mailwait") || holder == nil {
		t.Fatalf("start: %q %v", loc, holder)
	}
	got, _ := a.store.Ride(key)
	m := got.ClubMail
	if !m.Waiting() || m.By != "Jane Doe" || m.ReplyTo != "jane@example.com" || time.Until(m.At) < 9*time.Minute {
		t.Fatalf("waiting: %+v", m)
	}
	if strings.Contains(page(nil), `class="club-mail"`) {
		t.Error("only the browser that started it sees the waiting email")
	}
	if p := page(holder); !strings.Contains(p, `class="club-mail"`) || !strings.Contains(p, "data-left=") || !strings.Contains(p, `name="time"`) {
		t.Error("the leader's browser should see the waiting email, with the start time to fix")
	}
	if do(t, h, nil, "GET", base+"/mail/preview", "", nil).Code != http.StatusNotFound {
		t.Error("preview is only for the leader's browser and admins")
	}
	prev := do(t, h, holder, "GET", base+"/mail/preview", "", nil).Body.String()
	if !strings.Contains(prev, "Coffee Spin") || !strings.Contains(prev, "Leonardtown Square") || !strings.Contains(prev, "Jane Doe, ride leader") {
		t.Errorf("preview:\n%s", prev)
	}

	// Edits from another browser are refused; the leader's change the time.
	if loc, _ := post("/mail/edit", nil, url.Values{"mail_note": {"x"}}); !strings.Contains(loc, "err=nomail") {
		t.Errorf("edit from another browser: %q", loc)
	}
	if loc, _ := post("/mail/edit", holder, url.Values{"mail_note": {"Coffee after at the bakery"}, "reply_to": {"jane@example.com"}, "time": {"8:00am"}, "place": {"Leonardtown Square"}}); !strings.Contains(loc, "err=mailtime") {
		t.Errorf("bad time: %q", loc)
	}
	if loc, _ := post("/mail/edit", holder, url.Values{"mail_note": {"Coffee after at the bakery"}, "reply_to": {"jane@example.com"}, "time": {"08:30"}, "place": {"Leonardtown Square"}}); !strings.Contains(loc, "ok=mailsaved") {
		t.Errorf("edit: %q", loc)
	}
	got, _ = a.store.Ride(key)
	if got.Time != "08:30" || got.ClubMail.Note != "Coffee after at the bakery" {
		t.Errorf("after edit: %q %+v", got.Time, got.ClubMail)
	}

	// Sending: the email goes to the members, from the leader via the club.
	if loc, _ := post("/mail/now", holder, url.Values{"mail_note": {"Coffee after at the bakery!"}, "reply_to": {"jane@example.com"}}); !strings.Contains(loc, "ok=mailsent") {
		t.Fatalf("send now: %q", loc)
	}
	got, _ = a.store.Ride(key)
	if got.ClubMail.Waiting() || got.ClubMail.To != 1 || got.ClubMail.ReplyTo != "" || got.ClubMail.Code != "" || got.ClubMail.Note != "Coffee after at the bakery!" {
		t.Errorf("after sending: %+v", got.ClubMail)
	}
	c, mem, ok := a.store.NextSend()
	if !ok || mem.Email != "pat@example.com" || c.FromName != "Jane Doe via "+a.cfg.FromName || c.ReplyTo != "jane@example.com" {
		t.Fatalf("campaign: %v %+v %+v", ok, c, mem)
	}
	if !strings.Contains(c.Subject, "Coffee Spin") || !strings.Contains(c.Body, "8:30") || !strings.Contains(c.Body, "Coffee after at the bakery!") {
		t.Errorf("email:\n%s\n%s", c.Subject, c.Body)
	}
	o2, _ := a.store.Ride(key)
	o2.ClubMail.Note = "Hi {first}"
	if _, body := a.rideMailText(o2); strings.Contains(body, "{first}") {
		t.Error("a leader's {placeholders} stay as typed")
	}
	msg := string(a.mailer.build(mem.Name, mem.Email, c.Subject, "Hi", "<p>Hi</p>", memberLinks{FromName: c.FromName, ReplyTo: c.ReplyTo}))
	if !strings.Contains(msg, `From: "Jane Doe via `+a.cfg.FromName+`"`) || !strings.Contains(msg, `Reply-To: "Jane Doe" <jane@example.com>`) {
		t.Errorf("headers:\n%s", msg)
	}
	if p := page(nil); !strings.Contains(p, "Club email sent") || strings.Contains(p, `formaction="`+base+`/mail"`) {
		t.Error("a ride's club email goes once")
	}
	if loc, _ := post("/mail", nil, url.Values{"leader_name": {"Jane Doe"}, "pin": {"8356"}}); !strings.Contains(loc, "err=mailsent") {
		t.Errorf("a second email: %q", loc)
	}
}

// Left alone, the email goes when its time comes; an admin can stop one
// first; and only coming club rides can email the club.
func TestRideMailWaitsAndStops(t *testing.T) {
	a, h, _ := rideApp(t)
	admin := adminCookie(a)
	day := a.today().AddDate(0, 0, 1).Format("2006-01-02")
	add := func(c CalRide) string {
		c.Date, c.Leaders = day, []Leader{{Name: "Jane Doe"}}
		o, err := a.store.AddRide(c)
		if err != nil {
			t.Fatal(err)
		}
		return o.Key
	}
	wait := func(key string, at time.Time) {
		a.store.UpdateRide(key, func(c *CalRide) error {
			c.ClubMail = &RideMail{By: "Jane Doe", At: at, Code: "x"}
			return nil
		})
	}
	one, two := add(CalRide{Name: "One", Time: "08:00"}), add(CalRide{Name: "Two", Time: "09:00"})
	wait(one, time.Now().Add(-time.Second))
	wait(two, time.Now().Add(time.Hour))
	if due := a.store.DueRideMails(time.Now()); len(due) != 1 || due[0] != one {
		t.Fatalf("due: %v", due)
	}
	a.sendRideMail(one)
	if o, _ := a.store.Ride(one); o.ClubMail.Waiting() {
		t.Error("the due email should have gone")
	}
	if page := do(t, h, admin, "GET", "/admin/rides/"+two, "", nil).Body.String(); !strings.Contains(page, `id="club-email"`) || !strings.Contains(page, "/mail/stop") {
		t.Error("the ride's admin page should show the waiting email, with Don't send")
	}
	if loc := do(t, h, admin, "POST", "/admin/rides/"+two+"/mail/stop", "", nil).Header().Get("Location"); !strings.Contains(loc, "ok=mail-stopped") {
		t.Errorf("admin stop: %q", loc)
	}
	if o, _ := a.store.Ride(two); o.ClubMail != nil {
		t.Errorf("stopped: %+v", o.ClubMail)
	}

	if a.canMail(CalRide{Date: day, Unofficial: true}) || a.canMail(CalRide{Date: day, Cancelled: true}) ||
		a.canMail(CalRide{Date: a.today().AddDate(0, 0, -1).Format("2006-01-02")}) || !a.canMail(CalRide{Date: day}) {
		t.Error("only coming club rides can email the club")
	}
}
