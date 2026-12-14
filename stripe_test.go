package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeStripe stands in for Stripe's API: it starts Checkout sessions and
// answers for them, paid or not.
type fakeStripe struct {
	currency string
	mu       sync.Mutex
	started  []url.Values
	paid     map[string]bool
	member   map[string]string
	kit      map[string][3]string // a kit payment's order, amount and credit (kitcard.go)
	fee      int64                // 0: the fee isn't known yet
	// Yearly auto-renew (stripesub.go): sessions started as subscriptions,
	// invoices by id (as JSON), and subscriptions cancelled.
	subs      map[string]bool
	invoices  map[string]string
	cancelled []string
	cantStop  string   // a subscription Stripe won't cancel (500)
	expired   []string // checkouts closed before a new one started
	// Subscriptions Stripe has (renewstop.go), when each checkout started,
	// and, for the tests, Stripe down for subscriptions and something to do
	// right after a cancel.
	sub      map[string]*fakeSub
	created  map[string]int64
	down     bool
	onCancel func()
}

// fakeSub is a subscription in the fake Stripe.
type fakeSub struct {
	Status, Member, Customer, Kind string
}

func (f *fakeSub) json(id string) string {
	return fmt.Sprintf(`{"id":%q,"status":%q,"customer":%q,"livemode":false,"metadata":{"kind":%q,"member":%q}}`, id, f.Status, f.Customer, f.Kind, f.Member)
}

// addSub puts an active dues subscription in the fake Stripe.
func (f *fakeStripe) addSub(id string, member int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sub[id] = &fakeSub{Status: "active", Member: strconv.Itoa(member), Customer: "cus_" + id, Kind: "dues"}
}

// subStatus is a subscription's status in the fake Stripe ("" = none).
func (f *fakeStripe) subStatus(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s := f.sub[id]; s != nil {
		return s.Status
	}
	return ""
}

func newFakeStripe(t *testing.T, a *App) *fakeStripe {
	f := &fakeStripe{paid: map[string]bool{}, member: map[string]string{}, kit: map[string][3]string{}, fee: 132, subs: map[string]bool{}, invoices: map[string]string{},
		sub: map[string]*fakeSub{}, created: map[string]int64{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, _, _ := r.BasicAuth()
		switch u {
		case "sk_test_abc":
		case "sk_test_other", "sk_live_other": // a working key for another account or mode: it has none of these
			if r.Method == "GET" && (r.URL.Path == "/v1/subscriptions" || r.URL.Path == "/v1/checkout/sessions") {
				fmt.Fprint(w, `{"data":[]}`)
				return
			}
			http.Error(w, `{"error":{"code":"resource_missing","message":"No such object"}}`, http.StatusNotFound)
			return
		default:
			http.Error(w, `{"error":{"message":"Invalid API Key provided"}}`, http.StatusUnauthorized)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.down && strings.HasPrefix(r.URL.Path, "/v1/subscriptions") {
			http.Error(w, `{"error":{"message":"try later"}}`, http.StatusInternalServerError)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1/subscriptions":
			var out []string
			for id, s := range f.sub {
				if s.Customer == r.URL.Query().Get("customer") {
					out = append(out, s.json(id))
				}
			}
			fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(out, ","))
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/v1/subscriptions/"):
			id := strings.TrimPrefix(r.URL.Path, "/v1/subscriptions/")
			s := f.sub[id]
			if s == nil {
				http.Error(w, `{"error":{"code":"resource_missing","message":"No such subscription: '`+id+`'"}}`, http.StatusNotFound)
				return
			}
			fmt.Fprint(w, s.json(id))
		case r.Method == "POST" && r.URL.Path == "/v1/checkout/sessions":
			r.ParseForm()
			f.started = append(f.started, r.PostForm)
			id := fmt.Sprintf("cs_test_%d", len(f.started))
			f.member[id] = r.PostForm.Get("metadata[member]")
			f.subs[id] = r.PostForm.Get("mode") == "subscription"
			f.created[id] = time.Now().Unix()
			if r.PostForm.Get("metadata[kind]") == "kit" {
				var sum int64
				for i := 0; r.PostForm.Has(fmt.Sprintf("line_items[%d][quantity]", i)); i++ {
					n, _ := strconv.ParseInt(r.PostForm.Get(fmt.Sprintf("line_items[%d][price_data][unit_amount]", i)), 10, 64)
					sum += n
				}
				f.kit[id] = [3]string{r.PostForm.Get("metadata[order]"), strconv.FormatInt(sum, 10), r.PostForm.Get("metadata[credit]")}
			}
			fmt.Fprintf(w, `{"id":%q,"url":"https://checkout.stripe.com/c/pay/%s"}`, id, id)
		case r.Method == "GET" && r.URL.Path == "/v1/checkout/sessions": // the key check on Payments
			fmt.Fprint(w, `{"data":[]}`)
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/v1/checkout/sessions/"):
			id := strings.TrimPrefix(r.URL.Path, "/v1/checkout/sessions/")
			mem, ok := f.member[id]
			if !ok {
				http.Error(w, `{"error":{"message":"no such session"}}`, http.StatusNotFound)
				return
			}
			status, pi, sub, inv := "unpaid", `null`, "", `null`
			if f.paid[id] && f.subs[id] {
				status, sub = "paid", "sub_"+id
				inv = fmt.Sprintf(`{"id":"in_first_%s","payment_intent":"pi_%s","charge":{"balance_transaction":{"fee":%d}}}`, id, id, f.fee)
			} else if f.paid[id] {
				status = "paid"
				bt := "null"
				if f.fee != 0 && r.URL.Query().Get("expand[]") != "" {
					bt = fmt.Sprintf(`{"fee":%d}`, f.fee)
				}
				pi = fmt.Sprintf(`{"id":"pi_%s","latest_charge":{"balance_transaction":%s}}`, id, bt)
			}
			meta, amount := fmt.Sprintf(`{"member":%q,"kind":"dues"}`, mem), "3500"
			if k, ok := f.kit[id]; ok {
				meta, amount = fmt.Sprintf(`{"member":%q,"kind":"kit","order":%q,"credit":%q}`, mem, k[0], k[2]), k[1]
			}
			state, cus := "open", ""
			if f.paid[id] {
				state = "complete"
			} else if slices.Contains(f.expired, id) {
				state = "expired"
			}
			if f.subs[id] {
				cus = "cus_sub_" + id
			}
			fmt.Fprintf(w, `{"id":%q,"status":%q,"payment_status":%q,"amount_total":%s,"currency":%q,
				"metadata":%s,"livemode":false,"customer_details":{"email":"pat@example.com"},"payment_intent":%s,
				"subscription":%q,"invoice":%s,"customer":%q,"created":%d}`,
				id, state, status, amount, or(f.currency, "usd"), meta, pi, sub, inv, cus, f.created[id])
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/v1/invoices/"):
			in, ok := f.invoices[strings.TrimPrefix(r.URL.Path, "/v1/invoices/")]
			if !ok {
				http.Error(w, `{"error":{"message":"no such invoice"}}`, http.StatusNotFound)
				return
			}
			fmt.Fprint(w, in)
		case r.Method == "DELETE" && r.URL.Path == "/v1/subscriptions/"+f.cantStop:
			http.Error(w, `{"error":{"message":"try later"}}`, http.StatusInternalServerError)
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/expire"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/checkout/sessions/"), "/expire")
			if f.paid[id] {
				http.Error(w, `{"error":{"message":"Only Checkout Sessions with a status of open can be expired."}}`, http.StatusBadRequest)
				return
			}
			f.expired = append(f.expired, id)
			fmt.Fprint(w, `{"status":"expired"}`)
		case r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/v1/subscriptions/"):
			id := strings.TrimPrefix(r.URL.Path, "/v1/subscriptions/")
			s := f.sub[id]
			if s == nil {
				http.Error(w, `{"error":{"code":"resource_missing","message":"No such subscription: '`+id+`'"}}`, http.StatusNotFound)
				return
			}
			if s.Status != "canceled" {
				s.Status = "canceled"
				f.cancelled = append(f.cancelled, id)
			}
			if f.onCancel != nil {
				f.onCancel()
			}
			fmt.Fprint(w, s.json(id))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	a.cfg.StripeAPI, a.cfg.StripeSecretKey, a.cfg.StripeWebhookSecret = srv.URL, "sk_test_abc", "whsec_test"
	return f
}

// pay marks a checkout paid; a yearly one starts its subscription.
func (f *fakeStripe) pay(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paid[id] = true
	if f.subs[id] && f.sub["sub_"+id] == nil {
		f.sub["sub_"+id] = &fakeSub{Status: "active", Member: f.member[id], Customer: "cus_sub_" + id, Kind: "dues"}
	}
}

func signStripe(body, secret string, at time.Time) string {
	ts := strconv.FormatInt(at.Unix(), 10)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts + "." + body))
	return "t=" + ts + ",v1=" + hex.EncodeToString(m.Sum(nil))
}

