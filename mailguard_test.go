package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// newsSignupFrom sends the newsletter form from one connection.
func newsSignupFrom(t *testing.T, a *App, h http.Handler, ip, name, email string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", "/newsletter/subscribe", strings.NewReader(url.Values{"name": {name}, "email": {email}, "ft": {freshToken(a)}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = ip + ":4000"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func logged(a *App, kind, result string) int {
	n := 0
	for _, e := range a.mailer.log.All() {
		if e.Kind == kind && e.Result == result {
			n++
		}
	}
	return n
}

// A bot typing strangers' addresses into the newsletter form from many
// connections gets the site to send at most unverifiedPerDay confirm emails
// a day; the form answers the same for the rest.
func TestConfirmEmailsCappedPerDay(t *testing.T) {
	a, h, _ := testApp(t)
	sent := 0
	a.mailer.onSend = func(to, subject, body string) { sent++ }
	var first string
	for i := 0; i < unverifiedPerDay+10; i++ {
		w := newsSignupFrom(t, a, h, fmt.Sprintf("198.51.100.%d", i+1), "Test", fmt.Sprintf("stranger%d@example.com", i))
		a.mailer.bg.Wait()
		if i == 0 {
			first = w.Body.String()
		} else if w.Code != http.StatusOK || w.Body.String() != strings.ReplaceAll(first, "stranger0@", fmt.Sprintf("stranger%d@", i)) {
			t.Fatalf("signup %d answered differently: %d", i, w.Code)
		}
	}
	if sent != unverifiedPerDay {
		t.Errorf("sent %d confirm emails, want %d", sent, unverifiedPerDay)
	}
	if n := logged(a, mailConfirm, "held"); n != 10 {
		t.Errorf("sent log shows %d held, want 10", n)
	}

	// A restart reads the sent log, so the count carries on.
	a.mailer = newMailer(a.cfg, a.store, a.site)
	t.Cleanup(a.mailer.bg.Wait)
	if a.mailer.mayMailUnverified("someone.new@example.com") {
		t.Error("a restart started the day's count again")
	}
}

// One inbox, however its Gmail address is written, gets two a day and three
// a month.
func TestConfirmEmailsCappedPerInbox(t *testing.T) {
	a, h, _ := testApp(t)
	var to []string
	a.mailer.onSend = func(addr, subject, body string) { to = append(to, addr) }
	for i, email := range []string{"jo.rider@gmail.com", "jorider+news@gmail.com", "j.o.rider@googlemail.com"} {
		newsSignupFrom(t, a, h, fmt.Sprintf("203.0.113.%d", i+1), "Test", email)
		a.mailer.bg.Wait()
	}
	if len(to) != 2 {
		t.Fatalf("one inbox got %d confirm emails in a day: %v", len(to), to)
	}
	g := &a.mailer.unverified
	for i := range g.sent { // as if those were two days ago
		g.sent[i].at = g.sent[i].at.Add(-48 * time.Hour)
	}
	if !a.mailer.mayMailUnverified("JoRider@gmail.com") {
		t.Fatal("a third, on another day, was held")
	}
	for i := range g.sent {
		g.sent[i].at = g.sent[i].at.Add(-48 * time.Hour)
	}
	if a.mailer.mayMailUnverified("jorider@gmail.com") {
		t.Error("a fourth in 30 days went out")
	}
	if !a.mailer.mayMailUnverified("other@gmail.com") {
		t.Error("another inbox was held")
	}
	if !a.mailer.mayMailUnverified("jo.rider@example.com") || !a.mailer.mayMailUnverified("jorider@example.com") {
		t.Error("dots made two addresses one outside Gmail")
	}
}

