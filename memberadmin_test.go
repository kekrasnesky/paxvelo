package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// An admin can fix a member's details on their page, but not take another
// member's email.
func TestEditMember(t *testing.T) {
	a, h, c := testApp(t)
	pat, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual", Phone: "301-555-0123"}, 2026)
	a.store.Join(memberDetails{Name: "Sam Rider", Email: "sam@example.com", Plan: "individual"}, 2026)

	ct, body := form(url.Values{"name": {"Pat Ryder"}, "email": {"pat.ryder@example.com"}, "phone": {""}, "plan": {"family"},
		"emergency_name": {"Kim Ryder"}, "emergency_phone": {"240-555-0100"}, "level": {"racer"}})
	w := do(t, h, c, "POST", "/admin/members/"+itoa(pat.ID), ct, body)
	if loc := w.Header().Get("Location"); !strings.Contains(loc, "ok=member-saved") {
		t.Fatalf("saving went to %q", loc)
	}
	m, _ := a.store.MemberByID(pat.ID)
	if m.Name != "Pat Ryder" || m.Email != "pat.ryder@example.com" || m.Phone != "" || m.Plan != "family" || m.EmergencyName != "Kim Ryder" || m.Level != "racer" {
		t.Errorf("member after editing: %+v", m)
	}

	ct, body = form(url.Values{"name": {"Pat Ryder"}, "email": {"sam@example.com"}, "plan": {"family"}})
	w = do(t, h, c, "POST", "/admin/members/"+itoa(pat.ID), ct, body)
	if loc := w.Header().Get("Location"); !strings.Contains(loc, "err=email-taken") {
		t.Errorf("taking another member's email went to %q", loc)
	}
	if m, _ := a.store.MemberByID(pat.ID); m.Email != "pat.ryder@example.com" {
		t.Errorf("email changed to %q", m.Email)
	}
	if w := do(t, h, c, "GET", "/admin/members/999", "", nil); !strings.Contains(w.Header().Get("Location"), "err=no-member") {
		t.Error("a missing member should go back to the list")
	}
}

// Ticking several members marks them all paid, keeping the list's filter.
func TestMarkPaidMany(t *testing.T) {
	a, h, c := testApp(t)
	var ids []string
	for _, e := range []string{"a@example.com", "b@example.com", "c@example.com"} {
		m, _, _ := a.store.Join(memberDetails{Name: "Rider", Email: e, Plan: "individual"}, 2026)
		ids = append(ids, itoa(m.ID))
	}
	ct, body := form(url.Values{"id": ids[:2], "return": {"/admin/members?q=&dues=unpaid"}})
	w := do(t, h, c, "POST", "/admin/members/paid", ct, body)
	loc := w.Header().Get("Location")
	if !strings.Contains(loc, "dues=unpaid") || !strings.Contains(loc, "ok=paid-many") || !strings.Contains(loc, "n=2") {
		t.Errorf("went to %q", loc)
	}
	year := a.cfg.ThisYear()
	paid := 0
	for _, m := range a.store.Members() {
		if m.PaidFor(year) {
			paid++
		}
	}
	if paid != 2 {
		t.Errorf("%d marked paid, want 2", paid)
	}
	if page := do(t, h, c, "GET", loc, "", nil).Body.String(); !strings.Contains(page, "Marked 2 members as paid.") {
		t.Error("the list should say how many were marked paid")
	}

	// Marking one paid from its own page goes back there.
	ct, body = form(url.Values{"paid": {"1"}, "return": {"/admin/members/" + ids[2]}})
	if loc := do(t, h, c, "POST", "/admin/members/"+ids[2]+"/paid", ct, body).Header().Get("Location"); loc != "/admin/members/"+ids[2]+"?ok=paid" {
		t.Errorf("marking paid from the member page went to %q", loc)
	}
}

