package main

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Security → Connections: every outside service the site talks to, in one
// place, for the president only (they're the site's keys). Strava (its app's ID and secret, and the connection
// that imports the club's events), Ride with GPS (rwgpsadmin.go), Instagram
// through Behold (instafeed.go), card dues on Stripe and the PayPal links
// (paysettings.go), and, read only, the Brevo
// email login and the calendar API key, which stay in paxvelo.conf (a wrong
// email login would stop the emails that let admins back in). Each form keeps
// its own address; they all come back here.

const connectionsPage = "/admin/connections"

// StravaApp is the Strava API application's ID and secret, typed here
// instead of paxvelo.conf (STRAVA_CLIENT_ID, STRAVA_CLIENT_SECRET): once
// saved they replace the conf's (stravaApp).
type StravaApp struct {
	ClientID string    `json:"client_id,omitempty"`
	Secret   string    `json:"secret,omitempty"`
	By       string    `json:"by,omitempty"`
	At       time.Time `json:"at,omitzero"`
}

func (s *Store) StravaApp() StravaApp {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.StravaApp
}

func (s *Store) SetStravaApp(p StravaApp) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.StravaApp = p
	return s.save()
}

// stravaApp is the Strava application the site uses: the saved one, else
// the conf's.
func (a *App) stravaApp() (id, secret string) {
	if p := a.store.StravaApp(); p.ClientID != "" && p.Secret != "" {
		return p.ClientID, p.Secret
	}
	return a.cfg.StravaClientID, a.cfg.StravaClientSecret
}

// connectionsView is the Connections page.
type connectionsView struct {
	StravaID     string
	StravaSecret string // masked
	StravaSaved  bool   // typed here, not in paxvelo.conf
	StravaBy     string
	StravaAt     time.Time
	StravaHook   string // the callback domain Strava's app needs
	EmailOn      bool
	EmailFrom    string
	EmailLogin   string
	APIOn        bool
	Back         *Member // came from a member whose auto-renew is waiting on Stripe (renewstop.go)
}

func (a *App) connectionsPage(w http.ResponseWriter, r *http.Request) {
	id, secret := a.stravaApp()
	s := a.store.StravaApp()
	c := &connectionsView{StravaID: id, StravaSecret: maskKey(secret), StravaSaved: s.ClientID != "", StravaBy: s.By, StravaAt: s.At,
		StravaHook: a.siteHost(), EmailOn: a.cfg.SMTPHost != "", EmailFrom: a.cfg.FromEmail, EmailLogin: a.cfg.SMTPUser, APIOn: a.cfg.CalendarAPIKey != ""}
	if i := strings.IndexAny(c.StravaHook, ":/"); i >= 0 {
		c.StravaHook = c.StravaHook[:i]
	}
	v := adminView{Title: "Connections", Tab: "connections", Connections: c, StravaReady: a.stravaReady(), RWGPS: a.rwgpsAdminView(), Garmin: a.garminAdminView()}
	if l, ok := a.store.StravaLink(); ok {
		v.StravaLink = &l
	}
	if l, ok := a.store.InstagramLink(); ok {
		v.InstagramLink = &l
	}
	if p := a.paySetupView(r); p.Can {
		v.PaySetup = &p
	}
	v.Flash, v.Error = flashFrom(r)
	if id, _ := strconv.Atoi(r.URL.Query().Get("member")); id > 0 {
		if m, ok := a.store.MemberByID(id); ok {
			c.Back = &m
		}
	}
	a.renderAdmin(w, r, http.StatusOK, "connections", v)
}

// saveStravaApp saves the Strava application's ID and secret. A blank secret
// keeps the one there; Remove goes back to paxvelo.conf's.
func (a *App) saveStravaApp(w http.ResponseWriter, r *http.Request) {
	const to = connectionsPage
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	p := StravaApp{}
	if r.FormValue("remove") == "" {
		_, secret := a.stravaApp()
		p.ClientID = strings.TrimSpace(r.FormValue("client_id"))
		p.Secret = or(strings.TrimSpace(r.FormValue("secret")), secret)
		if p.ClientID == "" || p.Secret == "" || strings.Trim(p.ClientID, "0123456789") != "" {
			back(w, r, to+"?err=strava-app#strava")
			return
		}
		p.By, _ = a.adminName(r)
		p.At = time.Now()
	}
	if err := a.store.SetStravaApp(p); err != nil {
		back(w, r, to+"?err=save#strava")
		return
	}
	back(w, r, to+"?ok=strava-app#strava")
}
