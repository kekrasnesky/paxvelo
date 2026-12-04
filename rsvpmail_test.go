package main

import (
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// A follow-up to an invitation's people: Send to offers its groups, each
// reaches just its members, Email them picks one, and a removed invitation
// reaches nobody (never everyone).
func TestRSVPFollowUp(t *testing.T) {
	a, h, admin := testApp(t)
	year := a.cfg.ThisYear()
	joined := time.Now().AddDate(-1, 0, -1)
	a.store.Import([]Member{
		{Name: "Pat Yes", Email: "pat@example.com", PaidYears: []int{year}, Joined: joined},
		{Name: "Max Maybe", Email: "max@example.com", PaidYears: []int{year}, Joined: joined},
		{Name: "Nat No", Email: "nat@example.com", PaidYears: []int{year}, Joined: joined},
		{Name: "Quinn Quiet", Email: "quinn@example.com", PaidYears: []int{year}, Joined: joined},
	})
	who := map[string]Member{}
	for _, e := range []string{"pat", "max", "nat", "quinn"} {
		who[e], _ = a.store.MemberByEmail(e + "@example.com")
	}
	day := time.Now().In(clubTZ).AddDate(0, 0, 10).Format("2006-01-02")
	id, err := a.store.SaveRSVPEvent(RSVPEvent{Title: "December Meeting", Date: day, Public: true})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for k, ans := range map[string]string{"pat": rsvpYes, "max": rsvpMaybe, "nat": rsvpNo} {
		if err := a.store.AnswerRSVP(id, who[k], RSVPReply{Answer: ans}, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.store.AnswerRSVPPublic(id, "dev1", RSVPReply{Name: "Visitor", Answer: rsvpYes}, now); err != nil {
		t.Fatal(err)
	}

	names := func(audience string) []string {
		a.store.mu.Lock()
		ids := a.store.pendingFor("", audience, year)
		a.store.mu.Unlock()
		var out []string
		for _, m := range a.store.Members() {
			if slices.Contains(ids, m.ID) {
				out = append(out, strings.Fields(m.Name)[0])
			}
		}
		slices.Sort(out)
		return out
	}
	for group, want := range map[string]string{"yes": "Pat", "going": "Max Pat", "answered": "Max Nat Pat", "waiting": "Quinn"} {
		if got := strings.Join(names(rsvpAudience(id, group)), " "); got != want {
			t.Errorf("%s: %q, want %q", group, got, want)
		}
	}
	for _, bad := range []string{"rsvp-99-yes", "rsvp-1-everyone", "rsvp-x"} {
		if got := names(bad); len(got) != 0 {
			t.Errorf("%s should reach nobody: %v", bad, got)
		}
	}

	// Email them opens Send an email with the group picked, about events.
	page := do(t, h, admin, "GET", "/admin/rsvp/1", "", nil).Body.String()
	if !strings.Contains(page, `href="/admin/email?to=rsvp-1-going"`) || !strings.Contains(page, `href="/admin/email?to=rsvp-1-waiting"`) {
		t.Errorf("the RSVP page should offer Email them")
	}
	page = do(t, h, admin, "GET", "/admin/email?to=rsvp-1-going", "", nil).Body.String()
	if !strings.Contains(page, `value="rsvp-1-going" data-all="December Meeting: coming or maybe (2)"`) || !strings.Contains(page, `(2)" selected>`) || !strings.Contains(page, `<option value="events" selected>`) {
		t.Errorf("Send to should have the group picked: %s", page)
	}

	// Sending it: just those two, named in the sent list.
	ct, body := form(url.Values{"subject": {"Bring a chair"}, "body": {"Hi {first_name}"}, "topic": {"events"}, "audience": {"rsvp-1-going"}})
	do(t, h, admin, "POST", "/admin/email/send", ct, body)
	bySubject := func(subject string) Campaign {
		for _, c := range a.store.Campaigns() {
			if c.Subject == subject {
				return c
			}
		}
		return Campaign{}
	}
	if c := bySubject("Bring a chair"); c.Total != 2 || c.Audience != "December Meeting: coming or maybe" {
		t.Fatalf("the follow-up: %+v", c)
	}

	// Removed before a scheduled one goes: nobody, not everyone.
	if _, err := a.store.ScheduleCampaign(0, topicEvents, "Later", "Hi", "rsvp-1-yes", year, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	a.store.RemoveRSVPEvent(id)
	a.store.StartDue(time.Now())
	if last := bySubject("Later"); last.Status != "stopped" || last.Total != 0 {
		t.Errorf("a removed invitation's email: %+v", last)
	}
}
