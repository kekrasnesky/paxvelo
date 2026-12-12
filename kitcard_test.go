package main

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The card fee leaves the club the order's total after Stripe's 2.9% + 30¢.
func TestKitCardFee(t *testing.T) {
	for _, total := range []int64{1, 999, 4000, 5000, 13000, 28000, 123456} {
		fee := kitCardFee(total)
		if got := total + fee - stripeFeeGuess(total+fee); got < total || got > total+2 {
			t.Errorf("total %d: fee %d leaves %d", total, fee, got)
		}
	}
	if kitCardFee(4000) != 151 || kitCardFee(0) != 0 {
		t.Errorf("$40 → %d, $0 → %d; want 151, 0", kitCardFee(4000), kitCardFee(0))
	}
}

// With Stripe set up a member pays their kit order by card, card fee on
// top; coming back (or the webhook) marks it paid once.
func TestKitCard(t *testing.T) {
	a, h, admin := testApp(t)
	f := newFakeStripe(t, a)
	year := a.cfg.ThisYear()
	a.store.Import([]Member{{Name: "Pat Rider", Email: "pat@example.com", PaidYears: []int{year}, Joined: time.Now().AddDate(-1, 0, -1)}})
	pat, _ := a.store.MemberByEmail("pat@example.com")
	shop := a.store.Kit()
	jersey := *shop.Items[0]
	jersey.MemberPrice, jersey.Price = 4000, 9000
	a.store.SaveKitItem(jersey)
	tomorrow := time.Now().In(clubTZ).AddDate(0, 0, 1).Format("2006-01-02")
	a.store.SetKitShop("Kit", true, tomorrow, "https://paypal.me/paxvelo", false, 0, 0)
	o, err := a.store.PlaceKitOrder(pat, map[int]map[string]int{jersey.ID: {"M": 1}}, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}

	page := do(t, h, nil, "GET", "/kit/checkout?t="+pat.Token, "", nil).Body.String()
	if !strings.Contains(page, "Pay $41.51 by card") || !strings.Contains(page, "Card fee") || strings.Contains(page, "PayPal") {
		t.Errorf("the order should be paid by card, not PayPal: %s", page)
	}
	if adm := do(t, h, admin, "GET", "/admin/kit", "", nil).Body.String(); strings.Contains(adm, `name="pay_url"`) {
		t.Error("the PayPal box shows while orders are paid by card")
	}

	ct, body := form(url.Values{"t": {pat.Token}})
	w := do(t, h, nil, "POST", "/kit/pay", ct, body)
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "https://checkout.stripe.com/") {
		t.Fatalf("paying: %d %s", w.Code, w.Header().Get("Location"))
	}
	got := f.started[len(f.started)-1]
	if got.Get("metadata[kind]") != "kit" || got.Get("metadata[order]") != strconv.Itoa(o.ID) || got.Get("line_items[0][price_data][unit_amount]") != "4000" || got.Get("line_items[1][price_data][unit_amount]") != "151" {
		t.Errorf("the checkout: %v", got)
	}

	// Back before paying: nothing changes.
	do(t, h, nil, "GET", "/kit/checkout?t="+pat.Token+"&session=cs_test_1", "", nil)
	if o, _ := a.store.KitOrderFor(pat.ID); o.Paid() {
		t.Fatal("paid before Stripe said so")
	}
	// Paid: coming back marks it paid, and the webhook after doesn't again.
	f.pay("cs_test_1")
	// An older checkout's return to /kit goes on to the checkout page.
	if w := do(t, h, nil, "GET", "/kit?t="+pat.Token+"&session=cs_test_1", "", nil); w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/kit/checkout?session=cs_test_1") {
		t.Errorf("an older return: %d %s", w.Code, w.Header().Get("Location"))
	}
	page = do(t, h, nil, "GET", "/kit/checkout?t="+pat.Token+"&session=cs_test_1", "", nil).Body.String()
	if !strings.Contains(page, "kit-paid") || !strings.Contains(page, "Thank you, Pat!") || strings.Contains(page, "by card</button>") {
		t.Errorf("after paying: %s", page)
	}
	ev := `{"type":"checkout.session.completed","data":{"object":{"object":"checkout.session","id":"cs_test_1","metadata":{"kind":"kit","member":"` + strconv.Itoa(pat.ID) + `"}}}}`
	if w := webhook(t, h, ev, signStripe(ev, "whsec_test", time.Now())); w.Code != 200 {
		t.Errorf("webhook: %d", w.Code)
	}
	o, _ = a.store.KitOrderFor(pat.ID)
	if !o.Paid() || len(o.Cards) != 1 || o.Cards[0].Cents != 4151 || o.Cards[0].Fee != 132 || o.Cards[0].Credit != 4000 || o.Cards[0].Note != "" || o.Cards[0].Mode != "test" {
		t.Errorf("the order: %+v %+v", o, o.Cards)
	}
	if adm := do(t, h, admin, "GET", "/admin/kit", "", nil).Body.String(); !strings.Contains(adm, ">Card (test)<") || !strings.Contains(adm, "$41.51</strong> <span class=\"muted\">by card") {
		t.Errorf("the admin page: %s", adm)
	}
	// Someone else's session can't pay Pat's order from Pat's link.
	if ok, err := a.checkKitSession("cs_test_1", pat.ID+1); ok || err == nil {
		t.Error("a session for another member counted")
	}
}

