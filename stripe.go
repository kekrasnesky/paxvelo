package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Dues paid by card through Stripe Checkout. With STRIPE_SECRET_KEY and
// STRIPE_WEBHOOK_SECRET set, every Pay button and email pay link goes to
// /pay/<code> instead of PayPal. That page sends the member on to Stripe's
// own payment page (card numbers never reach the site), and when Stripe says
// the payment went through, the member is marked paid with no admin needed:
// the same as Mark paid, welcome email and household links included.
//
// Stripe tells the site two ways, and either one is enough: it calls
// /stripe/webhook, signed with the webhook secret, and the member's browser
// comes back to /pay/<code>?session=…, which asks Stripe about that payment.
// Each payment (a Checkout session) counts once however often it's heard of.
//
// No Stripe library: the API is form posts over HTTPS, and the webhook
// signature is an HMAC.

// StripePayment is one dues payment made through Stripe.
type StripePayment struct {
	ExactPaidOn bool `json:"exact_paid_on,omitempty"` // PaidOn uses the payment timestamp.

	Refund  CardRefund `json:"refund,omitzero"`
	Session string     `json:"session"` // the Checkout session, cs_…
	Member  int        `json:"member"`
	Name    string     `json:"name"`
	Year    int        `json:"year"` // the membership year it paid for (dues.go)
	Cents   int64      `json:"cents"`
	Fee     int64      `json:"fee"`                // what Stripe kept
	FeeSure bool       `json:"fee_sure,omitempty"` // from Stripe; otherwise worked out at its standard rate
	At      time.Time  `json:"at"`                 // when it was recorded
	Intent  string     `json:"intent,omitempty"`   // the payment, pi_…, to find it in Stripe's dashboard
	Email   string     `json:"email,omitempty"`    // what they typed at Stripe
	Renewed bool       `json:"renewed,omitempty"`  // paid up already: it added a year
	Plan    string     `json:"plan,omitempty"`     // their plan when they paid
	Via     string     `json:"via,omitempty"`      // "webhook" or "return", whichever was first
	Mode    string     `json:"mode,omitempty"`     // "test" for Stripe test keys
	Note    string     `json:"note,omitempty"`     // anything odd about it
	// Currency is set for a payment that wasn't in dollars ("EUR"): it's
	// kept for review at 0 cents, its amount in Note.
	Currency string `json:"currency,omitempty"`
	Sub      string `json:"sub,omitempty"`  // the yearly subscription it's part of (stripesub.go)
	Auto     bool   `json:"auto,omitempty"` // a yearly charge the subscription made by itself
	// Started is when its checkout was started (Stripe's created), for
	// RecordStripe: a yearly one started before auto-renew was turned off
	// doesn't turn it back on. Not kept.
	Started time.Time `json:"-"`
	// Unsaved: kept in memory but its save failed, so Stripe was told to try
	// again and what follows a payment hasn't run yet (RecordStripe).
	Unsaved bool `json:"unsaved,omitempty"`
}

// StripeCheckout is a card payment someone started: they pressed Pay and
// went to Stripe. Paid once Stripe says so; the rest are payments left
// unfinished, for admins and the Finish paying email.
type StripeCheckout struct {
	Plan    string    `json:"plan,omitempty"`
	Session string    `json:"session"`
	Member  int       `json:"member"`
	Cents   int64     `json:"cents"`
	Started time.Time `json:"started"`
	From    string    `json:"from,omitempty"` // "join" (the join form) or "pay" (a pay link)
	Mode    string    `json:"mode,omitempty"` // "subscription" (yearly) or "payment"; older records: not known
	Paid    bool      `json:"paid,omitempty"`
}

// checkoutKeep is how long started payments are kept.
const checkoutKeep = 180 * 24 * time.Hour

// stripeFeeGuess is Stripe's standard US card rate, 2.9% + 30¢, for a payment
// whose fee Stripe didn't say.
func stripeFeeGuess(cents int64) int64 { return (cents*29+500)/1000 + 30 }

// Stripe is on when both keys are set.
func (c Config) Stripe() bool { return c.StripeSecretKey != "" && c.StripeWebhookSecret != "" }

// ---- Pay links ----

// payKey signs pay links. A pay link only lets someone pay a member's dues,
// so it never runs out and can be forwarded; it opens nothing else.
func payKey(store *Store) []byte {
	k := sha256.Sum256([]byte("pay\x00" + store.Secret()))
	return k[:]
}

