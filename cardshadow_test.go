package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Every card on the public site's page background has the same outline and
// shadow, and the join form's plan buttons keep their styles to themselves
// (the home page's membership plans use the same class names). Ride cards
// are rows of a ride board (redesign, Dec 2026), not boxes, so they have
// neither.
func TestCardsLookAlike(t *testing.T) {
	b, err := os.ReadFile("web/static/site.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	if rule := regexp.MustCompile(`(?m)^\.ride-card\{[^}]*\}`).FindString(css); strings.Contains(rule, "--edge") || strings.Contains(rule, "--shadow-1") {
		t.Errorf("a ride card is a board row, without a card's outline or shadow: %s", rule)
	}
	for _, card := range []string{".cal-act", ".plan", ".ig", ".status", ".confirm-box"} {
		rule := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(card) + `\{[^}]*\}`).FindString(css)
		if !strings.Contains(rule, "var(--edge)") {
			t.Errorf("%s should have the card outline, --edge: %s", card, rule)
		}
		group := regexp.MustCompile(`(?m)^[^{]*(^|,)` + regexp.QuoteMeta(card) + `(,|\{)[^}]*box-shadow:var\(--shadow-1\)`)
		if !group.MatchString(css) {
			t.Errorf("%s should have the card shadow, --shadow-1", card)
		}
	}
	if n := len(regexp.MustCompile(`(?m)^\.plan-(price|note)\{`).FindAllString(css, -1)); n != 1 {
		t.Errorf("one unscoped .plan-price rule (the home page's), got %d", n)
	}
}