func webhook(t *testing.T, h http.Handler, body, sig string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", "/stripe/webhook", strings.NewReader(body))
	r.Header.Set("Stripe-Signature", sig)
	r.Header.Set("Origin", "https://stripe.com") // not our site, and that's fine here
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// A member pays by card: the pay link goes on to Stripe with their dues,
// and coming back marks them paid once, with Stripe's fee for the treasurer.
func TestStripeDues(t *testing.T) {
	a, h, _ := testApp(t)
	year := a.cfg.ThisYear()
	m, _, err := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, year)
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.PayPalIndividual = "https://paypal.example/ind"
	if got := a.payLink(m); got != "https://paypal.example/ind" {
		t.Fatalf("without Stripe the pay link is PayPal's, got %q", got)
	}
	if w := do(t, h, nil, "GET", "/pay/"+payCode(a.store, m.ID), "", nil); w.Code != http.StatusNotFound {
		t.Errorf("without Stripe the pay page isn't there: %d", w.Code)
	}

	f := newFakeStripe(t, a)
	code := payCode(a.store, m.ID)
	if got := a.payLink(m); got != a.cfg.SiteURL+"/pay/"+code {
		t.Fatalf("with Stripe the pay link is the site's pay page, got %q", got)
	}
	page := do(t, h, nil, "GET", "/membership?t="+m.Token, "", nil).Body.String()
	if !strings.Contains(page, "/pay/"+code) || !strings.Contains(page, "Pay $35") || strings.Contains(page, "with PayPal") {
		t.Error("the membership page's Pay button should go to the pay page")
	}
	for _, bad := range []string{"/pay/" + strconv.Itoa(m.ID) + ".nope", "/pay/999." + payCode(a.store, 999)[4:], "/pay/x"} {
		if w := do(t, h, nil, "GET", bad, "", nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: a pay link that isn't signed is not found, got %d", bad, w.Code)
		}
	}
	// PayPal still set up: both, and the page waits for a pick.
	if b := do(t, h, nil, "GET", "/pay/"+code, "", nil).Body.String(); strings.Contains(b, `"/pay/`+code+`" data-auto`) ||
		!strings.Contains(b, "Pay $35 by card") || !strings.Contains(b, `href="https://paypal.example/ind"`) {
		t.Errorf("card and PayPal side by side: %s", b)
	}
	a.cfg.PayPalIndividual = "" // card only
	w := do(t, h, nil, "GET", "/pay/"+code, "", nil)
	if b := w.Body.String(); strings.Contains(b, "PayPal") || w.Code != 200 || !strings.Contains(b, `"/pay/`+code+`" data-auto`) || !strings.Contains(b, "Pay $35") || strings.Contains(b, "Pat Rider") || strings.Contains(b, "pat@") {
		t.Errorf("the pay page goes on to Stripe and shows no name: %d %s", w.Code, b)
	}

	w = do(t, h, nil, "POST", "/pay/"+code, "application/x-www-form-urlencoded", nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "https://checkout.stripe.com/c/pay/cs_test_1" {
		t.Fatalf("Pay goes to Stripe's checkout: %d %q", w.Code, w.Header().Get("Location"))
	}
	sent := f.started[0]
	if sent.Get("line_items[0][price_data][unit_amount]") != "3500" || sent.Get("metadata[member]") != strconv.Itoa(m.ID) ||
		sent.Get("customer_email") != "pat@example.com" || !strings.HasSuffix(sent.Get("success_url"), "/pay/"+code+"?session={CHECKOUT_SESSION_ID}") {
		t.Errorf("checkout should carry the dues and the member: %v", sent)
	}

	// Back before Stripe has the money: nothing is marked.
	if b := do(t, h, nil, "GET", "/pay/"+code+"?session=cs_test_1", "", nil).Body.String(); !strings.Contains(b, "Payment processing") {
		t.Error("an unpaid session waits")
	}
	if got, _ := a.store.MemberByID(m.ID); got.Paid() {
		t.Fatal("not paid yet")
	}
	// Someone else's session can't mark this member paid.
	other, _, _ := a.store.Join(memberDetails{Name: "Sam Other", Email: "sam@example.com", Plan: "individual"}, year)
	f.pay("cs_test_1")
	do(t, h, nil, "GET", "/pay/"+payCode(a.store, other.ID)+"?session=cs_test_1", "", nil)
	if got, _ := a.store.MemberByID(other.ID); got.Paid() {
		t.Fatal("a session for one member marked another paid")
	}

	b := do(t, h, nil, "GET", "/pay/"+code+"?session=cs_test_1", "", nil).Body.String()
	if !strings.Contains(b, "your dues are paid") {
		t.Errorf("back from Stripe, paid: %s", b)
	}
	got, _ := a.store.MemberByID(m.ID)
	if !got.Paid() || len(got.PaidYears) != 1 {
		t.Fatalf("paid once: %+v", got.PaidYears)
	}
	// The webhook for the same payment, and reloading the page, change nothing.
	body := `{"type":"checkout.session.completed","data":{"object":{"object":"checkout.session","id":"cs_test_1","metadata":{"kind":"dues","member":"` + strconv.Itoa(m.ID) + `"}}}}`
	if w := webhook(t, h, body, signStripe(body, "whsec_test", time.Now())); w.Code != 200 {
		t.Errorf("webhook: %d %s", w.Code, w.Body)
	}
	do(t, h, nil, "GET", "/pay/"+code+"?session=cs_test_1", "", nil)
	got, _ = a.store.MemberByID(m.ID)
	ps := a.store.StripePayments()
	if len(got.PaidYears) != 1 || len(ps) != 1 {
		t.Fatalf("a payment counts once: years %v, payments %d", got.PaidYears, len(ps))
	}
	if p := ps[0]; p.Fee != 132 || !p.FeeSure || p.Cents != 3500 || p.Via != "return" || p.Mode != "test" || p.Intent != "pi_cs_test_1" {
		t.Errorf("payment record: %+v", p)
	}
	// Paid up and far from running out: Pay doesn't start another payment.
	if w := do(t, h, nil, "POST", "/pay/"+code, "application/x-www-form-urlencoded", nil); w.Header().Get("Location") != "/pay/"+code || len(f.started) != 1 {
		t.Errorf("paid up: back to the pay page, got %q", w.Header().Get("Location"))
	}

	// The treasurer sees Stripe's own fee.
	d := a.duesIncome(time.Now().In(a.cfg.Location).Year(), "9999-12-31")
	if len(d.Lines) != 1 || d.Lines[0].Fee != 132 || !d.Lines[0].Card {
		t.Errorf("dues income: %+v", d.Lines)
	}
}

// The webhook alone marks a member paid, and works out the fee when Stripe
// hasn't said it yet. Unsigned, stale or foreign events change nothing.
func TestStripeWebhook(t *testing.T) {
	a, h, _ := testApp(t)
	f := newFakeStripe(t, a)
	f.fee = 0
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	do(t, h, nil, "POST", "/pay/"+payCode(a.store, m.ID), "application/x-www-form-urlencoded", nil)
	f.pay("cs_test_1")
	body := `{"type":"checkout.session.completed","data":{"object":{"object":"checkout.session","id":"cs_test_1","metadata":{"kind":"dues"}}}}`

	for name, sig := range map[string]string{
		"no signature":    "",
		"wrong secret":    signStripe(body, "whsec_other", time.Now()),
		"too old":         signStripe(body, "whsec_test", time.Now().Add(-10*time.Minute)),
		"other body":      signStripe(body+" ", "whsec_test", time.Now()),
		"timestamp alone": "t=" + strconv.FormatInt(time.Now().Unix(), 10),
	} {
		if w := webhook(t, h, body, sig); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	if got, _ := a.store.MemberByID(m.ID); got.Paid() {
		t.Fatal("an unsigned webhook marked someone paid")
	}
	other := `{"type":"checkout.session.completed","data":{"object":{"object":"checkout.session","id":"cs_live_x","metadata":{}}}}`
	if w := webhook(t, h, other, signStripe(other, "whsec_test", time.Now())); w.Code != 200 {
		t.Errorf("a session that isn't dues is passed over: %d", w.Code)
	}
	if w := webhook(t, h, body, signStripe(body, "whsec_test", time.Now())); w.Code != 200 {
		t.Fatalf("webhook: %d %s", w.Code, w.Body)
	}
	got, _ := a.store.MemberByID(m.ID)
	ps := a.store.StripePayments()
	if !got.Paid() || len(ps) != 1 || ps[0].Fee != stripeFeeGuess(3500) || ps[0].FeeSure || ps[0].Via != "webhook" {
		t.Errorf("paid by the webhook: %v %+v", got.Paid(), ps)
	}
	if stripeFeeGuess(3500) != 132 {
		t.Errorf("2.9%% + 30¢ of $35 is $1.32, got %d", stripeFeeGuess(3500))
	}
}

// A Family rider's pay link goes to their plan holder's.
func TestStripeRiderPaysPlan(t *testing.T) {
	a, h, _ := testApp(t)
	newFakeStripe(t, a)
	p, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "family"}, a.cfg.ThisYear())
	r, _, _ := a.store.Join(memberDetails{Name: "Sam Rider", Email: "sam@example.com", Plan: "family"}, a.cfg.ThisYear())
	a.store.mu.Lock()
	a.store.byID(r.ID).FamilyOf = p.ID
	a.store.mu.Unlock()
	w := do(t, h, nil, "GET", "/pay/"+payCode(a.store, r.ID), "", nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/pay/"+payCode(a.store, p.ID) {
		t.Errorf("rider's pay link: %d %q", w.Code, w.Header().Get("Location"))
	}
}

