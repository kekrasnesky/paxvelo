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

// Turning off yearly auto-renew, one way for every button: the president's
// or a board member's on the member page, the member's own on My Membership,
// and deleting members (one or many).
//
// stopAutoRenew finds every dues subscription the member may have: the one
// kept (Member.StripeSub), the extras (ExtraSubs), any recorded on their
// payments (older records kept only the latest on the member), their
// checkouts still open or not yet heard of (closed at Stripe, or their
// subscription found), and every subscription of the Stripe customers those
// belong to whose metadata says kind=dues and this member. Only metadata
// says whose a subscription is, never the email. Each is read from Stripe
// and cancelled unless already ended; a subscription is only counted as
// stopped when Stripe says canceled (or incomplete_expired), or when
// Stripe doesn't know it and the key is in the same mode and account as
// the payment that started it.
//
// What's not done yet is kept on the member (Member.RenewStop: what
// stopped, what's left and why) and saved before Stripe is asked, so the
// member page shows it after a reload or a restart, and Retry picks it up.
// It counts as done only once nothing is left and that is saved.
//
// Member.RenewOffAt is when it was turned off: a yearly checkout started
// before then, paid late, is recorded as dues but never turns auto-renew
// back on (RecordStripe); its subscription is cancelled. A checkout started
// after it is the member choosing auto-renew again.

// RenewStop is a cancellation not finished yet.
type RenewStop struct {
	At     time.Time  `json:"at"`             // when it was asked for
	Done   []string   `json:"done,omitempty"` // subscriptions Stripe confirmed stopped
	Left   []StopItem `json:"left,omitempty"` // still to do
	Reason string     `json:"reason,omitempty"`
}

// StopItem is a subscription (sub_…), checkout (cs_…) or Stripe customer
// (cus_…) still to settle, and why it isn't.
type StopItem struct {
	ID  string `json:"id"`
	Why string `json:"why"` // nokey, badkey, wrongkey, stripe, open, save, new
}

var stopWhy = map[string]string{
	"nokey":    "No Stripe key",
	"badkey":   "Stripe key not accepted",
	"wrongkey": "Not in this Stripe account or mode",
	"stripe":   "Stripe didn’t answer",
	"open":     "Checkout still open",
	"save":     "Not saved",
	"new":      "Not tried yet",
}

// Text is the item's reason in words.
func (i StopItem) Text() string { return or(stopWhy[i.Why], stopWhy["stripe"]) }

// KeyProblem reports whether the Stripe key is why it isn't done: the
// president fixes the connection, then tries again.
func (r *RenewStop) KeyProblem() bool {
	return r != nil && (r.Reason == "nokey" || r.Reason == "badkey" || r.Reason == "wrongkey")
}

// errRenewLeft: something may still renew (RenewStop says what).
var errRenewLeft = errors.New("auto-renew not fully off")

// reasonOf is the reason that matters most: key problems first.
func reasonOf(left []StopItem) string {
	for _, w := range []string{"nokey", "badkey", "wrongkey", "save", "stripe", "open", "new"} {
		if slices.ContainsFunc(left, func(i StopItem) bool { return i.Why == w }) {
			return w
		}
	}
	if len(left) > 0 {
		return "stripe"
	}
	return ""
}

// stopTargets is what a member may still be charged by, as far as the
// site knows.
type stopTargets struct {
	Subs      []string
	Checkouts []string
	Customers []string
	Proof     map[string]StripePayment // sub → the payment that recorded it
	OptIn     map[string]bool          // chosen again after it was turned off: left alone
	Pending   bool                     // a cancellation is unfinished
}

func (t stopTargets) any() bool {
	return t.Pending || len(t.Subs)+len(t.Checkouts)+len(t.Customers) > 0
}

// checkoutHeard is how long after a checkout starts it may still be paid
// and heard of: Stripe closes it within a day and retries webhooks for
// three.
const checkoutHeard = 4 * 24 * time.Hour

