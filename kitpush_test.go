package main

import (
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// An item's member price goes on its first pieces only: past its limit,
// they're at the regular price, and the club's share is what it pays.
func TestKitLimit(t *testing.T) {
	jersey := KitItem{ID: 1, Name: "Club jersey", MemberPrice: 2500, Price: 10000, Limit: 1, Sizes: []string{"S", "M", "L"}}
	lines := jersey.priced(map[string]int{"M": 2, "L": 1})
	o := KitOrder{Lines: lines}
	if len(lines) != 3 || o.Total() != 2500+10000+10000 || o.Subsidy() != 7500 {
		t.Fatalf("lines %+v, total %d, subsidy %d", lines, o.Total(), o.Subsidy())
	}
	if o.Summary() != "Club jersey M ×2, Club jersey L" || o.Qty(1, "M") != 2 {
		t.Errorf("summary %q, qty %d", o.Summary(), o.Qty(1, "M"))
	}
	if jersey.LimitLabel() != "on your first" {
		t.Errorf("label %q", jersey.LimitLabel())
	}
	// No limit: every piece at the member price.
	jersey.Limit = 0
	if o := (KitOrder{Lines: jersey.priced(map[string]int{"M": 2})}); o.Total() != 5000 || o.Subsidy() != 15000 || jersey.LimitLabel() != "" {
		t.Errorf("no limit: %+v", o)
	}
}

// Orders can't open without a last day, the page counts members ordering,
// and the club's share shows on the board's page.
func TestKitOpenAndCount(t *testing.T) {
	a, h, admin := testApp(t)
	year := a.cfg.ThisYear()
	var ms []Member
	for _, e := range []string{"a", "b", "c"} {
		ms = append(ms, Member{Name: strings.ToUpper(e) + " Rider", Email: e + "@example.com", PaidYears: []int{year}, Joined: time.Now().AddDate(-1, 0, 0)})
	}
	a.store.Import(ms)
	shop := a.store.Kit()
	jersey := *shop.Items[0]
	jersey.MemberPrice, jersey.Price, jersey.Limit = 2500, 10000, 1
	a.store.SaveKitItem(jersey)

	ct, body := form(url.Values{"open": {"1"}})
	if w := do(t, h, admin, "POST", "/admin/kit/shop", ct, body); !strings.Contains(w.Header().Get("Location"), "err=kit-noclose") {
		t.Errorf("opening with no last day: %s", w.Header().Get("Location"))
	}
	yesterday := time.Now().In(clubTZ).AddDate(0, 0, -1).Format("2006-01-02")
	ct, body = form(url.Values{"open": {"1"}, "closes": {yesterday}})
	if w := do(t, h, admin, "POST", "/admin/kit/shop", ct, body); !strings.Contains(w.Header().Get("Location"), "err=kit-past") {
		t.Errorf("opening with a past last day: %s", w.Header().Get("Location"))
	}
	ct, body = form(url.Values{"name": {"Saved while closed"}})
	if w := do(t, h, admin, "POST", "/admin/kit/shop", ct, body); !strings.Contains(w.Header().Get("Location"), "ok=kit-saved") {
		t.Errorf("saving while closed needs no last day: %s", w.Header().Get("Location"))
	}
	soon := time.Now().In(clubTZ).AddDate(0, 0, 10).Format("2006-01-02")
	ct, body = form(url.Values{"open": {"1"}, "closes": {soon}})
	do(t, h, admin, "POST", "/admin/kit/shop", ct, body)
	if k := a.store.Kit(); !k.Open || k.Opened != time.Now().In(clubTZ).Format("2006-01-02") {
		t.Fatalf("opened: %+v", k)
	}

	page := do(t, h, nil, "GET", "/kit", "", nil).Body.String()
	if strings.Contains(page, "members ordering") || !strings.Contains(page, "Save $75.00 on your first") {
		t.Errorf("before orders: %s", page)
	}
	for i, e := range []string{"a", "b", "c"} {
		m, _ := a.store.MemberByEmail(e + "@example.com")
		if _, err := a.store.PlaceKitOrder(m, map[int]map[string]int{jersey.ID: {"M": 1 + i}}, "", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	page = do(t, h, nil, "GET", "/kit", "", nil).Body.String()
	if !strings.Contains(page, `<span class="kit-count">3 members ordering</span>`) {
		t.Errorf("the count: %s", page)
	}
	// 6 jerseys, 3 at $25: the club pays $75 on each of those.
	if page := do(t, h, admin, "GET", "/admin/kit", "", nil).Body.String(); !strings.Contains(page, "<strong>$225.00</strong> <span class=\"muted\">club pays</span>") {
		t.Errorf("admin page: %s", page)
	}
	m, _ := a.store.MemberByEmail("c@example.com")
	if page := do(t, h, nil, "GET", "/kit?t="+m.Token, "", nil); page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "regular price</span>") {
		t.Errorf("C's order should show the regular-price pieces: %s", page.Body)
	}
}

// The two kit emails: a last call before it closes to paid-up members who
// haven't ordered, and the link for a new member who joins while it's open.
// Neither goes while it's closed.
func TestKitAutomations(t *testing.T) {
	a, _, _ := testApp(t)
	var mu sync.Mutex
	var got []string
	a.mailer.onSend = func(to, subject, body string) { mu.Lock(); got = append(got, to+"|"+subject); mu.Unlock() }
	sent := func() []string { mu.Lock(); defer mu.Unlock(); out := got; got = nil; return out }

	loc := a.cfg.Location
	clubTZ = loc
	now := time.Now().In(loc)
	nine := time.Date(now.Year(), now.Month(), now.Day(), 9, 30, 0, 0, loc)
	year := a.cfg.ThisYear()
	a.store.Import([]Member{
		{Name: "Pat Paid", Email: "pat@example.com", PaidYears: []int{year - 1, year}, Joined: now.AddDate(-2, 0, 0)},
		{Name: "Oli Ordered", Email: "oli@example.com", PaidYears: []int{year - 1, year}, Joined: now.AddDate(-2, 0, 0)},
		{Name: "Una Unpaid", Email: "una@example.com", PaidYears: []int{year - 3}, Joined: now.AddDate(-4, 0, 0)},
	})
	shop := a.store.Kit()
	jersey := *shop.Items[0]
	jersey.MemberPrice, jersey.Price = 2500, 10000
	a.store.SaveKitItem(jersey)
	closes := now.AddDate(0, 0, 3).Format("2006-01-02")

	// Closed: nothing.
	a.runAutomations(nine)
	if s := sent(); len(s) != 0 {
		t.Fatalf("sent while closed: %q", s)
	}

	a.store.SetKitShop("Kit", true, closes, "")
	a.store.mu.Lock()
	a.store.d.Kit.Opened = now.AddDate(0, 0, -5).Format("2006-01-02")
	a.store.mu.Unlock()
	oli, _ := a.store.MemberByEmail("oli@example.com")
	a.store.PlaceKitOrder(oli, map[int]map[string]int{jersey.ID: {"M": 1}}, "", now)
	// Nia joined and paid yesterday, after the order opened.
	if _, _, err := a.store.Join(memberDetails{Name: "Nia New", Email: "nia@example.com", Plan: "individual"}, year); err != nil {
		t.Fatal(err)
	}
	a.store.mu.Lock()
	nia := a.store.byEmail("nia@example.com")
	nia.Unconfirmed, nia.PaidYears = false, []int{year}
	nia.PaidOn = map[int]time.Time{year: now.AddDate(0, 0, -1)}
	a.store.save()
	a.store.mu.Unlock()

	a.runAutomations(nine)
	s := strings.Join(sent(), "\n")
	if !strings.Contains(s, "pat@example.com|Last call for club kit, Pat") || !strings.Contains(s, "nia@example.com|Club kit for you, Nia") {
		t.Errorf("sent: %s", s)
	}
	if strings.Contains(s, "oli@") || strings.Contains(s, "una@") || strings.Count(s, "nia@") != 2 {
		// Nia hasn't ordered either, so she gets the last call too.
		t.Errorf("who got it: %s", s)
	}
	a.runAutomations(nine.Add(time.Hour))
	if s := sent(); len(s) != 0 {
		t.Errorf("sent twice: %q", s)
	}
}
