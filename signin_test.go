package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// cookieNamed finds a cookie a response set.
func cookieNamed(w interface{ Result() *http.Response }, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// A member asks for a sign-in link by email; it answers the same for any
// address, and only members get one.
func TestSignInEmail(t *testing.T) {
	a, h, _ := testApp(t)
	a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, 2026)
	ask := func(email string) string {
		ct, body := form(url.Values{"email": {email}, "ft": {oldToken(a)}, "next": {"/calendar/new"}})
		return do(t, h, nil, "POST", "/signin", ct, body).Body.String()
	}
	if p := ask("pat@example.com"); !strings.Contains(p, "Check your email") {
		t.Fatal("asking for a link should say to check email")
	}
	if p := ask("nobody@example.com"); !strings.Contains(p, "Check your email") {
		t.Error("an address that isn't a member's should get the same answer")
	}
	a.mailer.bg.Wait()
	var got []sentEmail
	for _, e := range a.mailer.log.All() {
		if e.Kind == mailSignIn {
			got = append(got, e)
		}
	}
	if len(got) != 1 || got[0].To != "pat@example.com" {
		t.Errorf("sign-in emails: %+v", got)
	}
	if links := a.store.d.SignInLinks; len(links) != 1 || links[0].Next != "/calendar/new" {
		t.Errorf("waiting links: %+v", links)
	}
	if p := do(t, h, nil, "GET", "/signin", "", nil).Body.String(); !strings.Contains(p, `name="website"`) || !strings.Contains(p, `name="ft"`) {
		t.Error("the sign-in form needs a honeypot and a form token")
	}
	if safeNext("//evil.example") != "" || safeNext("https://evil.example") != "" || safeNext("/calendar") != "/calendar" {
		t.Error("only pages on this site can be gone back to")
	}
}

