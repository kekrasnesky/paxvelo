package main

import (
	"log"
	"sync"
	"time"
)

// Emails to addresses nobody has shown are theirs: the Confirm button a
// newsletter signup, a join, "Email me my membership page link" or ride
// alerts sends. A bot can type anyone's address into those forms, and the
// site would then email strangers for it; their spam complaints land on the
// club's sending name, and the emails use up the day's sending limit. So each
// inbox (gmailKey: Gmail's dots and +tags are one inbox) gets at most two a
// day (the join page offers to send it again) and three in 30 days, and the whole site unverifiedPerDay a day. Past
// that the email is held (the sent log shows "held") and nothing else
// changes: the form answers the same, so it tells the bot nothing, and the
// address can still be confirmed later.

var unverifiedKinds = map[string]bool{mailConfirm: true, mailAlertConfirm: true, mailWaiverLink: true}

const (
	unverifiedPerDay      = 30 // the whole site, in 24 hours
	unverifiedPerInbox    = 2  // one inbox, in 24 hours: joining, then "Email me my link" when it's slow
	unverifiedPerInboxMon = 3  // one inbox, in 30 days
	unverifiedKeep        = 30 * 24 * time.Hour
)

type unverifiedGate struct {
	mu   sync.Mutex
	once sync.Once
	sent []unverifiedSend // the ones let through in the last 30 days
}

type unverifiedSend struct {
	inbox string
	at    time.Time
}

// mayMailUnverified reports whether a confirm email may go to this address
// now, and counts it if so. The first call reads the last 30 days from the
// sent log, so a restart doesn't start the counts again.
func (m *Mailer) mayMailUnverified(email string) bool { return m.unverifiedRoom(email, true) }

// canMailUnverified is whether a confirm email to this address would go now,
// without counting one: a resend that changes the address's check only when
// the new email will reach them (the old link keeps working otherwise).
func (m *Mailer) canMailUnverified(email string) bool { return m.unverifiedRoom(email, false) }

func (m *Mailer) unverifiedRoom(email string, take bool) bool {
	g := &m.unverified
	g.once.Do(func() {
		if m.log == nil {
			return
		}
		cut := time.Now().Add(-unverifiedKeep)
		for _, e := range m.log.All() {
			if unverifiedKinds[e.Kind] && (e.Result == "sent" || e.Result == "test mode") && e.Time.After(cut) {
				g.sent = append(g.sent, unverifiedSend{gmailKey(e.To), e.Time})
			}
		}
	})
	g.mu.Lock()
	defer g.mu.Unlock()
	now, inbox := time.Now(), gmailKey(email)
	day, inboxDay, inboxMonth := 0, 0, 0
	kept := g.sent[:0]
	for _, s := range g.sent {
		if now.Sub(s.at) > unverifiedKeep {
			continue
		}
		kept = append(kept, s)
		recent := now.Sub(s.at) < 24*time.Hour
		if recent {
			day++
		}
		if s.inbox == inbox {
			inboxMonth++
			if recent {
				inboxDay++
			}
		}
	}
	g.sent = kept
	if day >= unverifiedPerDay || inboxDay >= unverifiedPerInbox || inboxMonth >= unverifiedPerInboxMon {
		if day >= unverifiedPerDay && take {
			log.Printf("confirm emails: %d in the last day, holding the rest", day)
		}
		return false
	}
	if take {
		g.sent = append(g.sent, unverifiedSend{inbox, now})
	}
	return true
}

// pendingNews is a newsletter-only signup never confirmed: the admin's
// member list keeps these under Not confirmed, and tidyUnconfirmedNews drops
// them after 14 days.
func (m Member) pendingNews() bool {
	return m.newsOnly() && m.Unconfirmed && m.Unsubscribed == nil && len(m.PaidYears) == 0 && m.FamilyOf == 0
}

// tidyUnconfirmedNews drops newsletter-only addresses still unconfirmed
// after 14 days: they never got a club email, and a bot's signups shouldn't
// clutter the member list. Anyone who unsubscribed, paid, or has family on
// their record stays. Called with s.mu held.
func (s *Store) tidyUnconfirmedNews(now time.Time) {
	family := map[int]bool{}
	for _, m := range s.d.Members {
		if m.FamilyOf != 0 {
			family[m.FamilyOf] = true
		}
	}
	kept := s.d.Members[:0]
	dropped := 0
	for _, m := range s.d.Members {
		if m.pendingNews() && !family[m.ID] && !m.Joined.IsZero() && now.Sub(m.Joined) > 14*24*time.Hour {
			dropped++
			continue
		}
		kept = append(kept, m)
	}
	s.d.Members = kept
	if dropped > 0 {
		log.Printf("dropped %d newsletter signups never confirmed", dropped)
	}
}

// Emails someone asks for to a member's own address (a sign-in code, their
// membership link, an RSVP link): each form allows 3 an hour per address,
// which would still let a bot send one member 70 a day. These kinds share a
// daily cap per inbox; past it they're held like the confirm emails above.
var askedKinds = map[string]bool{mailSignIn: true, mailMyLink: true, mailRSVPLink: true}

const askedPerInboxDay = 10

func (m *Mailer) mayMailAsked(email string) bool {
	m.askedOnce.Do(func() { m.asked = newLimiter() })
	return m.asked.Allow("asked:"+gmailKey(email), askedPerInboxDay, 24*time.Hour)
}