// Use again copies a sent email into the draft, but never over an unsent one.
func TestEmailUseAgain(t *testing.T) {
	a, h, c := testApp(t)
	if err := a.store.RecordSent("Club meeting", "Meet at **7pm**.", "Everyone", 3); err != nil {
		t.Fatal(err)
	}
	id := strconv.Itoa(a.store.Campaigns()[0].ID)
	if page := do(t, h, c, "GET", "/admin/email/overview", "", nil).Body.String(); !strings.Contains(page, `action="/admin/email/`+id+`/reuse"`) {
		t.Error("a sent email should have a Use again button")
	}
	a.store.SetDraft(EmailDraft{Subject: "Half-written"})
	if loc := do(t, h, c, "POST", "/admin/email/"+id+"/reuse", "", nil).Header().Get("Location"); !strings.Contains(loc, "err=reuse-draft") || a.store.Draft().Subject != "Half-written" {
		t.Errorf("Use again wrote over an unsent draft (went to %q)", loc)
	}
	a.store.SetDraft(EmailDraft{})
	if loc := do(t, h, c, "POST", "/admin/email/"+id+"/reuse", "", nil).Header().Get("Location"); !strings.Contains(loc, "ok=reused") {
		t.Errorf("Use again went to %q", loc)
	}
	if d := a.store.Draft(); d.Subject != "Club meeting" || d.Body != "Meet at **7pm**." {
		t.Errorf("draft = %+v", d)
	}
	if w := do(t, h, c, "POST", "/admin/email/999/reuse", "", nil); w.Code != http.StatusNotFound {
		t.Errorf("an unknown email = %d", w.Code)
	}
	if w := do(t, h, nil, "POST", "/admin/email/"+id+"/reuse", "", nil); w.Code == http.StatusSeeOther && strings.Contains(w.Header().Get("Location"), "ok=reused") {
		t.Error("Use again needs a login")
	}
}

// The email being written is kept as it's typed.
func TestEmailDraftSaves(t *testing.T) {
	a, h, c := testApp(t)
	ct, body := form(url.Values{"subject": {"Spring kickoff"}, "body": {"See you **Saturday**."}})
	if w := do(t, h, c, "POST", "/admin/email/draft", ct, body); w.Code != 204 {
		t.Fatalf("saving the draft = %d", w.Code)
	}
	if d := a.store.Draft(); d.Subject != "Spring kickoff" || d.Body != "See you **Saturday**." {
		t.Errorf("draft = %+v", d)
	}
	if w := do(t, h, nil, "POST", "/admin/email/draft", ct, body); w.Code == 204 {
		t.Error("saving a draft needs a login")
	}
}

func TestEmailCorrectionRevokesOldAccess(t *testing.T) {
	a, h, _ := testApp(t)
	p, _, _ := a.store.Join(memberDetails{Name: "Pat", Email: "pat@example.com", Plan: "family"}, a.cfg.ThisYear())
	if _, err := a.store.AddHousehold(p.ID, []HouseholdAdult{{Name: "Jo", Email: "jo@example.com"}}, false); err != nil {
		t.Fatal(err)
	}
	r, _ := a.store.MemberByEmail("jo@example.com")
	for _, m := range []Member{p, r} {
		session := signIn(t, a, h, m, "")
		link, _, err := a.addSigninLink(m, "")
		if err != nil {
			t.Fatal(err)
		}
		next := "new" + m.Email
		if m.ID == p.ID {
			err = a.store.UpdateMember(m.ID, memberDetails{Name: m.Name, Email: next, Plan: "family"}, false)
		} else {
			err = a.store.UpdateHousehold(p.ID, m.Email, m.Name, next, false)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := a.store.SessionMember(session.Value); ok {
			t.Error("old session")
		}
		if _, ok := a.store.SignInLink(link); ok {
			t.Error("old sign-in link")
		}
		if _, ok := a.store.MemberByToken(m.Token); ok {
			t.Error("old member link")
		}
		if _, _, ok := a.store.HouseholdByToken(m.Token); ok {
			t.Error("old household link")
		}
		got, ok := a.store.MemberByEmail(next)
		if !ok || got.FeedGen == m.FeedGen || got.Token == "" {
			t.Error("missing new credentials")
		}
		if m.ID == r.ID {
			if _, _, ok := a.store.HouseholdByToken(got.Token); !ok {
				t.Error("new rider link lost")
			}
		}
	}
}