// signIn signs a member in through a link, the way pressing it would.
func signIn(t *testing.T, a *App, h http.Handler, m Member, next string) *http.Cookie {
	t.Helper()
	code := randHex(16)
	if err := a.store.AddSignInLink(SignInLink{Hash: codeHash(code), Member: m.ID, Next: next, Expires: time.Now().Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	ct, body := form(url.Values{"c": {code}})
	w := do(t, h, nil, "POST", "/signin/link", ct, body)
	c := cookieNamed(w, signinCookie)
	if c == nil || c.Value == "" {
		t.Fatalf("signing in should set the cookie: %v", w.Result().Cookies())
	}
	return c
}

// The emailed link signs in only when its button is pressed, once, and the
// data file keeps only hashes.
func TestSignInLink(t *testing.T) {
	a, h, _ := testApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, 2026)
	code := "link-code-123"
	a.store.AddSignInLink(SignInLink{Hash: codeHash(code), Member: m.ID, Next: "/calendar", Expires: time.Now().Add(time.Minute)})

	w := do(t, h, nil, "GET", "/signin/link?c="+code, "", nil)
	if !strings.Contains(w.Body.String(), "Sign in on this device") || len(w.Result().Cookies()) != 0 {
		t.Fatal("opening the link should only show the Sign in button")
	}
	if rp := w.Header().Get("Referrer-Policy"); rp != "same-origin" {
		t.Errorf("Referrer-Policy %q: no-referrer makes the button post Origin: null, which is refused", rp)
	}
	if _, ok := a.store.SignInLink(code); !ok {
		t.Fatal("opening the link (an email scanner) must not use it up")
	}
	ct, body := form(url.Values{"c": {code}})
	w = do(t, h, nil, "POST", "/signin/link", ct, body)
	c := cookieNamed(w, signinCookie)
	if w.Header().Get("Location") != "/calendar" || c == nil || c.Path != "/" || !c.HttpOnly || c.MaxAge < 300*24*3600 {
		t.Fatalf("pressing it: %q %+v", w.Header().Get("Location"), c)
	}
	if mc := cookieNamed(w, memberCookie); mc == nil || mc.Value != m.Token {
		t.Error("signing in should also open My Membership on this device")
	}
	if p := do(t, h, c, "GET", "/signin", "", nil).Body.String(); !strings.Contains(p, "Signed in") || !strings.Contains(p, "Pat Rider") {
		t.Error("/signin should say who's signed in")
	}
	ct, body = form(url.Values{"c": {code}})
	if p := do(t, h, nil, "POST", "/signin/link", ct, body).Body.String(); !strings.Contains(p, "expired or was already used") {
		t.Error("a link works once")
	}
	raw, _ := os.ReadFile(filepath.Join(a.cfg.DataDir, "paxvelo.json"))
	if strings.Contains(string(raw), c.Value) || strings.Contains(string(raw), code) {
		t.Error("the data file must keep only hashes")
	}

	// An expired link.
	a.store.AddSignInLink(SignInLink{Hash: codeHash("old"), Member: m.ID, Expires: time.Now().Add(-time.Minute)})
	if p := do(t, h, nil, "GET", "/signin/link?c=old", "", nil).Body.String(); !strings.Contains(p, "expired") {
		t.Error("an expired link should say so")
	}

	// Signing out ends the session, not just the cookie.
	w = do(t, h, c, "POST", "/signout", "", nil)
	if k := cookieNamed(w, signinCookie); k == nil || k.MaxAge >= 0 {
		t.Error("signing out should clear the cookie")
	}
	if _, ok := a.store.SessionMember(c.Value); ok {
		t.Error("signing out should end the session")
	}
	if p := do(t, h, c, "GET", "/signin", "", nil).Body.String(); !strings.Contains(p, "Email me a sign-in link") {
		t.Error("an ended session shouldn't sign in")
	}
}

// Signed in, a leader runs their ride without their name or the club PIN,
// and a paid-up member's rides skip review.
func TestSignedInLeader(t *testing.T) {
	a, h, _ := rideApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, 2026)
	day := a.today().AddDate(0, 0, 2).Format("2006-01-02")
	o, err := a.store.AddRide(CalRide{Date: day, Time: "08:00", Name: "Coffee Spin", Leaders: []Leader{{Name: "pat rider", Member: m.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	c := signIn(t, a, h, m, "")

	page := do(t, h, c, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String()
	if !strings.Contains(page, "Signed in as pat rider") || strings.Contains(page, `name="pin"`) || !strings.Contains(page, `name="status" value="on"`) {
		t.Fatal("a signed-in leader should get the tools without name or PIN, even with no club PIN set")
	}
	if p := do(t, h, nil, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String(); strings.Contains(p, `name="status"`) {
		t.Error("with no club PIN, someone not signed in gets no leader tools")
	}
	ct, body := form(url.Values{"status": {statusOn}})
	if loc := do(t, h, c, "POST", "/calendar/ride/"+o.Key+"/status", ct, body).Header().Get("Location"); !strings.Contains(loc, "ok=on") {
		t.Fatalf("status signed in: %q", loc)
	}
	if got, _ := a.store.Ride(o.Key); !got.IsOn() || got.StatusBy != "pat rider" {
		t.Errorf("after on: %+v", got.CalRide)
	}

	// Someone else's ride: signed in doesn't make them its leader.
	other, _ := a.store.AddRide(CalRide{Date: day, Time: "09:00", Name: "Hill Repeats", Leaders: []Leader{{Name: "Jane Doe"}}})
	ct, body = form(url.Values{"status": {statusCancel}})
	if loc := do(t, h, c, "POST", "/calendar/ride/"+other.Key+"/status", ct, body).Header().Get("Location"); strings.Contains(loc, "ok=") {
		t.Errorf("someone else's ride: %q", loc)
	}

	// I'll lead, signed in: their name, and the spot remembers them.
	open, _ := a.store.AddRide(CalRide{Date: day, Time: "10:00", Name: "Open Ride"})
	if p := do(t, h, c, "GET", "/calendar/ride/"+open.Key, "", nil).Body.String(); strings.Contains(p, `name="leader_name"`) {
		t.Error("I'll lead shouldn't ask a signed-in member's name")
	}
	ct, body = form(url.Values{"ft": {oldToken(a)}})
	if loc := do(t, h, c, "POST", "/calendar/ride/"+open.Key+"/lead", ct, body).Header().Get("Location"); !strings.Contains(loc, "ok=led") {
		t.Fatalf("lead signed in: %q", loc)
	}
	if got, _ := a.store.Ride(open.Key); len(got.Leaders) != 1 || got.Leaders[0].Name != "Pat Rider" || got.Leaders[0].Member != m.ID {
		t.Errorf("leaders: %+v", got.Leaders)
	}

	// Adding a ride: held for an admin until their dues are paid.
	add := func() CalRide {
		ct, body := form(url.Values{"date": {day}, "time": {"07:00"}, "name": {"Dawn Patrol"}, "ft": {oldToken(a)}, "official": {"yes"}, "lead": {"on"}})
		w := do(t, h, c, "POST", "/calendar/new", ct, body)
		if w.Code != http.StatusSeeOther {
			t.Fatalf("add ride: %d %s", w.Code, w.Body.String())
		}
		for _, r := range a.store.d.CalRides {
			if r.Name == "Dawn Patrol" {
				got := *r
				a.store.d.CalRides = a.store.d.CalRides[:len(a.store.d.CalRides)-1]
				return got
			}
		}
		t.Fatal("ride not added")
		return CalRide{}
	}
	if p := do(t, h, c, "GET", "/calendar/new", "", nil).Body.String(); !strings.Contains(p, "Signed in as Pat Rider") || strings.Contains(p, `name="leader_name"`) {
		t.Error("Add to the Calendar shouldn't ask a signed-in member's name")
	}
	if r := add(); !r.Held || r.AddedBy != "Pat Rider" || r.Leaders[0].Member != m.ID {
		t.Errorf("unpaid member's ride: %+v", r)
	}
	a.store.SetPaid(m.ID, time.Now().In(a.cfg.Location).Year(), true)
	if r := add(); r.Held {
		t.Error("a paid-up member's ride should go straight on the calendar")
	}
}

// The 6-digit code in the email signs in where the link doesn't open (an
// iPhone home-screen app), and wrong codes soon stop working.
func TestSignInCode(t *testing.T) {
	a, h, _ := testApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, 2026)
	ct, body := form(url.Values{"email": {"pat@example.com"}, "ft": {oldToken(a)}, "next": {"/calendar"}})
	if p := do(t, h, nil, "POST", "/signin", ct, body).Body.String(); !strings.Contains(p, `action="/signin/code"`) || !strings.Contains(p, `autocomplete="one-time-code"`) {
		t.Fatal("Check your email should have a code box")
	}
	a.mailer.bg.Wait()
	if l := a.store.d.SignInLinks; len(l) != 1 || l[0].Digits == "" {
		t.Fatalf("the email's code should be kept as a hash: %+v", l)
	}
	for _, e := range a.mailer.log.All() {
		if e.Kind == mailSignIn && e.Subject != "PaxVelo sign-in code: ······" {
			t.Errorf("the code shows in the subject (for the phone's notification), not in the sent log: %q", e.Subject)
		}
	}
	if hideSigninCode("Your PaxVelo membership link · code 123456") != "Your PaxVelo membership link · code ······" {
		t.Error("the membership email's code should be hidden in the log too")
	}
	// A link with a known code.
	a.store.d.SignInLinks = nil
	a.store.AddSignInLink(SignInLink{Hash: codeHash("h1"), Member: m.ID, Next: "/calendar", Expires: time.Now().Add(time.Minute), Digits: digitsHash(codeHash("h1"), "042917")})
	var current *http.Cookie
	try := func(email, code string) *httptest.ResponseRecorder {
		ct, body := form(url.Values{"email": {email}, "code": {code}})
		return do(t, h, current, "POST", "/signin/code", ct, body)
	}
	if w := try("pat@example.com", "111111"); !strings.Contains(w.Body.String(), "code didn’t work") || cookieNamed(w, signinCookie) != nil {
		t.Fatal("a wrong code")
	}
	if w := try("someone@example.com", "042917"); cookieNamed(w, signinCookie) != nil {
		t.Fatal("the code is only good with its member's email")
	}
	w := try("pat@example.com", "042 917")
	if c := cookieNamed(w, signinCookie); c == nil || w.Header().Get("Location") != "/calendar" {
		t.Fatalf("the right code: %q %v", w.Header().Get("Location"), w.Result().Cookies())
	}
	// The same form sent twice (the sixth digit sends it, then a tap on Sign
	// in) before the first answer's cookie is back: the page, not "That code
	// didn't work", and no wrong try. It starts no second session: the
	// first answer's cookie is what signs this browser in.
	tries := a.store.d.SignInLinks[0].Tries
	second := try("pat@example.com", "042917")
	if cookieNamed(second, signinCookie) != nil || len(a.store.d.Sessions) != 1 {
		t.Fatal("one code signed in a different browser")
	}
	if second.Header().Get("Location") != "/calendar" || a.store.d.SignInLinks[0].Tries != tries {
		t.Fatalf("a code sent twice: %q, tries %d", second.Header().Get("Location"), a.store.d.SignInLinks[0].Tries)
	}
	current = cookieNamed(w, signinCookie)
	if w := try("pat@example.com", "042917"); w.Header().Get("Location") != "/calendar" || len(a.store.d.Sessions) != 1 {
		t.Fatal("the right code sent again just after should still sign in")
	}
	if _, ok := a.store.SignInLink("h1"); ok {
		t.Error("once its code is used, the emailed link doesn't work")
	}
	a.store.d.SignInLinks[0].Used = time.Now().Add(-signinCodeGrace - time.Second)
	if w := try("pat@example.com", "042917"); w.Header().Get("Location") == "/calendar" || cookieNamed(w, signinCookie) != nil {
		t.Error("after the grace minutes, a used code is spent")
	}
	a.store.AddSignInLink(SignInLink{Hash: "h3", Member: m.ID, Expires: time.Now().Add(time.Minute)})
	if len(a.store.d.SignInLinks) != 1 || a.store.d.SignInLinks[0].Hash != "h3" {
		t.Errorf("a spent code is dropped with the expired ones: %+v", a.store.d.SignInLinks)
	}
	a.store.d.SignInLinks = nil

	// Five wrong codes and the right one no longer works.
	a.store.AddSignInLink(SignInLink{Hash: "h2", Member: m.ID, Expires: time.Now().Add(time.Minute), Digits: digitsHash("h2", "555555")})
	for i := 0; i < signinCodeTries; i++ {
		a.store.UseSignInCode(m.ID, "000000", randHex(8), "") // wrong
	}
	if w := try("pat@example.com", "555555"); cookieNamed(w, signinCookie) != nil {
		t.Error("too many wrong codes should stop the code working")
	}
}

// Signed in, Join ride is one tap: the member's name, and their email for
// changes, from any of their devices.
func TestSignedInImIn(t *testing.T) {
	a, h, _ := rideApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, 2026)
	day := a.today().AddDate(0, 0, 2).Format("2006-01-02")
	o, _ := a.store.AddRide(CalRide{Date: day, Time: "08:00", Name: "Coffee Spin", Leaders: []Leader{{Name: "Jane Doe"}}})
	c := signIn(t, a, h, m, "")
	page := do(t, h, c, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String()
	if strings.Contains(page, `name="rider_name"`) || strings.Contains(page, `name="email"`) || !strings.Contains(page, `action="/calendar/ride/`+o.Key+`/in"`) {
		t.Fatal("signed in, Join ride shouldn't ask a name or email")
	}
	ct, body := form(url.Values{"ft": {oldToken(a)}})
	if loc := do(t, h, c, "POST", "/calendar/ride/"+o.Key+"/in", ct, body).Header().Get("Location"); !strings.Contains(loc, "ok=in") {
		t.Fatalf("Join ride: %q", loc)
	}
	got, _ := a.store.Ride(o.Key)
	if len(got.Riders) != 1 || got.Riders[0].Name != "Pat Rider" || got.Riders[0].Email != "pat@example.com" || got.Riders[0].Member != m.ID {
		t.Fatalf("riders: %+v", got.Riders)
	}
	// Another device, signed in too: it's still them, and they can say they're out.
	c2 := signIn(t, a, h, m, "")
	if p := do(t, h, c2, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String(); strings.Contains(p, `id="in-form"`) {
		t.Error("their other device should show them as in")
	}
	do(t, h, c2, "POST", "/calendar/ride/"+o.Key+"/out", "", nil)
	if got, _ := a.store.Ride(o.Key); len(got.Riders) != 0 {
		t.Errorf("out from another device: %+v", got.Riders)
	}
}

// The My Membership link email has a sign-in code too, for the club's
// home-screen app, and its Check your email page takes it.
func TestMembershipLinkCode(t *testing.T) {
	a, h, _ := testApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, 2026)
	a.store.d.Members[len(a.store.d.Members)-1].Unconfirmed = false
	ct, body := form(url.Values{"email": {"pat@example.com"}, "ft": {oldToken(a)}})
	p := do(t, h, nil, "POST", "/membership/link", ct, body).Body.String()
	if !strings.Contains(p, `action="/signin/code"`) || !strings.Contains(p, `name="next" value="/membership"`) {
		t.Fatalf("Check your email should have a code box: %s", p)
	}
	a.mailer.bg.Wait()
	if l := a.store.d.SignInLinks; len(l) != 1 || l[0].Digits == "" || l[0].Next != "/membership" || l[0].Member != m.ID {
		t.Fatalf("the membership email should carry a code: %+v", l)
	}
}

// Signing in is the one way in: My Membership's form emails the usual
// sign-in link, and a signed-in device opens My Membership and the kit page
// without a link of its own.
func TestSignInOpensMembership(t *testing.T) {
	a, h, _ := testApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, 2026)
	a.store.d.Members[len(a.store.d.Members)-1].Unconfirmed = false
	ct, body := form(url.Values{"email": {"pat@example.com"}, "ft": {oldToken(a)}})
	do(t, h, nil, "POST", "/membership/link", ct, body)
	a.mailer.bg.Wait()
	sent := a.mailer.log.All()
	if len(sent) == 0 || sent[0].Kind != mailSignIn {
		t.Fatalf("My Membership should send the sign-in email: %+v", sent)
	}
	c := signIn(t, a, h, m, "")
	page := do(t, h, c, "GET", "/membership", "", nil).Body.String()
	if !strings.Contains(page, "Pat R., Individual plan") || !strings.Contains(page, "pat@example.com") {
		t.Error("a signed-in device should open their page")
	}
	if page := do(t, h, c, "GET", "/signin", "", nil).Body.String(); !strings.Contains(page, `href="/membership"`) {
		t.Error("Signed in should link to My Membership")
	}
	if a.kitToken(httptest.NewRecorder(), withCookie(httptest.NewRequest("GET", "/kit", nil), c)) != m.Token {
		t.Error("the kit page should know a signed-in member")
	}
}

func withCookie(r *http.Request, c *http.Cookie) *http.Request { r.AddCookie(c); return r }

// An adult on a Family plan asking My Membership for their link gets a
// sign-in code too, in a sign-in email, and the code signs them in.
func TestFamilyRiderSignInCode(t *testing.T) {
	a, h, _ := testApp(t)
	pat, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "family"}, a.cfg.ThisYear())
	if _, err := a.store.AddHousehold(pat.ID, []HouseholdAdult{{Name: "Jo Rider", Email: "jo@example.com"}}, false); err != nil {
		t.Fatal(err)
	}
	jo, _ := a.store.MemberByEmail("jo@example.com")
	ct, body := form(url.Values{"email": {"jo@example.com"}, "ft": {oldToken(a)}})
	do(t, h, nil, "POST", "/membership/link", ct, body)
	a.mailer.bg.Wait()
	if len(a.store.d.SignInLinks) != 0 {
		t.Fatal("before the plan's dues are paid, a rider gets no email at all")
	}
	a.store.MarkLinksSent(pat.ID, []string{"jo@example.com"}) // dues paid: their link went out
	ct, body = form(url.Values{"email": {"jo@example.com"}, "ft": {oldToken(a)}})
	do(t, h, nil, "POST", "/membership/link", ct, body)
	a.mailer.bg.Wait()
	links := a.store.d.SignInLinks
	if len(links) != 1 || links[0].Member != jo.ID || links[0].Digits == "" || links[0].Next != "/membership" {
		t.Fatalf("a family rider should get a sign-in code: %+v", links)
	}
	links[0].Digits = digitsHash(links[0].Hash, "246810")
	ct, body = form(url.Values{"email": {"jo@example.com"}, "code": {"246810"}, "next": {"/membership"}})
	w := do(t, h, nil, "POST", "/signin/code", ct, body)
	c := cookieNamed(w, signinCookie)
	if c == nil || w.Header().Get("Location") != "/membership" {
		t.Fatalf("the code should sign them in: %q", w.Header().Get("Location"))
	}
	if p := do(t, h, cookieNamed(w, memberCookie), "GET", "/membership", "", nil); p.Code != 200 || strings.Contains(p.Body.String(), "Send me my link") {
		t.Error("signed in, My Membership should open their page")
	}
	// A member whose own link email went out isn't sent a second email.
	a.store.d.SignInLinks = nil
	pat2, _, _ := a.store.Join(memberDetails{Name: "Sam Solo", Email: "sam@example.com", Plan: "individual"}, a.cfg.ThisYear())
	_ = pat2
	before := len(a.mailer.log.All())
	ct, body = form(url.Values{"email": {"sam@example.com"}, "ft": {oldToken(a)}})
	do(t, h, nil, "POST", "/membership/link", ct, body)
	a.mailer.bg.Wait()
	if n := len(a.mailer.log.All()) - before; n != 1 {
		t.Errorf("one email, not %d", n)
	}
}

// Signed in, the top bar shows the member's initials (pv_in, read by
// site.js); a device signed in before it gets it on its next page, and it
// goes when the sign-in ends.
func TestSignedInMark(t *testing.T) {
	a, h, _ := testApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Karl van Krasnesky", Email: "pat@example.com", Plan: "individual"}, 2026)
	if got := initials(m.Name); got != "KK" {
		t.Fatalf("initials: %q", got)
	}
	if initials("Émile") != "É" || initials("  ") != "" {
		t.Error("one name, one letter; none, none")
	}
	a.store.AddSignInLink(SignInLink{Hash: "h1", Member: m.ID, Expires: time.Now().Add(time.Minute), Digits: digitsHash("h1", "123456")})
	ct, body := form(url.Values{"email": {"pat@example.com"}, "code": {"123456"}})
	w := do(t, h, nil, "POST", "/signin/code", ct, body)
	c, mark := cookieNamed(w, signinCookie), cookieNamed(w, signedInMark)
	if c == nil || mark == nil || mark.Value != "KK%7CKarl" || mark.HttpOnly || mark.Path != "/" {
		t.Fatalf("signing in should set the initials: %+v", mark)
	}
	if p := do(t, h, nil, "GET", "/", "", nil).Body.String(); strings.Contains(p, `class="me"`) {
		t.Error("the header has no signed-in circle (Karl, 2026-12-10: the home page's card shows it)")
	} else if !strings.Contains(p, `pv_in=[^;]/.test(document.cookie))r.classList.add('signed-in')`) || !strings.Contains(p, `class="nav-join join-link"`) || !strings.Contains(p, `<li class="join-link"><a href="/join">`) {
		t.Error("signed in, the Join button and footer link hide (the head script marks <html>)")
	} else if strings.Contains(p, `nav-admin`) || !strings.Contains(p, `<a class="ftr-admin" href="/admin" rel="nofollow">Admin</a>`) {
		t.Error("Admin is at the bottom of the footer, not in the top bar")
	}
	if cookieNamed(do(t, h, c, "GET", "/calendar", "", nil), signedInMark).Value != "KK%7CKarl" {
		t.Error("a device signed in before the circle gets its initials on the next page")
	}
	two := func(a, b *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/", nil)
		r.AddCookie(a)
		r.AddCookie(b)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	if cookieNamed(two(c, mark), signedInMark) != nil {
		t.Error("nothing to change: no cookie sent")
	}
	// The day's first visit renews the sign-in for another 400 days; later
	// ones that day leave it alone.
	a.store.d.Sessions[len(a.store.d.Sessions)-1].Seen = time.Now().Add(-25 * time.Hour)
	rw := two(c, mark)
	if got := cookieNamed(rw, signinCookie); got == nil || got.Value != c.Value || got.MaxAge != int(signinMaxAge.Seconds()) || !got.HttpOnly {
		t.Fatalf("the day's first visit should renew the sign-in cookie: %+v", got)
	}
	if cookieNamed(rw, signedInMark) == nil {
		t.Error("and the initials with it")
	}
	if cookieNamed(two(c, mark), signinCookie) != nil {
		t.Error("once a day, not on every page")
	}
	a.store.EndSession(c.Value) // signed out on another page, or dropped as the oldest
	if got := cookieNamed(two(c, mark), signedInMark); got == nil || got.MaxAge >= 0 {
		t.Error("an ended sign-in should clear the initials")
	}
}

// Signing out, from either button, forgets the kit page's own link too, and
// empties what the browser kept; signed-in pages say so, so the home-screen
// app keeps no copy of them (sw.js).
func TestSignOutForgetsKit(t *testing.T) {
	a, h, _ := testApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	kit := cookieNamed(do(t, h, nil, "GET", "/kit?t="+m.Token, "", nil), kitCookie)
	if kit == nil || kit.Value != m.Token {
		t.Fatalf("the kit link should be remembered: %v", kit)
	}
	for _, path := range []string{"/signout", "/membership/forget"} {
		in := signIn(t, a, h, m, "")
		if w := do(t, h, in, "GET", "/calendar", "", nil); w.Header().Get("X-Signed-In") != "1" {
			t.Errorf("a signed-in page should say so for sw.js")
		}
		r := httptest.NewRequest("POST", path, nil)
		r.AddCookie(in) // not the kit cookie: it's on /kit, so a browser doesn't send it here
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		c := cookieNamed(w, kitCookie)
		if c == nil || c.MaxAge >= 0 || c.Path != "/kit" {
			t.Errorf("%s should expire the kit cookie on /kit: %v", path, c)
		}
		if w.Header().Get("Clear-Site-Data") != `"cache"` {
			t.Errorf("%s should empty the browser's kept pages and photos", path)
		}
	}
	if w := do(t, h, nil, "GET", "/calendar", "", nil); w.Header().Get("X-Signed-In") != "" {
		t.Error("signed out: the page may be kept")
	}
	if sw, _ := webFS.ReadFile("web/static/sw.js"); !strings.Contains(string(sw), "!res.headers.get('X-Signed-In')") {
		t.Error("sw.js should keep no page made for a signed-in member")
	}
}

// Signed in, the store keeps no cookie of its own and puts no link in its
// addresses, and the browser keeps no copy of the cart: once they sign out
// (Safari, or the home-screen app), the store shows no cart.
func TestSignedInKitLeavesNothing(t *testing.T) {
	a, h, _ := testApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	in := signIn(t, a, h, m, "")
	for _, path := range []string{"/kit", "/kit?t=" + m.Token, "/kit/cart", "/kit/cart?t=" + m.Token} {
		w := do(t, h, in, "GET", path, "", nil)
		if c := cookieNamed(w, kitCookie); c != nil && c.MaxAge >= 0 {
			t.Errorf("%s signed in should keep no kit cookie: %v", path, c)
		}
		if strings.Contains(w.Body.String(), "t="+m.Token) {
			t.Errorf("%s signed in should leave the link out of the store's addresses", path)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: a member's cart should not be kept by the browser", path)
		}
	}
	w := do(t, h, in, "POST", "/signout", "", nil)
	if c := cookieNamed(w, kitCookie); c == nil || c.MaxAge >= 0 {
		t.Error("signing out should expire the kit cookie even when the browser didn't send it")
	}
	if b := do(t, h, nil, "GET", "/kit/cart", "", nil).Body.String(); strings.Contains(b, "t="+m.Token) {
		t.Error("signed out, the cart should be nobody's")
	}
}

// A member's page shows admins the last day they were on the site signed in,
// kept after they sign out.
func TestMemberPageLastOnSite(t *testing.T) {
	a, h, _ := testApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	page := func() string {
		return do(t, h, adminCookie(a), "GET", "/admin/members/"+itoa(m.ID), "", nil).Body.String()
	}
	if p := page(); !strings.Contains(p, "never signed in") {
		t.Error("a member who never signed in says so")
	}
	in := signIn(t, a, h, m, "")
	today := time.Now().In(a.cfg.Location).Format("Jan 2, 2006")
	if p := page(); !strings.Contains(p, "last on the site "+today) {
		t.Error("signing in counts as on the site")
	}
	// The day's first visit moves it on.
	old := time.Now().Add(-49 * time.Hour)
	a.store.mu.Lock()
	a.store.d.Sessions[len(a.store.d.Sessions)-1].Seen = old
	a.store.byID(m.ID).LastSeen = old
	a.store.mu.Unlock()
	if got := a.store.LastSeen(m.ID); !got.Equal(old) {
		t.Fatalf("LastSeen = %v, want %v", got, old)
	}
	do(t, h, in, "GET", "/calendar", "", nil)
	if got := a.store.LastSeen(m.ID); time.Since(got) > time.Minute {
		t.Errorf("a visit should move LastSeen on: %v", got)
	}
	a.store.EndSession(in.Value)
	if p := page(); !strings.Contains(p, "last on the site "+today) {
		t.Error("signing out keeps the date")
	}
	// Devices signed in before the date was kept on the member still count.
	a.store.mu.Lock()
	a.store.byID(m.ID).LastSeen = time.Time{}
	a.store.d.Sessions = append(a.store.d.Sessions, MemberSession{Hash: "x", Member: m.ID, Created: old, Seen: old})
	a.store.mu.Unlock()
	if got := a.store.LastSeen(m.ID); !got.Equal(old) {
		t.Errorf("a device's Seen should count: %v", got)
	}
}

// A leader named on the admin ride form gets the tools when signed in, if
// they're paid up and no other member has their name.
func TestAdminNamedLeaderSignedIn(t *testing.T) {
	a, h, _ := rideApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	o, _ := a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, 2).Format("2006-01-02"), Time: "08:00", Name: "Coffee Spin", Leaders: []Leader{{Name: "Pat Rider", SetBy: "admin"}}})
	tools := func() bool {
		page := do(t, h, signIn(t, a, h, m, ""), "GET", "/calendar/ride/"+o.Key, "", nil).Body.String()
		return strings.Contains(page, `name="status" value="on"`)
	}
	if tools() {
		t.Error("not paid up: no leader tools by name")
	}
	a.store.SetPaid(m.ID, a.cfg.ThisYear(), true)
	if !tools() {
		t.Error("the admin-named leader, signed in, should get the tools")
	}
	twin, _, _ := a.store.Join(memberDetails{Name: "pat rider", Email: "twin@example.com", Plan: "individual"}, a.cfg.ThisYear())
	a.store.SetPaid(twin.ID, a.cfg.ThisYear(), true)
	if tools() {
		t.Error("two members with the name: neither leads by name")
	}
}

func TestLeaderControlsRequireMemberIdentity(t *testing.T) {
	m := Member{ID: 7, Name: "Alex Rider"}
	for _, id := range []int{0, 8, 7} {
		c := CalRide{Leaders: []Leader{{Name: m.Name, Member: id}}}
		if (c.leaderNameFor(m) != "") != (id == m.ID) {
			t.Errorf("leader %d matched by name", id)
		}
	}
}
