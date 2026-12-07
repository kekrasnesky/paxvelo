package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Paying for a kit order by card. While Stripe is set up (the same keys as
// dues, stripe.go), a member's order on /kit has Pay by card: the member
// pays the card fee on top, so the club gets the order's total. The order is
// marked paid when Stripe says so, by the webhook or the way back to /kit,
// whichever comes first; Mark paid on Club kit still works for cash.

// KitCard is a card payment for a kit order.
type KitCard struct {
	Session string    `json:"session"`            // the Checkout session, cs_…
	Cents   int64     `json:"cents"`              // what the member paid, card fee and all
	Fee     int64     `json:"fee"`                // what Stripe kept
	FeeSure bool      `json:"fee_sure,omitempty"` // from Stripe; otherwise worked out at its standard rate
	Intent  string    `json:"intent,omitempty"`   // the payment, pi_…
	At      time.Time `json:"at"`
	Mode    string    `json:"mode,omitempty"` // "test" for Stripe test keys
	Note    string    `json:"note,omitempty"` // anything odd about it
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

// CardFee is the card fee on this order.
func (o KitOrder) CardFee() int64 { return kitCardFee(o.Total()) }

// CardTotal is what the order costs by card.
func (o KitOrder) CardTotal() int64 { return o.Total() + o.CardFee() }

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
	v := a.kitView(t)
	switch {
	case v.Test:
		a.renderKit(w, http.StatusOK, v)
		return
	case v.Member == nil:
		v.Message = "That link doesn’t work any more. Open the newest kit email, or get a new link from My Membership."
		a.renderKit(w, http.StatusBadRequest, v)
		return
	case v.Order == nil || v.Order.Paid() || !a.kitCardOn() || v.Order.Total() <= 0:
		http.Redirect(w, r, "/kit?t="+url.QueryEscape(t)+"#order", http.StatusSeeOther)
		return
	}
	if !a.limit.Allow("kitpay:"+clientIP(r), 20, time.Hour) {
		v.Message = "Too many tries from your connection. Wait a bit and try again."
		a.renderKit(w, http.StatusTooManyRequests, v)
		return
	}
	o, m := *v.Order, *v.Member
	back := a.cfg.SiteURL + "/kit?t=" + url.QueryEscape(t)
	f := url.Values{
		"mode":                                   {"payment"},
		"success_url":                            {back + "&session={CHECKOUT_SESSION_ID}#order"},
		"cancel_url":                             {back + "#order"},
		"client_reference_id":                    {strconv.Itoa(m.ID)},
		"metadata[member]":                       {strconv.Itoa(m.ID)},
		"metadata[kind]":                         {"kit"},
		"metadata[order]":                        {strconv.Itoa(o.ID)},
		"submit_type":                            {"pay"},
		"line_items[0][quantity]":                {"1"},
		"line_items[0][price_data][currency]":    {"usd"},
		"line_items[0][price_data][unit_amount]": {strconv.FormatInt(o.Total(), 10)},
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
	if s.Metadata["kind"] != "kit" || member == 0 || order == 0 || (want != 0 && member != want) {
		return false, fmt.Errorf("session %s isn't a kit payment for member %d", id, want)
	}
	if s.PaymentStatus != "paid" {
		return false, nil
	}
	intent, fee, sure := s.payment()
	if !sure {
		fee = stripeFeeGuess(s.AmountTotal)
	}
	c := KitCard{Session: s.ID, Cents: s.AmountTotal, Fee: fee, FeeSure: sure, Intent: intent}
	if !s.Livemode {
		c.Mode = "test"
	}
	if !strings.EqualFold(s.Currency, "usd") {
		c.Note = "paid in " + strings.ToUpper(s.Currency)
	}
	isNew, err := a.store.PayKitOrder(order, member, c, time.Now())
	if err != nil {
		return false, err
	}
	if isNew {
		log.Printf("stripe: %s paid $%s for kit order %d", s.ID, moneyInput(s.AmountTotal), order)
	}
	return true, nil
}

// PayKitOrder marks a kit order paid by card, once per payment. It reports
// whether the payment is new.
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
		if o.Card != nil && o.Card.Session == c.Session {
			return false, nil
		}
		if o.Card != nil {
			c.Note = strings.TrimSpace(c.Note + " paid by card twice; the first was " + o.Card.Session)
		}
		if !o.Paid() {
			s.kitOff(o) // the thank-you as it stands, kept from now on
			o.PaidOn = now.In(clubTZ).Format("2006-01-02")
		}
		if want := o.Total() + kitCardFee(o.Total()); c.Cents < want && c.Note == "" {
			c.Note = "paid " + money(c.Cents) + "; the order came to " + money(want) + " by card"
		}
		c.At = now.UTC()
		o.Card = &c
		return true, s.save()
	}
	return false, errNotFound
}