// payCode is "member.signature".
func payCode(store *Store, id int) string {
	v := strconv.Itoa(id)
	return v + "." + sign(payKey(store), v)[:24]
}

// readPayCode checks a pay code and returns its member's id.
func readPayCode(store *Store, code string) (int, bool) {
	v, sig, ok := strings.Cut(code, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(sign(payKey(store), v)[:24])) {
		return 0, false
	}
	id, err := strconv.Atoi(v)
	return id, err == nil && id > 0
}

// payWays is how members can pay a plan's dues now: by card (the Stripe
// keys set) and the plan's PayPal link (PAYPAL_*_URL set), less whichever
// Treasurer → Payments switched off. Switching one off only counts while
// the other works, so there's always a way to pay if either is set up.
func payWays(cfg Config, store *Store, plan string) (card bool, paypal string) {
	cfg = payCfg(cfg, store)
	card, paypal = cfg.Stripe(), cfg.PayLink(plan)
	switch store.PayWith() {
	case "card":
		if card {
			paypal = ""
		}
	case "paypal":
		if paypal != "" {
			card = false
		}
	}
	return card, paypal
}

// cardOn reports whether members pay dues by card now (any plan).
func (a *App) cardOn() bool {
	c1, _ := payWays(a.cfg, a.store, "individual")
	c2, _ := payWays(a.cfg, a.store, "family")
	return c1 || c2
}

// cardOnly reports whether every plan's dues are paid by card and none by
// PayPal: a joiner's payment then marks them paid, so Home and the app stop
// asking admins to press Mark paid (it stays on Members for cash and checks).
func (a *App) cardOnly() bool {
	for _, plan := range []string{"individual", "family"} {
		if card, paypal := payWays(a.cfg, a.store, plan); !card || paypal != "" {
			return false
		}
	}
	return true
}

// payLink is where a member pays their dues: the site's own pay page while
// card payments are on, otherwise the PayPal link for their plan ("" if
// neither is set up).
func payLink(cfg Config, store *Store, m Member) string {
	card, paypal := payWays(cfg, store, m.Plan)
	if card && m.ID > 0 {
		return cfg.SiteURL + "/pay/" + payCode(store, m.ID)
	}
	return paypal
}

func (a *App) payLink(m Member) string { return payLink(a.cfg, a.store, m) }

// payLabel is the pay button's words.
func (a *App) payLabel(plan string) string {
	if card, _ := payWays(a.cfg, a.store, plan); card {
		return fmt.Sprintf("Pay $%d", a.cfg.Dues(plan))
	}
	return fmt.Sprintf("Pay $%d with PayPal", a.cfg.Dues(plan))
}

// ---- The pay page ----

type payData struct {
	State   string // go (on to Stripe), back (came back without paying), paid, wait (Stripe is still working on it)
	Code    string
	Plan    string // Individual or Family
	Dues    int
	Year    int    // the membership year a payment now pays for, by when it starts
	Through string // paid up through, like June 3, 2027
	Renew   bool   // paid up, but close enough to the end to renew
	// AutoRenew: the page offers "Renew automatically each year" (stripesub.go),
	// ticked unless the join form's box was unticked (?auto=0). Renewing is
	// set when the member already renews automatically.
	AutoRenew, AutoTicked, Renewing bool
	Message                         string
	// PayPal is the plan's PayPal link, offered beside the card while both
	// are set up (empty PAYPAL_*_URL = card only). With it the page waits
	// for them to pick instead of going straight on to Stripe.
	PayPal string
	// Joining: they came from the join form (from=join), so coming back
	// paid is the end of joining.
	Join        bool
	Welcome     bool      // just paid on joining: Welcome to PaxVelo
	First       string    // their first name, on that welcome
	Unconfirmed bool      // their email isn't confirmed yet
	Rides       []RideOcc // rides coming up that suit them, on that welcome
}

// renewWindow is how close to running out paid-up dues can be renewed from
// the pay page.
const renewWindow = 60 * 24 * time.Hour

func (a *App) payView(m Member, code string, join bool) payData {
	d := payData{State: "go", Code: code, Plan: m.PlanName(), Dues: a.cfg.Dues(m.Plan), Join: join}
	_, d.PayPal = payWays(a.cfg, a.store, m.Plan)
	d.Year = m.anniversary(m.nextPaidYear(time.Now())).Year()
	if m.Paid() {
		d.State, d.Through = "paid", m.DuesExpire().Format("January 2, 2006")
		d.Renew = time.Until(m.DuesExpire()) < renewWindow && m.StripeSub == ""
	}
	d.Renewing = m.StripeSub != ""
	d.AutoRenew, d.AutoTicked = a.autoRenewOn() && !d.Renewing, true
	return d
}

