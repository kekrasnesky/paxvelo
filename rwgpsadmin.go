package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"
)

// The Ride with GPS API key and token, set on Security → Connections by the
// president instead of paxvelo.conf (RWGPS_API_KEY, RWGPS_AUTH_TOKEN): once
// saved they replace the conf's (rwgpsCreds). The president types the API
// key (not the API client's secret, which only OAuth uses) and their Ride
// with GPS email and password; the site trades those for an auth token
// (rwgpsMakeToken) and keeps the key and token, never the password. Neither
// goes back to a browser.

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
}

func (a *App) rwgpsAdminView() *rwgpsAdminView {
	key, token := a.rwgpsCreds()
	s := a.store.RWGPSKeys()
	return &rwgpsAdminView{Set: key != "" && token != "", Key: maskKey(key), Saved: s.Key != "", By: s.By, At: s.At}
}

// rwgpsMakeToken asks Ride with GPS for an auth token for a key and an
// account's email and password: the token, else the problem's code.
func rwgpsMakeToken(ctx context.Context, key, email, password string) (token, problem string) {
	var body bytes.Buffer
	json.NewEncoder(&body).Encode(map[string]any{"user": map[string]string{"email": email, "password": password}})
	req, err := http.NewRequestWithContext(ctx, "POST", rwgpsBase+"/api/v1/auth_tokens.json", &body)
	if err != nil {
		return "", "rwgps-no"
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-rwgps-api-key", key)
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		log.Printf("rwgps: making a token: %v", err)
		return "", "rwgps-down"
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK, http.StatusCreated:
		var t struct {
			AuthToken struct {
				Token string `json:"auth_token"`
			} `json:"auth_token"`
		}
		if json.NewDecoder(http.MaxBytesReader(nil, res.Body, 64<<10)).Decode(&t) != nil || t.AuthToken.Token == "" {
			log.Printf("rwgps: making a token: no token in the answer")
			return "", "rwgps-down"
		}
		return t.AuthToken.Token, ""
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity:
		return "", "rwgps-no"
	case 418, http.StatusTooManyRequests:
		return "", "rwgps-blocked"
	}
	log.Printf("rwgps: making a token: %s", res.Status)
	return "", "rwgps-down"
}

// saveRWGPS saves the box: the key, email and password make a new token
// and replace the keys, Remove clears them. Then the calendar's Ride with
// GPS routes are read again with them.
func (a *App) saveRWGPS(w http.ResponseWriter, r *http.Request) {
	const to = connectionsPage
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	k := RWGPSKeys{}
	if r.FormValue("remove") == "" {
		k.Key = strings.TrimSpace(r.FormValue("key"))
		email, password := strings.TrimSpace(r.FormValue("email")), r.FormValue("password")
		if k.Key == "" || email == "" || password == "" {
			back(w, r, to+"?err=rwgps-both#rwgps")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		var problem string
		k.Token, problem = rwgpsMakeToken(ctx, k.Key, email, password)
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
