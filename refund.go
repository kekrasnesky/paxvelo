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

// CardRefund records a full refund of one original payment. Requested is
// persisted before contacting Stripe, including when the response is lost.
type CardRefund struct {
	ID            string    `json:"id,omitempty"`
	Status        string    `json:"status,omitempty"`
	By            string    `json:"by,omitempty"`
	Settled       time.Time `json:"settled,omitzero"`
	Requested     time.Time `json:"requested,omitempty"`
	RemovedPaidOn time.Time `json:"removed_paid_on,omitempty"`
	ReopenedOn    string    `json:"reopened_on,omitempty"`
}

func (r CardRefund) Completed() bool { return r.Status == "succeeded" }
func (p StripePayment) NetReceived() int64 {
	if p.Refund.Completed() {
		return -p.Fee
	}
	return p.Cents - p.Fee
}

type refundTarget struct {
	intent, mode, back string
	cents              int64
	refund             *CardRefund
	dues               *StripePayment
	kit                *KitOrder
}

// Used only under the store lock. References never escape the locked operation.
func (s *Store) refundTarget(session string) (refundTarget, bool) {
	for i := range s.d.Payments {
		p := &s.d.Payments[i]
		if p.Session == session && !p.Unsaved && p.Currency == "" && !strings.Contains(p.Note, "paid in ") {
			return refundTarget{intent: p.Intent, mode: p.Mode, cents: p.Cents, refund: &p.Refund, dues: p, back: "/admin/treasurer/payments?year=" + strconv.Itoa(p.At.In(clubTZ).Year())}, true
		}
	}
	for _, o := range s.d.Kit.Orders {
		for i := range o.Cards {
			c := &o.Cards[i]
			if c.Session == session && !c.Unsaved && c.Currency == "" && !strings.Contains(c.Note, "paid in ") {
				return refundTarget{intent: c.Intent, mode: c.Mode, cents: c.Cents, refund: &c.Refund, kit: o, back: "/admin/kit?round=" + strconv.Itoa(o.Round)}, true
			}
		}
	}
	return refundTarget{}, false
}

type stripeRefund struct {
	ID, Status, Currency string
	Amount               int64
	Intent               string `json:"payment_intent"`
	Metadata             map[string]string
}

type refundRequest struct {
	session, intent, mode, back string
	cents                       int64
	state                       CardRefund
}

func (s *Store) prepareRefund(session, by string) (refundRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.refundTarget(session)
	if !ok || t.cents <= 0 {
		return refundRequest{}, errNotFound
	}
	r := t.refund
	if by != "" && r.Status == "" {
		*r = CardRefund{Status: "requested", By: by, Requested: time.Now().UTC()}
		if err := s.save(); err != nil {
			*r = CardRefund{}
			return refundRequest{}, err
		}
	}
	return refundRequest{session, t.intent, t.mode, t.back, t.cents, *r}, nil
}

func (a *App) refundPayment(w http.ResponseWriter, r *http.Request) {
	by, _ := a.adminName(r)
	if by == "" {
		by = "President"
	}
	a.refundMu.Lock()
	defer a.refundMu.Unlock()
	q, err := a.store.prepareRefund(r.PostFormValue("session"), by)
	if err == nil && !q.state.Completed() {
		err = a.syncRefund(q, "", true)
	}
	to := q.back
	if to == "" {
		to = "/admin/treasurer/payments?view=payments"
	}
	if err != nil {
		log.Printf("stripe refund %s: %v", q.session, err)
		to += "&err=refund"
	}
	back(w, r, to)
}

func (a *App) refreshRefund(session, id string) error {
	a.refundMu.Lock()
	defer a.refundMu.Unlock()
	q, err := a.store.prepareRefund(session, "")
	if errors.Is(err, errNotFound) || err == nil && q.state.Status == "" {
		return nil
	}
	if err != nil {
		return err
	}
	return a.syncRefund(q, id, false)
}

// Older subscriptions sometimes recorded only their invoice or Checkout ID.
func (a *App) originalIntent(key string, q refundRequest) (string, error) {
	path := url.PathEscape(q.session)
	var intent string
	switch {
	case strings.HasPrefix(q.session, "in_"):
		var in stripeInvoice
		if err := a.stripeAs(key, "GET", "/v1/invoices/"+path, nil, &in); err != nil {
			return "", err
		}
		if in.ID == q.session && in.Paid && in.AmountPaid == q.cents && in.Currency == "usd" {
			intent, _ = in.PaymentIntent.(string)
		}
	case strings.HasPrefix(q.session, "cs_"):
		var cs stripeSession
		if err := a.stripeAs(key, "GET", "/v1/checkout/sessions/"+path+"?expand[]=invoice", nil, &cs); err != nil {
			return "", err
		}
		if cs.ID == q.session && cs.PaymentStatus == "paid" && cs.AmountTotal == q.cents && cs.Currency == "usd" {
			intent, _, _ = cs.payment()
		}
	}
	if intent == "" {
		return "", errors.New("original payment intent unavailable")
	}
	return intent, nil
}