func (a *App) renderPay(w http.ResponseWriter, status int, d payData) {
	title := "Pay your dues — " + siteName
	if d.Welcome {
		title = "Welcome — " + siteName
	}
	a.site.render(w, status, "pay", "/pay", title, d)
}

// payPage is the page a pay link opens. Unpaid, it goes straight on to
// Stripe (site.js presses the button); back from Stripe it shows how it went.
func (a *App) payPage(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	id, ok := readPayCode(a.store, code)
	m, found := a.store.MemberByID(id)
	if !ok || !found || !a.payCfg().Stripe() || m.FamilyOf != 0 {
		if found && m.FamilyOf != 0 { // a Family rider's dues are the plan holder's
			if p, ok := a.store.MemberByID(m.FamilyOf); ok && a.payCfg().Stripe() {
				http.Redirect(w, r, "/pay/"+payCode(a.store, p.ID), http.StatusSeeOther)
				return
			}
		}
		a.site.notFound(w, r)
		return
	}
	q := r.URL.Query()
	join := q.Get("from") == "join"
	if card, paypal := payWays(a.cfg, a.store, m.Plan); !card && q.Get("session") == "" {
		// Card payments switched off on Treasurer → Payments: an old link
		// goes on to PayPal. Someone back from Stripe still sees how it went.
		if paypal == "" {
			a.site.notFound(w, r)
			return
		}
		http.Redirect(w, r, paypal, http.StatusSeeOther)
		return
	}
	if sid := q.Get("session"); sid != "" {
		done, err := a.checkSession(sid, id, "return")
		if err != nil {
			log.Printf("stripe: checking %s on return: %v", sid, err)
		}
		m, _ = a.store.MemberByID(id)
		d := a.payView(m, code, join)
		switch {
		case errors.Is(err, errDuesReview) || errors.Is(err, errPaymentCurrency):
			d.State = "review"
		case err == nil && !done && d.State != "paid":
			d.State = "wait"
		case done && join:
			d.Welcome, d.First, d.Unconfirmed = true, m.FirstName(), m.Unconfirmed
			d.Rides = a.ridesFor(m.Level, 3)
		}
		a.renderPay(w, http.StatusOK, d)
		return
	}
	d := a.payView(m, code, join)
	if d.State == "go" && q.Get("back") != "" {
		d.State = "back"
	}
	d.AutoTicked = q.Get("auto") != "0"
	a.renderPay(w, http.StatusOK, d)
}

