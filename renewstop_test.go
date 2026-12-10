package main

import (
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Turning off auto-renew (renewstop.go), through the real admin handlers,
// against the fake Stripe, with made-up members only.

// yearlyMember is a member who paid a yearly checkout: paid up, with the
// subscription kept. It returns the member and the checkout's id.
func yearlyMember(t *testing.T, a *App, h http.Handler, f *fakeStripe, name, email string) (Member, string) {
	t.Helper()
	m, _, err := a.store.Join(memberDetails{Name: name, Email: email, Plan: "individual"}, a.cfg.ThisYear())
	if err != nil {
		t.Fatal(err)
	}
	cs := startYearly(t, a, h, f, m)
	f.pay(cs)
	do(t, h, nil, "GET", "/pay/"+payCode(a.store, m.ID)+"?session="+cs, "", nil)
	m, _ = a.store.MemberByID(m.ID)
	if m.StripeSub != "sub_"+cs || !m.Paid() {
		t.Fatalf("set up: %+v", m)
	}
	return m, cs
}

// startYearly opens a yearly checkout for a member and returns its id.
func startYearly(t *testing.T, a *App, h http.Handler, f *fakeStripe, m Member) string {
	t.Helper()
	ct, body := form(url.Values{"auto_renew": {"yes"}})
	do(t, h, nil, "POST", "/pay/"+payCode(a.store, m.ID), ct, body)
	f.mu.Lock()
	defer f.mu.Unlock()
	return "cs_test_" + strconv.Itoa(len(f.started))
}

// turnOff presses Turn off auto-renew (or Retry cancellation) on the member
// page and returns the page it lands on.
func turnOff(t *testing.T, h http.Handler, c *http.Cookie, id int) string {
	t.Helper()
	w := do(t, h, c, "POST", "/admin/members/"+strconv.Itoa(id)+"/autorenew", "application/x-www-form-urlencoded", nil)
	loc := w.Header().Get("Location")
	if w.Code != http.StatusSeeOther || loc == "" {
		t.Fatalf("turn off: %d %q", w.Code, loc)
	}
	return do(t, h, c, "GET", page(loc), "", nil).Body.String()
}

// page is a redirect's address as a browser asks for it: no #fragment.
func page(loc string) string { loc, _, _ = strings.Cut(loc, "#"); return loc }

func memberPageOf(t *testing.T, h http.Handler, c *http.Cookie, id int) string {
	t.Helper()
	return do(t, h, c, "GET", "/admin/members/"+strconv.Itoa(id), "", nil).Body.String()
}

// restart reopens the data file, as after the site restarts.
func restart(t *testing.T, a *App) http.Handler {
	t.Helper()
	st, err := openStore(a.cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	a.store, a.mailer.store = st, st
	return a.routes()
}

func offText(a *App, m Member) string {
	return "Auto-renew is off. Membership is paid through " + m.DuesExpire().In(a.cfg.Location).Format("January 2, 2006") + "."
}

// Two yearly checkouts paid by one member, kept the way older records kept
// them (only the latest on the member, the first only on its payment):
// both are cancelled, and the paid-through date stays.
func TestRenewStopTwoSubscriptions(t *testing.T) {
	a, h, _ := testApp(t)
	f := newFakeStripe(t, a)
	_, _, pres := adminLevels(t, a)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	cs1, cs2 := startYearly(t, a, h, f, m), startYearly(t, a, h, f, m) // two tabs
	f.cantStop = "sub_" + cs2                                          // the second isn't cancelled when it's paid
	for _, cs := range []string{cs1, cs2} {
		f.pay(cs)
		do(t, h, nil, "GET", "/pay/"+payCode(a.store, m.ID)+"?session="+cs, "", nil)
	}
	f.cantStop = ""
	a.store.SetStripeSub(m.ID, "")
	a.store.SetStripeSub(m.ID, "sub_"+cs2) // older records: only the latest
	m, _ = a.store.MemberByID(m.ID)
	through, years := m.DuesExpire(), len(m.PaidYears)

	page := turnOff(t, h, pres, m.ID)
	if !strings.Contains(page, offText(a, m)) {
		g, _ := a.store.MemberByID(m.ID)
		t.Errorf("the president should see it's off: %s\n%+v %+v", snip(page), g, g.RenewStop)
	}
	for _, cs := range []string{cs1, cs2} {
		if got := f.subStatus("sub_" + cs); got != "canceled" {
			t.Errorf("sub_%s is %q, want canceled", cs, got)
		}
	}
	got, _ := a.store.MemberByID(m.ID)
	if got.StripeSub != "" || len(got.ExtraSubs) != 0 || got.RenewStop != nil || !got.DuesExpire().Equal(through) || len(got.PaidYears) != years {
		t.Errorf("off, still paid through %v: %+v", through, got)
	}
	if strings.Contains(memberPageOf(t, h, pres, m.ID), "Turn off auto-renew") {
		t.Error("nothing left to turn off")
	}
}

// One cancels, the other fails: the page says which is still on, it stays
// after a reload and a restart, and Retry finishes it without losing the
// first.
func TestRenewStopPartial(t *testing.T) {
	a, h, _ := testApp(t)
	f := newFakeStripe(t, a)
	_, _, pres := adminLevels(t, a)
	m, cs1 := yearlyMember(t, a, h, f, "Pat Rider", "pat@example.com")
	f.addSub("sub_stuck", m.ID)
	a.store.mu.Lock()
	a.store.byID(m.ID).ExtraSubs = []string{"sub_stuck"}
	a.store.mu.Unlock()
	f.cantStop = "sub_stuck"

	page := turnOff(t, h, pres, m.ID)
	for _, want := range []string{"Cancellation isn’t finished. This member may still be charged.", "Stopped</span> <code>sub_" + cs1, "Still on</span> <code>sub_stuck", "Stripe didn’t answer", "Retry cancellation"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page should show %q", want)
		}
	}
	if strings.Contains(page, "Auto-renew is off.") {
		t.Error("not off yet")
	}
	h = restart(t, a)
	if page = memberPageOf(t, h, pres, m.ID); !strings.Contains(page, "Still on</span> <code>sub_stuck") || !strings.Contains(page, "Stopped</span> <code>sub_"+cs1) {
		t.Errorf("after a restart it still shows: %s", page)
	}
	f.cantStop = ""
	m, _ = a.store.MemberByID(m.ID)
	if page = turnOff(t, h, pres, m.ID); !strings.Contains(page, offText(a, m)) {
		t.Errorf("retry finishes it: %s", page)
	}
	n := 0
	for _, s := range f.cancelled {
		if s == "sub_"+cs1 {
			n++
		}
	}
	if n != 1 || f.subStatus("sub_stuck") != "canceled" {
		t.Errorf("each cancelled once: %v", f.cancelled)
	}
}

// Stripe answers 500 for an id with 404 in it: that's a failure. The member
// and the id stay, deleting them is refused, and Retry works.
func TestRenewStop500With404(t *testing.T) {
	a, h, _ := testApp(t)
	f := newFakeStripe(t, a)
	_, _, pres := adminLevels(t, a)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	a.store.Pay(m.ID, false)
	a.store.SetStripeSub(m.ID, "sub_404x")
	f.addSub("sub_404x", m.ID)
	f.cantStop = "sub_404x"

	page := turnOff(t, h, pres, m.ID)
	if !strings.Contains(page, "Still on</span> <code>sub_404x") || !strings.Contains(page, "Retry cancellation") || strings.Contains(page, "Auto-renew is off") {
		t.Errorf("a 500 is a failure: %s", page)
	}
	w := do(t, h, pres, "POST", "/admin/members/"+strconv.Itoa(m.ID)+"/delete", "", nil)
	if got, ok := a.store.MemberByID(m.ID); !ok || got.StripeSub != "sub_404x" || !strings.Contains(w.Header().Get("Location"), "err=autorenew-delete") {
		t.Fatalf("kept, with the id: %v %+v %s", ok, got, w.Header().Get("Location"))
	}
	f.cantStop = ""
	m, _ = a.store.MemberByID(m.ID)
	if page = turnOff(t, h, pres, m.ID); !strings.Contains(page, offText(a, m)) || f.subStatus("sub_404x") != "canceled" {
		t.Errorf("retry: %s", page)
	}
}

// No key, a key Stripe refuses, or a working key for another account or
// mode: nothing is counted as stopped, the president gets Fix Stripe
// connection and a way back, other board members are told to ask the
// president.
func TestRenewStopKeyProblems(t *testing.T) {
	for _, key := range []string{"", "sk_test_bad", "sk_live_other", "sk_test_other"} {
		t.Run("key "+key, func(t *testing.T) {
			a, h, _ := testApp(t)
			f := newFakeStripe(t, a)
			_, board, pres := adminLevels(t, a)
			m, cs := yearlyMember(t, a, h, f, "Pat Rider", "pat@example.com")
			a.cfg.StripeSecretKey = key

			page := turnOff(t, h, pres, m.ID)
			for _, want := range []string{"Cancellation could not be verified. This member may still be charged.", "Fix Stripe connection",
				`href="/admin/connections?member=` + strconv.Itoa(m.ID) + `#stripe"`, "Retry cancellation", "Still on</span> <code>sub_" + cs} {
				if !strings.Contains(page, want) {
					t.Errorf("the president should see %q", want)
				}
			}
			if got, _ := a.store.MemberByID(m.ID); got.StripeSub != "sub_"+cs || got.RenewStop == nil || !got.RenewStop.KeyProblem() {
				t.Errorf("unresolved: %+v", got)
			}
			if f.subStatus("sub_"+cs) != "active" {
				t.Error("it wasn't cancelled")
			}
			bp := memberPageOf(t, h, board, m.ID)
			if !strings.Contains(bp, "Ask the president to restore the Stripe connection.") || strings.Contains(bp, "Fix Stripe connection") {
				t.Errorf("a board member asks the president: %s", bp)
			}
			if cp := do(t, h, pres, "GET", "/admin/connections?member="+strconv.Itoa(m.ID), "", nil).Body.String(); !strings.Contains(cp, `href="/admin/members/`+strconv.Itoa(m.ID)+`#dues"`) ||
				!strings.Contains(cp, `name="member" value="`+strconv.Itoa(m.ID)+`"`) {
				t.Errorf("Connections leads back to the member: %s", cp)
			}

			a.cfg.StripeSecretKey = "sk_test_abc" // fixed
			m, _ = a.store.MemberByID(m.ID)
			if page = turnOff(t, h, pres, m.ID); !strings.Contains(page, offText(a, m)) || f.subStatus("sub_"+cs) != "canceled" {
				t.Errorf("after fixing the key: %s", page)
			}
		})
	}
}

// A subscription Stripe doesn't have counts as gone only when the key is
// in the mode and account of the payment that started it.
func TestRenewStopGoneHere(t *testing.T) {
	a, h, _ := testApp(t)
	f := newFakeStripe(t, a)
	_, _, pres := adminLevels(t, a)
	m, cs := yearlyMember(t, a, h, f, "Pat Rider", "pat@example.com")
	f.mu.Lock()
	delete(f.sub, "sub_"+cs) // gone from this account
	f.mu.Unlock()
	if page := turnOff(t, h, pres, m.ID); !strings.Contains(page, offText(a, m)) {
		t.Errorf("not in the account its payment is in: gone: %s", page)
	}
	// One no payment of theirs started can't be proved gone.
	a.store.SetStripeSub(m.ID, "sub_nowhere")
	if page := turnOff(t, h, pres, m.ID); !strings.Contains(page, "Still on</span> <code>sub_nowhere") || !strings.Contains(page, "Not in this Stripe account or mode") {
		t.Errorf("unproved: %s", page)
	}
}

// twoTabs is a member who opened two yearly checkouts and paid the first:
// the second is still open. It returns the member and both checkouts.
func twoTabs(t *testing.T, a *App, h http.Handler, f *fakeStripe, name, email string) (Member, string, string) {
	t.Helper()
	m, _, _ := a.store.Join(memberDetails{Name: name, Email: email, Plan: "individual"}, a.cfg.ThisYear())
	cs1, cs2 := startYearly(t, a, h, f, m), startYearly(t, a, h, f, m)
	f.pay(cs1)
	do(t, h, nil, "GET", "/pay/"+payCode(a.store, m.ID)+"?session="+cs1, "", nil)
	m, _ = a.store.MemberByID(m.ID)
	if m.StripeSub != "sub_"+cs1 {
		t.Fatalf("set up: %+v", m)
	}
	return m, cs1, cs2
}

// paidOnce counts a checkout's payments.
func paidOnce(a *App, cs string) bool {
	n := 0
	for _, p := range a.store.StripePayments() {
		if p.Session == cs {
			n++
		}
	}
	return n == 1
}

// A second yearly checkout started before auto-renew was turned off, paid
// as it's turned off: the payment counts once, and its subscription is
// cancelled, not taken up. A checkout started after is the member choosing
// auto-renew again.
func TestRenewStopOpenCheckout(t *testing.T) {
	a, h, _ := testApp(t)
	f := newFakeStripe(t, a)
	_, _, pres := adminLevels(t, a)

	// Paid at Stripe, its notice not here yet: found and cancelled; the
	// notice, when it comes (twice), records the dues once and turns nothing on.
	m, cs1, cs2 := twoTabs(t, a, h, f, "Pat Rider", "pat@example.com")
	years := len(m.PaidYears)
	f.pay(cs2)
	if page := turnOff(t, h, pres, m.ID); !strings.Contains(page, "Auto-renew is off.") {
		t.Errorf("off: %s", snip(page))
	}
	if f.subStatus("sub_"+cs1) != "canceled" || f.subStatus("sub_"+cs2) != "canceled" {
		t.Errorf("both cancelled: %q %q", f.subStatus("sub_"+cs1), f.subStatus("sub_"+cs2))
	}
	ev := `{"type":"checkout.session.completed","data":{"object":{"object":"checkout.session","id":"` + cs2 + `","metadata":{"kind":"dues"}}}}`
	for range 2 {
		if w := webhook(t, h, ev, signStripe(ev, "whsec_test", time.Now())); w.Code != http.StatusOK {
			t.Fatalf("webhook: %d", w.Code)
		}
	}
	got, _ := a.store.MemberByID(m.ID)
	if !paidOnce(a, cs2) || len(got.PaidYears) != years+1 || got.StripeSub != "" || got.RenewStop != nil {
		t.Errorf("dues kept once, auto-renew off: %+v", got)
	}

	// Paid during the cancel, from a checkout too old for the site to ask
	// about: its notice comes in the middle, and it's cancelled too.
	m, cs1, cs2 = twoTabs(t, a, h, f, "Sam Spoke", "sam@example.com")
	a.store.mu.Lock()
	for i := range a.store.d.Checkouts {
		if a.store.d.Checkouts[i].Session == cs2 {
			a.store.d.Checkouts[i].Started = time.Now().Add(-5 * 24 * time.Hour)
		}
	}
	a.store.mu.Unlock()
	var wg sync.WaitGroup
	ev = `{"type":"checkout.session.completed","data":{"object":{"object":"checkout.session","id":"` + cs2 + `","metadata":{"kind":"dues"}}}}`
	f.onCancel = func() { // inside the fake, which holds its lock
		f.onCancel = nil
		f.paid[cs2] = true
		f.sub["sub_"+cs2] = &fakeSub{Status: "active", Member: strconv.Itoa(m.ID), Customer: "cus_sub_" + cs2, Kind: "dues"}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 2 {
				webhook(t, h, ev, signStripe(ev, "whsec_test", time.Now()))
			}
		}()
	}
	turnOff(t, h, pres, m.ID)
	wg.Wait()
	got, _ = a.store.MemberByID(m.ID)
	if !paidOnce(a, cs2) || got.StripeSub != "" || got.RenewStop != nil || f.subStatus("sub_"+cs1) != "canceled" || f.subStatus("sub_"+cs2) != "canceled" {
		t.Errorf("nothing renews: %+v %q %q", got, f.subStatus("sub_"+cs1), f.subStatus("sub_"+cs2))
	}
	if page := memberPageOf(t, h, pres, m.ID); strings.Contains(page, "Turn off auto-renew") || strings.Contains(page, "Still on") {
		t.Errorf("off: %s", snip(page))
	}

	// Still open: closed at Stripe.
	m, _, cs2 = twoTabs(t, a, h, f, "Lee Chain", "lee@example.com")
	turnOff(t, h, pres, m.ID)
	if !contains(f.expired, cs2) {
		t.Errorf("the open checkout should be closed: %v", f.expired)
	}

	// Choosing auto-renew again later.
	a.store.mu.Lock()
	a.store.byID(m.ID).PaidYears = nil
	a.store.mu.Unlock()
	cs3 := startYearly(t, a, h, f, m)
	f.pay(cs3)
	do(t, h, nil, "GET", "/pay/"+payCode(a.store, m.ID)+"?session="+cs3, "", nil)
	if got, _ := a.store.MemberByID(m.ID); got.StripeSub != "sub_"+cs3 || got.RenewStop != nil {
		t.Errorf("chosen again, it's on: %+v", got)
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// Stripe cancels, the save fails and the site restarts: the next try reads
// Stripe, saves, and only then says it's off.
func TestRenewStopSaveFails(t *testing.T) {
	a, h, _ := testApp(t)
	f := newFakeStripe(t, a)
	_, _, pres := adminLevels(t, a)
	m, cs := yearlyMember(t, a, h, f, "Pat Rider", "pat@example.com")
	block := a.store.path + ".tmp" // a folder where save writes its temp file
	f.onCancel = func() { f.onCancel = nil; os.Mkdir(block, 0o755) }

	page := turnOff(t, h, pres, m.ID)
	if strings.Contains(page, "Auto-renew is off") || !strings.Contains(page, "Retry cancellation") {
		t.Errorf("not saved, not off: %s", page)
	}
	if f.subStatus("sub_"+cs) != "canceled" {
		t.Fatal("Stripe should have cancelled it")
	}
	if page = turnOff(t, h, pres, m.ID); strings.Contains(page, "Auto-renew is off") {
		t.Errorf("still can't save: not off: %s", page)
	}
	if b, _ := os.ReadFile(a.store.path); !strings.Contains(string(b), `"stripe_sub": "sub_`+cs) || !strings.Contains(string(b), `"renew_stop"`) {
		t.Fatalf("on disk: still renewing, cancellation unfinished")
	}

	os.Remove(block)
	h = restart(t, a)
	if page = memberPageOf(t, h, pres, m.ID); !strings.Contains(page, "Retry cancellation") {
		t.Errorf("after the restart, unfinished: %s", page)
	}
	m, _ = a.store.MemberByID(m.ID)
	if page = turnOff(t, h, pres, m.ID); !strings.Contains(page, offText(a, m)) {
		t.Errorf("retry: %s", page)
	}
	b, _ := os.ReadFile(a.store.path)
	if strings.Contains(string(b), `"stripe_sub"`) || strings.Contains(string(b), `"renew_stop"`) || !strings.Contains(string(b), `"subs_ended"`) {
		t.Errorf("on disk now: off")
	}
	if len(f.cancelled) != 1 {
		t.Errorf("cancelled once: %v", f.cancelled)
	}
}

// A website admin can't turn it off; the kit order, its card payment and an
// unrelated subscription on the same Stripe customer stay as they are.
func TestRenewStopPermissionAndKit(t *testing.T) {
	a, h, _ := testApp(t)
	f := newFakeStripe(t, a)
	web, _, pres := adminLevels(t, a)
	m, cs := yearlyMember(t, a, h, f, "Pat Rider", "pat@example.com")
	f.mu.Lock()
	f.sub["sub_donation"] = &fakeSub{Status: "active", Member: strconv.Itoa(m.ID), Customer: "cus_sub_" + cs, Kind: "donation"}
	f.mu.Unlock()

	shop := a.store.Kit()
	jersey := *shop.Items[0]
	jersey.MemberPrice, jersey.Price = 4000, 9000
	a.store.SaveKitItem(jersey)
	a.store.SetKitShop("Kit", true, time.Now().In(clubTZ).AddDate(0, 0, 1).Format("2006-01-02"), "", false, 0, 0)
	m, _ = a.store.MemberByID(m.ID)
	if _, err := a.store.PlaceKitOrder(m, map[int]map[string]int{jersey.ID: {"M": 1}}, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	ct, body := form(url.Values{"t": {m.Token}})
	do(t, h, nil, "POST", "/kit/pay", ct, body)
	kitCS := "cs_test_" + strconv.Itoa(len(f.started))
	f.pay(kitCS)
	do(t, h, nil, "GET", "/kit/checkout?t="+m.Token+"&session="+kitCS, "", nil)
	before, _ := a.store.KitOrderFor(m.ID)
	if !before.Paid() || len(before.Cards) != 1 {
		t.Fatalf("set up the kit order: %+v", before)
	}

	w := do(t, h, web, "POST", "/admin/members/"+strconv.Itoa(m.ID)+"/autorenew", "", nil)
	if got, _ := a.store.MemberByID(m.ID); got.StripeSub != "sub_"+cs || f.subStatus("sub_"+cs) != "active" || strings.Contains(w.Header().Get("Location"), "ok=") {
		t.Fatalf("a website admin can't: %s %+v", w.Header().Get("Location"), got)
	}
	if page := turnOff(t, h, pres, m.ID); !strings.Contains(page, offText(a, m)) {
		t.Errorf("the president can: %s", page)
	}
	after, _ := a.store.KitOrderFor(m.ID)
	if !after.Paid() || len(after.Cards) != 1 || after.Cards[0].Cents != before.Cards[0].Cents || after.Total() != before.Total() {
		t.Errorf("the kit order is untouched: %+v", after)
	}
	if f.subStatus("sub_donation") != "active" {
		t.Error("a subscription that isn't dues is left alone")
	}
}

// The member's own Turn off shows when it fails, and when it worked.
func TestRenewStopMemberButton(t *testing.T) {
	a, h, _ := testApp(t)
	f := newFakeStripe(t, a)
	m, cs := yearlyMember(t, a, h, f, "Pat Rider", "pat@example.com")
	f.cantStop = "sub_" + cs
	press := func() string {
		ct, body := form(url.Values{"t": {m.Token}})
		loc := do(t, h, nil, "POST", "/membership/autorenew", ct, body).Header().Get("Location")
		return do(t, h, nil, "GET", page(loc), "", nil).Body.String()
	}
	if page := press(); !strings.Contains(page, "Auto-renew isn’t off yet. You may still be charged.") || !strings.Contains(page, "Try again") {
		t.Errorf("the member should see it failed: %s", page)
	}
	f.cantStop = ""
	if page := press(); !strings.Contains(page, "Auto-renew is off.") || strings.Contains(page, "isn’t off yet") {
		t.Errorf("then that it's off: %s", page)
	}
}

// Deleting many: anyone whose auto-renew isn't off stays, by name; the rest go.
func TestRenewStopBulkDelete(t *testing.T) {
	a, h, _ := testApp(t)
	f := newFakeStripe(t, a)
	_, _, pres := adminLevels(t, a)
	m1, cs1 := yearlyMember(t, a, h, f, "Pat Rider", "pat@example.com")
	m2, cs2 := yearlyMember(t, a, h, f, "Sam Spoke", "sam@example.com")
	m3, cs3 := yearlyMember(t, a, h, f, "Lee Chain", "lee@example.com")
	plain, _, _ := a.store.Join(memberDetails{Name: "Kim Plain", Email: "kim@example.com", Plan: "individual"}, a.cfg.ThisYear())
	f.cantStop = "sub_" + cs1
	f.mu.Lock()
	f.sub["sub_"+cs2].Status = "past_due"
	f.mu.Unlock()
	a.store.mu.Lock()
	a.store.byID(m2.ID).StripeSub = "sub_" + cs2
	a.store.mu.Unlock()
	a.cfg.StripeSecretKey = "sk_test_abc"

	ids := url.Values{"id": {strconv.Itoa(m1.ID), strconv.Itoa(m2.ID), strconv.Itoa(m3.ID), strconv.Itoa(plain.ID)}}
	ct, body := form(ids)
	loc := do(t, h, pres, "POST", "/admin/members/delete", ct, body).Header().Get("Location")
	list := do(t, h, pres, "GET", page(loc), "", nil).Body.String()
	if !strings.Contains(list, "Not deleted, auto-renew not fully off: Pat Rider.") {
		t.Errorf("the list names who stayed: %s", loc)
	}
	if _, ok := a.store.MemberByID(m1.ID); !ok {
		t.Error("Pat stays")
	}
	for _, id := range []int{m2.ID, m3.ID, plain.ID} {
		if _, ok := a.store.MemberByID(id); ok {
			t.Errorf("member %d should be deleted", id)
		}
	}
	if f.subStatus("sub_"+cs2) != "canceled" || f.subStatus("sub_"+cs3) != "canceled" {
		t.Error("the deleted members' auto-renew is cancelled")
	}
}

func snip(page string) string {
	var out []string
	for _, l := range strings.Split(page, "\n") {
		if strings.Contains(l, "flash") || strings.Contains(l, "Still on") || strings.Contains(l, "renew") {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
