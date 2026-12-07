package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Yearly auto-renew: a card payment can be a Stripe subscription instead of
// a one-off. The pay page's "Renew automatically each year" box (ticked by
// default; the join form's box carries into it) starts Checkout in
// subscription mode at the plan's dues a year. The first payment is
// recorded like any other (checkSession); each yearly charge after it comes
// only by webhook (invoice.paid, billing_reason subscription_cycle) and adds
// a year the same way, as RecordStripe always does. The member's
// subscription id is kept (Member.StripeSub) so the Renewal reminder skips
// them and they, or a board member, can turn it off (it's cancelled in
// Stripe at once; what they paid stays paid). Stripe saying the
// subscription ended (customer.subscription.deleted: cancelled in its
// dashboard, or the card kept failing) clears it too, and deleting a member
// cancels theirs.
//
// Treasurer → Payments has the switch (Store.AutoRenewOff): off, the box
// isn't offered and every card payment is a one-off; subscriptions already
// running carry on.

// autoRenewOn reports whether card payments offer yearly auto-renew.
func (a *App) autoRenewOn() bool { return a.cardOn() && !a.store.AutoRenewOff() }

// subscriptionForm turns a Checkout session's form into a yearly
// subscription for the same dues.
func subscriptionForm(f url.Values, m Member, cents int64) {
	for k := range f {
		if k == "submit_type" || strings.HasPrefix(k, "payment_intent_data") {
			f.Del(k) // payment mode only
		}
	}
	f.Set("mode", "subscription")
	f.Set("line_items[0][price_data][recurring][interval]", "year")
	f.Set("subscription_data[description]", fmt.Sprintf("PaxVelo %s dues, renewing yearly", strings.ToLower(m.PlanName())))
	f.Set("subscription_data[metadata][member]", strconv.Itoa(m.ID))
	f.Set("subscription_data[metadata][kind]", "dues")
	f.Set("subscription_data[metadata][plan]", m.Plan)
	f.Set("custom_text[submit][message]", fmt.Sprintf("Renews every year at $%d. Turn it off any time on My Membership.", cents/100))
}

// stripeInvoice is the part of an invoice the site reads: a subscription's
// yearly charge.
type stripeInvoice struct {
	ID                  string `json:"id"`
	BillingReason       string `json:"billing_reason"` // subscription_create, subscription_cycle…
	Subscription        string `json:"subscription"`
	Paid                bool   `json:"paid"`
	AmountPaid          int64  `json:"amount_paid"`
	Currency            string `json:"currency"`
	CustomerEmail       string `json:"customer_email"`
	Livemode            bool   `json:"livemode"`
	PaymentIntent       any    `json:"payment_intent"` // its id
	SubscriptionDetails struct {
		Metadata map[string]string `json:"metadata"`
	} `json:"subscription_details"`
	// The charge: its id, or (expanded) with the fee Stripe kept.
	Charge json.RawMessage `json:"charge"`
}

// fee reads Stripe's fee from an expanded charge.
func (in stripeInvoice) fee() (int64, bool) {
	var c struct {
		BalanceTransaction *struct {
			Fee int64 `json:"fee"`
		} `json:"balance_transaction"`
	}
	if len(in.Charge) == 0 || json.Unmarshal(in.Charge, &c) != nil || c.BalanceTransaction == nil {
		return 0, false
	}
	return c.BalanceTransaction.Fee, true
}

// checkInvoice asks Stripe about a subscription's yearly charge and, when
// it's paid dues, records it once and does what any payment does.
func (a *App) checkInvoice(id string) error {
	if !strings.HasPrefix(id, "in_") || len(id) > 255 || strings.ContainsAny(id, "/?#&") {
		return fmt.Errorf("%q isn't an invoice id", id)
	}
	var in stripeInvoice
	q := url.Values{"expand[]": {"charge.balance_transaction"}}
	if err := a.stripe("GET", "/v1/invoices/"+id+"?"+q.Encode(), nil, &in); err != nil {
		if err2 := a.stripe("GET", "/v1/invoices/"+id, nil, &in); err2 != nil {
			return err
		}
	}
	md := in.SubscriptionDetails.Metadata
	member, _ := strconv.Atoi(md["member"])
	if md["kind"] != "dues" || member == 0 || in.BillingReason != "subscription_cycle" || !in.Paid {
		return nil // the first payment comes with its Checkout session; anything else isn't ours
	}
	fee, sure := in.fee()
	if !sure {
		fee = stripeFeeGuess(in.AmountPaid)
	}
	p := StripePayment{Session: in.ID, Member: member, Cents: in.AmountPaid, Fee: fee, FeeSure: sure,
		Email: in.CustomerEmail, Via: "webhook", Sub: in.Subscription, Auto: true}
	if s, ok := in.PaymentIntent.(string); ok {
		p.Intent = s
	}
	if !in.Livemode {
		p.Mode = "test"
	}
	if !strings.EqualFold(in.Currency, "usd") {
		p.Note = "paid in " + strings.ToUpper(in.Currency)
	}
	return a.recordPayment(p)
}