// startPay is the Pay button: it starts a Stripe Checkout payment for the
// member's dues and sends them to it.
func (a *App) startPay(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	code := r.PathValue("code")
	id, ok := readPayCode(a.store, code)
	m, found := a.store.MemberByID(id)
	if !ok || !found || !a.payCfg().Stripe() || m.FamilyOf != 0 {
		a.site.notFound(w, r)
		return
	}
	if card, _ := payWays(a.cfg, a.store, m.Plan); !card {
		http.Redirect(w, r, "/pay/"+code, http.StatusSeeOther)
		return
	}
	join := r.FormValue("from") == "join"
	d := a.payView(m, code, join)
	if d.State == "paid" && !(d.Renew && r.FormValue("renew") != "") {
		http.Redirect(w, r, "/pay/"+code, http.StatusSeeOther)
		return
	}
	if !a.limit.Allow("pay:"+clientIP(r), 20, time.Hour) {
		d.State, d.Message = "back", "Too many tries from your connection. Wait a bit and try again."
		a.renderPay(w, http.StatusTooManyRequests, d)
		return
	}
	cents := int64(a.cfg.Dues(m.Plan)) * 100
	back, from := a.cfg.SiteURL+"/pay/"+code, ""
	if join {
		from = "&from=join"
	}
	f := url.Values{
		"mode":                                   {"payment"},
		"success_url":                            {back + "?session={CHECKOUT_SESSION_ID}" + from},
		"cancel_url":                             {back + "?back=1" + from},
		"client_reference_id":                    {strconv.Itoa(m.ID)},
		"metadata[member]":                       {strconv.Itoa(m.ID)},
		"metadata[kind]":                         {"dues"},
		"metadata[plan]":                         {m.Plan},
		"submit_type":                            {"pay"},
		"line_items[0][quantity]":                {"1"},
		"line_items[0][price_data][currency]":    {"usd"},
		"line_items[0][price_data][unit_amount]": {strconv.FormatInt(cents, 10)},
		"line_items[0][price_data][product_data][name]": {fmt.Sprintf("PaxVelo %s membership", m.PlanName())},
		"payment_intent_data[description]":              {fmt.Sprintf("PaxVelo %s dues", strings.ToLower(m.PlanName()))},
		"payment_intent_data[metadata][member]":         {strconv.Itoa(m.ID)},
	}
	if m.Email != "" {
		f.Set("customer_email", m.Email)
	}
	if d.AutoRenew && r.FormValue("auto_renew") != "" {
		subscriptionForm(f, m, cents)
	}
	a.expireOpenCheckouts(m.ID)
	var s stripeSession
	if err := a.stripe("POST", "/v1/checkout/sessions", f, &s); err != nil || s.URL == "" {
		log.Printf("stripe: starting a payment for member %d: %v", m.ID, err)
		d.State, d.Message = "back", "Card payments aren’t working right now. Try again in a few minutes."
		a.renderPay(w, http.StatusBadGateway, d)
		return
	}
	src := "pay"
	if join {
		src = "join"
	}
	a.store.RecordCheckout(StripeCheckout{Session: s.ID, Member: m.ID, Plan: m.Plan, Cents: cents, From: src, Mode: f.Get("mode")})
	http.Redirect(w, r, s.URL, http.StatusSeeOther)
}

// expireOpenCheckouts closes a member's earlier unpaid dues checkouts at
// Stripe before a new one starts, so two tabs can't both be paid (two
// yearly subscriptions). One already paid, or gone, is left as it is.
func (a *App) expireOpenCheckouts(member int) {
	for _, c := range a.store.Checkouts() {
		if c.Member != member || c.Paid || time.Since(c.Started) > 24*time.Hour || !strings.HasPrefix(c.Session, "cs_") {
			continue
		}
		var out struct{}
		if err := a.stripe("POST", "/v1/checkout/sessions/"+url.PathEscape(c.Session)+"/expire", url.Values{}, &out); err != nil {
			log.Printf("stripe: expiring %s for member %d: %v", c.Session, member, err)
		}
	}
}

// ---- Stripe's API ----

// stripeSession is the part of a Checkout session the site reads.
type stripeSession struct {
	ID                string            `json:"id"`
	URL               string            `json:"url"`
	Status            string            `json:"status"`         // open, complete, expired
	PaymentStatus     string            `json:"payment_status"` // paid, unpaid, no_payment_required
	AmountTotal       int64             `json:"amount_total"`
	Currency          string            `json:"currency"`
	ClientReferenceID string            `json:"client_reference_id"`
	Metadata          map[string]string `json:"metadata"`
	Livemode          bool              `json:"livemode"`
	Subscription      string            `json:"subscription"` // a yearly auto-renew (stripesub.go)
	Created           int64             `json:"created"`      // when it was started (Unix)
	CustomerDetails   struct {
		Email string `json:"email"`
	} `json:"customer_details"`
	// The payment: just its id, or (asked for with expand) the payment with
	// its charge and the fee Stripe kept.
	PaymentIntent json.RawMessage `json:"payment_intent"`
	// A subscription's first payment has no payment of its own: its
	// invoice does (asked for with expand: the charge and its fee).
	Invoice json.RawMessage `json:"invoice"`
}

// payment reads the payment's id and, when it was expanded, Stripe's fee.
func (s stripeSession) payment() (id string, fee int64, sure bool) {
	if len(s.PaymentIntent) == 0 || string(s.PaymentIntent) == "null" {
		var in stripeInvoice
		if len(s.Invoice) == 0 || json.Unmarshal(s.Invoice, &in) != nil {
			return "", 0, false
		}
		id, _ = in.PaymentIntent.(string)
		fee, sure = in.fee()
		return id, fee, sure
	}
	if json.Unmarshal(s.PaymentIntent, &id) == nil {
		return id, 0, false
	}
	var pi struct {
		ID           string `json:"id"`
		LatestCharge struct {
			BalanceTransaction *struct {
				Fee int64 `json:"fee"`
			} `json:"balance_transaction"`
		} `json:"latest_charge"`
	}
	if json.Unmarshal(s.PaymentIntent, &pi) != nil {
		return "", 0, false
	}
	if bt := pi.LatestCharge.BalanceTransaction; bt != nil {
		return pi.ID, bt.Fee, true
	}
	return pi.ID, 0, false
}