func (a *App) syncRefund(q refundRequest, id string, create bool) error {
	key := a.payCfg().StripeSecretKey
	if key == "" || isLiveKey(key) != (q.mode != "test") {
		return errors.New("Stripe key does not match payment mode")
	}
	if q.intent == "" {
		var err error
		q.intent, err = a.originalIntent(key, q)
		if err != nil {
			return err
		}
	}
	if id == "" {
		id = q.state.ID
	}
	var result stripeRefund
	if id != "" {
		if !strings.HasPrefix(id, "re_") || strings.ContainsAny(id, "/?#") {
			return errors.New("invalid refund ID")
		}
		if err := a.stripeAs(key, "GET", "/v1/refunds/"+url.PathEscape(id), nil, &result); err != nil {
			return err
		}
	} else if create {
		// Recover a successful request even after Stripe's idempotency key expires.
		var list struct{ Data []stripeRefund }
		query := url.Values{"payment_intent": {q.intent}, "limit": {"100"}}
		if err := a.stripeAs(key, "GET", "/v1/refunds?"+query.Encode(), nil, &list); err != nil {
			return err
		}
		for _, prior := range list.Data {
			if prior.Metadata["paxvelo_session"] == q.session {
				result = prior
				break
			}
		}
		if result.ID == "" {
			if len(list.Data) > 0 {
				return errors.New("another refund exists on this payment; review in Stripe")
			}
			f := url.Values{"payment_intent": {q.intent}, "amount": {strconv.FormatInt(q.cents, 10)}, "metadata[paxvelo_session]": {q.session}}
			if err := a.stripeRequest(key, "POST", "/v1/refunds", f, &result, "paxvelo-full-"+q.intent); err != nil {
				return err
			}
		}
	} else {
		return errors.New("missing refund ID")
	}
	if result.ID == "" || result.Intent != q.intent || result.Amount != q.cents || result.Currency != "usd" || result.Metadata["paxvelo_session"] != q.session || (id != "" && result.ID != id) {
		return errors.New("refund does not match payment")
	}
	return a.store.applyRefund(q.session, result)
}

func (s *Store) applyRefund(session string, result stripeRefund) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.refundTarget(session)
	if !ok {
		return errNotFound
	}
	r := t.refund
	if r.ID != "" && r.ID != result.ID {
		return errors.New("refund ID mismatch")
	}
	switch result.Status {
	case "pending", "requires_action", "succeeded", "failed", "canceled":
	default:
		return fmt.Errorf("unknown refund status %q", result.Status)
	}
	if r.Status == result.Status && r.ID == result.ID {
		return nil
	}
	previous := *r
	var member *Member
	var original Member
	var paidOn string
	coveredByCard := false
	if t.dues != nil {
		member = s.byID(t.dues.Member)
	}
	if member != nil {
		original = *member
	}
	if t.kit != nil {
		paidOn = t.kit.PaidOn
		// Legacy orders have no ManualPaid marker. If all payments arrived
		// after the order was marked paid, or the cards never covered it,
		// preserve the existing manual settlement.
		coveredByCard = t.kit.Due() == 0 && slices.ContainsFunc(t.kit.Cards, func(c KitCard) bool {
			return !strings.Contains(c.Note, "paid twice")
		})
	}
	r.ID, r.Status = result.ID, result.Status
	if previous.Completed() != r.Completed() {
		if r.Completed() {
			r.Settled = time.Now().UTC()
		} else {
			r.Settled = time.Time{}
		}
		if p := t.dues; p != nil && member != nil && p.Year > 0 {
			day := member.PaidOn[p.Year]
			// Older payments stamped PaidOn a few instructions after the payment.
			// A later manual payment for this year belongs to the member.
			matches := day.Equal(p.At) || (!p.ExactPaidOn && !day.Before(p.At) && day.Sub(p.At) < time.Second)
			if r.Completed() && matches {
				other := slices.ContainsFunc(s.d.Payments, func(other StripePayment) bool {
					return other.Session != session && other.Member == p.Member && other.Year == p.Year && !other.Refund.Completed() && other.At.After(p.At)
				})
				if !other {
					r.RemovedPaidOn = day
					s.setPaid(member, p.Year, false)
				}
			} else if !r.Completed() && !r.RemovedPaidOn.IsZero() && !member.PaidFor(p.Year) {
				s.setPaid(member, p.Year, true)
				member.PaidOn[p.Year] = r.RemovedPaidOn
			}
		}
		if o := t.kit; o != nil {
			if r.Completed() && o.Paid() && !o.ManualPaid && coveredByCard && o.Due() > 0 {
				r.ReopenedOn = o.PaidOn
				o.PaidOn = ""
			} else if !r.Completed() && !o.Paid() && r.ReopenedOn != "" && o.Due() == 0 {
				o.PaidOn = r.ReopenedOn
			}
		}
	}
	if err := s.save(); err != nil {
		*r = previous
		if member != nil {
			*member = original
		}
		if t.kit != nil {
			t.kit.PaidOn = paidOn
		}
		return err
	}
	return nil
}
