package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

// The switches on My Membership and its card (Dark mode, email topics) save in
// the background: site.js sends X-Autosave and gets a 204, so the page and the
// card don't redirect or reload. Without the header they redirect as before.
func TestSwitchesSaveInTheBackground(t *testing.T) {
	a, h, _ := testApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	c := signIn(t, a, h, m, "/membership")

	post := func(path string, vals url.Values, withCookie bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(vals.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-Autosave", "1")
		if withCookie {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	w := post("/membership/look", url.Values{"dark": {"yes"}}, true)
	if w.Code != http.StatusNoContent || w.Header().Get("Location") != "" {
		t.Fatalf("the dark switch should answer 204: %d %s", w.Code, w.Header().Get("Location"))
	}
	if got, _ := a.store.MemberByID(m.ID); !got.Dark {
		t.Error("the dark look should still be saved")
	}
	if mark := cookieNamed(w, signedInMark); mark == nil || mark.Value != "PR%7CPat%7Cdark" {
		t.Errorf("the 204 still carries the new pv_in: %+v", mark)
	}
	// Signed out, it must not look saved: the page rolls the switch back.
	if w := post("/membership/look", url.Values{"dark": {"yes"}}, false); w.Code == http.StatusNoContent {
		t.Error("a signed-out device must not get a 204")
	}

	w = post("/membership/emails", url.Values{"t": {m.Token}, "do": {"topics"}, "newsletter": {"yes"}}, false)
	if w.Code != http.StatusNoContent {
		t.Fatalf("the email switches should answer 204: %d", w.Code)
	}
	if got, _ := a.store.MemberByToken(m.Token); !got.NoEvents || got.NoNewsletter {
		t.Errorf("the topics should still be saved: %+v", got)
	}
	if w := post("/membership/emails", url.Values{"t": {"nope"}, "do": {"topics"}}, false); w.Code == http.StatusNoContent {
		t.Error("a bad link must not get a 204")
	}

	// A failed save must leave the same state on screen and in memory.
	path := a.store.path
	a.store.path = t.TempDir() + "/missing/store"
	if post("/membership/look", url.Values{}, true).Code == http.StatusNoContent ||
		post("/membership/emails", url.Values{"t": {m.Token}, "do": {"topics"}, "events": {"yes"}}, true).Code == http.StatusNoContent {
		t.Fatal("failed writes should not be acknowledged")
	}
	a.store.path = path
	if got, _ := a.store.MemberByID(m.ID); !got.Dark || !got.NoEvents || got.NoNewsletter {
		t.Error("failed writes must leave the previous preferences intact")
	}

	js, err := os.ReadFile("web/static/site.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), "'X-Autosave'") {
		t.Error("site.js should send X-Autosave for the switches")
	}
}