var stripeHTTP = &http.Client{Timeout: 20 * time.Second}

// stripeError is Stripe answering with an error: its HTTP status and code.
type stripeError struct {
	Method, Path, StatusText string
	Status                   int
	Code, Message            string // e.g. resource_missing
}

func (e *stripeError) Error() string {
	return fmt.Sprintf("stripe %s %s: %s %s", e.Method, e.Path, e.StatusText, e.Message)
}

// stripeMissing reports whether Stripe said the thing asked for doesn't
// exist (404, resource_missing), and nothing less sure.
func stripeMissing(err error) bool {
	var e *stripeError
	return errors.As(err, &e) && e.Status == http.StatusNotFound && e.Code == "resource_missing"
}

// stripe calls Stripe's API with the secret key, reading the answer into out.
func (a *App) stripe(method, path string, form url.Values, out any) error {
	return a.stripeAs(a.payCfg().StripeSecretKey, method, path, form, out)
}

// stripeAs is stripe with a given secret key.
func (a *App) stripeAs(key, method, path string, form url.Values, out any) error {
	return a.stripeRequest(key, method, path, form, out, "")
}

func (a *App) stripeRequest(key, method, path string, form url.Values, out any, idem string) error {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, a.cfg.StripeAPI+path, body)
	if err != nil {
		return err
	}
	if idem != "" {
		req.Header.Set("Idempotency-Key", idem)
	}
	req.SetBasicAuth(key, "")
	req.Header.Set("Stripe-Version", "2024-06-20")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := stripeHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		json.Unmarshal(b, &e)
		return &stripeError{Method: method, Path: path, Status: resp.StatusCode, StatusText: resp.Status, Code: e.Error.Code, Message: e.Error.Message}
	}
	return json.Unmarshal(b, out)
}

// checkSession asks Stripe about a Checkout session and, if it's a paid dues
// payment, records it (once). want is the member it should be for, or 0 for
// any (the webhook). It reports whether the payment is in.
func (a *App) checkSession(id string, want int, via string) (bool, error) {
	if !strings.HasPrefix(id, "cs_") || len(id) > 255 || strings.ContainsAny(id, "/?#&") {
		return false, errors.New("not a Checkout session id")
	}
	var s stripeSession
	q := url.Values{"expand[]": {"payment_intent.latest_charge.balance_transaction", "invoice.charge.balance_transaction"}}
	if err := a.stripe("GET", "/v1/checkout/sessions/"+id+"?"+q.Encode(), nil, &s); err != nil {
		// A key that may not read charges can still read the session; the
		// fee is then worked out.
		if err2 := a.stripe("GET", "/v1/checkout/sessions/"+id, nil, &s); err2 != nil {
			return false, err
		}
	}
	member, _ := strconv.Atoi(s.Metadata["member"])
	if s.ID != id || s.Metadata["kind"] != "dues" || member == 0 || (want != 0 && member != want) {
		return false, fmt.Errorf("session %s isn't a dues payment for member %d", id, want)
	}
	if s.PaymentStatus != "paid" {
		return false, nil
	}
	if err := a.recordStripe(s, member, via); err != nil {
		return false, err
	}
	return true, nil
}

// recordStripe marks the member paid for a Stripe payment, once, then does
// what Mark paid does: the welcome email when it's due, waiver links for
// the other adults on a Family plan, and a note to admins' phones.
func (a *App) recordStripe(s stripeSession, member int, via string) error {
	intent, fee, sure := s.payment()
	if !sure {
		fee = stripeFeeGuess(s.AmountTotal)
	}
	p := StripePayment{Session: s.ID, Member: member, Plan: s.Metadata["plan"], Cents: s.AmountTotal, Fee: fee, FeeSure: sure,
		Intent: intent, Email: s.CustomerDetails.Email, Via: via, Sub: s.Subscription}
	if s.Created > 0 {
		p.Started = time.Unix(s.Created, 0)
	}
	if !s.Livemode {
		p.Mode = "test"
	}
	p.notDollars(s.Currency)
	return a.recordPayment(p)
}

