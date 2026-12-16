package main

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The yearly kit order: the board prices the items and opens it, members
// reserve sizes from their own link at the member price and pay with PayPal,
// and the board marks orders paid and sees the totals by size.
func TestKitOrder(t *testing.T) {
	a, h, admin := testApp(t)
	year := a.cfg.ThisYear()
	a.store.Import([]Member{
		{Name: "Pat Rider", Email: "pat@example.com", PaidYears: []int{year}, Joined: time.Now().AddDate(-1, 0, -1)},
		{Name: "Lee Lapsed", Email: "lee@example.com", PaidYears: []int{year - 3}, Joined: time.Now().AddDate(-4, 0, 0)},
	})
	pat, _ := a.store.MemberByEmail("pat@example.com")
	lee, _ := a.store.MemberByEmail("lee@example.com")

	// The two seeded pieces have no price yet, so the page shows none.
	page := do(t, h, nil, "GET", "/kit", "", nil).Body.String()
	if !strings.Contains(page, "Closed right now") || strings.Contains(page, "Club jersey") || !strings.Contains(page, "The team store is open all year") {
		t.Errorf("a closed, unpriced store: %s", page)
	}

	shop := a.store.Kit()
	if len(shop.Items) != 2 {
		t.Fatalf("seeded items: %+v", shop.Items)
	}
	jersey, bibs := *shop.Items[0], *shop.Items[1]
	jersey.MemberPrice, jersey.Price = 7000, 9500
	bibs.MemberPrice, bibs.Price = 8000, 11000
	a.store.SaveKitItem(jersey)
	a.store.SaveKitItem(bibs)
	tomorrow := time.Now().In(clubTZ).AddDate(0, 0, 1).Format("2006-01-02")
	ct, body := form(url.Values{"name": {"2027 club kit order"}, "open": {"1"}, "closes": {tomorrow}, "pay_url": {"https://paypal.me/paxvelo"}})
	if w := do(t, h, admin, "POST", "/admin/kit/shop", ct, body); w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "ok=kit-saved") {
		t.Fatalf("saving the shop: %d %s", w.Code, w.Header().Get("Location"))
	}

	// A visitor sees the prices but no form.
	page = do(t, h, nil, "GET", "/kit", "", nil).Body.String()
	if !strings.Contains(page, "Open now") || !strings.Contains(page, "$70.00") || !strings.Contains(page, "Save $25.00") || strings.Count(page, `class="kit-card"`) != 2 || strings.Contains(page, "Add to cart") {
		t.Errorf("a visitor's page: %s", page)
	}
	if page := do(t, h, nil, "GET", "/kit/p/1", "", nil).Body.String(); !strings.Contains(page, "<h1>Club jersey</h1>") || !strings.Contains(page, "Sign in to order") || strings.Contains(page, "Add to cart") {
		t.Errorf("a visitor's product page: %s", page)
	}
	for _, p := range []string{"/kit/p/99", "/kit/p/x"} {
		if w := do(t, h, nil, "GET", p, "", nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", p, w.Code)
		}
	}

	// Pat's link shows the form, and remembers them on /kit.
	w := do(t, h, nil, "GET", "/kit?t="+pat.Token, "", nil)
	if !strings.Contains(w.Body.String(), `href="/kit/p/1?t=`+pat.Token+`"`) || !strings.Contains(w.Header().Get("Set-Cookie"), "pv_kit=") {
		t.Errorf("a member's page: %s", w.Body)
	}
	if page := do(t, h, nil, "GET", "/kit/p/1?t="+pat.Token, "", nil).Body.String(); !strings.Contains(page, "Add to cart") || !strings.Contains(page, `href="https://jakroo.com/fit-and-sizing" target="_blank" rel="noopener">Find my size`) {
		t.Errorf("a member's product page: %s", page)
	}
	// An empty cart: no checkout yet.
	if w := do(t, h, nil, "GET", "/kit/checkout?t="+pat.Token, "", nil); w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/kit/cart") {
		t.Errorf("checking out an empty cart: %d %s", w.Code, w.Header().Get("Location"))
	}
	// A jersey in M, then a bib in L twice, and a note.
	for _, f := range []url.Values{
		{"t": {pat.Token}, "item": {"1"}, "size": {"M"}, "qty": {"1"}},
		{"t": {pat.Token}, "item": {"2"}, "size": {"L"}},
		{"t": {pat.Token}, "item": {"2"}, "size": {"L"}, "qty": {"1"}},
	} {
		ct, body = form(f)
		if w := do(t, h, nil, "POST", "/kit/add", ct, body); w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "/kit/p/"+f.Get("item")+"?") || !strings.Contains(w.Header().Get("Location"), "added=1") {
			t.Fatalf("adding %v: %d %s", f, w.Code, w.Header().Get("Location"))
		}
	}
	// After adding, the piece's page opens the cart.
	if page := do(t, h, nil, "GET", "/kit/p/2?t="+pat.Token+"&added=1", "", nil).Body.String(); !strings.Contains(page, `class="kit-drawer open"`) || !strings.Contains(page, "Added to your cart") || !strings.Contains(page, "Bib shorts") {
		t.Errorf("the cart after adding: %s", page)
	}
	ct, body = form(url.Values{"t": {pat.Token}, "note": {"Long legs"}})
	do(t, h, nil, "POST", "/kit/order", ct, body)
	// A size it doesn't come in changes nothing.
	ct, body = form(url.Values{"t": {pat.Token}, "item": {"1"}, "size": {"XXXL"}})
	if w := do(t, h, nil, "POST", "/kit/add", ct, body); w.Code != http.StatusBadRequest {
		t.Errorf("a size that isn't there: %d", w.Code)
	}
	o, ok := a.store.KitOrderFor(pat.ID)
	if !ok || o.Total() != 23000 || o.Summary() != "Club jersey M, Bib shorts L ×2" || o.Note != "Long legs" {
		t.Fatalf("Pat's order: %+v", o)
	}
	page = do(t, h, nil, "GET", "/kit/cart?t="+pat.Token+"&saved=1", "", nil).Body.String()
	if !strings.Contains(page, "Cart updated") || !strings.Contains(page, `action="/kit/remove"`) || !strings.Contains(page, `action="/kit/qty"`) || !strings.Contains(page, "$230.00") || !strings.Contains(page, `href="/kit/checkout?t=`+pat.Token+`"`) {
		t.Errorf("the cart: %s", page)
	}
	if page = do(t, h, nil, "GET", "/kit/checkout?t="+pat.Token, "", nil).Body.String(); !strings.Contains(page, "https://paypal.me/paxvelo/230.00USD") || !strings.Contains(page, "Pat Rider") {
		t.Errorf("the checkout, the pay button: %s", page)
	}
	// One more bib, then one fewer, from the cart; none takes the line out.
	for _, f := range []url.Values{{"qty": {"3"}}, {"n": {"1"}}} {
		f.Set("t", pat.Token)
		f.Set("item", "2")
		f.Set("size", "L")
		ct, body = form(f)
		if w := do(t, h, nil, "POST", "/kit/qty", ct, body); w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/kit/cart") {
			t.Fatalf("changing how many %v: %d %s", f, w.Code, w.Header().Get("Location"))
		}
		want := map[string]int{"3": 3, "": 1}[f.Get("qty")]
		if o, _ := a.store.KitOrderFor(pat.ID); o.Qty(2, "", "L") != want {
			t.Errorf("after %v: %d bibs", f, o.Qty(2, "", "L"))
		}
	}
	ct, body = form(url.Values{"t": {pat.Token}, "item": {"2"}, "size": {"L"}, "qty": {"2"}})
	do(t, h, nil, "POST", "/kit/qty", ct, body)
	if page := do(t, h, nil, "GET", "/membership?t="+pat.Token, "", nil).Body.String(); !strings.Contains(page, "In your cart · $") || !strings.Contains(page, `href="/kit?t=`+pat.Token+`"`) || !strings.Contains(page, `<dt>Club kit</dt><dd><span class="todo">Not paid</span>`) || !strings.Contains(page, `href="/kit/checkout?t=`+pat.Token+`">Check out</a>`) {
		t.Errorf("their membership page should point to the order: %s", page)
	}

	// Lee's dues ran out: no member price.
	if page := do(t, h, nil, "GET", "/kit/p/1?t="+lee.Token, "", nil).Body.String(); !strings.Contains(page, "membership has lapsed") || !strings.Contains(page, "Renew to order") || strings.Contains(page, "Add to cart") {
		t.Errorf("a lapsed member's page: %s", page)
	}
	ct, body = form(url.Values{"t": {lee.Token}, "item": {"1"}, "size": {"M"}})
	if w := do(t, h, nil, "POST", "/kit/add", ct, body); w.Code != http.StatusBadRequest {
		t.Errorf("a lapsed member ordering: %d", w.Code)
	}

	// The board's page, totals and spreadsheet.
	if page := do(t, h, admin, "GET", "/admin/kit", "", nil).Body.String(); !strings.Contains(page, "Pat Rider") || !strings.Contains(page, "Mark paid") || !strings.Contains(page, "$0.00</strong> <span class=\"muted\">of $230.00") {
		t.Errorf("the admin page: %s", page)
	}
	if w := do(t, h, admin, "GET", "/admin/kit/orders.xlsx", "", nil); w.Code != http.StatusOK {
		t.Errorf("spreadsheet: %d", w.Code)
	} else {
		_, sheets := readXLSX(t, w.Body.Bytes())
		if !slices.Contains(sheets["Jakroo order"], "Bib shorts|L|0|2") || !slices.Contains(sheets["Orders"], "1|Pat Rider|pat@example.com||3|Club jersey M; Bib shorts L ×2|230|0|230|85|No||||Long legs") || !slices.Contains(sheets["Who ordered what"], "Pat Rider|Bib shorts|L|2|Not paid yet||pat@example.com|1") {
			t.Errorf("spreadsheet: %q", sheets)
		}
	}
	tally := a.store.Kit().Tally(a.store.Kit().RoundOrders(1))
	if len(tally) != 2 || tally[0].Item != "Club jersey" || tally[1].Total != 2 || tally[1].Cols[0] != "L" || len(tally[1].Rows) != 1 {
		t.Errorf("tally: %+v", tally)
	}

	// Paid: the same link starts a fresh cart with its own PayPal total.
	ct, body = form(url.Values{"paid": {"1"}})
	do(t, h, admin, "POST", "/admin/kit/orders/"+strconv.Itoa(o.ID)+"/paid", ct, body)
	ct, body = form(url.Values{"t": {pat.Token}, "item": {"1"}, "size": {"M"}, "qty": {"3"}})
	if w := do(t, h, nil, "POST", "/kit/add", ct, body); w.Code != http.StatusSeeOther {
		t.Fatalf("ordering again: %d", w.Code)
	}
	cart, _ := a.store.KitOrderFor(pat.ID)
	if cart.ID == o.ID || cart.Paid() || cart.Note != "" || cart.Total() != 21000 || cart.Summary() != "Club jersey M ×3" {
		t.Fatalf("new cart: %+v", cart)
	}
	if page := do(t, h, nil, "GET", "/kit/checkout?t="+pat.Token, "", nil).Body.String(); !strings.Contains(page, "https://paypal.me/paxvelo/210.00USD") {
		t.Error("checkout should only charge for the new pieces")
	}
	ct, body = form(url.Values{"t": {pat.Token}, "item": {"1"}, "size": {"M"}, "order": {strconv.Itoa(cart.ID)}})
	do(t, h, nil, "POST", "/kit/remove", ct, body)
	if paid, _ := a.store.KitOrderFor(pat.ID); paid.ID != o.ID || !paid.Paid() || paid.Total() != 23000 || paid.Note != "Long legs" {
		t.Errorf("emptying the new cart changed the paid order: %+v", paid)
	}

	// The email: each member's own link.
	if w := do(t, h, admin, "POST", "/admin/kit/email", "", nil); !strings.Contains(w.Header().Get("Location"), "ok=kit-drafted") {
		t.Fatalf("kit email: %s", w.Header().Get("Location"))
	}
	d := a.store.Draft()
	if d.Subject != "2027 club kit order is open" || !strings.Contains(d.Body, "[[Reserve my kit]({kit_link})]") || !strings.Contains(d.Body, "**Club jersey:** $70.00 (regular price $95.00)") {
		t.Errorf("draft: %+v", d)
	}
	if got := a.mailer.personalize("{kit_link}", pat); got != a.cfg.SiteURL+"/kit?t="+pat.Token {
		t.Errorf("{kit_link} = %q", got)
	}

	// Closed: nothing changes.
	yesterday := time.Now().In(clubTZ).AddDate(0, 0, -1).Format("2006-01-02")
	a.store.SetKitShop("2027 club kit order", true, yesterday, "", false, 0, 0)
	if _, err := a.store.PlaceKitOrder(pat, map[int]map[string]int{1: {"S": 1}}, "", time.Now()); err != errKitClosed {
		t.Errorf("ordering after it closed: %v", err)
	}

	// Next year's order starts empty; this year's orders stay.
	ct, body = form(url.Values{"name": {"2028 club kit order"}})
	do(t, h, admin, "POST", "/admin/kit/round", ct, body)
	if _, ok := a.store.KitOrderFor(pat.ID); ok {
		t.Error("a new round starts with no orders")
	}
	if k := a.store.Kit(); k.Open || len(k.RoundOrders(1)) != 1 || len(k.Rounds()) != 2 {
		t.Errorf("new round: open %v, rounds %v", k.Open, k.Rounds())
	}
}