// With card payments on, joining goes straight on to pay and comes back to
// a welcome; the payment shows on Treasurer → Payments and the member page.
func TestStripeJoin(t *testing.T) {
	a, h, admin := testApp(t)
	f := newFakeStripe(t, a)
	ct, body := joinForm(a, url.Values{"plan": {"individual"}, "first": {"Pat"}, "last": {"Rider"}, "email": {"pat@example.com"},
		"phone": {"301-555-0123"}, "level": {"some"}, "emergency_name": {"Sam Rider"}, "emergency_phone": {"240-555-0199"}, "auto_renew": {"yes"}})
	r := httptest.NewRequest("POST", "/join", body)
	r.Header.Set("Content-Type", ct)
	r.Header.Set("Accept", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	var got map[string]any
	json.Unmarshal(rec.Body.Bytes(), &got)
	m, ok := a.store.MemberByEmail("pat@example.com")
	code := payCode(a.store, m.ID)
	if !ok || got["go"] != true || got["pay_url"] != a.cfg.SiteURL+"/pay/"+code+"?from=join" {
		t.Fatalf("join answer: %s", rec.Body)
	}
	if b := do(t, h, nil, "GET", "/pay/"+code+"?from=join", "", nil).Body.String(); !strings.Contains(b, `name="from" value="join"`) {
		t.Error("the pay page keeps that it came from joining")
	}
	fct, fbody := form(url.Values{"from": {"join"}})
	do(t, h, nil, "POST", "/pay/"+code, fct, fbody)
	if s := f.started[0]; !strings.HasSuffix(s.Get("success_url"), "&from=join") || !strings.HasSuffix(s.Get("cancel_url"), "?back=1&from=join") {
		t.Errorf("Stripe comes back to the join welcome: %v", s)
	}
	cs := a.store.Checkouts()
	if len(cs) != 1 || cs[0].From != "join" || cs[0].Paid || a.store.Unfinished(m).IsZero() {
		t.Fatalf("the started payment is kept, unfinished: %+v", cs)
	}
	// Left without paying: Payments lists them.
	page := do(t, h, admin, "GET", "/admin/treasurer/payments", "", nil).Body.String()
	if !strings.Contains(page, "Started, not paid") || !strings.Contains(page, "Pat Rider") || !strings.Contains(page, "Stripe test mode") {
		t.Error("Payments should list the unfinished payment")
	}
	if b := do(t, h, admin, "GET", "/admin/members/"+strconv.Itoa(m.ID), "", nil).Body.String(); !strings.Contains(b, "not finished") {
		t.Error("the member page says they started paying")
	}

	f.pay("cs_test_1")
	b := do(t, h, nil, "GET", "/pay/"+code+"?session=cs_test_1&from=join", "", nil).Body.String()
	if !strings.Contains(b, "Welcome to PaxVelo, Pat!") || !strings.Contains(b, "Confirm your email") || !strings.Contains(b, "/calendar") {
		t.Errorf("paid on joining: the welcome: %s", b)
	}
	m, _ = a.store.MemberByID(m.ID)
	if !a.store.Unfinished(m).IsZero() || !a.store.Checkouts()[0].Paid {
		t.Error("paid: no longer unfinished")
	}
	page = do(t, h, admin, "GET", "/admin/treasurer/payments", "", nil).Body.String()
	if strings.Contains(page, "Started, not paid") || !strings.Contains(page, "dashboard.stripe.com/test/payments/pi_cs_test_1") || !strings.Contains(page, "$35.00") {
		t.Errorf("Payments should list the payment: %s", page)
	}
	csv := do(t, h, admin, "GET", "/admin/treasurer/payments.csv", "", nil)
	if !strings.Contains(csv.Body.String(), "Pat Rider,Individual,") || !strings.Contains(csv.Header().Get("Content-Disposition"), "card payments.csv") {
		t.Errorf("spreadsheet: %s", csv.Body)
	}
	if b := do(t, h, admin, "GET", "/admin/members/"+strconv.Itoa(m.ID), "", nil).Body.String(); !strings.Contains(b, "$35.00 by card") {
		t.Error("the member page lists the card payment")
	}
}

// The membership emails: Finish paying the day after someone leaves the card
// payment page, Thanks for renewing on a renewal (not a first payment), and
// Membership ran out a week after dues lapse.
func TestMembershipAutomations(t *testing.T) {
	a, _, _ := testApp(t)
	var mu sync.Mutex
	var got []string
	a.mailer.onSend = func(to, subject, body string) { mu.Lock(); got = append(got, to+"|"+subject+"|"+body); mu.Unlock() }
	sent := func() []string {
		a.mailer.bg.Wait()
		mu.Lock()
		defer mu.Unlock()
		out := got
		got = nil
		return out
	}
	byName := map[string]Automation{}
	for _, au := range a.store.Automations() {
		byName[au.Name] = au
	}
	for name, when := range map[string]string{
		"Thanks for renewing": "The day a member renews",
		"Finish paying":       "1 day after someone starts paying by card, if they haven’t finished",
		"Membership ran out":  "7 days after a member’s dues ran out, if they haven’t renewed",
	} {
		if au, ok := byName[name]; !ok || au.Paused || au.When() != when {
			t.Errorf("%s: %+v (%q)", name, au, au.When())
		}
	}
	loc := a.cfg.Location
	now := time.Now().In(loc)
	nine := time.Date(now.Year(), now.Month(), now.Day(), 9, 30, 0, 0, loc)
	a.store.mu.Lock()
	for _, au := range a.store.d.Automations {
		au.Created = nine.AddDate(0, 0, -30)
	}
	a.store.mu.Unlock()
	add := func(name string, joinedDaysAgo int) Member {
		m, _, err := a.store.Join(memberDetails{Name: name, Email: strings.ToLower(strings.Fields(name)[0]) + "@example.com", Plan: "individual"}, now.Year())
		if err != nil {
			t.Fatal(err)
		}
		a.store.mu.Lock()
		p := a.store.byID(m.ID)
		p.Joined, p.Unconfirmed = nine.AddDate(0, 0, -joinedDaysAgo), false
		m = *p
		a.store.mu.Unlock()
		return m
	}

	// Left the card payment page yesterday, and someone who left today.
	left := add("Lee Left", 3)
	today := add("Tia Today", 3)
	a.store.RecordCheckout(StripeCheckout{Session: "cs_a", Member: left.ID, Cents: 3500})
	a.store.RecordCheckout(StripeCheckout{Session: "cs_b", Member: today.ID, Cents: 3500})
	a.store.mu.Lock()
	a.store.d.Checkouts[0].Started = nine.AddDate(0, 0, -1)
	a.store.d.Checkouts[1].Started = nine
	a.store.mu.Unlock()
	// A renewal today, and a first payment today.
	renew := add("Rae Renew", 400)
	a.store.mu.Lock()
	a.store.byID(renew.ID).PaidYears = []int{renew.Joined.Year()}
	a.store.mu.Unlock()
	a.store.Pay(renew.ID, true)
	first := add("Finn First", 1)
	a.store.Pay(first.ID, false)
	// Dues ran out 7 days ago.
	lapsed := add("Lou Lapsed", 372)
	a.store.mu.Lock()
	a.store.byID(lapsed.ID).PaidYears = []int{lapsed.Joined.Year()}
	a.store.mu.Unlock()

	a.runAutomations(nine)
	s := sent()
	has := func(prefix string) bool {
		return slices.ContainsFunc(s, func(e string) bool { return strings.HasPrefix(e, prefix) })
	}
	if !has("lee@example.com|Finish paying your PaxVelo dues|") || has("tia@example.com|Finish") {
		t.Errorf("Finish paying goes the day after: %q", s)
	}
	if !has("rae@example.com|Thanks for renewing, Rae|") || has("finn@example.com|Thanks") {
		t.Errorf("Thanks for renewing goes on renewals only: %q", s)
	}
	if !has("lou@example.com|Your PaxVelo membership ran out|") {
		t.Errorf("Membership ran out: %q", s)
	}
	for _, e := range s {
		if strings.HasPrefix(e, "lee@") && !strings.Contains(e, "/pay/") && !strings.Contains(e, "/join") {
			t.Errorf("Finish paying carries a pay link: %q", e)
		}
	}
	// Paid since leaving: no more Finish paying.
	a.store.Pay(left.ID, false)
	lee, _ := a.store.MemberByID(left.ID)
	if !a.store.Unfinished(lee).IsZero() {
		t.Error("paid by other means: not unfinished")
	}
}

// Treasurer → Payments switches dues between card, PayPal and both. A way
// that isn't set up can't be picked, and switching one off only counts
// while the other works.
func TestPayWithSwitch(t *testing.T) {
	a, h, _ := testApp(t)
	admin := adminCookie(a)
	m, _, err := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.PayPalIndividual = "https://paypal.example/ind"
	page := do(t, h, admin, "GET", "/admin/treasurer/payments", "", nil).Body.String()
	if !strings.Contains(page, `value="card" aria-pressed="false" disabled`) || !strings.Contains(page, `value="paypal" aria-pressed="true">`) {
		t.Errorf("without Stripe keys, Card can't be picked and PayPal is on: %s", page)
	}
	newFakeStripe(t, a)
	code := payCode(a.store, m.ID)
	pick := func(with string) {
		t.Helper()
		ct, body := form(url.Values{"with": {with}, "year": {"2026"}})
		if w := do(t, h, admin, "POST", "/admin/treasurer/payments/with", ct, body); w.Code != http.StatusSeeOther {
			t.Fatalf("%s: %d", with, w.Code)
		}
	}
	if !strings.Contains(do(t, h, admin, "GET", "/admin/treasurer/payments", "", nil).Body.String(), `value="both" aria-pressed="true">`) {
		t.Error("both set up: both, to start")
	}

	pick("paypal")
	if got := a.payLink(m); got != "https://paypal.example/ind" {
		t.Errorf("PayPal only: the pay link is PayPal's, got %q", got)
	}
	if w := do(t, h, nil, "GET", "/pay/"+code, "", nil); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "https://paypal.example/ind" {
		t.Errorf("an old card link goes on to PayPal: %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := do(t, h, nil, "POST", "/pay/"+code, "application/x-www-form-urlencoded", nil); w.Header().Get("Location") != "/pay/"+code {
		t.Errorf("no card payment starts: %q", w.Header().Get("Location"))
	}
	if p := do(t, h, nil, "GET", "/membership?t="+m.Token, "", nil).Body.String(); !strings.Contains(p, "Pay $35 with PayPal") {
		t.Error("the membership page says PayPal")
	}

	pick("card")
	if got := a.payLink(m); got != a.cfg.SiteURL+"/pay/"+code {
		t.Errorf("card only: the pay page, got %q", got)
	}
	if b := do(t, h, nil, "GET", "/pay/"+code, "", nil).Body.String(); strings.Contains(b, "PayPal") || !strings.Contains(b, "data-auto") {
		t.Error("card only: no PayPal button, straight on to Stripe")
	}

	pick("both")
	if b := do(t, h, nil, "GET", "/pay/"+code, "", nil).Body.String(); !strings.Contains(b, "Pay $35 by card") || !strings.Contains(b, "Pay with PayPal") {
		t.Error("both: side by side")
	}

	pick("paypal")
	a.cfg.PayPalIndividual, a.cfg.PayPalFamily = "", "" // PayPal taken out of the conf: card it is
	if got := a.payLink(m); got != a.cfg.SiteURL+"/pay/"+code {
		t.Errorf("with no PayPal link, card still works: %q", got)
	}
	if ct, body := form(url.Values{"with": {"cash"}}); do(t, h, admin, "POST", "/admin/treasurer/payments/with", ct, body).Header().Get("Location") == "" || a.store.PayWith() != "paypal" {
		t.Error("an unknown pick isn't saved")
	}
}

// With a PayPal link for one plan only, picking PayPal still shows PayPal
// (the other plan pays by card, as there's no other way).
func TestPayWithOnePlanPayPal(t *testing.T) {
	a, h, _ := testApp(t)
	newFakeStripe(t, a)
	a.cfg.PayPalIndividual = "https://paypal.example/ind"
	a.store.SetPayWith("paypal")
	if page := do(t, h, adminCookie(a), "GET", "/admin/treasurer/payments", "", nil).Body.String(); !strings.Contains(page, `value="paypal" aria-pressed="true">`) {
		t.Error("the switch shows what was picked")
	}
	if card, _ := payWays(a.cfg, a.store, "family"); !card {
		t.Error("Family has no PayPal link, so it stays on card")
	}
}

// The Stripe keys and PayPal links can be typed on Payments instead of
// paxvelo.conf, by the president only (Security → Connections). Keys never go back
// to the browser, a blank key stays as it was, and a key Stripe refuses
// isn't saved.
func TestPaySetup(t *testing.T) {
	k := newReqKit(t)
	a, h := k.a, k.h
	newFakeStripe(t, a)
	api := a.cfg.StripeAPI
	a.cfg.StripeSecretKey, a.cfg.StripeWebhookSecret = "", "" // nothing in the conf
	a.cfg.PayPalIndividual = "https://paypal.example/conf"
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	post := func(c *http.Cookie, v url.Values) string {
		t.Helper()
		ct, body := form(v)
		return do(t, h, c, "POST", "/admin/treasurer/payments/setup", ct, body).Header().Get("Location")
	}

	page := do(t, h, k.as(k.karl), "GET", "/admin/connections", "", nil).Body.String()
	if !strings.Contains(page, `id="stripe"`) || !strings.Contains(page, `value="https://paypal.example/conf"`) {
		t.Error("the president sees the setup, with the conf's PayPal link")
	}
	if page := do(t, h, k.as(k.gabe), "GET", "/admin/connections", "", nil).Body.String(); strings.Contains(page, `id="stripe"`) {
		t.Error("the treasurer doesn't see it")
	}
	if loc := post(k.as(k.gabe), url.Values{"secret": {"sk_test_abc"}}); !strings.Contains(loc, "president-only") || a.store.PaySettings().Set {
		t.Errorf("another board member can't save: %q", loc)
	}

	if loc := post(k.as(k.karl), url.Values{"secret": {"sk_test_wrong"}, "webhook": {"whsec_test"}}); !strings.Contains(loc, "err=pay-secret-no") || a.store.PaySettings().Set {
		t.Errorf("a key Stripe refuses isn't saved: %q", loc)
	}
	if loc := post(k.as(k.karl), url.Values{"secret": {"pk_test_abc"}}); !strings.Contains(loc, "err=pay-secret") {
		t.Errorf("a publishable key is refused: %q", loc)
	}
	if loc := post(k.as(k.karl), url.Values{"paypal_individual": {"http://paypal.example"}}); !strings.Contains(loc, "err=pay-paypal") {
		t.Errorf("a PayPal link must be https: %q", loc)
	}
	if loc := post(k.as(k.karl), url.Values{"secret": {"sk_test_abc"}, "webhook": {"whsec_test"}, "paypal_individual": {"https://paypal.example/new"}}); !strings.Contains(loc, "ok=pay-setup") {
		t.Fatalf("saved: %q", loc)
	}
	c := a.payCfg()
	if !c.Stripe() || c.StripeSecretKey != "sk_test_abc" || c.PayPalIndividual != "https://paypal.example/new" || c.StripeAPI != api {
		t.Fatalf("the saved settings are used: %+v", a.store.PaySettings())
	}
	if got := a.payLink(m); got != a.cfg.SiteURL+"/pay/"+payCode(a.store, m.ID) {
		t.Errorf("card payments are on: %q", got)
	}
	page = do(t, h, k.as(k.karl), "GET", "/admin/connections", "", nil).Body.String()
	if strings.Contains(page, "sk_test_abc") || strings.Contains(page, "whsec_test") || !strings.Contains(page, `placeholder="sk_test_…_abc"`) && !strings.Contains(page, `placeholder="••••••••"`) {
		t.Error("the keys never go back to the browser")
	}
	if !strings.Contains(page, "Karl") || !strings.Contains(page, "/stripe/webhook") {
		t.Error("who saved it, and the webhook address to give Stripe")
	}

	// Blank keys stay; clearing a PayPal link clears it (the conf's isn't used any more).
	post(k.as(k.karl), url.Values{"paypal_individual": {""}})
	if c := a.payCfg(); c.StripeSecretKey != "sk_test_abc" || c.StripeWebhookSecret != "whsec_test" || c.PayPalIndividual != "" {
		t.Errorf("blank keys kept, PayPal cleared: %+v", a.store.PaySettings())
	}
	// The webhook checks against the saved signing secret.
	body := `{"type":"checkout.session.completed","data":{"object":{"id":"cs_none"}}}`
	if w := webhook(t, h, body, signStripe(body, "whsec_test", time.Now())); w.Code == http.StatusBadRequest {
		t.Errorf("the saved signing secret is used: %d", w.Code)
	}
	// Remove takes the keys out: card payments off.
	post(k.as(k.karl), url.Values{"remove": {"1"}, "paypal_individual": {"https://paypal.example/new"}})
	if a.payCfg().Stripe() || a.payLink(m) != "https://paypal.example/new" {
		t.Errorf("removed: %+v", a.store.PaySettings())
	}
}

func TestMaskKey(t *testing.T) {
	for k, want := range map[string]string{"": "", "sk_live_51Habcdefghij1234": "sk_live_…1234", "whsec_abcdefghijklmn9876": "whsec_…9876", "rk_test_x": "••••••••"} {
		if got := maskKey(k); got != want {
			t.Errorf("maskKey(%q) = %q, want %q", k, got, want)
		}
	}
}

// Yearly auto-renew: the pay page offers it (ticked; ?auto=0 from the join
// form unticks it), the box starts a Stripe subscription, its first payment
// marks the member paid and keeps the subscription, the next year's charge
// comes by webhook and adds a year, the Renewal reminder skips them, and
// turning it off (the member, or deleting them) cancels it in Stripe.
func TestStripeAutoRenew(t *testing.T) {
	a, h, admin := testApp(t)
	f := newFakeStripe(t, a)
	year := a.cfg.ThisYear()
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, year)
	code := payCode(a.store, m.ID)

	page := do(t, h, nil, "GET", "/pay/"+code, "", nil).Body.String()
	if !strings.Contains(page, `name="auto_renew" value="yes" checked`) {
		t.Error("the pay page should offer auto-renew, ticked")
	}
	if page := do(t, h, nil, "GET", "/pay/"+code+"?from=join&auto=0", "", nil).Body.String(); strings.Contains(page, `value="yes" checked`) {
		t.Error("unticked on the join form, unticked here")
	}
	if page := do(t, h, nil, "GET", "/join", "", nil).Body.String(); !strings.Contains(page, `name="auto_renew"`) {
		t.Error("the join form should offer auto-renew")
	}

	ct, body := form(url.Values{"auto_renew": {"yes"}})
	do(t, h, nil, "POST", "/pay/"+code, ct, body)
	started := f.started[len(f.started)-1]
	if started.Get("mode") != "subscription" || started.Get("line_items[0][price_data][recurring][interval]") != "year" ||
		started.Get("subscription_data[metadata][member]") != strconv.Itoa(m.ID) || started.Has("submit_type") || started.Has("payment_intent_data[description]") {
		t.Fatalf("a yearly subscription: %v", started)
	}
	id := fmt.Sprintf("cs_test_%d", len(f.started))
	f.pay(id)
	do(t, h, nil, "GET", "/pay/"+code+"?session="+id, "", nil)
	m, _ = a.store.MemberByID(m.ID)
	if !m.Paid() || m.StripeSub != "sub_"+id {
		t.Fatalf("paid, with the subscription kept: %+v", m)
	}
	pays := a.store.StripePayments()
	if len(pays) != 1 || pays[0].Fee != 132 || !pays[0].FeeSure || pays[0].Intent != "pi_"+id {
		t.Errorf("the first payment, fee from its invoice: %+v", pays)
	}
	if page := do(t, h, nil, "GET", "/pay/"+code, "", nil).Body.String(); !strings.Contains(page, "Automatically each year") || strings.Contains(page, "Renew now") {
		t.Error("paid and renewing by itself: no Renew now")
	}
	if page := do(t, h, nil, "GET", "/membership?t="+m.Token, "", nil).Body.String(); !strings.Contains(page, "Turn off auto-renew") {
		t.Error("the member page should offer turning it off")
	}
	for _, au := range a.store.Automations() {
		if au.Trigger == "expiring" {
			if _, _, ok := a.autoDue(au, m); ok {
				t.Error("the Renewal reminder should skip auto-renew members")
			}
		}
	}

	// A year on: Stripe charges again and says so by webhook.
	expire := m.DuesExpire()
	f.mu.Lock()
	f.invoices["in_2"] = fmt.Sprintf(`{"id":"in_2","billing_reason":"subscription_cycle","subscription":"sub_%s","paid":true,"amount_paid":3500,
		"currency":"usd","customer_email":"pat@example.com","livemode":false,"payment_intent":"pi_2","subscription_details":{"metadata":{"member":"%d","kind":"dues"}},
		"charge":{"balance_transaction":{"fee":132}}}`, id, m.ID)
	f.mu.Unlock()
	ev := `{"type":"invoice.paid","data":{"object":{"object":"invoice","id":"in_2","subscription":"sub_` + id + `"}}}`
	for range 2 { // Stripe may send it twice
		if w := webhook(t, h, ev, signStripe(ev, "whsec_test", time.Now())); w.Code != http.StatusOK {
			t.Fatalf("webhook: %d %s", w.Code, w.Body)
		}
	}
	m, _ = a.store.MemberByID(m.ID)
	if pays := a.store.StripePayments(); len(pays) != 2 || !pays[0].Auto || !m.DuesExpire().After(expire) {
		t.Errorf("the yearly charge should add a year, once: %+v, %v → %v", pays, expire, m.DuesExpire())
	}
	if page := do(t, h, admin, "GET", "/admin/members/"+strconv.Itoa(m.ID), "", nil).Body.String(); !strings.Contains(page, "Auto-renew") || !strings.Contains(page, "auto-renew") {
		t.Error("the admin member page should show auto-renew")
	}

	// The member turns it off.
	ct, body = form(url.Values{"t": {m.Token}})
	do(t, h, nil, "POST", "/membership/autorenew", ct, body)
	m, _ = a.store.MemberByID(m.ID)
	if m.StripeSub != "" || len(f.cancelled) != 1 || f.cancelled[0] != "sub_"+id || !m.Paid() {
		t.Errorf("cancelled in Stripe, still paid: %+v %v", m, f.cancelled)
	}

	// Stripe ending one (cancelled in its dashboard) clears it too.
	a.store.SetStripeSub(m.ID, "sub_other")
	ev = `{"type":"customer.subscription.deleted","data":{"object":{"object":"subscription","id":"sub_other","metadata":{"kind":"dues","member":"1"}}}}`
	webhook(t, h, ev, signStripe(ev, "whsec_test", time.Now()))
	if m, _ = a.store.MemberByID(m.ID); m.StripeSub != "" {
		t.Error("Stripe ending it should clear it")
	}

	// Deleting a member cancels theirs.
	a.store.SetStripeSub(m.ID, "sub_gone")
	f.addSub("sub_gone", m.ID)
	do(t, h, admin, "POST", "/admin/members/"+strconv.Itoa(m.ID)+"/delete", "", nil)
	if !slices.Contains(f.cancelled, "sub_gone") {
		t.Errorf("deleting a member should cancel their auto-renew: %v", f.cancelled)
	}

	// Switched off on Payments: no box, and a one-off payment.
	a.store.SetAutoRenewOff(true)
	m2, _, _ := a.store.Join(memberDetails{Name: "Sam Spoke", Email: "sam@example.com", Plan: "individual"}, year)
	if page := do(t, h, nil, "GET", "/pay/"+payCode(a.store, m2.ID), "", nil).Body.String(); strings.Contains(page, "auto_renew") {
		t.Error("auto-renew off: not offered")
	}
	ct, body = form(url.Values{"auto_renew": {"yes"}})
	do(t, h, nil, "POST", "/pay/"+payCode(a.store, m2.ID), ct, body)
	if got := f.started[len(f.started)-1].Get("mode"); got != "payment" {
		t.Errorf("auto-renew off: a one-off payment, got %q", got)
	}
}

// A yearly charge's event in Stripe's newer format (2025-03-31.basil on):
// the subscription sits under parent.subscription_details, not at the top.
// It still adds a year: the invoice is read from Stripe either way.
func TestStripeAutoRenewNewEventFormat(t *testing.T) {
	a, h, _ := testApp(t)
	f := newFakeStripe(t, a)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	a.store.Pay(m.ID, false)
	a.store.SetStripeSub(m.ID, "sub_1")
	m, _ = a.store.MemberByID(m.ID)
	expire := m.DuesExpire()
	f.invoices["in_new"] = fmt.Sprintf(`{"id":"in_new","billing_reason":"subscription_cycle","subscription":"sub_1","paid":true,"amount_paid":3500,
		"currency":"usd","livemode":false,"subscription_details":{"metadata":{"member":"%d","kind":"dues"}}}`, m.ID)
	ev := `{"type":"invoice.paid","data":{"object":{"object":"invoice","id":"in_new",
		"parent":{"type":"subscription_details","subscription_details":{"subscription":"sub_1","metadata":{"kind":"dues"}}}}}}`
	if w := webhook(t, h, ev, signStripe(ev, "whsec_test", time.Now())); w.Code != http.StatusOK {
		t.Fatalf("webhook: %d %s", w.Code, w.Body)
	}
	m, _ = a.store.MemberByID(m.ID)
	if pays := a.store.StripePayments(); len(pays) != 1 || !pays[0].Auto || !m.DuesExpire().After(expire) {
		t.Errorf("the yearly charge should add a year: %+v, %v → %v", pays, expire, m.DuesExpire())
	}
	// An invoice that isn't a subscription's yearly dues adds nothing.
	f.invoices["in_other"] = `{"id":"in_other","billing_reason":"manual","paid":true,"amount_paid":900,"currency":"usd"}`
	ev = `{"type":"invoice.paid","data":{"object":{"object":"invoice","id":"in_other"}}}`
	if w := webhook(t, h, ev, signStripe(ev, "whsec_test", time.Now())); w.Code != http.StatusOK || len(a.store.StripePayments()) != 1 {
		t.Errorf("another invoice: %d, %d payments", w.Code, len(a.store.StripePayments()))
	}
}

// Deleting a member whose yearly charge Stripe won't stop keeps them, with
// the subscription, so it can be tried again; so does having no key.
func TestStripeDeleteKeepsUncancelled(t *testing.T) {
	a, h, admin := testApp(t)
	f := newFakeStripe(t, a)
	year := a.cfg.ThisYear()
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, year)
	m2, _, _ := a.store.Join(memberDetails{Name: "Sam Spoke", Email: "sam@example.com", Plan: "individual"}, year)
	a.store.SetStripeSub(m.ID, "sub_stuck")
	f.addSub("sub_stuck", m.ID)
	f.cantStop = "sub_stuck"

	do(t, h, admin, "POST", "/admin/members/"+strconv.Itoa(m.ID)+"/delete", "", nil)
	if got, ok := a.store.MemberByID(m.ID); !ok || got.StripeSub != "sub_stuck" {
		t.Fatalf("kept, with the subscription: %v %+v", ok, got)
	}

	ct, body := form(url.Values{"id": {strconv.Itoa(m.ID), strconv.Itoa(m2.ID)}})
	w := do(t, h, admin, "POST", "/admin/members/delete", ct, body)
	if got, ok := a.store.MemberByID(m.ID); !ok || got.StripeSub != "sub_stuck" {
		t.Errorf("bulk delete should keep them too: %v %+v", ok, got)
	}
	if _, ok := a.store.MemberByID(m2.ID); ok {
		t.Error("the others are still deleted")
	}
	if loc := w.Header().Get("Location"); !strings.Contains(loc, "err=autorenew-kept") {
		t.Errorf("the list should say who was kept: %q", loc)
	}

	a.cfg.StripeSecretKey = ""
	f.cantStop = ""
	m, _ = a.store.MemberByID(m.ID)
	if _, err := a.stopAutoRenew(m.ID); err == nil {
		t.Error("no key: it can't be cancelled, so it isn't forgotten")
	}
	if got, _ := a.store.MemberByID(m.ID); got.StripeSub != "sub_stuck" {
		t.Errorf("no key: the subscription is kept, got %q", got.StripeSub)
	}
}