// notDollars keeps a payment that wasn't in dollars for review: no amount
// in the books (it isn't dollars), what was paid in its note.
func (p *StripePayment) notDollars(currency string) {
	if strings.EqualFold(currency, "usd") {
		return
	}
	p.Currency = strings.ToUpper(or(currency, "?"))
	p.Note = "Paid " + moneyInput(p.Cents) + " " + p.Currency + ": review in Stripe"
	p.Cents, p.Fee = 0, 0
}

// recordPayment records a Stripe payment (a Checkout session's, or a
// subscription's yearly charge) once, then does what Mark paid does. An
// error means it isn't safely on disk: the webhook answers 500 so Stripe
// sends it again.
func (a *App) recordPayment(p StripePayment) error {
	m, isNew, err := a.store.RecordStripe(p, a.cfg.Dues)
	if errors.Is(err, errDuesReview) && p.Via == "webhook" {
		log.Printf("stripe: %s: %v", p.Session, err)
		return nil
	}
	if err != nil {
		return fmt.Errorf("recording %s: %w", p.Session, err)
	}
	if !isNew {
		return nil
	}
	log.Printf("stripe: %s paid $%s for member %d (%s)", p.Session, moneyInput(p.Cents), p.Member, m.Name)
	switch {
	case m.RenewStop != nil: // auto-renew is being turned off, or a checkout from before it was turned off was paid
		if _, err := a.stopAutoRenew(p.Member); err != nil {
			log.Printf("stripe: %s paid; auto-renew for member %d not fully off: %v", p.Session, p.Member, err)
		}
	case len(m.ExtraSubs) > 0:
		a.cancelExtraSubs(m) // one yearly charge is enough; the treasurer sees the second payment's note
	}
	a.afterPaid(p.Member)
	a.alertPaid(m, p.Cents)
	if a.mailer != nil {
		a.mailer.Go(func() { a.runAutomations(time.Now()) }) // the receipt now, not in 15 minutes (from 9 am)
	}
	return nil
}

