package main

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// kitQA sets up a priced jersey (Gender × Fit, $50 on the first, $100 after)
// and bibs, open until tomorrow, and two paid-up members.
func kitQA(t *testing.T) (a *App, h http.Handler, admin *http.Cookie, pat, ada Member, jersey, bibs KitItem) {
	a, h, admin = testApp(t)
	year := a.cfg.ThisYear()
	a.store.Import([]Member{
		{Name: "Pat Rider", Email: "pat@example.com", Phone: "301-555-0101", PaidYears: []int{year}, Joined: time.Now().AddDate(-1, 0, 0)},
		{Name: "Ada Zimmer & Co <b>", Email: "ada@example.com", PaidYears: []int{year}, Joined: time.Now().AddDate(-1, 0, 0)},
	})
	pat, _ = a.store.MemberByEmail("pat@example.com")
	ada, _ = a.store.MemberByEmail("ada@example.com")
	shop := a.store.Kit()
	jersey, bibs = *shop.Items[0], *shop.Items[1]
	jersey.MemberPrice, jersey.Price, jersey.Limit = 5000, 10000, 1
	jersey.Options = []KitOption{{Name: "Gender", Choices: []string{"Men", "Women"}}, {Name: "Fit", Choices: []string{"Standard", "Slim"}}}
	bibs.MemberPrice, bibs.Price = 8000, 11000
	a.store.SaveKitItem(jersey)
	a.store.SaveKitItem(bibs)
	a.store.SetKitShop("2027 club kit order", true, time.Now().In(clubTZ).AddDate(0, 0, 1).Format("2006-01-02"), "", false, 0, 0)
	return
}

// The spreadsheet: the Jakroo order counts paid pieces only, the pickup
// sheet lists paid orders by last name, and the orders sheet adds up.
func TestKitSpreadsheet(t *testing.T) {
	a, h, admin, pat, ada, jersey, bibs := kitQA(t)
	now := time.Now()
	po, _ := a.store.PlaceKitOrder(pat, map[int]map[string]int{jersey.ID: {kitKey("Men, Slim", "M"): 2}, bibs.ID: {"L": 1}}, "=SUM(A1) my wife picks up", now)
	ao, _ := a.store.PlaceKitOrder(ada, map[int]map[string]int{jersey.ID: {kitKey("Women, Standard", "S"): 1}}, "", now)
	a.store.SetKitPaid(po.ID, true, now)
	a.store.SetKitPickup("Old Line Cycles, Wildewood")
	if err := a.store.SetKitStage(po.ID, "ready"); err != nil {
		t.Fatal(err)
	}

	w := do(t, h, admin, "GET", "/admin/kit/orders.xlsx", "", nil)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" || !strings.Contains(w.Header().Get("Content-Disposition"), `filename="2027-club-kit-order.xlsx"`) {
		t.Fatalf("download: %d %v", w.Code, w.Header())
	}
	names, sheets := readXLSX(t, w.Body.Bytes())
	if strings.Join(names, ",") != "Who ordered what,Jakroo order,Orders" {
		t.Errorf("sheets: %q", names)
	}
	jak := sheets["Jakroo order"]
	for _, want := range []string{
		"Item|Gender|Fit|Size|To order (paid)|Not paid yet",
		"Club jersey|Men|Slim|M|2|0", // one at the member price, one regular: one row
		"Club jersey|Women|Standard|S|0|1",
		"Bib shorts|||L|1|0",
		"Club jersey total||||2|1",
		"All pieces||||3|1",
	} {
		if !slices.Contains(jak, want) {
			t.Errorf("Jakroo order is missing %q: %q", want, jak)
		}
	}
	// Every order, paid or not, by last name (Ada's is "<b>"): who ordered what.
	if who := strings.Join(sheets["Who ordered what"], "\n"); who != strings.Join([]string{
		"Member|Item|Gender|Fit|Size|Qty|Status|Phone|Email|Order #|Note",
		"Ada Zimmer & Co <b>|Club jersey|Women|Standard|S|1|Not paid yet||ada@example.com|2",
		"Pat Rider|Club jersey|Men|Slim|M|2|Ready to pick up|301-555-0101|pat@example.com|1|=SUM(A1) my wife picks up",
		"Pat Rider|Bib shorts|||L|1|Ready to pick up|301-555-0101|pat@example.com|1",
	}, "\n") {
		t.Errorf("who ordered what:\n%s", who)
	}
	ord := sheets["Orders"]
	if !slices.Contains(ord, "2|Ada Zimmer & Co <b>|ada@example.com||1|Club jersey Women, Standard, S|50|0|50|50|No") ||
		!slices.Contains(ord, "|All orders|||||280|0|280|130|||0|0") || !slices.Contains(ord, "|Paid orders|||||230|0|230|80|||0|0") {
		t.Errorf("orders: %q", ord)
	}
	_ = ao

	// The admin page counts paid pieces first, the rest after.
	page := do(t, h, admin, "GET", "/admin/kit", "", nil).Body.String()
	if !strings.Contains(page, `title="2 paid, 1 not paid yet">Club jersey <span class="muted small">2 +1</span>`) || !strings.Contains(page, `orders.xlsx?round=1`) || !strings.Contains(page, `value="Old Line Cycles, Wildewood"`) {
		t.Errorf("admin page: %s", page)
	}
}

