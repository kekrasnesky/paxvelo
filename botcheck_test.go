package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The join and newsletter forms keep their token out of the page until
// someone touches the form (site.js), want 5 seconds on the join form, and
// take one signup per token, so a bot posting the fields gets nobody on
// the member list.
func TestSignupFormsStopBots(t *testing.T) {
	a, h, _ := testApp(t)
	a.refreshNewsletter()
	for _, path := range []string{"/join", "/newsletter"} {
		page := do(t, h, nil, "GET", path, "", nil).Body.String()
		if !strings.Contains(page, `name="ft" value="" data-ft="`) {
			t.Errorf("%s: the form token should wait for the script", path)
		}
	}
	if js := string(a.site.js); !strings.Contains(js, "input[name=ft][data-ft]") {
		t.Error("site.js should put the token in")
	}

	join := func(email, ft string) (int, string) {
		v := url.Values{"plan": {"individual"}, "first": {"Pat"}, "last": {"Rider"}, "email": {email},
			"level": {"some"}, "emergency_name": {"Sam Rider"}, "emergency_phone": {"240-555-0199"}}
		joinForm(a, v)
		v.Set("ft", ft)
		ct, body := form(v)
		w := do(t, h, nil, "POST", "/join", ct, body)
		return w.Code, w.Body.String()
	}
	if code, page := join("nojs@example.com", ""); code != http.StatusBadRequest || !strings.Contains(page, noScript) {
		t.Errorf("no token: %d", code)
	}
	ts := strconv.FormatInt(time.Now().Add(-3*time.Second).Unix(), 10)
	if code, _ := join("fast@example.com", ts+"."+sign(a.formKey(), ts)[:24]); code != http.StatusBadRequest {
		t.Errorf("filled in under 5 seconds: %d", code)
	}
	ft := freshToken(a)
	if code, _ := join("one@example.com", ft); code != http.StatusOK {
		t.Fatalf("a real signup: %d", code)
	}
	if code, page := join("two@example.com", ft); code != http.StatusBadRequest || !strings.Contains(page, "sent already") {
		t.Errorf("the same token again: %d", code)
	}
	for _, e := range []string{"nojs@example.com", "fast@example.com", "two@example.com"} {
		if _, ok := a.store.MemberByEmail(e); ok {
			t.Errorf("%s shouldn't be on the list", e)
		}
	}

	news := func(email, ft string) string {
		ct, body := form(url.Values{"name": {"Nell Reader"}, "email": {email}, "ft": {ft}})
		return do(t, h, nil, "POST", "/newsletter/subscribe", ct, body).Body.String()
	}
	if !strings.Contains(news("nojs@example.com", ""), noScript) {
		t.Error("newsletter with no token")
	}
	ft = freshToken(a)
	news("nell@example.com", ft)
	news("nora@example.com", ft)
	if _, ok := a.store.MemberByEmail("nora@example.com"); ok {
		t.Error("a newsletter token should sign up one address")
	}
	if _, ok := a.store.MemberByEmail("nell@example.com"); !ok {
		t.Error("the first newsletter signup should work")
	}
}

func TestSeparateSignupPagesHaveSeparateTokens(t *testing.T) {
	a, h, _ := testApp(t)
	for _, path := range []string{"/join", "/newsletter"} {
		seen := map[string]bool{}
		for i := 0; i < 3; i++ {
			page := do(t, h, nil, "GET", path, "", nil).Body.String()
			_, rest, _ := strings.Cut(page, `data-ft="`)
			ft, _, _ := strings.Cut(rest, `"`)
			if _, valid := a.formTokenAge(ft); !valid {
				t.Fatalf("%s invalid token", path)
			}
			if seen[ft] || !a.spendFormToken(ft) {
				t.Errorf("duplicate token on %s", path)
				break
			}
			seen[ft] = true
		}
	}
}
