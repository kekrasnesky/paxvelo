package main

import (
	"os"
	"strings"
	"testing"
)

func TestExampleStripeEvents(t *testing.T) {
	b, err := os.ReadFile("paxvelo.conf.example")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"https://www.paxvelo.club/stripe/webhook", "checkout.session.completed", "checkout.session.async_payment_succeeded", "invoice.paid", "customer.subscription.deleted", "refund.created", "refund.updated", "refund.failed", "president only"} {
		if !strings.Contains(string(b), s) {
			t.Errorf("missing %s", s)
		}
	}
}

func TestWeeklyArchiveBeforeSync(t *testing.T) {
	b, err := os.ReadFile("deploy/setup.sh")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if strings.Contains(s, "30 3 * * * paxvelo /usr/local/bin/paxvelo-offsite") {
		t.Error("weekly archive and offsite cron start together")
	}
	for _, line := range strings.Split(s, "\n") {
		if !strings.HasPrefix(line, "30 3 * * 0 paxvelo ") {
			continue
		}
		_, rest, ok := strings.Cut(line, "tar -czf")
		if !ok || !strings.Contains(rest, ".tmp") || !strings.Contains(rest, "&& mv ") || strings.Index(rest, "/usr/local/bin/paxvelo-offsite") < strings.Index(rest, "&& mv ") {
			t.Error("publish the finished file before syncing")
		}
		return
	}
	t.Fatal("missing weekly backup")
}
