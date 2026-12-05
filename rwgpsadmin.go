package main

import (
	"context"
	"log"
	"net/http"
	"strings"
	"time"
)

// The Ride with GPS API key and token, typed on Security → Connections by the
// president instead of paxvelo.conf (RWGPS_API_KEY, RWGPS_AUTH_TOKEN): once
// saved they replace the conf's (rwgpsCreds). Both come from the API
// client's page on ridewithgps.com/api/api_clients: the "API key" (not the
// "API secret", which only OAuth uses) and a token from its "Create new Auth
// Token" button, which works for accounts that sign in with Google and have
// no password. They're tried on Ride with GPS before they're kept, and never
// go back to a browser.

type RWGPSKeys struct {
	Key   string    `json:"key,omitempty"`
	Token string    `json:"token,omitempty"`
	By    string    `json:"by,omitempty"`
	At    time.Time `json:"at,omitzero"`
}

func (s *Store) RWGPSKeys() RWGPSKeys {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.RWGPS
}

func (s *Store) SetRWGPSKeys(k RWGPSKeys) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.RWGPS = k
	return s.save()
}

// rwgpsCreds is the key and token the site reads Ride with GPS with: the
// saved ones, else the conf's, else none (the public pages).
func (a *App) rwgpsCreds() (key, token string) {
	if k := a.store.RWGPSKeys(); k.Key != "" && k.Token != "" {
		return k.Key, k.Token
	}
	return a.cfg.RWGPSKey, a.cfg.RWGPSToken
}

// rwgpsAdminView is the Ride with GPS box on Admin → Rides.
type rwgpsAdminView struct {
	Set   bool
	Key   string // masked
	Saved bool   // typed here, not in paxvelo.conf
	By    string
	At    time.Time
	// Members connecting their own accounts (rwgpsconnect.go)
	AppID, AppSecret string // the secret masked
	AppBy            string
	AppAt            time.Time
	Redirect         string // for the API client's Redirect URIs
	Members          int    // connected
}

func (a *App) rwgpsAdminView() *rwgpsAdminView {
	key, token := a.rwgpsCreds()
	s, p := a.store.RWGPSKeys(), a.store.RWGPSApp()
	return &rwgpsAdminView{Set: key != "" && token != "", Key: maskKey(key), Saved: s.Key != "", By: s.By, At: s.At,
		AppID: p.ClientID, AppSecret: maskKey(p.Secret), AppBy: p.By, AppAt: p.At, Redirect: a.rwgpsRedirect(), Members: len(a.store.RWGPSMembers())}
}

// rwgpsTry asks Ride with GPS who a key and token belong to: "" when it
// answers, else the problem's code.
func rwgpsTry(ctx context.Context, key, token string) string {
	req, err := http.NewRequestWithContext(ctx, "GET", rwgpsBase+"/api/v1/users/current.json", nil)
	if err != nil {
		return "rwgps-no"
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("x-rwgps-api-key", key)
	req.Header.Set("x-rwgps-auth-token", token)
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		log.Printf("rwgps: trying the keys: %v", err)
		return "rwgps-down"
	}
	res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
		return ""
	case http.StatusUnauthorized, http.StatusForbidden:
		return "rwgps-no"
	case 418, http.StatusTooManyRequests:
		return "rwgps-blocked"
	}
	log.Printf("rwgps: trying the keys: %s", res.Status)
	return "rwgps-down"
}

// saveRWGPS saves the box: both boxes filled replaces the keys (once Ride
// with GPS takes them), Remove clears them. Then the calendar's Ride with
// GPS routes are read again with them.
func (a *App) saveRWGPS(w http.ResponseWriter, r *http.Request) {
	const to = connectionsPage
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	k := RWGPSKeys{}
	if r.FormValue("remove") == "" {
		k.Key, k.Token = strings.TrimSpace(r.FormValue("key")), strings.TrimSpace(r.FormValue("token"))
		if k.Key == "" || k.Token == "" {
			back(w, r, to+"?err=rwgps-both#rwgps")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		problem := rwgpsTry(ctx, k.Key, k.Token)
		cancel()
		if problem != "" {
			back(w, r, to+"?err="+problem+"#rwgps")
			return
		}
		k.By, _ = a.adminName(r)
		k.At = time.Now()
	}
	if err := a.store.SetRWGPSKeys(k); err != nil {
		back(w, r, to+"?err=save#rwgps")
		return
	}
	log.Printf("rwgps: API keys %s by %s", map[bool]string{true: "removed", false: "saved"}[k.Key == ""], or(k.By, "an admin"))
	if k.Key != "" {
		go a.rereadRWGPS()
	}
	go a.readRWGPSLibraryNow() // the Route box's list (rwgpslibrary.go); emptied when the keys go
	back(w, r, to+"?ok=rwgps#rwgps")
}

// rereadRWGPS reads the calendar's Ride with GPS routes again, after new
// keys, so the ones the public pages kept from the site fill in now.
func (a *App) rereadRWGPS() {
	n := 0
	for _, id := range a.store.rideRouteIDs() {
		if !isRWGPS(id) || n >= 50 {
			continue
		}
		n++
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		a.readRWGPS(ctx, id)
		cancel()
	}
}
