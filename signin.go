package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Member sign-in: a member types their email on /signin and gets a link that
// works once, for half an hour. Opening it shows a Sign in button (email
// scanners open every link, so loading it changes nothing); pressing it puts
// a random code in the pv_signin cookie for the whole site, for 400 days. The
// data file keeps only a hash of each code. The My membership link in club
// emails never signs anyone in, since those emails get forwarded.
//
// Signed in, a ride leader leads, cancels, emails the club and sets the
// route without typing their name or the club PIN, and a member with dues
// paid adds rides straight onto the calendar.

const (
	signinCookie    = "pv_signin"
	signedInMark    = "pv_in" // the member's initials and first name, for the top bar's circle and the home page's greeting (site.js), and their dark look (layout.html); not HttpOnly, signs nobody in
	signinLinkTTL   = 30 * time.Minute
	signinMaxAge    = 400 * 24 * time.Hour // browsers cap cookies at 400 days
	signinPerMember = 10                   // devices; the oldest goes first
	signinCodeTries = 5                    // wrong codes before a member's links stop working
	// signinCodeGrace: only the original session may retry this long, so the
	// same form sent twice (the sixth digit sends it, then a tap on Sign
	// in) doesn't answer the second time with "That code didn't work".
	signinCodeGrace = 2 * time.Minute
)

// SignInLink is an emailed sign-in link not pressed yet.
type SignInLink struct {
	Hash    string    `json:"hash"` // sha256 of the link's code
	Member  int       `json:"member"`
	Next    string    `json:"next,omitempty"` // the page to go back to
	Expires time.Time `json:"expires"`
	// Digits is a hash of the 6-digit code in the same email, for a device
	// the link doesn't open in (an iPhone home-screen app keeps its own
	// cookies; links open in Safari).
	Digits string `json:"digits,omitempty"`
	Tries  int    `json:"tries,omitempty"` // wrong codes typed for this member
	// Used is when its code signed someone in (signinCodeGrace); the link
	// itself no longer works.
	Used        time.Time `json:"used,omitempty"`
	SessionHash string    `json:"session_hash,omitempty"`
}

// codeWaiting is whether a link's code still signs in: not expired, and
// unused or used only just now.
func (l SignInLink) codeWaiting(now time.Time) bool {
	return l.Digits != "" && l.Expires.After(now) && (l.Used.IsZero() || now.Sub(l.Used) < signinCodeGrace)
}