// stopTargets lists them.
func (s *Store) stopTargets(id int) (stopTargets, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.byID(id)
	if m == nil {
		return stopTargets{}, false
	}
	t := stopTargets{Proof: map[string]StripePayment{}, OptIn: map[string]bool{}, Pending: m.RenewStop != nil}
	started := map[string]time.Time{}
	for _, c := range s.d.Checkouts {
		if c.Member != id {
			continue
		}
		started[c.Session] = c.Started
		if !c.Paid && c.Mode != "payment" && time.Since(c.Started) < checkoutHeard && strings.HasPrefix(c.Session, "cs_") {
			t.Checkouts = append(t.Checkouts, c.Session)
		}
	}
	add := func(list *[]string, v string) {
		if v != "" && !slices.Contains(*list, v) {
			*list = append(*list, v)
		}
	}
	for _, p := range s.d.Payments {
		if p.Member != id || p.Sub == "" || slices.Contains(m.SubsEnded, p.Sub) {
			continue
		}
		if _, ok := t.Proof[p.Sub]; !ok {
			t.Proof[p.Sub] = p
		}
		if st, ok := started[p.Session]; ok && !m.RenewOffAt.IsZero() && st.After(m.RenewOffAt) {
			t.OptIn[p.Sub] = true // a yearly checkout started after turning it off
			continue
		}
		add(&t.Subs, p.Sub)
	}
	for _, sub := range append([]string{m.StripeSub}, m.ExtraSubs...) {
		if !t.OptIn[sub] {
			add(&t.Subs, sub)
		}
	}
	if m.RenewStop != nil {
		for _, it := range m.RenewStop.Left {
			switch {
			case strings.HasPrefix(it.ID, "cs_"):
				add(&t.Checkouts, it.ID)
			case strings.HasPrefix(it.ID, "cus_"):
				add(&t.Customers, it.ID)
			default:
				add(&t.Subs, it.ID)
			}
		}
	}
	return t, true
}

// stopRun is one go at stopping a member's subscriptions.
type stopRun struct {
	a     *App
	id    int
	key   string
	t     stopTargets
	tried map[string]bool
	left  []StopItem
	cus   []string
}

func (r *stopRun) fail(id, why string) {
	if !slices.ContainsFunc(r.left, func(i StopItem) bool { return i.ID == id }) {
		r.left = append(r.left, StopItem{ID: id, Why: why})
	}
}

// whyOf reads Stripe's answer: the key refused, or anything else.
func whyOf(err error) string {
	var e *stripeError
	if errors.As(err, &e) && (e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden) {
		return "badkey"
	}
	return "stripe"
}

// stripeSub is the part of a subscription the site reads.
type stripeSub struct {
	ID       string            `json:"id"`
	Status   string            `json:"status"`
	Customer string            `json:"customer"`
	Livemode bool              `json:"livemode"`
	Metadata map[string]string `json:"metadata"`
}

// subEnded reports whether a subscription can't charge again.
func subEnded(status string) bool { return status == "canceled" || status == "incomplete_expired" }

func (r *stopRun) ours(md map[string]string) bool {
	return md["kind"] == "dues" && md["member"] == strconv.Itoa(r.id)
}

func (r *stopRun) customer(c string) {
	if c != "" && !slices.Contains(r.cus, c) {
		r.cus = append(r.cus, c)
	}
}

// checkout closes a checkout still open, or finds the subscription it
// started.
func (r *stopRun) checkout(cs string) {
	if r.tried[cs] {
		return
	}
	r.tried[cs] = true
	var s struct {
		Status       string            `json:"status"`
		Subscription string            `json:"subscription"`
		Customer     string            `json:"customer"`
		Metadata     map[string]string `json:"metadata"`
	}
	path := "/v1/checkout/sessions/" + url.PathEscape(cs)
	if err := r.a.stripeAs(r.key, "GET", path, nil, &s); err != nil {
		if stripeMissing(err) { // the site started it with its key: another account or mode now
			r.fail(cs, "wrongkey")
			return
		}
		r.fail(cs, whyOf(err))
		return
	}
	if !r.ours(s.Metadata) {
		return
	}
	if s.Status == "open" {
		if err := r.a.stripeAs(r.key, "POST", path+"/expire", url.Values{}, &s); err != nil {
			if err2 := r.a.stripeAs(r.key, "GET", path, nil, &s); err2 != nil || s.Status == "open" {
				why := "open"
				if whyOf(err) == "badkey" {
					why = "badkey"
				}
				r.fail(cs, why)
				return
			}
		}
	}
	r.customer(s.Customer)
	if s.Status == "complete" && s.Subscription != "" {
		r.sub(s.Subscription)
	}
}