// A payment whose save fails isn't acknowledged: the webhook answers 500,
// and Stripe's next try saves it and runs what follows a payment, once.
func TestStripePaymentSaveFails(t *testing.T) {
	a, h, _ := testApp(t)
	f := newFakeStripe(t, a)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	do(t, h, nil, "POST", "/pay/"+payCode(a.store, m.ID), "application/x-www-form-urlencoded", nil)
	f.pay("cs_test_1")
	ev := `{"type":"checkout.session.completed","data":{"object":{"object":"checkout.session","id":"cs_test_1","metadata":{"kind":"dues"}}}}`

	block := a.store.path + ".tmp" // a folder where save writes its temp file
	if err := os.Mkdir(block, 0o755); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if w := webhook(t, h, ev, signStripe(ev, "whsec_test", time.Now())); w.Code != http.StatusInternalServerError {
			t.Fatalf("an unsaved payment should be tried again: %d", w.Code)
		}
	}
	if b, _ := os.ReadFile(a.store.path); strings.Contains(string(b), `"via": "webhook"`) {
		t.Fatal("it can't be on disk yet")
	}
	os.Remove(block)
	if w := webhook(t, h, ev, signStripe(ev, "whsec_test", time.Now())); w.Code != http.StatusOK {
		t.Fatalf("saved on the next try: %d %s", w.Code, w.Body)
	}
	b, _ := os.ReadFile(a.store.path)
	if !strings.Contains(string(b), `"via": "webhook"`) || strings.Contains(string(b), `"unsaved"`) {
		t.Error("the payment should be on disk, saved")
	}
	got, _ := a.store.MemberByID(m.ID)
	if ps := a.store.StripePayments(); !got.Paid() || len(ps) != 1 || got.PaidYears[len(got.PaidYears)-1] != ps[0].Year {
		t.Errorf("paid once: %+v %+v", got, ps)
	}
}

