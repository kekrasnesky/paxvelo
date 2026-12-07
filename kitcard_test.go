package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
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

	page := do(t, h, nil, "GET", "/kit?t="+pat.Token, "", nil).Body.String()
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
	do(t, h, nil, "GET", "/kit?t="+pat.Token+"&session=cs_test_1", "", nil)
	if o, _ := a.store.KitOrderFor(pat.ID); o.Paid() {
		t.Fatal("paid before Stripe said so")
	}
	// Paid: coming back marks it paid, and the webhook after doesn't again.
	f.pay("cs_test_1")
	page = do(t, h, nil, "GET", "/kit?t="+pat.Token+"&session=cs_test_1", "", nil).Body.String()
	if !strings.Contains(page, "kit-paid") || strings.Contains(page, "by card</button>") {
		t.Errorf("after paying: %s", page)
	}
	ev := `{"type":"checkout.session.completed","data":{"object":{"object":"checkout.session","id":"cs_test_1","metadata":{"kind":"kit","member":"` + strconv.Itoa(pat.ID) + `"}}}}`
	if w := webhook(t, h, ev, signStripe(ev, "whsec_test", time.Now())); w.Code != 200 {
		t.Errorf("webhook: %d", w.Code)
	}
	o, _ = a.store.KitOrderFor(pat.ID)
	if !o.Paid() || o.Card == nil || o.Card.Cents != 4151 || o.Card.Fee != 132 || o.Card.Note != "" || o.Card.Mode != "test" {
		t.Errorf("the order: %+v %+v", o, o.Card)
	}
	if adm := do(t, h, admin, "GET", "/admin/kit", "", nil).Body.String(); !strings.Contains(adm, ">Card (test)<") || !strings.Contains(adm, "$41.51</strong> <span class=\"muted\">by card") {
		t.Errorf("the admin page: %s", adm)
	}
	// Someone else's session can't pay Pat's order from Pat's link.
	if ok, err := a.checkKitSession("cs_test_1", pat.ID+1); ok || err == nil {
		t.Error("a session for another member counted")
	}
}
