package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Paying for a kit order by card. While Stripe is set up (the same keys as
// dues, stripe.go), the store's checkout (/kit/checkout) has Pay by card: the
// member pays the card fee on top, so the club gets the order's total. The
// order is marked paid when Stripe says so, by the webhook or the way back to
// the checkout,
// whichever comes first; Mark paid on Club kit still works for cash.

// KitCard is a card payment for a kit order.
type KitCard struct {
	Refund  CardRefund `json:"refund,omitzero"`
	Session string     `json:"session"`            // the Checkout session, cs_…
	Cents   int64      `json:"cents"`              // what the member paid, card fee and all
	Fee     int64      `json:"fee"`                // what Stripe kept
	FeeSure bool       `json:"fee_sure,omitempty"` // from Stripe; otherwise worked out at its standard rate
	Intent  string     `json:"intent,omitempty"`   // the payment, pi_…
	At      time.Time  `json:"at"`
	Mode    string     `json:"mode,omitempty"` // "test" for Stripe test keys
	Note    string     `json:"note,omitempty"` // anything odd about it
	// Currency is set for a payment that wasn't in dollars ("EUR"): kept
	// for review, nothing toward the order, its amount in Note.
	Currency string `json:"currency,omitempty"`
	// Credit is how much of the order's total it pays, the card fee aside:
	// what was due when the checkout started.
	Credit int64 `json:"credit,omitempty"`
	// Unsaved: kept in memory but its save failed, so Stripe was told to
	// try again (PayKitOrder).
	Unsaved bool `json:"unsaved,omitempty"`
}

// CardPaid is what card payments have paid toward the order's total.
func (o KitOrder) CardPaid() int64 {
	var t int64
	for _, c := range o.Cards {
		if !c.Refund.Completed() {
			t += c.Credit
		}
	}
	return t
}

// CardCents is what the member paid by card, card fees and all; CardFees
// what Stripe kept of it.
func (o KitOrder) CardCents() (in, fees int64) {
	for _, c := range o.Cards {
		if !c.Refund.Completed() {
			in += c.Cents
		}
		fees += c.Fee
	}
	return in, fees
}

// Due is what's left to pay of the total.
func (o KitOrder) Due() int64 { return max(0, o.Total()-o.CardPaid()) }

// kitCredit is how much of an order a card payment of cents pays when the
// checkout didn't say: the most whose total with its card fee fits.
func kitCredit(cents int64) int64 {
	t := cents - stripeFeeGuess(cents)
	for t > 0 && t+kitCardFee(t) > cents {
		t--
	}
	return max(0, t)
}

// kitCardFee is what's added to a kit order paid by card, so that after
// Stripe's 2.9% + 30¢ the club still gets total.
func kitCardFee(total int64) int64 {
	if total <= 0 {
		return 0
	}
	charge := ((total+30)*1000 + 970) / 971 // rounded up
	for stripeFeeGuess(charge) > charge-total {
		charge++
	}
	return charge - total
}

// CardFee is the card fee on what's left to pay.
func (o KitOrder) CardFee() int64 { return kitCardFee(o.Due()) }

// CardTotal is what's left to pay, by card.
func (o KitOrder) CardTotal() int64 { return o.Due() + o.CardFee() }

// kitCardOn reports whether kit orders are paid by card.
func (a *App) kitCardOn() bool { return a.payCfg().Stripe() }

// kitPay starts a card payment for the member's order.
func (a *App) kitPay(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	r.ParseForm()
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	t := r.PostFormValue("t")
	v := a.kitViewFor(r, t)
	v.View = "checkout"
	if id := r.PostFormValue("order"); id != "" {
		v.Order = v.Orders.byID(id)
	}
	switch {
	case v.Test:
		a.renderKit(w, http.StatusOK, v)
		return
	case v.Member == nil:
		v.Message = "That link doesn’t work any more. Open the newest kit email, or get a new link from My Membership."
		a.renderKit(w, http.StatusBadRequest, v)
		return
	case !v.CanCheckout() || !a.kitCardOn() || v.Order.Due() <= 0:
		http.Redirect(w, r, v.U("/kit/cart"), http.StatusSeeOther)
		return
	}
	if !a.limit.Allow("kitpay:"+clientIP(r), 20, time.Hour) {
		v.Message = "Too many tries from your connection. Wait a bit and try again."
		a.renderKit(w, http.StatusTooManyRequests, v)
		return
	}
	o, m := *v.Order, *v.Member
	back := a.cfg.SiteURL + "/kit/checkout?t=" + url.QueryEscape(t) + "&order=" + strconv.Itoa(o.ID)
	f := url.Values{
		"mode":                                   {"payment"},
		"success_url":                            {back + "&session={CHECKOUT_SESSION_ID}"},
		"cancel_url":                             {back},
		"client_reference_id":                    {strconv.Itoa(m.ID)},
		"metadata[member]":                       {strconv.Itoa(m.ID)},
		"metadata[kind]":                         {"kit"},
		"metadata[order]":                        {strconv.Itoa(o.ID)},
		"metadata[credit]":                       {strconv.FormatInt(o.Due(), 10)},
		"submit_type":                            {"pay"},
		"line_items[0][quantity]":                {"1"},
		"line_items[0][price_data][currency]":    {"usd"},
		"line_items[0][price_data][unit_amount]": {strconv.FormatInt(o.Due(), 10)},
		"line_items[0][price_data][product_data][name]":        {or(v.Shop.Name, "PaxVelo club kit")},
		"line_items[0][price_data][product_data][description]": {clip(o.Summary(), 500)},
		"line_items[1][quantity]":                              {"1"},
		"line_items[1][price_data][currency]":                  {"usd"},
		"line_items[1][price_data][unit_amount]":               {strconv.FormatInt(o.CardFee(), 10)},
		"line_items[1][price_data][product_data][name]":        {"Card fee"},
		"payment_intent_data[description]":                     {"PaxVelo club kit order"},
		"payment_intent_data[metadata][member]":                {strconv.Itoa(m.ID)},
		"payment_intent_data[metadata][order]":                 {strconv.Itoa(o.ID)},
	}
	if m.Email != "" {
		f.Set("customer_email", m.Email)
	}
	var s stripeSession
	if err := a.stripe("POST", "/v1/checkout/sessions", f, &s); err != nil || s.URL == "" {
		log.Printf("stripe: starting a kit payment for order %d: %v", o.ID, err)
		v.Message = "Card payments aren’t working right now. Try again in a few minutes."
		a.renderKit(w, http.StatusBadGateway, v)
		return
	}
	http.Redirect(w, r, s.URL, http.StatusSeeOther)
}

// checkKitSession asks Stripe about a kit payment and, if it's paid, marks
// the order paid (once). want is the member it should be for, or 0 for any
// (the webhook). It reports whether the payment is in.
func (a *App) checkKitSession(id string, want int) (bool, error) {
	if !strings.HasPrefix(id, "cs_") || len(id) > 255 || strings.ContainsAny(id, "/?#&") {
		return false, errors.New("not a Checkout session id")
	}
	var s stripeSession
	q := url.Values{"expand[]": {"payment_intent.latest_charge.balance_transaction"}}
	if err := a.stripe("GET", "/v1/checkout/sessions/"+id+"?"+q.Encode(), nil, &s); err != nil {
		if err2 := a.stripe("GET", "/v1/checkout/sessions/"+id, nil, &s); err2 != nil {
			return false, err
		}
	}
	member, _ := strconv.Atoi(s.Metadata["member"])
	order, _ := strconv.Atoi(s.Metadata["order"])
	if s.ID != id || s.Metadata["kind"] != "kit" || member == 0 || order == 0 || (want != 0 && member != want) {
		return false, fmt.Errorf("session %s isn't a kit payment for member %d", id, want)
	}
	if s.PaymentStatus != "paid" {
		return false, nil
	}
	intent, fee, sure := s.payment()
	if !sure {
		fee = stripeFeeGuess(s.AmountTotal)
	}
	c := KitCard{Session: s.ID, Cents: s.AmountTotal, Fee: fee, FeeSure: sure, Intent: intent, Credit: kitCredit(s.AmountTotal)}
	if n, err := strconv.ParseInt(s.Metadata["credit"], 10, 64); err == nil && n > 0 && n+kitCardFee(n) <= s.AmountTotal {
		c.Credit = n
	}
	if !s.Livemode {
		c.Mode = "test"
	}
	if !strings.EqualFold(s.Currency, "usd") {
		cur := strings.ToUpper(or(s.Currency, "?"))
		c = KitCard{Session: s.ID, Intent: intent, Mode: c.Mode, Currency: cur, Note: "Paid " + moneyInput(s.AmountTotal) + " " + cur + ": review in Stripe"}
		if _, err := a.store.PayKitOrder(order, member, c, time.Now()); err != nil {
			return false, err
		}
		return false, errPaymentCurrency
	}
	isNew, err := a.store.PayKitOrder(order, member, c, time.Now())
	if err != nil {
		return false, err
	}
	if isNew {
		log.Printf("stripe: %s paid $%s for kit order %d", s.ID, moneyInput(s.AmountTotal), order)
	}
	a.sendKitReceipt(order) // once it's paid in full
	return true, nil
}

// PayKitOrder adds a card payment to a kit order, once per payment, and
// marks the order paid once its card payments cover the total. It reports
// whether the payment is new. One whose save failed stays in memory marked
// Unsaved; Stripe sends it again, and then it's saved.
func (s *Store) PayKitOrder(id, member int, c KitCard, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.d.Kit.Orders {
		if o.ID != id {
			continue
		}
		if o.Member != member {
			return false, errNotFound
		}
		if i := slices.IndexFunc(o.Cards, func(k KitCard) bool { return k.Session == c.Session }); i >= 0 {
			if !o.Cards[i].Unsaved {
				return false, nil
			}
			o.Cards[i].Unsaved = false
			if err := s.save(); err != nil {
				o.Cards[i].Unsaved = true
				return false, err
			}
			return true, nil
		}
		c.At = now.UTC()
		if c.Currency != "" { // not dollars: kept for the treasurer, nothing paid toward the order
			o.Cards = append(o.Cards, c)
			if err := s.save(); err != nil {
				o.Cards[len(o.Cards)-1].Unsaved = true
				return false, err
			}
			return true, nil
		}
		if o.Paid() {
			c.Note = strings.TrimSpace(c.Note + " paid twice")
		}
		o.Cards = append(o.Cards, c)
		if !o.Paid() {
			s.kitOff(o) // the thank-you as it stands, kept from now on
			if o.CardPaid() >= o.Total() {
				o.PaidOn = now.In(clubTZ).Format("2006-01-02")
				if over := o.CardPaid() - o.Total(); over > 0 { // pieces taken out while the card page was open
					o.Cards[len(o.Cards)-1].Note = strings.TrimSpace(c.Note + " " + money(over) + " more than the order")
				}
			} else {
				o.Cards[len(o.Cards)-1].Note = strings.TrimSpace(c.Note + " " + money(o.Due()) + " still to pay")
			}
		}
		if err := s.save(); err != nil {
			o.Cards[len(o.Cards)-1].Unsaved = true
			return false, err
		}
		return true, nil
	}
	return false, errNotFound
}

// moveKitCards moves each order's card payment from where it was kept
// before into Cards. Callers hold s.mu.
func (s *Store) moveKitCards() {
	for _, o := range s.d.Kit.Orders {
		if o.OldCard != nil {
			c := *o.OldCard
			if c.Credit == 0 {
				c.Credit = kitCredit(c.Cents)
				if o.Paid() {
					c.Credit = max(c.Credit, o.Total()) // it paid the order then
				}
			}
			o.Cards, o.OldCard = append([]KitCard{c}, o.Cards...), nil
		}
	}
}