// Two yearly checkouts for one member: starting the second closes the
// first; if both are paid anyway, the second subscription isn't lost: it's
// cancelled at once, or kept with the first until it can be, and Turn off
// stops both.
func TestStripeTwoSubscriptions(t *testing.T) {
	a, h, _ := testApp(t)
	f := newFakeStripe(t, a)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	code := payCode(a.store, m.ID)
	for range 2 {
		ct, body := form(url.Values{"auto_renew": {"yes"}})
		do(t, h, nil, "POST", "/pay/"+code, ct, body)
	}
	if len(f.expired) != 1 || f.expired[0] != "cs_test_1" {
		t.Errorf("the second checkout should close the first: %v", f.expired)
	}

	// Both paid anyway (the first was paid as it closed).
	for _, id := range []string{"cs_test_1", "cs_test_2"} {
		f.pay(id)
		do(t, h, nil, "GET", "/pay/"+code+"?session="+id, "", nil)
	}
	m, _ = a.store.MemberByID(m.ID)
	if m.StripeSub != "sub_cs_test_1" || len(m.ExtraSubs) != 0 || !slices.Contains(f.cancelled, "sub_cs_test_2") {
		t.Errorf("the first kept, the second cancelled: %q %v %v", m.StripeSub, m.ExtraSubs, f.cancelled)
	}
	if pays := a.store.StripePayments(); len(pays) != 2 || !strings.Contains(pays[0].Note, "second auto-renew") {
		t.Errorf("the treasurer should see the second payment: %+v", pays)
	}

	// Stripe won't cancel the second: both are kept, and Turn off tries both.
	f.cantStop = "sub_cs_test_4"
	m, _, _ = a.store.Join(memberDetails{Name: "Sam Spoke", Email: "sam@example.com", Plan: "individual"}, a.cfg.ThisYear())
	code = payCode(a.store, m.ID)
	for range 2 {
		ct, body := form(url.Values{"auto_renew": {"yes"}})
		do(t, h, nil, "POST", "/pay/"+code, ct, body)
	}
	for _, id := range []string{"cs_test_3", "cs_test_4"} {
		f.pay(id)
		do(t, h, nil, "GET", "/pay/"+code+"?session="+id, "", nil)
	}
	m, _ = a.store.MemberByID(m.ID)
	if m.StripeSub != "sub_cs_test_3" || !slices.Equal(m.ExtraSubs, []string{"sub_cs_test_4"}) {
		t.Fatalf("both kept: %q %v", m.StripeSub, m.ExtraSubs)
	}
	ct, body := form(url.Values{"t": {m.Token}})
	do(t, h, nil, "POST", "/membership/autorenew", ct, body)
	m, _ = a.store.MemberByID(m.ID)
	if m.StripeSub != "sub_cs_test_4" || len(m.ExtraSubs) != 0 || !slices.Contains(f.cancelled, "sub_cs_test_3") {
		t.Errorf("the one Stripe wouldn't cancel should still show as auto-renew: %q %v", m.StripeSub, m.ExtraSubs)
	}
	f.cantStop = ""
	ct, body = form(url.Values{"t": {m.Token}})
	do(t, h, nil, "POST", "/membership/autorenew", ct, body)
	if m, _ = a.store.MemberByID(m.ID); m.StripeSub != "" {
		t.Errorf("both off now: %q", m.StripeSub)
	}
}