// stripeWebhook is where Stripe says a payment went through.
func (a *App) stripeWebhook(w http.ResponseWriter, r *http.Request) {
	if !a.payCfg().Stripe() {
		http.NotFound(w, r)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 256<<10))
	if err != nil {
		http.Error(w, "unreadable", http.StatusBadRequest)
		return
	}
	if !stripeSigned(body, r.Header.Get("Stripe-Signature"), a.payCfg().StripeWebhookSecret, time.Now()) {
		http.Error(w, "bad signature", http.StatusBadRequest)
		return
	}
	var ev struct {
		Type string `json:"type"`
		Data struct {
			Object struct {
				Object   string            `json:"object"`
				ID       string            `json:"id"`
				Metadata map[string]string `json:"metadata"`
			} `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &ev); err != nil {
		http.Error(w, "bad event", http.StatusBadRequest)
		return
	}
	o := ev.Data.Object
	switch ev.Type {
	case "refund.created", "refund.updated", "refund.failed":
		if o.Object == "refund" && o.Metadata["paxvelo_session"] != "" {
			if err := a.refreshRefund(o.Metadata["paxvelo_session"], o.ID); err != nil {
				http.Error(w, "try again", http.StatusInternalServerError)
				return
			}
		}
	case "invoice.paid": // a yearly auto-renew charge (stripesub.go)
		// Whether it's a subscription's is read from the invoice itself:
		// where the event carries it depends on the endpoint's API version.
		if o.Object != "invoice" {
			break
		}
		if err := a.checkInvoice(o.ID); err != nil {
			log.Printf("stripe: webhook %s: %v", o.ID, err)
			http.Error(w, "try again", http.StatusInternalServerError)
			return
		}
	case "customer.subscription.deleted":
		if o.Object == "subscription" && o.Metadata["kind"] == "dues" {
			a.subEnded(o.ID)
		}
	case "checkout.session.completed", "checkout.session.async_payment_succeeded":
		if o.Object == "checkout.session" && o.Metadata["kind"] == "kit" { // a kit order (kitcard.go)
			if _, err := a.checkKitSession(o.ID, 0); err != nil && !errors.Is(err, errPaymentCurrency) { // not dollars: kept for review
				log.Printf("stripe: webhook %s: %v", o.ID, err)
				http.Error(w, "try again", http.StatusInternalServerError)
				return
			}
			break
		}
		if o.Object != "checkout.session" || o.Metadata["kind"] != "dues" {
			break // not one of ours: Payment Links, invoices…
		}
		// Ask Stripe rather than trust the event, and get the fee with it.
		if _, err := a.checkSession(o.ID, 0, "webhook"); err != nil {
			log.Printf("stripe: webhook %s: %v", o.ID, err)
			http.Error(w, "try again", http.StatusInternalServerError) // Stripe tries again later
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}

// stripeTolerance is how old a webhook's signature may be, against replays.
const stripeTolerance = 5 * time.Minute

// stripeSigned checks a Stripe-Signature header ("t=…,v1=…[,v1=…]"): an
// HMAC-SHA256 of "t.body" with the webhook secret, made within the tolerance.
func stripeSigned(body []byte, header, secret string, now time.Time) bool {
	var ts string
	var sigs []string
	for _, part := range strings.Split(header, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch k {
		case "t":
			ts = v
		case "v1":
			sigs = append(sigs, v)
		}
	}
	n, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || len(sigs) == 0 {
		return false
	}
	if d := now.Sub(time.Unix(n, 0)); d > stripeTolerance || d < -stripeTolerance {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	want := hex.EncodeToString(mac.Sum(nil))
	return slices.ContainsFunc(sigs, func(s string) bool { return hmac.Equal([]byte(s), []byte(want)) })
}

// ---- Store ----

// RecordStripe records a Stripe payment and marks the member paid for the
// next membership year (a year more, if they're paid up), unless that
// payment was recorded before. It reports whether it was new.
//
// A payment whose save failed stays in memory marked Unsaved (taking it back
// out would race other changes); Stripe sends it again, and then it's saved
// and reported new, so what follows a payment runs once it's on disk.
func (s *Store) RecordStripe(p StripePayment, dues func(plan string) int) (Member, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.IndexFunc(s.d.Payments, func(q StripePayment) bool { return q.Session == p.Session }); i >= 0 {
		var review error
		if s.d.Payments[i].Note == errDuesReview.Error() || s.d.Payments[i].Currency != "" {
			review = errDuesReview
		}
		if !s.d.Payments[i].Unsaved {
			return Member{}, false, review
		}
		s.d.Payments[i].Unsaved = false
		if err := s.save(); err != nil {
			s.d.Payments[i].Unsaved = true
			return Member{}, false, err
		}
		if review != nil {
			return Member{}, false, review
		}
		m := s.byID(p.Member)
		if m == nil {
			return Member{}, false, nil
		}
		return *m, true, nil
	}
	m := s.byID(p.Member)
	if m == nil { // deleted since: keep the payment, so the treasurer can see it
		p.Note = strings.TrimSpace(p.Note + " member deleted")
		p.At = time.Now().UTC()
		s.d.Payments = append(s.d.Payments, p)
		return Member{}, false, s.savePayment()
	}
	now := time.Now()
	p.Name, p.At = m.Name, now.UTC()
	started := p.Started
	review := p.Cents <= 0 || p.Currency != ""
	for i, c := range s.d.Checkouts {
		if c.Session == p.Session {
			started = c.Started
			review = review || c.Member != p.Member || c.Cents != p.Cents
			if c.Member == p.Member {
				s.d.Checkouts[i].Paid = true
			}
			if p.Plan == "" {
				p.Plan = c.Plan
			}
		}
	}
	// Paid for another plan than they're on now (changed since checkout, or
	// a yearly charge after an admin changed it): fine if it covers this
	// plan's dues, else the treasurer looks.
	if p.Plan != "" && p.Plan != m.Plan {
		if dues == nil || p.Cents < int64(dues(m.Plan))*100 {
			review = true
		} else {
			p.Note = strings.TrimSpace(p.Note + " Paid as " + p.Plan)
		}
	}
	if review {
		p.Note = or(p.Note, errDuesReview.Error())
		s.d.Payments = append(s.d.Payments, p)
		if err := s.savePayment(); err != nil {
			return Member{}, false, err
		}
		return Member{}, false, errDuesReview
	}
	p.Plan, p.Renewed, p.Year = m.Plan, m.PaidAt(now), m.nextPaidYear(now)
	// A subscription that was stopped, or a yearly checkout started before
	// auto-renew was turned off, doesn't turn it back on (renewstop.go).
	stray := p.Sub != "" && p.Sub != m.StripeSub && !slices.Contains(m.ExtraSubs, p.Sub) &&
		(slices.Contains(m.SubsEnded, p.Sub) || (!m.RenewOffAt.IsZero() && !started.After(m.RenewOffAt)))
	p.ExactPaidOn = true
	s.d.Payments = append(s.d.Payments, p)
	s.setPaid(m, p.Year, true)
	m.PaidOn[p.Year] = p.At
	switch {
	case p.Sub == "" || p.Sub == m.StripeSub:
	case stray:
		s.d.Payments[len(s.d.Payments)-1].Note = strings.TrimSpace(p.Note + " auto-renew was off")
		if !slices.Contains(m.SubsEnded, p.Sub) {
			rs := RenewStop{At: now.UTC()}
			if m.RenewStop != nil {
				rs = *m.RenewStop
			}
			if !slices.ContainsFunc(rs.Left, func(i StopItem) bool { return i.ID == p.Sub }) {
				rs.Left = append(slices.Clone(rs.Left), StopItem{ID: p.Sub, Why: "new"})
			}
			rs.Reason = reasonOf(rs.Left)
			m.RenewStop = &rs
		}
	case m.StripeSub == "":
		m.StripeSub = p.Sub // renews by itself from now on (stripesub.go)
	default: // two checkouts paid as yearly: keep both, so neither is forgotten
		if !slices.Contains(m.ExtraSubs, p.Sub) {
			m.ExtraSubs = append(m.ExtraSubs, p.Sub)
		}
		s.d.Payments[len(s.d.Payments)-1].Note = strings.TrimSpace(p.Note + " second auto-renew")
	}
	return *m, true, s.savePayment()
}

// savePayment saves after a payment was added last, marking it Unsaved when
// that fails. Callers hold s.mu.
func (s *Store) savePayment() error {
	err := s.save()
	if err != nil {
		s.d.Payments[len(s.d.Payments)-1].Unsaved = true
	}
	return err
}

// RecordCheckout keeps a payment someone just started, dropping ones older
// than checkoutKeep.
func (s *Store) RecordCheckout(c StripeCheckout) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	c.Started = now
	keep := s.d.Checkouts[:0:0]
	for _, o := range s.d.Checkouts {
		if now.Sub(o.Started) < checkoutKeep {
			keep = append(keep, o)
		}
	}
	s.d.Checkouts = append(keep, c)
	return s.save()
}

// Checkouts is every payment started in the last checkoutKeep, newest first.
func (s *Store) Checkouts() []StripeCheckout {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(s.d.Checkouts)
	slices.Reverse(out)
	return out
}

// unfinished is when a member last started paying without finishing, or
// zero: their latest checkout, if it wasn't paid and no payment came after.
func unfinished(cs []StripeCheckout, m Member) time.Time {
	var last *StripeCheckout
	for i := range cs {
		if cs[i].Member == m.ID && (last == nil || cs[i].Started.After(last.Started)) {
			last = &cs[i]
		}
	}
	if last == nil || last.Paid || m.lastPaidOn().After(last.Started) {
		return time.Time{}
	}
	return last.Started
}

// Unfinished is when a member last started paying without finishing, or zero.
func (s *Store) Unfinished(m Member) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return unfinished(s.d.Checkouts, m)
}

// StripePayments is every Stripe payment, newest first.
func (s *Store) StripePayments() []StripePayment {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(s.d.Payments)
	slices.Reverse(out)
	return out
}

// stripeFees is the fee Stripe kept on each member's dues, by member and
// membership year, for the treasurer (duesIncome).
func (s *Store) stripeFees() map[int]map[int]int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[int]map[int]int64{}
	for _, p := range s.d.Payments {
		if p.Refund.Completed() {
			continue
		}
		if out[p.Member] == nil {
			out[p.Member] = map[int]int64{}
		}
		out[p.Member][p.Year] += p.Fee
	}
	return out
}

// PayWith is how members pay dues, as picked on Treasurer → Payments:
// "card", "paypal", or "" for both.
func (s *Store) PayWith() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.PayWith
}

// SetPayWith saves it.
func (s *Store) SetPayWith(v string) error {
	if v != "" && v != "card" && v != "paypal" {
		return errors.New("card, paypal or both")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.PayWith = v
	return s.save()
}

var (
	errDuesReview      = errors.New("Review dues amount or plan before marking paid")
	errPaymentCurrency = errors.New("unexpected payment currency, review in Stripe")
)
