package main

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

// An email can be scheduled for a time in club time (Eastern), waits until
// then, and goes out to whoever is in the group at that moment.
func TestScheduledEmail(t *testing.T) {
	a, h, c := testApp(t)
	year := a.cfg.ThisYear()
	a.store.Join(memberDetails{Name: "Pat", Email: "pat@example.com", Plan: "individual", Level: "some"}, year)

	// A time typed on the form is read as Eastern time.
	at := time.Now().In(a.cfg.Location).Add(48 * time.Hour).Truncate(time.Minute)
	typed := at.Format("2006-01-02T15:04")
	ct, body := form(url.Values{"subject": {"Spring kickoff"}, "body": {"See you Saturday."}, "audience": {"all"}, "topic": {""}, "send_at": {typed}})
	if loc := do(t, h, c, "POST", "/admin/email/schedule", ct, body).Header().Get("Location"); !strings.Contains(loc, "ok=scheduled") {
		t.Fatalf("scheduling went to %q", loc)
	}
	camps := a.store.Campaigns()
	if len(camps) != 1 || camps[0].Status != "scheduled" || camps[0].SendAt == nil || !camps[0].SendAt.Equal(at) {
		t.Fatalf("campaign = %+v", camps)
	}
	if _, _, ok := a.store.NextSend(); ok {
		t.Fatal("a scheduled email must not send before its time")
	}
	if a.store.StartDue(time.Now()) != 0 {
		t.Fatal("started early")
	}

	// Someone who joins before it goes is in the group.
	a.store.Join(memberDetails{Name: "Sam", Email: "sam@example.com", Plan: "individual", Level: "some"}, year)
	if a.store.StartDue(at.Add(time.Minute)) != 1 {
		t.Fatal("it should start once its time comes")
	}
	camp, mem, ok := a.store.NextSend()
	if !ok || camp.Total != 2 || mem.Email == "" {
		t.Fatalf("after its time: %+v %+v %v", camp, mem, ok)
	}

	// Past times, missing times and a way out.
	for _, typed := range []string{"", time.Now().In(a.cfg.Location).Add(-time.Hour).Format("2006-01-02T15:04")} {
		ct, body = form(url.Values{"subject": {"Late"}, "body": {"Hi"}, "audience": {"all"}, "send_at": {typed}})
		if w := do(t, h, c, "POST", "/admin/email/schedule", ct, body); w.Code != 200 || !strings.Contains(w.Body.String(), "Pick") && !strings.Contains(w.Body.String(), "passed") {
			t.Errorf("send_at %q: code %d", typed, w.Code)
		}
	}
	later := time.Now().In(a.cfg.Location).Add(72 * time.Hour)
	c2, err := a.store.ScheduleCampaign(0, "", "Later", "Hi", "all", year, later)
	if err != nil {
		t.Fatal(err)
	}
	a.store.StopCampaign(c2.ID)
	if a.store.StartDue(later.Add(time.Hour)) != 0 {
		t.Error("a cancelled email started anyway")
	}
}