// sub cancels one subscription unless it has ended.
func (r *stopRun) sub(sub string) {
	if r.tried[sub] || r.t.OptIn[sub] {
		return
	}
	r.tried[sub] = true
	path := "/v1/subscriptions/" + url.PathEscape(sub)
	var o stripeSub
	if err := r.a.stripeAs(r.key, "GET", path, nil, &o); err != nil {
		switch {
		case !stripeMissing(err):
			r.fail(sub, whyOf(err))
		case r.goneHere(sub):
			r.ended(sub)
		default:
			r.fail(sub, "wrongkey")
		}
		return
	}
	r.customer(o.Customer)
	if !r.ours(o.Metadata) {
		log.Printf("stripe: %s isn't member %d's dues, left alone", sub, r.id)
		r.a.store.NotDues(r.id, sub)
		return
	}
	if subEnded(o.Status) {
		r.ended(sub)
		return
	}
	var out stripeSub
	err := r.a.stripeAs(r.key, "DELETE", path, nil, &out)
	if err == nil && subEnded(out.Status) {
		r.ended(sub)
		return
	}
	// Not sure (an error, or an answer that isn't canceled): ask again.
	var again stripeSub
	if err2 := r.a.stripeAs(r.key, "GET", path, nil, &again); err2 == nil && subEnded(again.Status) {
		r.ended(sub)
		return
	}
	if err == nil {
		err = fmt.Errorf("still %s", out.Status)
	}
	log.Printf("stripe: cancelling %s for member %d: %v", sub, r.id, err)
	r.fail(sub, whyOf(err))
}

// goneHere decides a subscription Stripe doesn't know: it's gone only if the
// key is in the mode the payment that started it was made in, and that
// payment is in this account. Otherwise it's a different account or mode,
// where it may still charge.
func (r *stopRun) goneHere(sub string) bool {
	p, ok := r.t.Proof[sub]
	if !ok {
		return false
	}
	if (p.Mode == "test") != keyIsTest(r.key) {
		return false
	}
	var path string
	switch {
	case strings.HasPrefix(p.Session, "cs_"):
		path = "/v1/checkout/sessions/" + url.PathEscape(p.Session)
	case strings.HasPrefix(p.Session, "in_"):
		path = "/v1/invoices/" + url.PathEscape(p.Session)
	default:
		return false
	}
	var out struct{}
	return r.a.stripeAs(r.key, "GET", path, nil, &out) == nil
}

// keyIsTest reports whether a Stripe key is a test-mode key.
func keyIsTest(key string) bool { return strings.Contains(key, "_test_") }

// customers looks through each customer's subscriptions for more of this
// member's dues.
func (r *stopRun) customers() {
	for i := 0; i < len(r.cus); i++ {
		c := r.cus[i]
		if r.tried[c] {
			continue
		}
		r.tried[c] = true
		var list struct {
			Data []stripeSub `json:"data"`
		}
		q := url.Values{"customer": {c}, "status": {"all"}, "limit": {"100"}}
		if err := r.a.stripeAs(r.key, "GET", "/v1/subscriptions?"+q.Encode(), nil, &list); err != nil {
			r.fail(c, whyOf(err))
			continue
		}
		for _, s := range list.Data {
			if r.ours(s.Metadata) && !subEnded(s.Status) {
				r.sub(s.ID)
			}
		}
	}
}

func (r *stopRun) ended(sub string) {
	log.Printf("stripe: auto-renew %s off for member %d", sub, r.id)
	if err := r.a.store.SubStopped(r.id, sub); err != nil {
		log.Printf("stripe: saving %s stopped for member %d: %v", sub, r.id, err)
	}
}