// Renaming a piece while orders are open keeps it one item in the totals;
// hiding it keeps members' pieces when they change something else.
func TestKitItemChangedMidOrder(t *testing.T) {
	a, h, _, pat, ada, jersey, bibs := kitQA(t)
	now := time.Now()
	a.store.PlaceKitOrder(pat, map[int]map[string]int{jersey.ID: {kitKey("Men, Slim", "M"): 1}}, "", now)
	jersey.Name = "Club jersey 2027"
	a.store.SaveKitItem(jersey)
	a.store.PlaceKitOrder(ada, map[int]map[string]int{jersey.ID: {kitKey("Men, Slim", "M"): 1}}, "", now)
	tally := a.store.Kit().Tally(a.store.Kit().RoundOrders(1))
	if len(tally) != 1 || tally[0].Item != "Club jersey 2027" || tally[0].Total != 2 {
		t.Errorf("a renamed piece split the totals: %+v", tally)
	}

	// The board hides the jersey; Pat adds bibs: the jersey stays.
	jersey.Hidden = true
	a.store.SaveKitItem(jersey)
	ct, body := form(url.Values{"t": {pat.Token}, "item": {"2"}, "size": {"L"}})
	if w := do(t, h, nil, "POST", "/kit/add", ct, body); w.Code != http.StatusSeeOther {
		t.Fatalf("adding bibs: %d %s", w.Code, w.Body)
	}
	o, _ := a.store.KitOrderFor(pat.ID)
	if o.Summary() != "Bib shorts L, Club jersey Men, Slim, M" || o.Total() != 8000+5000 {
		t.Errorf("the hidden jersey went missing: %s %d", o.Summary(), o.Total())
	}
	// Taking it out still works.
	ct, body = form(url.Values{"t": {pat.Token}, "item": {"1"}, "opts": {"Men, Slim"}, "size": {"M"}})
	do(t, h, nil, "POST", "/kit/remove", ct, body)
	if o, _ := a.store.KitOrderFor(pat.ID); o.Summary() != "Bib shorts L" {
		t.Errorf("removing the hidden jersey: %s", o.Summary())
	}
	// A size taken away keeps what was ordered in it, and + can't add more of it.
	bibs.Sizes = []string{"S", "M"}
	a.store.SaveKitItem(bibs)
	ct, body = form(url.Values{"t": {pat.Token}, "item": {"2"}, "size": {"L"}, "qty": {"3"}})
	do(t, h, nil, "POST", "/kit/qty", ct, body)
	if o, _ := a.store.KitOrderFor(pat.ID); o.Summary() != "Bib shorts L" {
		t.Errorf("a size the store dropped: %s", o.Summary())
	}
}

// Once the order closes, an unpaid order can't be paid (the board has sent
// the order to Jakroo); the cart says it isn't in.
func TestKitClosedUnpaid(t *testing.T) {
	a, h, _, pat, _, jersey, _ := kitQA(t)
	newFakeStripe(t, a)
	a.store.PlaceKitOrder(pat, map[int]map[string]int{jersey.ID: {kitKey("Men, Slim", "M"): 1}}, "", time.Now())
	if page := do(t, h, nil, "GET", "/kit/checkout?t="+pat.Token, "", nil).Body.String(); !strings.Contains(page, "Pay $") || !strings.Contains(page, "<h2>Pickup</h2>") || !strings.Contains(page, "Old Line Cycles") {
		t.Errorf("an open checkout: %s", page)
	}
	if page := do(t, h, nil, "GET", "/membership?t="+pat.Token, "", nil).Body.String(); !strings.Contains(page, `data-todo="kit"`) || !strings.Contains(page, "Pay for your club kit") {
		t.Errorf("My Membership's To do: %s", page)
	}

	yesterday := time.Now().In(clubTZ).AddDate(0, 0, -1).Format("2006-01-02")
	a.store.SetKitShop("2027 club kit order", true, yesterday, "https://paypal.me/paxvelo", false, 0, 0)
	if w := do(t, h, nil, "GET", "/kit/checkout?t="+pat.Token, "", nil); w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/kit/cart") {
		t.Errorf("checkout after closing: %d %s", w.Code, w.Header().Get("Location"))
	}
	ct, body := form(url.Values{"t": {pat.Token}})
	if w := do(t, h, nil, "POST", "/kit/pay", ct, body); w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/kit/cart") {
		t.Errorf("paying after closing: %d %s", w.Code, w.Header().Get("Location"))
	}
	page := do(t, h, nil, "GET", "/kit/cart?t="+pat.Token, "", nil).Body.String()
	if !strings.Contains(page, "Not paid before the order closed") || strings.Contains(page, "Check out") || strings.Contains(page, "paypal.me") {
		t.Errorf("the cart after closing: %s", page)
	}
	if page := do(t, h, nil, "GET", "/membership?t="+pat.Token, "", nil).Body.String(); strings.Contains(page, `data-todo="kit"`) {
		t.Error("To do asks to pay for a closed order")
	}
}

// A card payment for more than the order (pieces taken out while the card
// page was open) marks it paid and says how much over, for a refund.
func TestKitOverpaid(t *testing.T) {
	a, _, _, pat, _, jersey, bibs := kitQA(t)
	o, _ := a.store.PlaceKitOrder(pat, map[int]map[string]int{jersey.ID: {kitKey("Men, Slim", "M"): 1}, bibs.ID: {"L": 1}}, "", time.Now())
	due := o.Due() // $130 when the card page opened
	a.store.PlaceKitOrder(pat, map[int]map[string]int{jersey.ID: {kitKey("Men, Slim", "M"): 1}}, "", time.Now())
	if _, err := a.store.PayKitOrder(o.ID, pat.ID, KitCard{Session: "cs_1", Cents: due + kitCardFee(due), Credit: due}, time.Now()); err != nil {
		t.Fatal(err)
	}
	got, _ := a.store.KitOrderFor(pat.ID)
	if !got.Paid() || len(got.Cards) != 1 || got.Cards[0].Note != "$80.00 more than the order" {
		t.Errorf("overpaid: %+v", got)
	}
}
