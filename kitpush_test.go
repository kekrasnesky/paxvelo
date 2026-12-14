package main

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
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
	if o.Summary() != "Club jersey M ×2, Club jersey L" || o.Qty(1, "", "M") != 2 {
		t.Errorf("summary %q, qty %d", o.Summary(), o.Qty(1, "", "M"))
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
	if page := do(t, h, nil, "GET", "/kit/cart?t="+m.Token, "", nil); page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "regular price</span>") {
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

	a.store.SetKitShop("Kit", true, closes, "", false, 0, 0)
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
	if strings.Count(s, "oli@") != 1 || !strings.Contains(s, "oli@example.com|Your club kit isn’t paid yet, Oli") || strings.Contains(s, "una@") || strings.Count(s, "nia@") != 2 {
		// Nia hasn't ordered either, so she gets the last call too; Oli
		// ordered but hasn't paid, so only the reminder to pay.
		t.Errorf("who got it: %s", s)
	}
	a.runAutomations(nine.Add(time.Hour))
	if s := sent(); len(s) != 0 {
		t.Errorf("sent twice: %q", s)
	}
}

// A piece with options (Gender, Fit): members pick one of each and a size,
// add it, and can take it out again; the member price goes on one whatever
// the options, and the totals have a row for each mix.
func TestKitOptions(t *testing.T) {
	a, h, admin := testApp(t)
	a.store.Import([]Member{{Name: "Pat Rider", Email: "pat@example.com", PaidYears: []int{a.cfg.ThisYear()}, Joined: time.Now().AddDate(-1, 0, 0)}})
	pat, _ := a.store.MemberByEmail("pat@example.com")
	ct, body := multipartForm(t, map[string]string{"id": "1", "name": "Classic jersey", "sizes": "S, M, L", "options": "Gender: Men, Women, men\r\nFit: Standard, Relaxed, Slim\r\n\r\njunk:", "member_price": "60", "price": "110", "limit": "1"})
	if w := do(t, h, admin, "POST", "/admin/kit/items", ct, body); !strings.Contains(w.Header().Get("Location"), "ok=kit-item") {
		t.Fatalf("saving: %s", w.Header().Get("Location"))
	}
	jersey := *a.store.Kit().Items[0]
	if jersey.OptionText() != "Gender: Men, Women\nFit: Standard, Relaxed, Slim" || len(jersey.Variants()) != 6 || jersey.Variants()[1] != "Men, Relaxed" {
		t.Fatalf("options: %q %q", jersey.OptionText(), jersey.Variants())
	}
	a.store.SetKitShop("Kit", true, time.Now().In(clubTZ).AddDate(0, 0, 7).Format("2006-01-02"), "", false, 0, 0)

	page := do(t, h, nil, "GET", "/kit/p/1?t="+pat.Token, "", nil).Body.String()
	if !strings.Contains(page, "<legend>Fit</legend>") || !strings.Contains(page, `name="o1" value="Slim" required`) || !strings.Contains(page, `name="size" value="M" required`) {
		t.Fatalf("the form: %s", page)
	}
	add := func(f url.Values) int {
		f.Set("t", pat.Token)
		f.Set("item", "1")
		ct, body := form(f)
		return do(t, h, nil, "POST", "/kit/add", ct, body).Code
	}
	if c := add(url.Values{"o0": {"Men"}, "size": {"M"}}); c != http.StatusBadRequest {
		t.Errorf("no fit picked: %d", c)
	}
	add(url.Values{"o0": {"Men"}, "o1": {"Standard"}, "size": {"M"}})
	add(url.Values{"o0": {"Women"}, "o1": {"Relaxed"}, "size": {"L"}, "qty": {"2"}})
	o, _ := a.store.KitOrderFor(pat.ID)
	if o.Total() != 6000+2*11000 || o.Summary() != "Classic jersey Men, Standard, M, Classic jersey Women, Relaxed, L ×2" || o.Qty(1, "Women, Relaxed", "L") != 2 {
		t.Fatalf("order: %+v", o)
	}
	page = do(t, h, nil, "GET", "/kit/cart?t="+pat.Token, "", nil).Body.String()
	if !strings.Contains(page, `<span class="kit-line-choice">Women, Relaxed, L</span> <span class="kit-line-note">regular price</span>`) || !strings.Contains(page, `name="n" value="2"`) {
		t.Errorf("the order list: %s", page)
	}
	tally := a.store.Kit().Tally(a.store.Kit().RoundOrders(a.store.Kit().Round))
	if len(tally) != 1 || strings.Join(tally[0].Cols, ",") != "M,L" || len(tally[0].Rows) != 2 || tally[0].Rows[0].Opts != "Men, Standard" || tally[0].Rows[1].Cells[1].Qty != 2 {
		t.Errorf("tally: %+v", tally)
	}
	if page := do(t, h, admin, "GET", "/admin/kit", "", nil).Body.String(); !strings.Contains(page, "<th>Women, Relaxed</th>") {
		t.Errorf("admin totals by option: %s", page)
	}
	if _, sheets := readXLSX(t, do(t, h, admin, "GET", "/admin/kit/orders.xlsx", "", nil).Body.Bytes()); !slices.Contains(sheets["Jakroo order"], "Item|Gender|Fit|Size|To order (paid)|Not paid yet") || !slices.Contains(sheets["Jakroo order"], "Classic jersey|Women|Relaxed|L|0|2") {
		t.Errorf("spreadsheet: %q", sheets)
	}

	// Taking out the Men's jersey: the member price moves to a Women's one.
	ct, body = form(url.Values{"t": {pat.Token}, "item": {"1"}, "opts": {"Men, Standard"}, "size": {"M"}})
	do(t, h, nil, "POST", "/kit/remove", ct, body)
	if o, _ := a.store.KitOrderFor(pat.ID); o.Total() != 6000+11000 || o.Summary() != "Classic jersey Women, Relaxed, L ×2" {
		t.Errorf("after removing: %+v", o)
	}
}