// stopAutoRenew turns off a member's auto-renew everywhere it may charge.
// nil: nothing can renew and that's saved. Otherwise the error, and what's
// left (also kept on the member).
func (a *App) stopAutoRenew(id int) (*RenewStop, error) {
	a.renewMu.Lock()
	defer a.renewMu.Unlock()
	if err := a.store.BeginRenewStop(id); err != nil {
		m, _ := a.store.MemberByID(id)
		return m.RenewStop, err
	}
	r := &stopRun{a: a, id: id, key: a.payCfg().StripeSecretKey, tried: map[string]bool{}}
	for range 3 { // again if a payment added one meanwhile
		t, ok := a.store.stopTargets(id)
		if !ok {
			return nil, errNotFound
		}
		r.t = t
		before := len(r.tried)
		for _, x := range slices.Concat(t.Checkouts, t.Subs, t.Customers) {
			switch {
			case r.tried[x]:
			case r.key == "":
				r.tried[x] = true
				r.fail(x, "nokey")
			case strings.HasPrefix(x, "cs_"):
				r.checkout(x)
			case strings.HasPrefix(x, "cus_"):
				r.customer(x)
			default:
				r.sub(x)
			}
		}
		if r.key != "" {
			r.customers()
		}
		if len(r.tried) == before {
			break
		}
	}
	return a.store.SettleRenewStop(id, r.tried, r.t.OptIn, r.left)
}

// stopAutoRenews turns off auto-renew for members about to be deleted and
// returns those who may go; anyone who may still be charged stays.
func (a *App) stopAutoRenews(ids []int) (ok, kept []int) {
	for _, id := range ids {
		if t, found := a.store.stopTargets(id); found && t.any() {
			if _, err := a.stopAutoRenew(id); err != nil {
				log.Printf("stripe: member %d being deleted, kept: auto-renew not off: %v", id, err)
				kept = append(kept, id)
				continue
			}
		}
		ok = append(ok, id)
	}
	return ok, kept
}