// A card payment not in dollars: the webhook answers 200 (Stripe would
// otherwise send it for days) and keeps it once for the treasurer.
func TestStripeWebhookNotDollars(t *testing.T) {
	a, h, _ := testApp(t)
	f := newFakeStripe(t, a)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	do(t, h, nil, "POST", "/pay/"+payCode(a.store, m.ID), "application/x-www-form-urlencoded", nil)
	f.pay("cs_test_1")
	f.mu.Lock()
	f.currency = "eur"
	f.mu.Unlock()
	body := `{"type":"checkout.session.completed","data":{"object":{"object":"checkout.session","id":"cs_test_1","metadata":{"kind":"dues"}}}}`
	for range 2 {
		if w := webhook(t, h, body, signStripe(body, "whsec_test", time.Now())); w.Code != 200 {
			t.Fatalf("webhook: %d", w.Code)
		}
	}
	got, _ := a.store.MemberByID(m.ID)
	if ps := a.store.StripePayments(); got.Paid() || len(ps) != 1 || ps[0].Currency != "EUR" || ps[0].Cents != 0 {
		t.Errorf("kept once for review, not paid: %v %+v", got.Paid(), ps)
	}
}

func TestDuesSettlementMatchesCheckout(t *testing.T) {
	for _, tc := range []struct {
		plan, currency string
		cents          int64
	}{{"family", "usd", 3500}, {"individual", "usd", 500}, {"individual", "eur", 3500}} {
		a, _, _ := testApp(t)
		m, _, _ := a.store.Join(memberDetails{Name: "Pat", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
		if err := a.store.RecordCheckout(StripeCheckout{Session: "cs_review", Member: m.ID, Cents: 3500}); err != nil {
			t.Fatal(err)
		}
		if err := a.store.UpdateMember(m.ID, memberDetails{Name: m.Name, Email: m.Email, Plan: tc.plan}, true); err != nil {
			t.Fatal(err)
		}
		s := stripeSession{ID: "cs_review", AmountTotal: tc.cents, Currency: tc.currency, PaymentStatus: "paid", Metadata: map[string]string{"plan": "individual"}}
		for i := 0; i < 2; i++ {
			a.recordStripe(s, m.ID, "webhook")
		}
		if got, _ := a.store.MemberByID(m.ID); got.Paid() {
			t.Errorf("mismatched receipt credited: %+v", tc)
		}
		// Every one is kept once, for review; one not in dollars at 0 cents,
		// so the books' dollar total stays right.
		rows := a.store.StripePayments()
		if len(rows) != 1 || rows[0].Year != 0 || rows[0].Note == "" {
			t.Fatalf("missing one review record: %+v %+v", tc, rows)
		}
		if tc.currency == "eur" && (rows[0].Cents != 0 || rows[0].Currency != "EUR" || !strings.Contains(rows[0].Note, "35.00 EUR")) {
			t.Errorf("a euro payment: %+v", rows[0])
		}
		if _, ok := a.store.refundTarget("cs_review"); tc.currency == "eur" && ok {
			t.Error("a payment not in dollars is refunded in Stripe, not here")
		}
	}
}

// A member who started a family checkout and moved to individual before
// paying has paid more than they owe now: marked paid, no review.
func TestDuesPaidForDearerPlan(t *testing.T) {
	a, _, _ := testApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat", Email: "pat@example.com", Plan: "family"}, a.cfg.ThisYear())
	cents := int64(a.cfg.Dues("family")) * 100
	if err := a.store.RecordCheckout(StripeCheckout{Session: "cs_family", Member: m.ID, Plan: "family", Cents: cents}); err != nil {
		t.Fatal(err)
	}
	if err := a.store.UpdateMember(m.ID, memberDetails{Name: m.Name, Email: m.Email, Plan: "individual"}, true); err != nil {
		t.Fatal(err)
	}
	s := stripeSession{ID: "cs_family", AmountTotal: cents, Currency: "usd", PaymentStatus: "paid", Metadata: map[string]string{"plan": "family"}}
	if err := a.recordStripe(s, m.ID, "webhook"); err != nil {
		t.Fatal(err)
	}
	if got, _ := a.store.MemberByID(m.ID); !got.Paid() {
		t.Error("paid enough for their plan, not marked paid")
	}
	if rows := a.store.StripePayments(); len(rows) != 1 || rows[0].Plan != "individual" || rows[0].Note != "Paid as family" {
		t.Errorf("payment: %+v", rows)
	}
}
