package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Email → Overview answers four questions: how the emails to members did
// (opens and clicks against the 4 before, counts only), how many emails
// are left today, what failed this week and what each automation sent in
// the last 4 weeks; the sent log sits under them. Every admin sees the
// counts; the sent log and who emails went to are the board's.
func TestEmailOverview(t *testing.T) {
	a, h, c := testApp(t)
	a.cfg.EmailLimit = 300
	pat, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, 2026)
	for i, subject := range []string{"Old one", "Rides", "Kit", "Meeting", "Spring kickoff"} {
		if err := a.store.RecordSent(subject, "Hi", "Everyone", 10); err != nil {
			t.Fatal(err)
		}
		id := a.store.Campaigns()[0].ID
		opened := 6 // 60% for the last 4, 30% for the one before
		if i == 0 {
			opened = 3
		}
		for j := 0; j < opened; j++ {
			a.stats.EmailEvent(id, fmt.Sprintf("%016x", j), "")
		}
	}
	renew := 0
	for _, au := range a.store.Automations() {
		if au.Trigger == "expiring" {
			renew = au.ID
		}
	}
	now := time.Now().UTC()
	a.mailer.log.Add(sentEmail{Time: now.AddDate(0, 0, -40), Kind: mailWelcome, To: pat.Email, Subject: "Too old to count", Result: "sent"})
	a.mailer.log.Add(sentEmail{Time: now.Add(-time.Hour), Kind: mailWelcome, To: pat.Email, Subject: "Welcome", Result: "sent"})
	a.mailer.log.Add(sentEmail{Time: now.Add(-time.Hour), Kind: mailAuto, Campaign: renew, To: pat.Email, Subject: "Renew", Result: "sent"})
	a.mailer.log.Add(sentEmail{Time: now.Add(-time.Minute), Kind: mailAuto, Campaign: renew, To: "gone@example.com", Subject: "Renew", Result: "failed", Error: "550 no such user"})

	w := do(t, h, c, "GET", "/admin/email/overview", "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("overview: %d", w.Code)
	}
	page := w.Body.String()
	for _, want := range []string{
		"<strong>60%</strong> opened", "▲ 30 pts", "Spring kickoff", "Use again", // the last 4 against the 4 before
		"left of 300", "<strong>1</strong> failed", "550 no such user", // today's limit, this week's failures
		`href="/admin/email/auto#a-welcome">Welcome email</a>`, // automations
		`id="log"`, "gone@example.com", // the sent log
	} {
		if !strings.Contains(page, want) {
			t.Errorf("overview is missing %q", want)
		}
	}
	welcome := page[strings.Index(page, `#a-welcome">`):]
	if !strings.Contains(welcome[:400], "</span>1</span>") {
		t.Errorf("Welcome email sent 1 in 4 weeks (not the old one): %s", welcome[:400])
	}
	if !strings.Contains(page, "Too old to count") {
		t.Error("the sent log keeps older emails")
	}
	// The old Sent log address opens it too, filtered.
	if failed := do(t, h, c, "GET", "/admin/email/log?result=failed", "", nil).Body.String(); !strings.Contains(failed, `checked> Failed only`) {
		t.Error("/admin/email/log should open the overview's log, filtered")
	}

	// A website admin sees the counts, but not who emails went to: no sent
	// log, no names or addresses on the failures, no links to Automations.
	web, _, _ := adminLevels(t, a)
	wp := do(t, h, web, "GET", "/admin/email/overview", "", nil).Body.String()
	for _, want := range []string{"<strong>60%</strong> opened", "Spring kickoff", "<strong>1</strong> failed", "550 no such user", "Welcome email"} {
		if !strings.Contains(wp, want) {
			t.Errorf("website admin's overview is missing %q", want)
		}
	}
	for _, not := range []string{`id="log"`, "gone@example.com", "pat@example.com", `href="/admin/email/auto`} {
		if strings.Contains(wp, not) {
			t.Errorf("website admin's overview shows %q", not)
		}
	}
	if loc := do(t, h, web, "GET", "/admin/email/log", "", nil).Header().Get("Location"); loc != "/admin?err=board-only" {
		t.Errorf("website admin opening the sent log went to %q", loc)
	}
	if !strings.Contains(wp, `href="/admin/email/overview"`) {
		t.Error("website admins should have Overview in the Email menu")
	}
}

// A scheduled email waits on Write (under the form) and on Overview, each
// with Cancel, until its time comes.
func TestScheduledShowsOnWriteAndOverview(t *testing.T) {
	a, h, c := testApp(t)
	a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, 2026)
	camp, err := a.store.ScheduleCampaign(0, "", "Saturday plans", "Hi", "all", 2026, time.Now().Add(48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	cancel := `action="/admin/email/` + fmt.Sprint(camp.ID) + `/stop"`
	for _, p := range []string{"/admin/email", "/admin/email/overview"} {
		page := do(t, h, c, "GET", p, "", nil).Body.String()
		if !strings.Contains(page, "Saturday plans") || !strings.Contains(page, cancel) || !strings.Contains(page, "Cancel") {
			t.Errorf("%s should list the scheduled email with Cancel", p)
		}
	}
}