// A member asked for sign-in emails all day gets 10, not 72.
func TestAskedEmailsCappedPerDay(t *testing.T) {
	a, h, _ := testApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	_ = m
	for i := 0; i < askedPerInboxDay+5; i++ {
		a.limit = newLimiter() // each hour's 3 per address, all day long
		r := httptest.NewRequest("POST", "/signin", strings.NewReader(url.Values{"email": {"pat@example.com"}, "ft": {oldToken(a)}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	a.mailer.bg.Wait()
	if n, held := logged(a, mailSignIn, "test mode"), logged(a, mailSignIn, "held"); n != askedPerInboxDay || held != 5 {
		t.Errorf("sign-in emails: %d sent, %d held", n, held)
	}
}

// Newsletter signups never confirmed go after 14 days; anything else stays.
func TestTidyUnconfirmedNews(t *testing.T) {
	a, _, _ := testApp(t)
	old := time.Now().Add(-20 * 24 * time.Hour)
	add := func(name string, joined time.Time, f func(*Member)) {
		m := &Member{ID: len(a.store.d.Members) + 1000, Name: name, Email: strings.ToLower(name) + "@example.com", Joined: joined, Unconfirmed: true, Token: randHex(8)}
		if f != nil {
			f(m)
		}
		a.store.d.Members = append(a.store.d.Members, m)
	}
	now := time.Now()
	add("Bot", old, nil)
	add("Recent", now.Add(-24*time.Hour), nil)
	add("Confirmed", old, func(m *Member) { m.Unconfirmed = false })
	add("Unsubscribed", old, func(m *Member) { m.Unsubscribed = &now })
	add("Joiner", old, func(m *Member) { m.Plan = "individual" })
	add("Parent", old, nil)
	parent := a.store.d.Members[len(a.store.d.Members)-1].ID
	add("Kid", now, func(m *Member) { m.FamilyOf = parent; m.Unconfirmed = false })
	a.store.mu.Lock()
	a.store.tidyUnconfirmedNews(now)
	a.store.mu.Unlock()
	var left []string
	for _, m := range a.store.d.Members {
		left = append(left, m.Name)
	}
	if got := strings.Join(left, ","); got != "Recent,Confirmed,Unsubscribed,Joiner,Parent,Kid" {
		t.Errorf("left: %s", got)
	}
}

// A flood of keys no longer wipes every limit: recent ones are kept.
func TestLimiterKeepsRecentKeys(t *testing.T) {
	l := newLimiter()
	for i := 0; i < 3; i++ {
		l.Allow("signin-code:1.2.3.4", 3, time.Hour)
	}
	old := time.Now().Add(-48 * time.Hour)
	for i := 0; i < 10001; i++ {
		l.hits[fmt.Sprintf("news-signup:x%d@example.com", i)] = []time.Time{old}
	}
	if l.Allow("signin-code:1.2.3.4", 3, time.Hour) {
		t.Error("a flood of other keys reset a used-up limit")
	}
	if len(l.hits) > 10 {
		t.Errorf("idle keys kept: %d", len(l.hits))
	}
}

// Members: newsletter signups never confirmed wait under Not confirmed (or a
// search), out of the other tabs and their counts.
func TestMembersNotConfirmedTab(t *testing.T) {
	a, h, c := testApp(t)
	year := a.cfg.ThisYear()
	paid, _, _ := a.store.Join(memberDetails{Name: "Pat Paid", Email: "pat@example.com", Plan: "individual"}, year)
	a.store.SetPaid(paid.ID, year, true)
	joiner, _, _ := a.store.JoinPublic(memberDetails{Name: "Jo Joiner", Email: "jo@example.com", Plan: "individual"}, year)
	if !joiner.Unconfirmed {
		t.Fatal("a website joiner should start unconfirmed")
	}
	a.store.SubscribeNews("Test", "stranger@example.com")
	a.store.SubscribeNews("Real Reader", "reader@example.com")
	everyone := do(t, h, c, "GET", "/admin/members", "", nil).Body.String()
	if strings.Contains(everyone, "stranger@example.com") || !strings.Contains(everyone, "jo@example.com") || !strings.Contains(everyone, "Everyone (2)") {
		t.Errorf("Everyone shows a never-confirmed signup, or misses the joiner")
	}
	if !strings.Contains(everyone, "Not confirmed (3)") {
		t.Error("no Not confirmed tab with its count")
	}
	if list := do(t, h, c, "GET", "/admin/members?dues=list", "", nil).Body.String(); strings.Contains(list, "stranger@example.com") {
		t.Error("Email list only shows a never-confirmed signup")
	}
	tab := do(t, h, c, "GET", "/admin/members?dues=unconfirmed", "", nil).Body.String()
	for _, want := range []string{"stranger@example.com", "reader@example.com", "jo@example.com"} {
		if !strings.Contains(tab, want) {
			t.Errorf("Not confirmed misses %s", want)
		}
	}
	if strings.Contains(tab, "pat@example.com") {
		t.Error("Not confirmed shows a confirmed member")
	}
	if found := do(t, h, c, "GET", "/admin/members?q=stranger", "", nil).Body.String(); !strings.Contains(found, "stranger@example.com") {
		t.Error("a search doesn't find a never-confirmed signup")
	}
}