// The pay button adds the total to a PayPal.me link; any other link is used as is.
func TestKitPayLink(t *testing.T) {
	for _, c := range []struct{ url, want string }{
		{"https://paypal.me/paxvelo", "https://paypal.me/paxvelo/45.50USD"},
		{"https://www.paypal.me/paxvelo/", "https://www.paypal.me/paxvelo/45.50USD"},
		{"https://www.paypal.com/ncp/payment/ABC", "https://www.paypal.com/ncp/payment/ABC"},
		{"", ""},
	} {
		if got := (KitShop{PayURL: c.url}).PayLink(4550); got != c.want {
			t.Errorf("%q: %q, want %q", c.url, got, c.want)
		}
	}
}

// Answering the kit's survey, signed in, takes the thank-you off the order,
// whether they answer before or after ordering; a paid order keeps it.
func TestKitSurveyThankYou(t *testing.T) {
	a, h, admin := testApp(t)
	year := a.cfg.ThisYear()
	a.store.Import([]Member{
		{Name: "Pat Rider", Email: "pat@example.com", PaidYears: []int{year}, Joined: time.Now().AddDate(-1, 0, -1)},
		{Name: "Kim Rider", Email: "kim@example.com", PaidYears: []int{year}, Joined: time.Now().AddDate(-1, 0, -1)},
	})
	pat, _ := a.store.MemberByEmail("pat@example.com")
	kim, _ := a.store.MemberByEmail("kim@example.com")
	shop := a.store.Kit()
	jersey := *shop.Items[0]
	jersey.MemberPrice, jersey.Price = 5000, 10000
	a.store.SaveKitItem(jersey)
	sv, err := a.store.SaveSurvey(Survey{Title: "Jersey vote", MembersOnly: true, Questions: []SurveyQuestion{{Kind: qOne, Text: "Which?", Options: []string{"A", "B"}}}})
	if err != nil {
		t.Fatal(err)
	}
	tomorrow := time.Now().In(clubTZ).AddDate(0, 0, 1).Format("2006-01-02")
	ct, body := form(url.Values{"name": {"Kit"}, "open": {"1"}, "closes": {tomorrow}, "survey_on": {"1"}, "survey": {strconv.Itoa(sv)}, "survey_off": {"10"}})
	if w := do(t, h, admin, "POST", "/admin/kit/shop", ct, body); !strings.Contains(w.Header().Get("Location"), "ok=kit-saved") {
		t.Fatalf("saving the shop: %s", w.Header().Get("Location"))
	}
	if k := a.store.Kit(); !k.SurveyOn || k.SurveyID != sv || k.SurveyOff != 1000 {
		t.Fatalf("thank-you not saved: %v %d %d", k.SurveyOn, k.SurveyID, k.SurveyOff)
	}
	// On with no amount is refused.
	ct2, body2 := form(url.Values{"name": {"Kit"}, "open": {"1"}, "closes": {tomorrow}, "survey_on": {"1"}, "survey": {strconv.Itoa(sv)}})
	if w := do(t, h, admin, "POST", "/admin/kit/shop", ct2, body2); !strings.Contains(w.Header().Get("Location"), "err=kit-survey") {
		t.Errorf("on with no amount: %s", w.Header().Get("Location"))
	}

	// Pat orders first: full price, and the page asks for the survey.
	if _, err := a.store.PlaceKitOrder(pat, map[int]map[string]int{jersey.ID: {"M": 1}}, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	page := do(t, h, nil, "GET", "/kit?t="+pat.Token, "", nil).Body.String()
	if !strings.Contains(page, "Jersey vote survey") || !strings.Contains(page, "$10.00 off") || strings.Contains(page, "Save $10.00 from Survey") || strings.Contains(page, "Thanks for the survey response") || strings.Contains(page, "Discount applied") {
		t.Errorf("before answering: %s", page)
	}
	if !strings.Contains(do(t, h, nil, "GET", "/survey/"+strconv.Itoa(sv), "", nil).Body.String(), "$10.00 off") {
		t.Error("the survey doesn't say what answering gets")
	}
	// Then answers: $10 off the order already placed, and no more asking.
	if err := a.store.AnswerSurvey(sv, pat, "", SurveyAnswer{Picks: map[int][]string{1: {"A"}}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	o, _ := a.store.KitOrderFor(pat.ID)
	if o.Total() != 4000 || o.Subsidy() != 6000 {
		t.Errorf("after answering: total %d, club pays %d", o.Total(), o.Subsidy())
	}
	page = do(t, h, nil, "GET", "/kit?t="+pat.Token, "", nil).Body.String()
	if !strings.Contains(page, "Thanks for the survey response, Pat!") || !strings.Contains(page, "$40.00") || !strings.Contains(page, "$10.00 off · Discount applied when you check out") || !strings.Contains(page, "Save $10.00 from Survey") || !strings.Contains(page, "<strong>$40.00</strong> <span class=\"muted\">for you</span>") || strings.Contains(page, "for answering") {
		t.Errorf("after answering: %s", page)
	}
	// Switched off: the unpaid order goes back to full price, and the
	// survey and amount stay for switching it on again.
	a.store.SetKitShop("Kit", true, tomorrow, "", false, sv, 1000)
	if o, _ := a.store.KitOrderFor(pat.ID); o.Total() != 5000 {
		t.Errorf("switched off: %d", o.Total())
	}
	if k := a.store.Kit(); k.SurveyOn || k.SurveyID != sv || k.SurveyOff != 1000 {
		t.Errorf("switching off lost the settings: %+v", k)
	}
	if strings.Contains(do(t, h, nil, "GET", "/survey/"+strconv.Itoa(sv), "", nil).Body.String(), "$10.00 off") {
		t.Error("the survey still offers the thank-you when it's off")
	}
	a.store.SetKitShop("Kit", true, tomorrow, "", true, sv, 1000)
	// Paid, it keeps the thank-you even if the board turns it off.
	a.store.SetKitPaid(o.ID, true, time.Now())
	a.store.SetKitShop("Kit", true, tomorrow, "", false, sv, 1000)
	if o, _ := a.store.KitOrderFor(pat.ID); o.Total() != 4000 {
		t.Errorf("a paid order lost its thank-you: %d", o.Total())
	}

	// Kim answers first, then orders: off from the start, once only.
	a.store.SetKitShop("Kit", true, tomorrow, "", true, sv, 1000)
	if o, err := a.store.PlaceKitOrder(pat, map[int]map[string]int{jersey.ID: {"L": 1}}, "", time.Now()); err != nil || o.Discount() != 0 || o.Total() != 5000 {
		t.Errorf("Pat's second order got the thank-you again: %+v, %v", o, err)
	}
	if page := do(t, h, nil, "GET", "/kit?t="+pat.Token, "", nil).Body.String(); strings.Contains(page, "Thanks for the survey") || strings.Contains(page, "Save $10.00 from Survey") {
		t.Error("the shop still offers a used thank-you")
	}
	a.store.AnswerSurvey(sv, kim, "", SurveyAnswer{Picks: map[int][]string{1: {"B"}}}, time.Now())
	if o, _ := a.store.PlaceKitOrder(kim, map[int]map[string]int{jersey.ID: {"M": 1}}, "", time.Now()); o.Total() != 4000 {
		t.Errorf("Kim's order: %d", o.Total())
	}
}

func TestKitRepeatSharedLimit(t *testing.T) {
	a, h, _, pat, ada, jersey, bibs := kitQA(t)
	s := a.store
	now := time.Now()
	jersey.Limit = 2
	s.SaveKitItem(jersey)
	bibs.Shares = jersey.ID
	s.SaveKitItem(bibs)
	first, err := s.PlaceKitOrder(pat, map[int]map[string]int{jersey.ID: {kitKey("Men, Slim", "M"): 1}}, "", now)
	if err != nil {
		t.Fatal(err)
	}
	s.SetKitPaid(first.ID, true, now)
	want := map[int]map[string]int{bibs.ID: {"L": 2}}
	second, err := s.PlaceKitOrder(pat, want, "", now)
	if err != nil || second.Total() != 8000+11000 || second.Picks()[0].AtFull != 1 {
		t.Fatalf("one shared saving left: %+v, %v", second, err)
	}
	// Changing the limit reprices the cart, keeping the paid order intact.
	jersey.Limit = 1
	s.SaveKitItem(jersey)
	if cart, _ := s.KitOrderFor(pat.ID); cart.ID != second.ID || cart.Total() != 22000 {
		t.Errorf("after repricing: %+v", cart)
	}
	// Reopening the earlier reservation shouldn't replace the new cart
	// or let both orders claim the same member-price piece.
	s.SetKitPaid(first.ID, false, now)
	if cart, err := s.PlaceKitOrder(pat, want, "New order", now); err != nil || cart.ID != second.ID || cart.Total() != 22000 {
		t.Fatalf("editing the cart with the first order reopened: %+v, %v", cart, err)
	}
	s.SetKitPaid(first.ID, true, now)
	s.SetKitPaid(second.ID, true, now)
	if o, _ := s.PlaceKitOrder(ada, want, "", now); o.Total() != 19000 {
		t.Error("another member lost their saving")
	}
	if w := do(t, h, nil, "GET", "/kit/checkout?order=1&t="+ada.Token, "", nil); w.Code != http.StatusSeeOther {
		t.Error("a member should only see their own receipts")
	}
	s.SetKitShop("Kit", false, "", "", false, 0, 0)
	if page := do(t, h, nil, "GET", "/kit/p/2?t="+pat.Token, "", nil).Body.String(); strings.Contains(page, "Add to cart") || !strings.Contains(page, "See order #1") || !strings.Contains(page, "See order #2") {
		t.Error("closing the shop should keep both receipts and stop further orders")
	}
	s.NewKitRound("Next kit")
	s.SetKitShop("Next kit", true, "", "", false, 0, 0)
	if o, _ := s.PlaceKitOrder(pat, want, "", now); o.Total() != 19000 {
		t.Error("a new round should reset the shared limit")
	}
}

// My Membership shows the kit line while the shop is closed too, so members
// know where the order will be.
func TestKitOnMembershipClosed(t *testing.T) {
	a, h, admin := testApp(t)
	a.store.Import([]Member{{Name: "Pat Rider", Email: "pat@example.com", PaidYears: []int{a.cfg.ThisYear()}, Joined: time.Now().AddDate(-1, 0, -1)}})
	pat, _ := a.store.MemberByEmail("pat@example.com")
	page := do(t, h, nil, "GET", "/membership?t="+pat.Token, "", nil).Body.String()
	if !strings.Contains(page, "Closed right now") || !strings.Contains(page, `href="/kit?t=`+pat.Token+`"`) {
		t.Error("a closed shop should still show on My Membership")
	}
	if strings.Contains(page, `class="mm-glow"`) {
		t.Error("the Club kit tile glows while the shop is closed")
	}
	tomorrow := time.Now().In(clubTZ).AddDate(0, 0, 1).Format("2006-01-02")
	ct, body := form(url.Values{"name": {"Kit"}, "open": {"1"}, "closes": {tomorrow}})
	do(t, h, admin, "POST", "/admin/kit/shop", ct, body)
	if page := do(t, h, nil, "GET", "/membership?t="+pat.Token, "", nil).Body.String(); !strings.Contains(page, "Order open until") || !strings.Contains(page, `class="mm-glow"`) {
		t.Error("an open shop should offer Reserve my kit, on a glowing tile")
	}
}

// The member price on one jersey, men's or women's: with the women's jersey
// counting with the men's, a member gets one of them at the member price, and
// a cart filled with both before that was set is priced again when it is.
func TestKitOneJerseyAtMemberPrice(t *testing.T) {
	a, _, _ := testApp(t)
	s := a.store
	s.SetKitShop("Kit", true, "", "", false, 0, 0)
	pat, _, _ := s.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	sam, _, _ := s.Join(memberDetails{Name: "Sam Rider", Email: "sam@example.com", Plan: "individual"}, a.cfg.ThisYear())
	men, _ := s.SaveKitItem(KitItem{Name: "Men's jersey", MemberPrice: 5000, Price: 10000, Limit: 1, Sizes: []string{"M"}})
	women := KitItem{Name: "Women's jersey", MemberPrice: 5000, Price: 10000, Limit: 1, Sizes: []string{"M"}}
	women.ID, _ = s.SaveKitItem(women)
	both := map[int]map[string]int{men: {kitKey("", "M"): 1}, women.ID: {kitKey("", "M"): 1}}
	if o, _ := s.PlaceKitOrder(pat, both, "", time.Now()); o.Pieces() != 10000 {
		t.Fatalf("each with its own limit, both are at the member price: %d", o.Pieces())
	}
	o, _ := s.PlaceKitOrder(sam, both, "", time.Now())
	s.SetKitPaid(o.ID, true, time.Now())

	women.Shares = men
	if _, err := s.SaveKitItem(women); err != nil {
		t.Fatal(err)
	}
	if o, _ := s.KitOrderFor(pat.ID); o.Pieces() != 15000 {
		t.Errorf("counting together, a cart with both should have one at the regular price: %d", o.Pieces())
	}
	if o, _ := s.KitOrderFor(sam.ID); o.Pieces() != 10000 {
		t.Errorf("a paid order keeps what was paid: %d", o.Pieces())
	}
	for _, w := range []map[int]map[string]int{both, {women.ID: {kitKey("", "M"): 2}}} {
		if o, _ := s.PlaceKitOrder(pat, w, "", time.Now()); o.Pieces() != 15000 {
			t.Errorf("one jersey at the member price, whichever: %v → %d", w, o.Pieces())
		}
	}
}