// digitsHash hashes a typed code with its link's hash, so the same six
// digits never hash the same twice.
func sameHash(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

func digitsHash(link, digits string) string { return codeHash(link + ":" + digits) }

// MemberSession is one signed-in device.
type MemberSession struct {
	Hash    string    `json:"hash"` // sha256 of the cookie's code
	Member  int       `json:"member"`
	Created time.Time `json:"created"`
	Seen    time.Time `json:"seen"` // updated at most once a day
}

func codeHash(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

// safeNext keeps a page to go back to on this site, or "".
func safeNext(s string) string {
	if len(s) > 300 || !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.ContainsAny(s, "\\\r\n") {
		return ""
	}
	return s
}

// canSignIn is whether a member record can sign in: a member, not someone
// who only gets the newsletter.
func canSignIn(m Member) bool { return !m.newsOnly() && m.Email != "" }

// ---- Store ----

// AddSignInLink keeps a new link's hash and drops expired ones.
func (s *Store) AddSignInLink(l SignInLink) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	kept := s.d.SignInLinks[:0]
	for _, old := range s.d.SignInLinks {
		if old.Expires.After(now) && (old.Used.IsZero() || old.codeWaiting(now)) {
			kept = append(kept, old)
		}
	}
	s.d.SignInLinks = append(kept, l)
	return s.save()
}

// SignInLink finds a link that hasn't expired.
func (s *Store) SignInLink(code string) (SignInLink, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := codeHash(code)
	for _, l := range s.d.SignInLinks {
		if sameHash(l.Hash, h) && l.Used.IsZero() && l.Expires.After(time.Now()) {
			return l, true
		}
	}
	return SignInLink{}, false
}

// UseSignInLink spends a link and starts a session for its member with the
// cookie code given.
func (s *Store) UseSignInLink(code, session string) (SignInLink, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, now := codeHash(code), time.Now()
	for i, l := range s.d.SignInLinks {
		if !sameHash(l.Hash, h) {
			continue
		}
		s.d.SignInLinks = append(s.d.SignInLinks[:i], s.d.SignInLinks[i+1:]...)
		if !l.Expires.After(now) || !l.Used.IsZero() || s.byID(l.Member) == nil {
			return l, false, s.save()
		}
		s.startSession(l.Member, session, now)
		return l, true, s.save()
	}
	return SignInLink{}, false, nil
}

// UseSignInCode signs a member in with the 6-digit code from their email:
// any of their links still waiting. Too many wrong codes and their links
// stop working; they ask for a new email. A right code keeps working for
// signinCodeGrace after it's used (a form sent twice).
func (s *Store) UseSignInCode(member int, digits, session, previous string) (SignInLink, bool, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	var mine []int
	unused := 0
	for i, l := range s.d.SignInLinks {
		if l.Member == member && l.codeWaiting(now) {
			mine = append(mine, i)
			if l.Used.IsZero() {
				unused++
			}
		}
	}
	if len(mine) == 0 || s.byID(member) == nil {
		return SignInLink{}, false, fmt.Sprintf("no code waiting (%d links in all)", len(s.d.SignInLinks)), nil
	}
	used := -1 // the right code, already used
	for _, i := range mine {
		l := &s.d.SignInLinks[i]
		if !l.Used.IsZero() {
			if !sameHash(l.Digits, digitsHash(l.Hash, digits)) {
				continue
			}
			if previous != "" && sameHash(l.SessionHash, codeHash(previous)) {
				for _, se := range s.d.Sessions {
					if se.Member == member && sameHash(se.Hash, l.SessionHash) && now.Sub(se.Seen) <= signinMaxAge {
						return *l, true, "", nil
					}
				}
			}
			used = i
			continue
		}
		if sameHash(l.Digits, digitsHash(l.Hash, digits)) {
			if l.Tries >= signinCodeTries {
				return SignInLink{}, false, "right code, but too many wrong tries before it", nil
			}
			l.Used = now.UTC()
			l.SessionHash = codeHash(session)
			s.startSession(member, session, now)
			return *l, true, "", s.save()
		}
	}
	if used >= 0 { // the form sent twice: not a wrong try, and no second session
		return s.d.SignInLinks[used], false, "right code, already used", errCodeUsed
	}
	for _, i := range mine {
		if s.d.SignInLinks[i].Used.IsZero() {
			s.d.SignInLinks[i].Tries++
		}
	}
	return SignInLink{}, false, fmt.Sprintf("wrong code (%d waiting, %d just used)", unused, len(mine)-unused), s.save()
}

// errCodeUsed is a right code that already signed in, sent again from
// another session (or the same form sent twice before its cookie came back).
var errCodeUsed = errors.New("code already used")

// startSession adds a signed-in device for a member, dropping sessions not
// seen in 400 days and the member's oldest past signinPerMember. Called with
// s.mu held.
func (s *Store) startSession(member int, session string, now time.Time) {
	if m := s.byID(member); m != nil && m.FamilyOf != 0 {
		m.Unconfirmed = false
	}
	kept := s.d.Sessions[:0]
	for _, se := range s.d.Sessions {
		if now.Sub(se.Seen) > signinMaxAge {
			continue
		}
		kept = append(kept, se)
	}
	s.d.Sessions = kept
	var mine []int // this member's sessions, oldest first
	for j, se := range s.d.Sessions {
		if se.Member == member {
			mine = append(mine, j)
		}
	}
	if len(mine) >= signinPerMember {
		j := mine[0]
		s.d.Sessions = append(s.d.Sessions[:j], s.d.Sessions[j+1:]...)
	}
	s.d.Sessions = append(s.d.Sessions, MemberSession{Hash: codeHash(session), Member: member, Created: now.UTC(), Seen: now.UTC()})
	if m := s.byID(member); m != nil {
		m.LastSeen = now.UTC()
	}
}

// LastSeen is the last time a member was on the site signed in: kept on
// their record, or a device's Seen from before it was.
func (s *Store) LastSeen(member int) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	var t time.Time
	if m := s.byID(member); m != nil {
		t = m.LastSeen
	}
	for _, se := range s.d.Sessions {
		if se.Member == member && se.Seen.After(t) {
			t = se.Seen
		}
	}
	return t
}