// cancelAutoRenew stops a member's yearly charges in Stripe and forgets
// each one Stripe confirms. Stripe not knowing one (cancelled there
// already) counts; anything less sure keeps the id to try again, and
// without a key nothing can be asked.
func (a *App) cancelAutoRenew(m Member) error {
	var first error
	for _, sub := range append(slices.Clone(m.ExtraSubs), m.StripeSub) {
		if sub == "" {
			continue
		}
		if err := a.cancelSub(m, sub); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// cancelExtraSubs cancels the subscriptions started by mistake after the
// first, keeping the one the member chose.
func (a *App) cancelExtraSubs(m Member) {
	for _, sub := range m.ExtraSubs {
		if err := a.cancelSub(m, sub); err != nil {
			log.Printf("stripe: member %d has a second auto-renew %s, not cancelled: %v", m.ID, sub, err)
		}
	}
}

func (a *App) cancelSub(m Member, sub string) error {
	if a.payCfg().StripeSecretKey == "" {
		return errors.New("no Stripe key to cancel " + sub + " with")
	}
	var out struct{}
	if err := a.stripe("DELETE", "/v1/subscriptions/"+url.PathEscape(sub), nil, &out); err != nil && !stripeMissing(err) {
		return err
	}
	log.Printf("stripe: auto-renew %s off for member %d (%s)", sub, m.ID, m.Name)
	_, err := a.store.DropStripeSub(m.ID, sub)
	return err
}

// cancelAutoRenews cancels the subscriptions of members about to be deleted
// and returns those it may delete: anyone whose charge couldn't be stopped
// is kept, with the id to try again.
func (a *App) cancelAutoRenews(ids []int) (ok []int) {
	for _, id := range ids {
		if m, found := a.store.MemberByID(id); found && m.StripeSub != "" {
			if err := a.cancelAutoRenew(m); err != nil {
				log.Printf("stripe: cancelling %s for member %d being deleted, kept: %v", m.StripeSub, id, err)
				continue
			}
		}
		ok = append(ok, id)
	}
	return ok
}

// memberAutoRenewOff is My Membership's "Turn off auto-renew".
func (a *App) memberAutoRenewOff(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	m, ok := a.store.MemberByToken(r.PostFormValue("t"))
	if !ok {
		http.Redirect(w, r, "/membership", http.StatusSeeOther)
		return
	}
	if err := a.cancelAutoRenew(m); err != nil {
		log.Printf("stripe: member %d turning off auto-renew: %v", m.ID, err)
		http.Redirect(w, r, "/membership?t="+url.QueryEscape(m.Token)+"&err=autorenew#dues", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/membership?t="+url.QueryEscape(m.Token)+"&ok=autorenew#dues", http.StatusSeeOther)
}

// adminAutoRenewOff is the member page's "Turn off auto-renew" (board).
func (a *App) adminAutoRenewOff(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	here := "/admin/members/" + strconv.Itoa(id)
	if !a.isBoard(r) {
		back(w, r, here+"?err=board-only")
		return
	}
	m, ok := a.store.MemberByID(id)
	if !ok {
		back(w, r, "/admin/members?err=save")
		return
	}
	if err := a.cancelAutoRenew(m); err != nil {
		log.Printf("stripe: admin turning off auto-renew for %d: %v", id, err)
		back(w, r, here+"?err=autorenew")
		return
	}
	back(w, r, here+"?ok=autorenew-off")
}

// autoRenewSwitch is the Yearly auto-renew switch on Treasurer → Payments.
func (a *App) autoRenewSwitch(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	on := r.FormValue("auto") == "on"
	if err := a.store.SetAutoRenewOff(!on); err != nil {
		back(w, r, "/admin/treasurer/payments?err=save")
		return
	}
	back(w, r, "/admin/treasurer/payments?year="+url.QueryEscape(r.FormValue("year")))
}

// autoRenewCount is how many members renew automatically.
func (s *Store) autoRenewCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, m := range s.d.Members {
		if m.StripeSub != "" {
			n++
		}
	}
	return n
}

// ---- Store ----

func (s *Store) AutoRenewOff() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.AutoRenewOff
}

func (s *Store) SetAutoRenewOff(off bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.AutoRenewOff = off
	return s.save()
}

// SetStripeSub keeps (or, with "", forgets) a member's yearly subscription.
func (s *Store) SetStripeSub(member int, sub string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.byID(member)
	if m == nil {
		return errNotFound
	}
	m.StripeSub = sub
	if sub == "" {
		m.ExtraSubs = nil
	}
	return s.save()
}

// dropSub forgets one of a member's subscriptions; an extra one takes the
// first's place when that goes. Callers hold s.mu.
func dropSub(m *Member, sub string) bool {
	switch {
	case sub == "":
		return false
	case m.StripeSub == sub:
		m.StripeSub = ""
		if len(m.ExtraSubs) > 0 {
			m.StripeSub, m.ExtraSubs = m.ExtraSubs[0], slices.Clone(m.ExtraSubs[1:])
		}
	case slices.Contains(m.ExtraSubs, sub):
		m.ExtraSubs = slices.DeleteFunc(slices.Clone(m.ExtraSubs), func(x string) bool { return x == sub })
	default:
		return false
	}
	if len(m.ExtraSubs) == 0 {
		m.ExtraSubs = nil
	}
	return true
}

// DropStripeSub forgets a subscription Stripe confirmed cancelled.
func (s *Store) DropStripeSub(member int, sub string) (Member, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.byID(member)
	if m == nil {
		return Member{}, errNotFound
	}
	if !dropSub(m, sub) {
		return *m, nil
	}
	return *m, s.save()
}

// EndStripeSub forgets a subscription Stripe says has ended, on whoever had it.
func (s *Store) EndStripeSub(sub string) (Member, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.d.Members {
		if dropSub(m, sub) {
			s.saveOrLog()
			return *m, true
		}
	}
	return Member{}, false
}

// subEnded is used by the webhook for customer.subscription.deleted.
func (a *App) subEnded(sub string) {
	if m, ok := a.store.EndStripeSub(sub); ok {
		log.Printf("stripe: %s ended in Stripe, auto-renew off for member %d (%s)", sub, m.ID, m.Name)
	}
}