// kitCardApp is a member with an open kit order for one $40 jersey, card
// payments on.
func kitCardApp(t *testing.T) (*App, http.Handler, *http.Cookie, *fakeStripe, Member, KitItem) {
	t.Helper()
	a, h, admin := testApp(t)
	f := newFakeStripe(t, a)
	a.store.Import([]Member{{Name: "Pat Rider", Email: "pat@example.com", PaidYears: []int{a.cfg.ThisYear()}, Joined: time.Now().AddDate(-1, 0, -1)}})
	pat, _ := a.store.MemberByEmail("pat@example.com")
	jersey := *a.store.Kit().Items[0]
	jersey.MemberPrice, jersey.Price = 4000, 9000
	a.store.SaveKitItem(jersey)
	a.store.SetKitShop("Kit", true, time.Now().In(clubTZ).AddDate(0, 0, 1).Format("2006-01-02"), "", false, 0, 0)
	if _, err := a.store.PlaceKitOrder(pat, map[int]map[string]int{jersey.ID: {"M": 1}}, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	return a, h, admin, f, pat, jersey
}

func kitPayStart(t *testing.T, h http.Handler, m Member) {
	t.Helper()
	ct, body := form(url.Values{"t": {m.Token}})
	if w := do(t, h, nil, "POST", "/kit/pay", ct, body); w.Code != http.StatusSeeOther {
		t.Fatalf("starting a kit payment: %d", w.Code)
	}
}

func kitWebhook(t *testing.T, h http.Handler, m Member, session string) int {
	t.Helper()
	ev := `{"type":"checkout.session.completed","data":{"object":{"object":"checkout.session","id":"` + session + `","metadata":{"kind":"kit","member":"` + strconv.Itoa(m.ID) + `"}}}}`
	return webhook(t, h, ev, signStripe(ev, "whsec_test", time.Now())).Code
}

// An order that grew after its checkout started isn't paid by that
// checkout: what's left is due, and paying it pays the order.
func TestKitCardOrderGrewAfterCheckout(t *testing.T) {
	a, h, _, f, pat, jersey := kitCardApp(t)
	kitPayStart(t, h, pat)
	o, err := a.store.PlaceKitOrder(pat, map[int]map[string]int{jersey.ID: {"M": 2}}, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	f.pay("cs_test_1")
	if code := kitWebhook(t, h, pat, "cs_test_1"); code != http.StatusOK {
		t.Fatalf("webhook: %d", code)
	}
	o, _ = a.store.KitOrderFor(pat.ID)
	if o.Paid() || o.CardPaid() != 4000 || o.Due() != o.Total()-4000 {
		t.Fatalf("part paid: paid %v, by card %d, due %d of %d", o.Paid(), o.CardPaid(), o.Due(), o.Total())
	}
	page := do(t, h, nil, "GET", "/kit/checkout?t="+pat.Token, "", nil).Body.String()
	if !strings.Contains(page, "Paid by card") || !strings.Contains(page, "Pay "+money(o.CardTotal())+" by card") {
		t.Errorf("the page should ask for what's left: %s", page)
	}
	kitPayStart(t, h, pat)
	if got := f.started[len(f.started)-1].Get("line_items[0][price_data][unit_amount]"); got != strconv.FormatInt(o.Due(), 10) {
		t.Errorf("the second checkout should be for what's left, got %s", got)
	}
	f.pay("cs_test_2")
	kitWebhook(t, h, pat, "cs_test_2")
	if o, _ = a.store.KitOrderFor(pat.ID); !o.Paid() || o.Due() != 0 {
		t.Errorf("paid in full now: %+v", o)
	}
}

// A kit payment whose save fails isn't acknowledged; Stripe's next try
// saves it, and it's still there after a restart.
func TestKitCardSaveFails(t *testing.T) {
	a, h, _, f, pat, _ := kitCardApp(t)
	kitPayStart(t, h, pat)
	f.pay("cs_test_1")
	block := a.store.path + ".tmp"
	if err := os.Mkdir(block, 0o755); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if code := kitWebhook(t, h, pat, "cs_test_1"); code != http.StatusInternalServerError {
			t.Fatalf("an unsaved kit payment should be tried again: %d", code)
		}
	}
	os.Remove(block)
	if code := kitWebhook(t, h, pat, "cs_test_1"); code != http.StatusOK {
		t.Fatalf("saved on the next try: %d", code)
	}
	again, err := openStore(filepath.Dir(a.store.path))
	if err != nil {
		t.Fatal(err)
	}
	o, _ := again.KitOrderFor(pat.ID)
	if !o.Paid() || len(o.Cards) != 1 || o.Cards[0].Unsaved {
		t.Errorf("paid after a restart: %+v", o)
	}
}

// Two checkouts for one order, both paid: both are kept and counted, and
// the second is marked for the treasurer.
func TestKitCardPaidTwice(t *testing.T) {
	a, h, admin, f, pat, _ := kitCardApp(t)
	kitPayStart(t, h, pat)
	kitPayStart(t, h, pat)
	for _, id := range []string{"cs_test_1", "cs_test_2"} {
		f.pay(id)
		kitWebhook(t, h, pat, id)
	}
	o, _ := a.store.KitOrderFor(pat.ID)
	if !o.Paid() || len(o.Cards) != 2 || !strings.Contains(o.Cards[1].Note, "paid twice") {
		t.Fatalf("both kept: %+v", o.Cards)
	}
	if adm := do(t, h, admin, "GET", "/admin/kit", "", nil).Body.String(); !strings.Contains(adm, "$83.02</strong> <span class=\"muted\">by card") {
		t.Error("the admin total should count both card payments")
	}
}

// A card payment kept the old way (one per order) moves into Cards.
func TestKitCardMovesOldCard(t *testing.T) {
	a, _, _, _, pat, _ := kitCardApp(t)
	a.store.mu.Lock()
	o := a.store.d.Kit.Orders[0]
	o.PaidOn, o.OldCard = "2026-12-01", &KitCard{Session: "cs_old", Cents: 4151, Fee: 132}
	a.store.save()
	a.store.mu.Unlock()
	again, err := openStore(filepath.Dir(a.store.path))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := again.KitOrderFor(pat.ID)
	if got.OldCard != nil || len(got.Cards) != 1 || got.Cards[0].Session != "cs_old" || got.Cards[0].Credit != 4000 || got.Due() != 0 {
		t.Errorf("moved: %+v %+v", got.OldCard, got.Cards)
	}
}

// Paying by card emails one receipt (the return and the webhook both hear
// of it), the thank-you page says so, and My Membership shows it paid.
func TestKitReceipt(t *testing.T) {
	a, h, _, f, pat, _ := kitCardApp(t)
	var mu sync.Mutex
	var got []string
	a.mailer.onSend = func(to, subject, body string) { mu.Lock(); got = append(got, to+"|"+subject+"|"+body); mu.Unlock() }
	kitPayStart(t, h, pat)
	f.pay("cs_test_1")
	page := do(t, h, nil, "GET", "/kit/checkout?t="+pat.Token+"&session=cs_test_1", "", nil).Body.String()
	if !strings.Contains(page, "Receipt sent to pat@example.com") || !strings.Contains(page, `href="/membership#kit"`) {
		t.Errorf("the thank-you page: %s", page)
	}
	kitWebhook(t, h, pat, "cs_test_1")
	a.mailer.bg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || !strings.HasPrefix(got[0], "pat@example.com|Your club kit order #1|Hi Pat,") ||
		!strings.Contains(got[0], "- **Club jersey** M: $40.00") || !strings.Contains(got[0], "**Total: $40.00**") ||
		!strings.Contains(got[0], "Paid by card: $41.51, card fee included") || !strings.Contains(got[0], "Pick it up at **Old Line Cycles**") ||
		!strings.Contains(got[0], "[[See my order](https://www.paxvelo.club/kit/checkout?t="+pat.Token+")]") {
		t.Fatalf("receipts: %q", got)
	}
	if o, _ := a.store.KitOrderFor(pat.ID); o.Receipt == "" {
		t.Error("the receipt wasn't noted on the order")
	}
	page = do(t, h, nil, "GET", "/membership?t="+pat.Token, "", nil).Body.String()
	for _, want := range []string{
		`<small class="ok">Paid · pick up at Old Line Cycles</small>`,
		`<div id="kit"><dt>Club kit</dt><dd><span class="ok">Paid</span><small>Order #1: Club jersey M</small><small>Pick up at Old Line Cycles when it arrives</small>`,
		`href="/kit/checkout?t=` + pat.Token + `">See my order</a>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("My Membership should have %s", want)
		}
	}
	if strings.Contains(page, `data-todo="kit"`) {
		t.Error("Pay for your club kit is still on the To do list")
	}
	if strings.Contains(page, `class="mm-glow"`) {
		t.Error("the Club kit tile still glows once the order is paid")
	}
}

// Mark paid (PayPal, cash) sends the receipt too, once: undoing and marking
// it paid again doesn't send another.
func TestKitReceiptMarkPaid(t *testing.T) {
	a, h, admin, _, pat, _ := kitCardApp(t)
	var mu sync.Mutex
	n := 0
	a.mailer.onSend = func(to, subject, body string) {
		if strings.HasPrefix(subject, "Your club kit order") {
			mu.Lock()
			n++
			mu.Unlock()
		}
	}
	o, _ := a.store.KitOrderFor(pat.ID)
	for _, paid := range []string{"1", "0", "1"} {
		ct, body := form(url.Values{"paid": {paid}})
		do(t, h, admin, "POST", "/admin/kit/orders/"+strconv.Itoa(o.ID)+"/paid", ct, body)
	}
	a.mailer.bg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if n != 1 {
		t.Errorf("receipts sent: %d", n)
	}
}

// A piece with a back photo shows it under the pointer in the store; one
// without doesn't.
func TestKitBackPhoto(t *testing.T) {
	a, h, _, _, pat, jersey := kitCardApp(t)
	if page := do(t, h, nil, "GET", "/kit?t="+pat.Token, "", nil).Body.String(); strings.Contains(page, `<img class="kit-alt"`) {
		t.Errorf("a piece with no back photo: %s", page)
	}
	jersey.Back = "/photos/kit-bibs.webp"
	a.store.SaveKitItem(jersey)
	if page := do(t, h, nil, "GET", "/kit?t="+pat.Token, "", nil).Body.String(); !strings.Contains(page, `<img class="kit-alt" src="/photos/kit-bibs.webp"`) {
		t.Errorf("the store card's back photo: %s", page)
	}
}