// SessionMember finds the member a cookie's code signs in.
func (s *Store) SessionMember(code string) (Member, bool) {
	m, ok, _ := s.sessionSeen(code)
	return m, ok
}

// sessionSeen is SessionMember, and whether this was the day's first visit
// (Seen moved on), when the cookie is renewed (markSignedIn).
func (s *Store) sessionSeen(code string) (Member, bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, now := codeHash(code), time.Now()
	for i := range s.d.Sessions {
		se := &s.d.Sessions[i]
		if !sameHash(se.Hash, h) || now.Sub(se.Seen) > signinMaxAge {
			continue
		}
		m := s.byID(se.Member)
		if m == nil || !canSignIn(*m) {
			return Member{}, false, false
		}
		renewed := false
		if now.Sub(se.Seen) > 24*time.Hour {
			se.Seen = now.UTC()
			m.LastSeen = se.Seen
			s.save()
			renewed = true
		}
		return *m, true, renewed
	}
	return Member{}, false, false
}

// EndSession signs a device out.
func (s *Store) EndSession(code string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := codeHash(code)
	for i, se := range s.d.Sessions {
		if sameHash(se.Hash, h) {
			s.d.Sessions = append(s.d.Sessions[:i], s.d.Sessions[i+1:]...)
			return s.save()
		}
	}
	return nil
}

// ---- Requests ----

// signedIn is the member signed in on this device, if any.
func (a *App) signedIn(r *http.Request) (Member, bool) {
	c, err := r.Cookie(signinCookie)
	if err != nil || c.Value == "" {
		return Member{}, false
	}
	return a.store.SessionMember(c.Value)
}

// initials are the first letters of a member's first and last names.
func initials(name string) string {
	f := strings.Fields(name)
	if len(f) == 0 {
		return ""
	}
	first := func(s string) string { r := []rune(s); return strings.ToUpper(string(r[0])) }
	if len(f) == 1 {
		return first(f[0])
	}
	return first(f[0]) + first(f[len(f)-1])
}

// signedInMarkValue is "KK|Karl": the initials, then the first name, then
// "|ph=<file>" for a member with a photo (memberphoto.go), then "|dark" for
// a member who picked the dark look (look.go), last, as layout.html's first
// script looks for it at the end.
func signedInMarkValue(m Member) string {
	v := initials(m.Name) + "|" + m.FirstName()
	if m.Photo != "" {
		v += "|ph=" + m.Photo
	}
	if m.Dark {
		v += "|dark"
	}
	return url.QueryEscape(v)
}

// setSignedInMark sets (maxAge < 0: clears) the cookie site.js reads to show
// a signed-in member's initials in the top bar and "Glad you're here, Karl"
// over the home page's heading. The pages are the same for everyone, so they're filled in
// on the phone.
func (a *App) setSignedInMark(w http.ResponseWriter, m Member, maxAge int) {
	v := signedInMarkValue(m)
	if maxAge < 0 {
		v = ""
	}
	http.SetCookie(w, &http.Cookie{
		Name: signedInMark, Value: v, Path: "/", MaxAge: maxAge,
		Secure: strings.HasPrefix(a.cfg.SiteURL, "https://"), SameSite: http.SameSiteLaxMode,
	})
}

