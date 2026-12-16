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
		!strings.Contains(got[0], "Paid by card: $41.51, card fee included") || !strings.Contains(got[0], "We’ll email you when it’s ready to pick up.") || strings.Contains(got[0], "Old Line Cycles") ||
		!strings.Contains(got[0], "[[See my order](https://www.paxvelo.club/kit/checkout?order=1&t="+pat.Token+")]") {
		t.Fatalf("receipts: %q", got)
	}
	if o, _ := a.store.KitOrderFor(pat.ID); o.Receipt == "" {
		t.Error("the receipt wasn't noted on the order")
	}
	page = do(t, h, nil, "GET", "/membership?t="+pat.Token, "", nil).Body.String()
	for _, want := range []string{
		`<small class="ok">Paid</small>`,
		`<div id="kit"><dt>Club kit</dt><dd><span class="ok">Paid</span><small>Order #1: Club jersey M</small>`,
		`href="/kit/checkout?order=1&amp;t=` + pat.Token + `">See my order</a>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("My Membership should have %s", want)
		}
	}
	if strings.Contains(page, "Old Line Cycles") {
		t.Error("the pick-up place should wait until the order is ready")
	}
	if strings.Contains(page, `data-todo="kit"`) {
		t.Error("Pay for your club kit is still on the To do list")
	}
	if strings.Contains(page, `class="mm-glow"`) {
		t.Error("the Club kit tile still glows once the order is paid")
	}
}

// A second checkout pays only for the new cart. The original receipt,
// Stripe return and pickup status all stay with the first purchase.
func TestKitRepeatCardPurchase(t *testing.T) {
	a, h, admin, f, pat, jersey := kitCardApp(t)
	jersey.Limit = 1
	a.store.SaveKitItem(jersey)
	kitPayStart(t, h, pat)
	f.pay("cs_test_1")
	if kitWebhook(t, h, pat, "cs_test_1") != http.StatusOK {
		t.Fatal("first payment failed")
	}
	if err := a.store.SetKitStage(1, "ready"); err != nil {
		t.Fatal(err)
	}
	get := func(path string) string {
		return do(t, h, nil, "GET", path+"?t="+pat.Token, "", nil).Body.String()
	}
	product := get("/kit/p/1")
	if !strings.Contains(product, "Add to cart") || !strings.Contains(product, "Cart, 0 pieces") ||
		!strings.Contains(product, "<strong>$90.00</strong>") || strings.Contains(product, "Save $50.00") || strings.Contains(product, "in your cart") {
		t.Errorf("the next jersey should be available at regular price: %s", product)
	}
	ct, body := form(url.Values{"t": {pat.Token}, "item": {"1"}, "size": {"L"}})
	if w := do(t, h, nil, "POST", "/kit/add", ct, body); w.Code != http.StatusSeeOther {
		t.Fatalf("adding the next jersey: %d", w.Code)
	}
	cart, _ := a.store.KitOrderFor(pat.ID)
	if cart.ID != 2 || cart.Summary() != "Club jersey L" || cart.Due() != 9000 || cart.Paid() || len(cart.Cards) != 0 || cart.Receipt != "" || cart.Stage != "" {
		t.Fatalf("new cart: %+v", cart)
	}
	if page := get("/membership"); !strings.Contains(page, "Order #1: Club jersey M") || !strings.Contains(page, "Ready to pick up") ||
		!strings.Contains(page, "In your cart · $90.00") || !strings.Contains(page, `data-todo="kit"`) {
		t.Error("My Membership needs both the paid order and a reminder for the new cart")
	}
	for _, query := range []string{"order=1", "session=cs_test_1"} {
		page := do(t, h, nil, "GET", "/kit/checkout?t="+pat.Token+"&"+query, "", nil).Body.String()
		if !strings.Contains(page, "Order #1") || !strings.Contains(page, "Ready to pick up") || strings.Contains(page, "/kit/pay") {
			t.Errorf("%s opened the wrong order", query)
		}
	}
	ct, body = form(url.Values{"t": {pat.Token}, "order": {"1"}, "item": {"1"}, "size": {"L"}})
	if w := do(t, h, nil, "POST", "/kit/remove", ct, body); w.Code != http.StatusConflict {
		t.Error("an old tab could change the new cart")
	}
	ct, body = form(url.Values{"t": {pat.Token}, "order": {"1"}})
	do(t, h, nil, "POST", "/kit/pay", ct, body)
	if len(f.started) != 1 {
		t.Fatal("a stale checkout started another payment")
	}
	kitPayStart(t, h, pat)
	if len(f.started) != 2 || f.started[1].Get("metadata[order]") != "2" || f.started[1].Get("metadata[credit]") != "9000" {
		t.Fatalf("second checkout: %v", f.started)
	}
	f.pay("cs_test_2")
	page := do(t, h, nil, "GET", "/kit/checkout?t="+pat.Token+"&session=cs_test_2", "", nil).Body.String()
	if !strings.Contains(page, "Order #2") || !strings.Contains(page, "Order more kit") || strings.Contains(page, "Ready to pick up") {
		t.Error("second order confirmation is wrong")
	}
	kitWebhook(t, h, pat, "cs_test_2")
	k := a.store.Kit()
	orders := k.RoundOrders(k.Round)
	if len(orders) != 2 || k.Ordering() != 1 || a.store.KitUnpaid() != 0 || k.Tally(orders)[0].Paid != 2 {
		t.Fatalf("totals after two payments: %+v", orders)
	}
	for i, o := range orders {
		if !o.Paid() || o.Receipt == "" || len(o.Cards) != 1 || o.Cards[0].Session != "cs_test_"+strconv.Itoa(i+1) {
			t.Errorf("payment or receipt: %+v", o)
		}
	}
	if page := get("/membership"); strings.Count(page, `id="kit"`) != 1 || !strings.Contains(page, "Order #2: Club jersey L") ||
		!strings.Contains(page, "Order #1: Club jersey M") || strings.Contains(page, `data-todo="kit"`) {
		t.Error("My Membership should show both paid orders")
	}
	if page := do(t, h, admin, "GET", "/admin/kit", "", nil).Body.String(); !strings.Contains(page, "<strong>$130.00</strong>") {
		t.Error("the board should see both payments")
	}
}

// The board moves a paid order along (On order, Ready to pick up, Picked
// up); My Membership's tile and Club kit row and the paid page show where it
// is, with the pick-up place only once it's ready.
func TestKitStage(t *testing.T) {
	a, h, admin, _, pat, _ := kitCardApp(t)
	o, _ := a.store.KitOrderFor(pat.ID)
	id := strconv.Itoa(o.ID)
	stage := func(s string) {
		t.Helper()
		ct, body := form(url.Values{"stage": {s}})
		do(t, h, admin, "POST", "/admin/kit/orders/"+id+"/stage", ct, body)
	}
	stage("ready")
	if o, _ := a.store.KitOrderFor(pat.ID); o.Stage != "" {
		t.Fatal("an unpaid order took a status")
	}
	ct, body := form(url.Values{"paid": {"1"}})
	do(t, h, admin, "POST", "/admin/kit/orders/"+id+"/paid", ct, body)
	if adm := do(t, h, admin, "GET", "/admin/kit", "", nil).Body.String(); !strings.Contains(adm, `<option value="" selected>Paid</option><option value="ordered">On order</option>`) || !strings.Contains(adm, "All ready to pick up") {
		t.Error("the admin page should have the order's status box and the All buttons")
	}
	tile := func() string {
		t.Helper()
		page := do(t, h, nil, "GET", "/membership?t="+pat.Token, "", nil).Body.String()
		i := strings.Index(page, "<b>Club kit</b>")
		if i < 0 {
			t.Fatal("no Club kit tile")
		}
		return page
	}
	ct, body = form(url.Values{"stage": {"ordered"}})
	do(t, h, admin, "POST", "/admin/kit/stage", ct, body)
	if page := tile(); !strings.Contains(page, `<b>Club kit</b><small class="ok">On order</small>`) || strings.Contains(page, "Old Line Cycles") {
		t.Error("On order should show on the tile, with no pick-up place yet")
	}
	stage("ready")
	page := tile()
	for _, want := range []string{
		`<b>Club kit</b><small class="ok">Ready to pick up at Old Line Cycles</small>`,
		`<small>Order #1: Club jersey M</small><small>Ready to pick up at Old Line Cycles</small>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("My Membership should have %s", want)
		}
	}
	if paid := do(t, h, nil, "GET", "/kit/checkout?t="+pat.Token, "", nil).Body.String(); !strings.Contains(paid, "<p>Ready to pick up at Old Line Cycles</p>") {
		t.Error("the paid page should say it's ready")
	}
	if store := do(t, h, nil, "GET", "/kit?t="+pat.Token, "", nil).Body.String(); !strings.Contains(store, `<span class="kit-paid">Paid</span> Ready to pick up at Old Line Cycles. <a`) || strings.Contains(store, "Your order is in.") {
		t.Error("the kit store should say it's ready")
	}
	stage("picked")
	ct, body = form(url.Values{"stage": {"ready"}})
	do(t, h, admin, "POST", "/admin/kit/stage", ct, body)
	if page := tile(); !strings.Contains(page, `<small class="ok">Picked up</small>`) {
		t.Error("All ready to pick up should never move a picked-up order back")
	}
	stage("lost")
	if o, _ := a.store.KitOrderFor(pat.ID); o.Stage != "picked" {
		t.Errorf("an unknown status was saved: %q", o.Stage)
	}
	ct, body = form(url.Values{"paid": {"0"}})
	do(t, h, admin, "POST", "/admin/kit/orders/"+id+"/paid", ct, body)
	if o, _ := a.store.KitOrderFor(pat.ID); o.Stage != "" || o.StageLabel() != "" {
		t.Errorf("marked not paid should clear the status: %q", o.Stage)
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

func TestKitCardNeedsCurrentMembership(t *testing.T) {
	a, h, _, _, m, _ := kitCardApp(t)
	if err := a.store.SetPaid(m.ID, a.cfg.ThisYear(), false); err != nil {
		t.Fatal(err)
	}
	if v := a.kitView(m.Token); !v.Lapsed || v.CanCheckout() {
		t.Fatal("fixture should be lapsed")
	}
	ct, b := form(url.Values{"t": {m.Token}})
	w := do(t, h, nil, "POST", "/kit/pay", ct, b)
	if loc := w.Header().Get("Location"); !strings.HasPrefix(loc, "/kit/cart") {
		t.Errorf("expected cart, got %q", loc)
	}
}

func TestKitCurrencyMustBeUSD(t *testing.T) {
	a, h, _, f, m, _ := kitCardApp(t)
	kitPayStart(t, h, m)
	f.pay("cs_test_1")
	f.mu.Lock()
	f.currency = "eur"
	f.mu.Unlock()
	if ok, _ := a.checkKitSession("cs_test_1", m.ID); ok || a.kitView(m.Token).Order.Paid() {
		t.Error("non-dollar amount credited to kit")
	}
	a.checkKitSession("cs_test_1", 0) // the webhook too: kept once
	o := a.kitView(m.Token).Order
	if len(o.Cards) != 1 || o.Cards[0].Currency != "EUR" || o.CardPaid() != 0 || o.Due() != o.Total() {
		t.Errorf("kept for review, nothing toward the order: %+v", o.Cards)
	}
	if in, _ := o.CardCents(); in != 0 {
		t.Errorf("no euros in the dollar totals: %d", in)
	}
}