// cancelExtraSubs cancels the subscriptions started by mistake after the
// first, keeping the one the member chose. One Stripe won't cancel stays in
// ExtraSubs, so Turn off and delete try it again.
func (a *App) cancelExtraSubs(m Member) {
	a.renewMu.Lock()
	defer a.renewMu.Unlock()
	t, _ := a.store.stopTargets(m.ID)
	r := &stopRun{a: a, id: m.ID, key: a.payCfg().StripeSecretKey, t: t, tried: map[string]bool{}}
	for _, sub := range m.ExtraSubs {
		if r.key != "" {
			r.sub(sub)
		}
	}
	for _, it := range r.left {
		log.Printf("stripe: member %d has a second auto-renew %s, not cancelled: %s", m.ID, it.ID, it.Text())
	}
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
	to := "/membership?t=" + url.QueryEscape(m.Token)
	if _, err := a.stopAutoRenew(m.ID); err != nil {
		log.Printf("stripe: member %d turning off auto-renew: %v", m.ID, err)
		http.Redirect(w, r, to+"&err=autorenew#dues", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, to+"&ok=autorenew#dues", http.StatusSeeOther)
}

// adminAutoRenewOff is the member page's "Turn off auto-renew" and "Retry
// cancellation" (board).
func (a *App) adminAutoRenewOff(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	here := "/admin/members/" + strconv.Itoa(id)
	if !a.isBoard(r) {
		back(w, r, here+"?err=board-only")
		return
	}
	if _, ok := a.store.MemberByID(id); !ok {
		back(w, r, "/admin/members?err=no-member")
		return
	}
	if _, err := a.stopAutoRenew(id); err != nil {
		log.Printf("stripe: admin turning off auto-renew for %d: %v", id, err)
		back(w, r, here+"?err=autorenew#dues")
		return
	}
	back(w, r, here+"?ok=autorenew-off#dues")
}

// autoRenewOffText is the member page's word that it's done, true only
// while nothing can renew.
func autoRenewOffText(m Member, loc *time.Location) string {
	if m.StripeSub != "" || len(m.ExtraSubs) > 0 || m.RenewStop != nil {
		return ""
	}
	if t := m.DuesExpire(); !t.IsZero() && m.Paid() {
		return "Auto-renew is off. Membership is paid through " + t.In(loc).Format("January 2, 2006") + "."
	}
	return "Auto-renew is off."
}

// ---- Store ----

// BeginRenewStop marks a member's auto-renew as being turned off, on disk,
// before Stripe is asked. A retry keeps when it was first turned off.
func (s *Store) BeginRenewStop(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.byID(id)
	if m == nil {
		return errNotFound
	}
	if m.RenewStop == nil {
		now := time.Now().UTC()
		m.RenewStop, m.RenewOffAt = &RenewStop{At: now}, now
	}
	if err := s.save(); err != nil {
		rs := *m.RenewStop
		rs.Reason = "save"
		m.RenewStop = &rs
		return err
	}
	return nil
}

// markEnded forgets a subscription that can't charge again and keeps it
// from being taken up again. Callers hold s.mu.
func markEnded(m *Member, sub string) {
	dropSub(m, sub)
	if !slices.Contains(m.SubsEnded, sub) {
		m.SubsEnded = append(slices.Clone(m.SubsEnded), sub)
	}
	if m.RenewStop != nil {
		rs := *m.RenewStop
		if !slices.Contains(rs.Done, sub) {
			rs.Done = append(slices.Clone(rs.Done), sub)
		}
		rs.Left = slices.DeleteFunc(slices.Clone(rs.Left), func(i StopItem) bool { return i.ID == sub })
		m.RenewStop = &rs
	}
}

// SubStopped records a subscription Stripe confirmed stopped.
func (s *Store) SubStopped(id int, sub string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.byID(id)
	if m == nil {
		return errNotFound
	}
	markEnded(m, sub)
	return s.save()
}

// NotDues forgets a subscription kept on a member that Stripe says isn't
// their dues, so it's never cancelled for them.
func (s *Store) NotDues(id int, sub string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m := s.byID(id); m != nil {
		dropSub(m, sub)
		if !slices.Contains(m.SubsEnded, sub) {
			m.SubsEnded = append(slices.Clone(m.SubsEnded), sub)
		}
		s.saveOrLog()
	}
}

// SettleRenewStop saves how a go at turning auto-renew off ended: what this
// run couldn't do, plus anything added meanwhile that it didn't try, plus
// any subscription still kept (not one chosen again since). Done only when nothing is left and it's on
// disk.
func (s *Store) SettleRenewStop(id int, tried, optIn map[string]bool, left []StopItem) (*RenewStop, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.byID(id)
	if m == nil {
		return nil, errNotFound
	}
	rs := RenewStop{At: time.Now().UTC()}
	if m.RenewStop != nil {
		rs = *m.RenewStop
	}
	keep := slices.Clone(left)
	has := func(id string) bool { return slices.ContainsFunc(keep, func(i StopItem) bool { return i.ID == id }) }
	for _, it := range rs.Left {
		if !tried[it.ID] && !slices.Contains(m.SubsEnded, it.ID) && !has(it.ID) {
			keep = append(keep, it)
		}
	}
	for _, sub := range append([]string{m.StripeSub}, m.ExtraSubs...) {
		if sub != "" && !has(sub) && !optIn[sub] {
			keep = append(keep, StopItem{ID: sub, Why: "new"})
		}
	}
	rs.Left, rs.Reason = keep, reasonOf(keep)
	if len(keep) == 0 {
		m.RenewStop = nil
	} else {
		m.RenewStop = &rs
	}
	if err := s.save(); err != nil {
		rs.Reason = "save"
		m.RenewStop = &rs
		return &rs, err
	}
	if m.RenewStop != nil {
		return m.RenewStop, errRenewLeft
	}
	return nil, nil
}

// joinInts and splitInts carry member ids in a link: "3,7".
func joinInts(ids []int) string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = strconv.Itoa(id)
	}
	return strings.Join(out, ",")
}

func splitInts(s string) []int {
	var out []int
	for _, v := range strings.Split(s, ",") {
		if id, err := strconv.Atoi(v); err == nil && id > 0 && len(out) < 500 {
			out = append(out, id)
		}
	}
	return out
}