// markSignedIn keeps the initials cookie in step with the sign-in on each
// page opened: set for a device signed in before it existed, cleared once
// the sign-in has ended (signed out elsewhere, or the oldest of too many).
// The day's first visit also renews both cookies for another 400 days, so a
// device in use stays signed in; one unused for 400 days is signed out.
func (a *App) markSignedIn(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(signinCookie); err == nil && c.Value != "" && r.Method == http.MethodGet && !strings.HasPrefix(r.URL.Path, "/static/") {
			mark, _ := r.Cookie(signedInMark)
			if m, ok, renewed := a.store.sessionSeen(c.Value); ok {
				if renewed {
					a.setSigninCookie(w, c.Value, int(signinMaxAge.Seconds()))
				}
				if renewed || mark == nil || mark.Value != signedInMarkValue(m) {
					a.setSignedInMark(w, m, int(signinMaxAge.Seconds()))
				}
			} else {
				a.setSigninCookie(w, "", -1)
				if mark != nil {
					a.setSignedInMark(w, Member{}, -1)
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) setSigninCookie(w http.ResponseWriter, code string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: signinCookie, Value: code, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: strings.HasPrefix(a.cfg.SiteURL, "https://"), SameSite: http.SameSiteLaxMode,
	})
}

type signinData struct {
	State   string // "form", "sent", "link", "expired" or "in"
	Email   string
	Message string
	Next    string
	Code    string // the link's code, on its Sign in button
	Name    string // who the link or device is for
	Token   string // form token
	Out     bool   // just signed out
}

func (a *App) renderSignin(w http.ResponseWriter, status int, d signinData) {
	a.site.render(w, status, "signin", "/signin", "Sign in — "+siteName, d)
}

// signinPage is /signin: who's signed in here, or the email form.
func (a *App) signinPage(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.URL.Query().Get("next"))
	if m, ok := a.signedIn(r); ok {
		if next != "" {
			http.Redirect(w, r, next, http.StatusSeeOther)
			return
		}
		a.renderSignin(w, http.StatusOK, signinData{State: "in", Name: m.Name, Email: m.Email})
		return
	}
	a.renderSignin(w, http.StatusOK, signinData{State: "form", Next: next, Token: a.formToken(), Out: r.URL.Query().Get("out") != ""})
}

// sendSigninLink emails a member a sign-in link. It answers the same whether
// or not the address is a member's, so it can't be used to find out who is.
func (a *App) sendSigninLink(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	typed := strings.TrimSpace(r.PostFormValue("email"))
	d := signinData{State: "form", Email: typed, Next: safeNext(r.PostFormValue("next")), Token: a.formToken()}
	email, ok := cleanEmail(typed)
	switch {
	case r.PostFormValue("website") != "" || !a.validFormToken(r.PostFormValue("ft")):
		d.Message = "This page was open a long time. Try again."
	case !ok:
		d.Message = joinProblems["email"]
	case !a.limit.Allow("signin:"+clientIP(r), 5, time.Hour) || !a.limit.Allow("signin:"+email, 3, time.Hour):
		d.Message = "Too many links sent. Try again in an hour."
	default:
		if m, found := a.store.MemberByEmail(email); found && canSignIn(m) && (m.FamilyOf == 0 || !m.Unconfirmed || m.Paid()) {
			if err := a.mailSigninLink(m, d.Next); err != nil {
				d.Message = "The email didn’t send. Try again later."
				break
			}
		}
		d.State = "sent"
	}
	status := http.StatusOK
	if d.Message != "" {
		status = http.StatusBadRequest
	}
	a.renderSignin(w, status, d)
}

