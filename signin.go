package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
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
	signinLinkTTL   = 30 * time.Minute
	signinMaxAge    = 400 * 24 * time.Hour // browsers cap cookies at 400 days
	signinPerMember = 10                   // devices; the oldest goes first
)

// SignInLink is an emailed sign-in link not pressed yet.
type SignInLink struct {
	Hash    string    `json:"hash"` // sha256 of the link's code
	Member  int       `json:"member"`
	Next    string    `json:"next,omitempty"` // the page to go back to
	Expires time.Time `json:"expires"`
}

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
		if old.Expires.After(now) {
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
		if l.Hash == h && l.Expires.After(time.Now()) {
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
		if l.Hash != h {
			continue
		}
		s.d.SignInLinks = append(s.d.SignInLinks[:i], s.d.SignInLinks[i+1:]...)
		if !l.Expires.After(now) || s.byID(l.Member) == nil {
			return l, false, s.save()
		}
		var mine []int // this member's sessions, oldest first
		kept := s.d.Sessions[:0]
		for _, se := range s.d.Sessions {
			if now.Sub(se.Seen) > signinMaxAge {
				continue
			}
			kept = append(kept, se)
		}
		s.d.Sessions = kept
		for j, se := range s.d.Sessions {
			if se.Member == l.Member {
				mine = append(mine, j)
			}
		}
		if len(mine) >= signinPerMember {
			j := mine[0]
			s.d.Sessions = append(s.d.Sessions[:j], s.d.Sessions[j+1:]...)
		}
		s.d.Sessions = append(s.d.Sessions, MemberSession{Hash: codeHash(session), Member: l.Member, Created: now.UTC(), Seen: now.UTC()})
		return l, true, s.save()
	}
	return SignInLink{}, false, nil
}

// SessionMember finds the member a cookie's code signs in.
func (s *Store) SessionMember(code string) (Member, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, now := codeHash(code), time.Now()
	for i := range s.d.Sessions {
		se := &s.d.Sessions[i]
		if se.Hash != h || now.Sub(se.Seen) > signinMaxAge {
			continue
		}
		m := s.byID(se.Member)
		if m == nil || !canSignIn(*m) {
			return Member{}, false
		}
		if now.Sub(se.Seen) > 24*time.Hour {
			se.Seen = now.UTC()
			s.save()
		}
		return *m, true
	}
	return Member{}, false
}

// EndSession signs a device out.
func (s *Store) EndSession(code string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := codeHash(code)
	for i, se := range s.d.Sessions {
		if se.Hash == h {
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
		if m, found := a.store.MemberByEmail(email); found && canSignIn(m) {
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

func (a *App) mailSigninLink(m Member, next string) error {
	code := randHex(32)
	if err := a.store.AddSignInLink(SignInLink{Hash: codeHash(code), Member: m.ID, Next: next, Expires: time.Now().Add(signinLinkTTL).UTC()}); err != nil {
		return err
	}
	link := strings.TrimRight(a.cfg.SiteURL, "/") + "/signin/link?c=" + url.QueryEscape(code)
	body := fmt.Sprintf("Hi %s,\n\nPress the button to sign in to the PaxVelo website on the device you asked from. It works once, within %d minutes.\n\n[[Sign in](%s)]\n\nDidn't ask for it? No action is needed.",
		or(m.FirstName(), "there"), int(signinLinkTTL.Minutes()), link)
	return a.mailer.SendMine(mailSignIn, m, "Sign in to PaxVelo", body)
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
}

// leaderAs is the name a signed-in member leads this ride under, or "".
func (a *App) leaderAs(r *http.Request, c CalRide) string {
	m, ok := a.signedIn(r)
	if !ok {
		return ""
	}
	return c.leaderNameFor(m)
}

// leaderNameFor is the name a member leads this ride under: a spot they took
// signed in, else one with their name.
func (c CalRide) leaderNameFor(m Member) string {
	for _, l := range c.Leaders {
		if l.Member == m.ID && m.ID != 0 {
			return l.Name
		}
	}
	for _, l := range c.Leaders {
		if sameLeader(l, m.Name) {
			return l.Name
		}
	}
	return ""
}
