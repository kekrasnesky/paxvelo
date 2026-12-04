package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Follow-up emails to an invitation's people: Send an email's "Send to"
// offers each recent invitation's groups ("rsvp-<id>-<group>"), and the
// RSVP page's Email them opens it with one picked (?to=). Who's in a group
// is worked out when the email goes, like every other group. Answers from
// the calendar (no member, no email) are never in one.

var rsvpGroups = []struct{ Key, Label string }{
	{"yes", "coming"},
	{"going", "coming or maybe"},
	{"answered", "everyone who answered"},
	{"waiting", "haven’t answered"},
}

// rsvpFollowUpDays is how long after an event its groups stay on the list.
const rsvpFollowUpDays = 30

func rsvpAudience(id int, group string) string { return "rsvp-" + strconv.Itoa(id) + "-" + group }

// parseRSVPAudience reads "rsvp-<id>-<group>".
func parseRSVPAudience(audience string) (id int, group string, ok bool) {
	rest, ok := strings.CutPrefix(audience, "rsvp-")
	if !ok {
		return 0, "", false
	}
	n, group, ok := strings.Cut(rest, "-")
	id, err := strconv.Atoi(n)
	if !ok || err != nil {
		return 0, "", false
	}
	for _, g := range rsvpGroups {
		if g.Key == group {
			return id, group, true
		}
	}
	return 0, "", false
}

func isRSVPAudience(audience string) bool { return strings.HasPrefix(audience, "rsvp-") }

// rsvpEventLocked is one invitation. Caller holds s.mu.
func (s *Store) rsvpEventLocked(id int) *RSVPEvent {
	for _, e := range s.d.RSVP.Events {
		if e.ID == id {
			return e
		}
	}
	return nil
}

// rsvpMatch says who's in an RSVP group; nil when the audience isn't one
// or its invitation is gone, so it reaches nobody (never everyone).
// Caller holds s.mu.
func (s *Store) rsvpMatch(audience string) func(Member) bool {
	id, group, ok := parseRSVPAudience(audience)
	if !ok {
		return nil
	}
	e := s.rsvpEventLocked(id)
	if e == nil {
		return nil
	}
	answers := map[int]string{}
	for _, r := range e.Replies {
		if r.Member > 0 {
			answers[r.Member] = r.Answer
		}
	}
	return func(m Member) bool {
		a, answered := answers[m.ID]
		switch group {
		case "yes":
			return a == rsvpYes
		case "going":
			return a == rsvpYes || a == rsvpMaybe
		case "answered":
			return answered
		}
		return !answered && m.Paid() && m.Active() // as the RSVP page lists them
	}
}

// rsvpAudienceLabel is a group's name, like "December Meeting: coming".
// Caller holds s.mu.
func (s *Store) rsvpAudienceLabel(audience string) string {
	id, group, ok := parseRSVPAudience(audience)
	e := s.rsvpEventLocked(id)
	if !ok || e == nil {
		return "Nobody (invitation removed)"
	}
	for _, g := range rsvpGroups {
		if g.Key == group {
			return e.Title + ": " + g.Label
		}
	}
	return e.Title
}

// rsvpAudiences are the groups of every invitation that's coming up or
// was in the last rsvpFollowUpDays days, plus pick's own whatever its date,
// with counts like emailAudiences. Haven't answered shows while it's open.
func (s *Store) rsvpAudiences(now time.Time, pick string) []audienceOption {
	s.mu.Lock()
	defer s.mu.Unlock()
	pickID, _, _ := parseRSVPAudience(pick)
	cutoff := now.In(clubTZ).AddDate(0, 0, -rsvpFollowUpDays).Format("2006-01-02")
	var out []audienceOption
	for _, e := range s.d.RSVP.Events {
		if e.ID != pickID && e.Date != "" && e.Date < cutoff {
			continue
		}
		for _, g := range rsvpGroups {
			v := rsvpAudience(e.ID, g.Key)
			if g.Key == "waiting" && !e.IsOpen(now) && v != pick {
				continue
			}
			match := s.rsvpMatch(v)
			n, events := 0, 0
			for _, m := range s.d.Members {
				if m.Emailable() && match(*m) {
					n++
					if m.Wants(topicEvents) {
						events++
					}
				}
			}
			label := s.rsvpAudienceLabel(v)
			out = append(out, audienceOption{v, fmt.Sprintf("%s (%d)", label, n), fmt.Sprintf("%s (%d)", label, events)})
		}
	}
	return out
}