func multipartForm(t *testing.T, fields map[string]string) (string, io.Reader) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	mw.Close()
	return mw.FormDataContentType(), &buf
}

// A women's jersey of its own shares the club jersey's member price: one of
// either at the member price, whichever is ordered, and one limit to set.
func TestKitSharedLimit(t *testing.T) {
	a, h, admin := testApp(t)
	a.store.Import([]Member{{Name: "Pat Rider", Email: "pat@example.com", PaidYears: []int{a.cfg.ThisYear()}, Joined: time.Now().AddDate(-1, 0, 0)}})
	pat, _ := a.store.MemberByEmail("pat@example.com")
	jersey := *a.store.Kit().Items[0]
	jersey.MemberPrice, jersey.Price, jersey.Limit = 5000, 12000, 1
	a.store.SaveKitItem(jersey)

	page := do(t, h, admin, "GET", "/admin/kit", "", nil).Body.String()
	if !strings.Contains(page, `<select name="shares"><option value="0">Just this piece</option><option value="1">Club jersey</option>`) {
		t.Fatalf("the new piece's Counts with: %s", page)
	}
	// Added with no limit typed: it takes the club jersey's.
	ct, body := multipartForm(t, map[string]string{"name": "Women’s jersey", "sizes": "XS, S, M, L, XL", "member_price": "50", "price": "120", "shares": "1"})
	if w := do(t, h, admin, "POST", "/admin/kit/items", ct, body); !strings.Contains(w.Header().Get("Location"), "ok=kit-item") {
		t.Fatalf("saving: %s", w.Header().Get("Location"))
	}
	shop := a.store.Kit()
	women := *shop.Items[2]
	if women.Shares != jersey.ID || women.Limit != 1 || shop.SharedWith(jersey) != "Women’s jersey" {
		t.Fatalf("the women's jersey: %+v, shared %q", women, shop.SharedWith(jersey))
	}
	// One limit: changing it on either changes both.
	women.Limit = 2
	a.store.SaveKitItem(women)
	if l := a.store.Kit().Items[0].Limit; l != 2 {
		t.Errorf("the club jersey's limit after the women's changed: %d", l)
	}
	women.Limit = 1
	a.store.SaveKitItem(women)

	a.store.SetKitShop("Kit", true, time.Now().In(clubTZ).AddDate(0, 0, 7).Format("2006-01-02"), "", false, 0, 0)
	if page := do(t, h, nil, "GET", "/kit?t="+pat.Token, "", nil).Body.String(); !strings.Contains(page, `title="Counts with Women’s jersey">Save $70.00 on your first`) {
		t.Errorf("the store's saving: %s", page)
	}
	if o, _ := a.store.PlaceKitOrder(pat, map[int]map[string]int{women.ID: {"S": 1}}, "", time.Now()); o.Total() != 5000 {
		t.Errorf("just the women's: %d", o.Total())
	}
	if o, _ := a.store.PlaceKitOrder(pat, map[int]map[string]int{jersey.ID: {"M": 1}, women.ID: {"S": 1}}, "", time.Now()); o.Total() != 5000+12000 {
		t.Errorf("one of each: %d %+v", o.Total(), o.Lines)
	}
	// Without the club jersey, the women's has its own count again.
	a.store.RemoveKitItem(jersey.ID)
	if o, _ := a.store.PlaceKitOrder(pat, map[int]map[string]int{women.ID: {"S": 2}}, "", time.Now()); o.Total() != 5000+12000 {
		t.Errorf("after the club jersey went: %d", o.Total())
	}
}

func TestRetainedKitDiscount(t *testing.T) {
	a, _, _, _, m, it := kitCardApp(t)
	it.Limit = 1
	a.store.SaveKitItem(it)
	other := it
	other.ID, other.Shares, other.Name = 0, it.ID, "Second jersey"
	id, err := a.store.SaveKitItem(other)
	if err != nil {
		t.Fatal(err)
	}
	it.Hidden = true
	a.store.SaveKitItem(it)
	want := map[int]map[string]int{it.ID: {"M": 1}, id: {"M": 1}}
	o, err := a.store.PlaceKitOrder(m, want, "", time.Now())
	if err != nil || o.Total() != it.MemberPrice+it.Price {
		t.Errorf("hidden item should count: %v %+v", err, o.Lines)
	}
	delete(want, it.ID)
	o, err = a.store.PlaceKitOrder(m, want, "", time.Now())
	if err != nil || o.Total() != it.MemberPrice {
		t.Errorf("removal must free the discount: %v %+v", err, o.Lines)
	}
}
