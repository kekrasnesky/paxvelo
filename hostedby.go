package main

import (
	"net/url"
	"strings"
)

// Rides and events someone else puts on (a gran fondo, another club's
// ride): CalRide.HostedBy names them and CalRide.EventURL is their own page,
// beside or instead of a Strava event. The ride page shows "Hosted by" and
// an Event website link; the calendar's hover card, the feed and the API
// carry them too.

const eventLinkProblem = "Paste the event’s web address, like https://example.com/event, or leave it empty."

// cleanHost is a host's name as typed, kept to one short line.
func cleanHost(s string) string {
	s = cleanName(s)
	if r := []rune(s); len(r) > 80 {
		s = strings.TrimSpace(string(r[:80]))
	}
	return s
}

// eventLink checks an event's web address: empty is fine; one typed without
// https:// gets it. ok is false for anything that isn't a web page address.
func eventLink(s string) (link string, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", true
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || len(s) > 400 || (u.Scheme != "https" && u.Scheme != "http") || !strings.Contains(u.Host, ".") || strings.ContainsAny(s, " \t\r\n\"<>") {
		return "", false
	}
	return u.String(), true
}

// EventSite is the event page's site, like "smgranfondo.com", for its link.
func (c CalRide) EventSite() string {
	u, err := url.Parse(c.EventURL)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}