// addSigninLink keeps a new sign-in link and its 6-digit code for a member.
func (a *App) addSigninLink(m Member, next string) (code, digits string, err error) {
	code, digits = randHex(32), sixDigits()
	h := codeHash(code)
	err = a.store.AddSignInLink(SignInLink{Hash: h, Member: m.ID, Next: next, Expires: time.Now().Add(signinLinkTTL).UTC(), Digits: digitsHash(h, digits)})
	return code, digits, err
}

func (a *App) mailSigninLink(m Member, next string) error {
	code, digits, err := a.addSigninLink(m, next)
	if err != nil {
		return err
	}
	link := strings.TrimRight(a.cfg.SiteURL, "/") + "/signin/link?c=" + url.QueryEscape(code)
	body := fmt.Sprintf("Hi %s,\n\nPress the button to sign in to the PaxVelo website. It works once, within %d minutes.\n\n[[Sign in](%s)]\n\nOr type this code on the sign-in page: **%s**\n\nDidn't ask for it? No action is needed.",
		or(m.FirstName(), "there"), int(signinLinkTTL.Minutes()), link, digits)
	// The code is in the subject too, so the phone's notification shows it.
	return a.mailer.SendMine(mailSignIn, m, "PaxVelo sign-in code: "+digits, body)
}

// sixDigits is a random code from 000000 to 999999.
func sixDigits() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%06d", n.Int64())
}

// useSigninCode is the code box on the Check your email page.
func (a *App) useSigninCode(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	typed := strings.TrimSpace(r.PostFormValue("email"))
	d := signinData{State: "sent", Email: typed, Next: safeNext(r.PostFormValue("next"))}
	digits := strings.Map(func(c rune) rune {
		if c >= '0' && c <= '9' {
			return c
		}
		return -1
	}, r.PostFormValue("code"))
	if !a.limit.Allow("signin-code:"+clientIP(r), 10, time.Hour) {
		d.Message = "Too many tries. Try again in an hour."
		a.renderSignin(w, http.StatusTooManyRequests, d)
		return
	}
	var l SignInLink
	ok := false
	// Why a code was refused goes to the server log, by member number only.
	email, valid := cleanEmail(typed)
	m, found := a.store.MemberByEmail(email)
	switch {
	case !valid:
		log.Printf("sign-in code refused: no email address with it")
	case len(digits) != 6:
		log.Printf("sign-in code refused: %d digits", len(digits))
	case !found:
		log.Printf("sign-in code refused: the address isn't a member's")
	case !canSignIn(m):
		log.Printf("sign-in code refused: member %d can't sign in (newsletter only)", m.ID)
	default:
		session := randHex(32)
		var err error
		var why string
		previous := ""
		if c, e := r.Cookie(signinCookie); e == nil {
			previous = c.Value
		}
		if l, ok, why, err = a.store.UseSignInCode(m.ID, digits, session, previous); err == nil && ok {
			if !sameHash(l.SessionHash, codeHash(session)) {
				session = previous
			}
			a.setSigninCookie(w, session, int(signinMaxAge.Seconds()))
			a.setSignedInMark(w, m, int(signinMaxAge.Seconds()))
			a.rememberMember(w, m.Token, int(signinMaxAge.Seconds()))
		} else if errors.Is(err, errCodeUsed) {
			// Sent twice: the first answer's cookie signs this browser in;
			// on any other it's just the page, signed out.
			http.Redirect(w, r, or(l.Next, or(d.Next, "/signin")), http.StatusSeeOther)
			return
		} else {
			ok = false
			if err != nil {
				why = err.Error()
			}
			log.Printf("sign-in code refused: member %d, %s", m.ID, why)
		}
	}
	if !ok {
		d.Message = "That code didn’t work. Check it, or send a new email."
		a.renderSignin(w, http.StatusBadRequest, d)
		return
	}
	http.Redirect(w, r, or(l.Next, or(d.Next, "/signin")), http.StatusSeeOther)
}

