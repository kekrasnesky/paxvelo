package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
)

// The Dark mode switch on the membership page: saved on the signed-in
// member, carried in pv_in so every page turns charcoal before it draws,
// and gone once the device signs out.
func TestDarkLook(t *testing.T) {
	a, h, _ := testApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, 2026)

	ct, body := form(url.Values{"dark": {"yes"}})
	if w := do(t, h, nil, "POST", "/membership/look", ct, body); w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/signin") {
		t.Fatalf("signed out, the switch should go to sign in: %d %s", w.Code, w.Header().Get("Location"))
	}
	if got, _ := a.store.MemberByID(m.ID); got.Dark {
		t.Fatal("nothing saved without a sign-in")
	}

	c := signIn(t, a, h, m, "/membership")
	ct, body = form(url.Values{"dark": {"yes"}})
	w := do(t, h, c, "POST", "/membership/look", ct, body)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/membership#look" {
		t.Fatalf("saving goes back to the switch: %d %s", w.Code, w.Header().Get("Location"))
	}
	if got, _ := a.store.MemberByID(m.ID); !got.Dark {
		t.Fatal("the dark look should be saved on the member")
	}
	if mark := cookieNamed(w, signedInMark); mark == nil || mark.Value != "PR%7CPat%7Cdark" {
		t.Fatalf("pv_in should carry the look: %+v", mark)
	}

	// Another device signed in as them picks it up on its next page.
	c2 := signIn(t, a, h, m, "/")
	if mark := cookieNamed(do(t, h, c2, "GET", "/", "", nil), signedInMark); mark == nil || !strings.HasSuffix(mark.Value, "%7Cdark") {
		t.Errorf("a second device should get the dark look too: %+v", mark)
	}

	ct, body = form(url.Values{})
	w = do(t, h, c, "POST", "/membership/look", ct, body)
	if got, _ := a.store.MemberByID(m.ID); got.Dark {
		t.Error("switching off should save light")
	}
	if mark := cookieNamed(w, signedInMark); mark == nil || mark.Value != "PR%7CPat" {
		t.Errorf("light again: %+v", mark)
	}

	req := httptest.NewRequest("POST", "/membership/look", strings.NewReader("dark=yes"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://evil.example")
	req.AddCookie(c)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("a post from another website should be refused: %d", rec.Code)
	}

	// The page: the switch shows only to a signed-in device (the head script
	// marks <html>), and the head script turns the page dark from pv_in.
	p := do(t, h, c, "GET", "/membership?t="+m.Token, "", nil).Body.String()
	if !strings.Contains(p, `action="/membership/look#look"`) || !strings.Contains(p, `signed-only`) || !strings.Contains(p, `data-dark`) {
		t.Error("the membership page needs the Dark mode switch")
	}
	if !strings.Contains(p, `%7Cdark(?:;|$)/.test(document.cookie))r.classList.add('dark')`) {
		t.Error("layout.html's first script should add .dark from pv_in")
	}
}

// TestDarkTokens keeps the dark look whole: it only re-sets tokens the light
// look has, and site.css draws surfaces with tokens, so nothing stays white
// on a charcoal page. The few white things left are on purpose.
func TestDarkTokens(t *testing.T) {
	b, err := os.ReadFile("web/static/tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, ":root.dark{")
	if i < 0 {
		t.Fatal("tokens.css lost its :root.dark block")
	}
	light := map[string]bool{}
	for _, m := range tokenDefRE.FindAllStringSubmatch(s[:i], -1) {
		light[m[1]] = true
	}
	for _, m := range tokenDefRE.FindAllStringSubmatch(s[i:], -1) {
		if !light[m[1]] {
			t.Errorf("the dark look sets %s, which the light look doesn't", m[1])
		}
	}
	for _, k := range []string{"--page", "--card", "--ink", "--text", "--red", "--red-fill", "--muted", "--field", "--edge", "--line"} {
		if !strings.Contains(s[i:], k+":") {
			t.Errorf("the dark look needs its own %s", k)
		}
	}
	css, err := os.ReadFile("web/static/site.css")
	if err != nil {
		t.Fatal(err)
	}
	// White on purpose: the photo hero's button, printing, the signature pad,
	// kit photos (shot on white) and the switch's knob.
	allowed := []string{".hero .btn:hover{", "body{background:#fff}", ".sig-canvas{", ".kit-media img{", ".kit-thumb img{", ".switch-track::after{"}
	rule := regexp.MustCompile(`[^{}]*\{[^{}]*background:#fff[;}\s][^{}]*\}?`)
	for _, r := range rule.FindAllString(string(css), -1) {
		ok := false
		for _, a := range allowed {
			if strings.Contains(r, a) {
				ok = true
			}
		}
		if !ok {
			t.Errorf("a white surface stays white in the dark look; use var(--card): %s", strings.TrimSpace(r))
		}
	}
}
