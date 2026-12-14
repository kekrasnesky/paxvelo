package main

import (
	"strings"
	"testing"
	"time"
)

func TestEmailAllowance(t *testing.T) {
	a, h, admin := testApp(t)
	a.mailer.cfg.SMTPHost = "smtp.example.com" // the card shows only when sending for real
	a.cfg.EmailLimit = 300
	for range 12 {
		a.store.CountEmail()
	}
	page := do(t, h, admin, "GET", "/admin/email", "", nil).Body.String()
	for _, want := range []string{"288 emails left today", "12 of 300 sent", `style="width:4%"`} {
		if !strings.Contains(page, want) {
			t.Errorf("Email tab is missing %q", want)
		}
	}
	if got := (emailAllowance{Sent: 290, Limit: 300}); got.Left() != 10 || got.Percent() != 96 {
		t.Errorf("allowance: %d left, %d%%", got.Left(), got.Percent())
	}
	if got := (emailAllowance{Sent: 320, Limit: 300}); got.Left() != 0 || got.Percent() != 100 {
		t.Errorf("past the limit: %d left, %d%%", got.Left(), got.Percent())
	}
}

func TestDailyLimitAndDelayCoverDirectMail(t *testing.T) {
	a, _, _ := testApp(t)
	m := a.mailer
	m.cfg.EmailLimit = 1
	m.cfg.SendDelay = 20 * time.Millisecond
	var calls []time.Time
	m.onSend = func(_, _, _ string) {
		// Never open a connection in this test.
		m.cfg.SMTPHost = ""
		calls = append(calls, time.Now())
	}
	send := func() error {
		m.cfg.SMTPHost = "smtp.example.com"
		return m.SendDirect(mailClub, "Pat", "pat@example.com", "Ride", "Hello")
	}
	for i := 0; i < 2; i++ {
		if err := send(); err != nil {
			t.Fatal(err)
		}
	}
	if len(calls) != 2 || calls[1].Sub(calls[0]) < m.cfg.SendDelay {
		t.Error("direct sends did not wait")
	}
	a.store.CountEmail()
	if err := send(); err == nil || len(calls) != 2 {
		t.Error("sent over daily allowance")
	}
}