// signinLinkPage is the emailed link: a Sign in button, so an email scanner
// opening it signs nobody in.
func (a *App) signinLinkPage(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("c")
	l, ok := a.store.SignInLink(code)
	m, found := a.store.MemberByID(l.Member)
	if !ok || !found || !canSignIn(m) {
		a.renderSignin(w, http.StatusOK, signinData{State: "expired", Token: a.formToken()})
		return
	}
	// The code is in the address: keep it from other sites. (no-referrer would
	// make the button post with Origin: null, which sameOrigin refuses.)
	w.Header().Set("Referrer-Policy", "same-origin")
	a.renderSignin(w, http.StatusOK, signinData{State: "link", Code: code, Name: m.Name})
}

// useSigninLink is the Sign in button: it spends the link and signs this
// device in.
func (a *App) useSigninLink(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	session := randHex(32)
	l, ok, err := a.store.UseSignInLink(r.PostFormValue("c"), session)
	if err != nil || !ok {
		a.renderSignin(w, http.StatusOK, signinData{State: "expired", Token: a.formToken()})
		return
	}
	a.setSigninCookie(w, session, int(signinMaxAge.Seconds()))
	if m, found := a.store.MemberByID(l.Member); found {
		a.setSignedInMark(w, m, int(signinMaxAge.Seconds()))
		a.rememberMember(w, m.Token, int(signinMaxAge.Seconds())) // My Membership opens their page too
	}
	next := l.Next
	if next == "" {
		next = "/signin"
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

// signOut signs this device out, and forgets its My Membership page.
func (a *App) signOut(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	a.forgetSignin(w, r)
	a.rememberMember(w, "", -1)
	http.Redirect(w, r, "/signin?out=1", http.StatusSeeOther)
}

func (a *App) forgetSignin(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(signinCookie); err == nil {
		if c.Value != "" {
			a.store.EndSession(c.Value)
		}
		a.setSigninCookie(w, "", -1)
	}
	if _, err := r.Cookie(signedInMark); err == nil {
		a.setSignedInMark(w, Member{}, -1)
	}
	// The kit page's own link (kitpage.go), always: it lives on /kit, so the
	// browser never sends it here and there's no telling whether it's kept.
	a.rememberKit(w, "", -1)
	// Pages kept for no signal and photos in the browser's cache may show
	// what only members see (sw.js keeps none made for a signed-in member
	// now, but a copy from before may linger).
	w.Header().Set("Clear-Site-Data", `"cache"`)
}

// leaderAs is the name a signed-in member leads this ride under, or "": a
// spot they took signed in or, for a spot named on the admin ride form (no
// member on it), a paid-up member who is the club's only one with that name.
func (a *App) leaderAs(r *http.Request, c CalRide) string {
	m, ok := a.signedIn(r)
	if !ok {
		return ""
	}
	if name := c.leaderNameFor(m); name != "" {
		return name
	}
	if !m.Paid() {
		return ""
	}
	for _, l := range c.Leaders {
		if l.Member == 0 && sameLeader(l, m.Name) && a.store.onlyMemberNamed(m.ID, m.Name) {
			return l.Name
		}
	}
	return ""
}

// onlyMemberNamed is whether no other member has this member's name.
func (s *Store) onlyMemberNamed(id int, name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.d.Members {
		if m.ID != id && sameLeader(Leader{Name: m.Name}, name) {
			return false
		}
	}
	return true
}

// leaderNameFor is the name a member leads this ride under: a spot they took
// signed in. A name alone cannot authorize leader actions.
func (c CalRide) leaderNameFor(m Member) string {
	for _, l := range c.Leaders {
		if l.Member == m.ID && m.ID != 0 {
			return l.Name
		}
	}
	return ""
}

// signinCodeRe is a sign-in code at the end of an email's subject.
var signinCodeRe = regexp.MustCompile(`(code:? )[0-9]{6}$`)

// hideSigninCode keeps a sign-in code out of the sent log and server log:
// admins see the subject there, and the code signs its member in.
func hideSigninCode(subject string) string {
	return signinCodeRe.ReplaceAllString(subject, "${1}······")
}
