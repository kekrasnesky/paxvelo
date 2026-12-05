package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Connect Ride with GPS: a signed-in member (signin.go) connects their own
// Ride with GPS account on My routes, and their public routes join My routes
// (myroutes.go) by themselves, newest first, kept up to date while it stays
// connected. It's OAuth (ridewithgps.com/api/v1/doc/authentication): the
// president saves the API client's Client ID and Client Secret on Security →
// Connections and adds the redirect address shown there to the client's
// Redirect URIs. Ride with GPS's tokens don't expire; a refused one marks the
// connection to reconnect.
//
// Only public routes come in, the same as the club's library: a ride page
// shows only routes anyone can open. Routes a member removes stay removed
// (SavedRoute.Hidden); disconnecting takes the imported routes off again,
// except ones put on a ride.

const (
	rwgpsStateCookie = "pv_rwgps"
	rwgpsImportMax   = 200            // routes, the most recently changed
	rwgpsResync      = time.Hour      // My routes reads the list again after this
	rwgpsDaily       = 24 * time.Hour // rwgpsLoop, for members who don't look
)

// RWGPSApp is the API client's OAuth ID and secret, typed on Connections.
type RWGPSApp struct {
	ClientID string    `json:"client_id,omitempty"`
	Secret   string    `json:"secret,omitempty"`
	By       string    `json:"by,omitempty"`
	At       time.Time `json:"at,omitzero"`
}

// RWGPSMember is a member's connected Ride with GPS account.
type RWGPSMember struct {
	Member    int       `json:"member"`
	User      int64     `json:"user,omitempty"` // their Ride with GPS user ID
	Token     string    `json:"token"`
	Connected time.Time `json:"connected"`
	Read      time.Time `json:"read,omitzero"`    // their route list, last read
	Routes    int       `json:"routes,omitempty"` // public routes it had
	Broken    bool      `json:"broken,omitempty"` // Ride with GPS refused the token
}

// ---- Store ----

func (s *Store) RWGPSApp() RWGPSApp {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.RWGPSApp
}

func (s *Store) SetRWGPSApp(p RWGPSApp) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.RWGPSApp = p
	return s.save()
}

// RWGPSMember is a member's connection, if they have one.
func (s *Store) RWGPSMember(member int) (RWGPSMember, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.d.RWGPSMembers {
		if l.Member == member {
			return l, true
		}
	}
	return RWGPSMember{}, false
}

// RWGPSMembers is every connection, for the daily read.
func (s *Store) RWGPSMembers() []RWGPSMember {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]RWGPSMember(nil), s.d.RWGPSMembers...)
}

// SetRWGPSMember adds or replaces a member's connection.
func (s *Store) SetRWGPSMember(l RWGPSMember) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.d.RWGPSMembers {
		if s.d.RWGPSMembers[i].Member == l.Member {
			s.d.RWGPSMembers[i] = l
			return s.save()
		}
	}
	s.d.RWGPSMembers = append(s.d.RWGPSMembers, l)
	return s.save()
}

// DropRWGPSMember ends a member's connection and takes its routes off their
// shelf, except ones they put on a ride, which become their own.
func (s *Store) DropRWGPSMember(member int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.d.RWGPSMembers[:0]
	for _, l := range s.d.RWGPSMembers {
		if l.Member != member {
			kept = append(kept, l)
		}
	}
	s.d.RWGPSMembers = kept
	shelf := s.d.SavedRoutes[:0]
	for _, sr := range s.d.SavedRoutes {
		if sr.Member == member && sr.From == fromRWGPS {
			if sr.Used.IsZero() || sr.Hidden {
				continue
			}
			sr.From = ""
		}
		shelf = append(shelf, sr)
	}
	s.d.SavedRoutes = shelf
	return s.save()
}

// ImportRoutes makes a member's imported routes the list given (newest
// first, Added = when Ride with GPS last changed it): new ones join, ones
// gone from the list leave unless they were put on a ride, and ones the
// member removed stay removed.
func (s *Store) ImportRoutes(member int, list []SavedRoute) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	in := map[string]SavedRoute{}
	for _, sr := range list {
		in[sr.Route] = sr
	}
	seen := map[string]bool{}
	shelf := s.d.SavedRoutes[:0]
	for _, sr := range s.d.SavedRoutes {
		if sr.Member == member {
			seen[sr.Route] = true
			if got, ok := in[sr.Route]; ok && sr.From == fromRWGPS {
				sr.Added = got.Added
			} else if !ok && sr.From == fromRWGPS && sr.Used.IsZero() && !sr.Hidden {
				continue
			}
		}
		shelf = append(shelf, sr)
	}
	for _, sr := range list {
		if !seen[sr.Route] {
			sr.Member, sr.From = member, fromRWGPS
			shelf = append(shelf, sr)
		}
	}
	s.d.SavedRoutes = shelf
	return s.save()
}

// ---- Ride with GPS ----

// rwgpsOAuth is the OAuth client the site uses, or "" when it's not set.
func (a *App) rwgpsOAuth() (id, secret string) {
	p := a.store.RWGPSApp()
	return p.ClientID, p.Secret
}

func (a *App) rwgpsRedirect() string {
	return strings.TrimRight(a.cfg.SiteURL, "/") + "/my-routes/rwgps/back"
}

// rwgpsPost posts JSON to Ride with GPS's OAuth endpoints.
func rwgpsPost(ctx context.Context, path string, body, out any) (int, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", rwgpsBase+path, bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return res.StatusCode, fmt.Errorf("ride with gps answered %s", res.Status)
	}
	if out == nil {
		return res.StatusCode, nil
	}
	return res.StatusCode, json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
}

// rwgpsUserGet reads the API as a connected member.
func (a *App) rwgpsUserGet(ctx context.Context, token, path string, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", rwgpsBase+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	if key, _ := a.rwgpsCreds(); key != "" {
		req.Header.Set("x-rwgps-api-key", key)
	}
	res, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return res.StatusCode, fmt.Errorf("ride with gps answered %s", res.Status)
	}
	return res.StatusCode, json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(out)
}

// syncRWGPSMember reads a member's public routes into My routes and the
// site's routes, then fills in the shapes it doesn't have yet.
func (a *App) syncRWGPSMember(ctx context.Context, l RWGPSMember) error {
	type item struct {
		ID            json.Number `json:"id"`
		Name          string      `json:"name"`
		Distance      float64     `json:"distance"`
		ElevationGain float64     `json:"elevation_gain"`
		Visibility    string      `json:"visibility"`
		UpdatedAt     time.Time   `json:"updated_at"`
	}
	var all []item
	for page := 1; page <= 5; page++ {
		var list struct {
			Routes []item `json:"routes"`
			Meta   struct {
				Pagination struct {
					Next string `json:"next_page_url"`
				} `json:"pagination"`
			} `json:"meta"`
		}
		code, err := a.rwgpsUserGet(ctx, l.Token, fmt.Sprintf("/api/v1/routes.json?visibility=public&archived=false&page_size=200&page=%d", page), &list)
		if code == http.StatusUnauthorized {
			l.Broken = true
			a.store.SetRWGPSMember(l)
			return err
		}
		if err != nil {
			return err
		}
		all = append(all, list.Routes...)
		if list.Meta.Pagination.Next == "" {
			break
		}
	}
	var shelf []SavedRoute
	now := time.Now().UTC()
	for _, r := range all {
		name := cleanName(r.Name)
		if r.Visibility != "public" || r.ID.String() == "" || name == "" {
			continue
		}
		id := rwgpsPrefix + r.ID.String()
		rt := Route{ID: id, Name: name, Distance: r.Distance, Elevation: r.ElevationGain, Map: rwgpsMapURL(id), Checked: now}
		if old := a.store.route(id); old != nil {
			rt.Line = old.Line
		}
		a.store.saveRoute(rt)
		at := r.UpdatedAt
		if at.IsZero() {
			at = now
		}
		shelf = append(shelf, SavedRoute{Route: id, Added: at.UTC()})
	}
	sort.SliceStable(shelf, func(i, j int) bool { return shelf[i].Added.After(shelf[j].Added) })
	if len(shelf) > rwgpsImportMax {
		shelf = shelf[:rwgpsImportMax]
	}
	if err := a.store.ImportRoutes(l.Member, shelf); err != nil {
		return err
	}
	l.Read, l.Routes, l.Broken = now, len(shelf), false
	if err := a.store.SetRWGPSMember(l); err != nil {
		return err
	}
	for _, sr := range shelf { // shapes, for the thumbnails
		if ctx.Err() != nil {
			break
		}
		if r := a.store.route(sr.Route); r == nil || r.Line != "" {
			continue
		}
		var p struct {
			Polyline struct {
				Data string `json:"data"`
			} `json:"polyline"`
		}
		_, n, _ := rwgpsParts(sr.Route)
		if _, err := a.rwgpsUserGet(ctx, l.Token, "/api/v1/routes/"+n+"/polyline.json", &p); err != nil || p.Polyline.Data == "" {
			continue
		}
		if r := a.store.route(sr.Route); r != nil {
			r.Line = p.Polyline.Data
			a.store.saveRoute(*r)
		}
	}
	return nil
}

// syncRWGPSSoon reads a member's routes in the background, once at a time.
func (a *App) syncRWGPSSoon(l RWGPSMember) {
	if !a.limit.Allow(fmt.Sprintf("rwgpssync:%d", l.Member), 1, 2*time.Minute) {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if err := a.syncRWGPSMember(ctx, l); err != nil {
			log.Printf("rwgps: member %d's routes: %v", l.Member, err)
		}
	}()
}

// syncRWGPSMembers reads every connection not read in a day (rwgpsLoop).
func (a *App) syncRWGPSMembers(ctx context.Context) {
	for _, l := range a.store.RWGPSMembers() {
		if l.Broken || time.Since(l.Read) < rwgpsDaily || ctx.Err() != nil {
			continue
		}
		if err := a.syncRWGPSMember(ctx, l); err != nil {
			log.Printf("rwgps: member %d's routes: %v", l.Member, err)
		}
	}
}

// ---- Pages ----

// connectRWGPS sends a signed-in member to Ride with GPS to approve the
// site. A short cookie proves the answer that comes back is theirs.
func (a *App) connectRWGPS(w http.ResponseWriter, r *http.Request) {
	m, ok := a.signedIn(r)
	id, _ := a.rwgpsOAuth()
	switch {
	case !sameOrigin(r):
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	case !ok:
		http.Redirect(w, r, "/signin?next=/my-routes", http.StatusSeeOther)
		return
	case id == "":
		http.Redirect(w, r, "/my-routes", http.StatusSeeOther)
		return
	}
	state := randHex(16)
	ret := base64.RawURLEncoding.EncodeToString([]byte(safeNext(r.URL.Query().Get("return")))) // the form it started from
	http.SetCookie(w, &http.Cookie{Name: rwgpsStateCookie, Value: fmt.Sprintf("%d.%s.%s", m.ID, state, ret), Path: "/my-routes/rwgps", MaxAge: 600,
		HttpOnly: true, Secure: strings.HasPrefix(a.cfg.SiteURL, "https://"), SameSite: http.SameSiteLaxMode})
	q := url.Values{"client_id": {id}, "redirect_uri": {a.rwgpsRedirect()}, "response_type": {"code"}, "state": {state}}
	http.Redirect(w, r, rwgpsBase+"/oauth/authorize?"+q.Encode(), http.StatusSeeOther)
}

// rwgpsBack is where Ride with GPS sends the member back: the code becomes
// their token, and their routes come in.
func (a *App) rwgpsBack(w http.ResponseWriter, r *http.Request) {
	m, ok := a.signedIn(r)
	if !ok {
		http.Redirect(w, r, "/signin?next=/my-routes", http.StatusSeeOther)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: rwgpsStateCookie, Path: "/my-routes/rwgps", MaxAge: -1, HttpOnly: true})
	c, err := r.Cookie(rwgpsStateCookie)
	q := r.URL.Query()
	who, state, _ := strings.Cut(func() string {
		if err != nil {
			return ""
		}
		return c.Value
	}(), ".")
	state, ret64, _ := strings.Cut(state, ".")
	ret, _ := base64.RawURLEncoding.DecodeString(ret64)
	code := q.Get("code")
	switch {
	case q.Get("error") != "":
		http.Redirect(w, r, "/my-routes?err=rwgps-no", http.StatusSeeOther)
		return
	case who != fmt.Sprint(m.ID) || state == "" || (q.Get("state") != "" && q.Get("state") != state) || code == "":
		// Only an answer to this member's own Connect, from this browser,
		// in the last 10 minutes.
		http.Redirect(w, r, "/my-routes?err=rwgps-failed", http.StatusSeeOther)
		return
	}
	id, secret := a.rwgpsOAuth()
	var tok struct {
		AccessToken string `json:"access_token"`
		UserID      int64  `json:"user_id"`
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	_, err = rwgpsPost(ctx, "/oauth/token.json", map[string]string{"grant_type": "authorization_code", "code": code,
		"client_id": id, "client_secret": secret, "redirect_uri": a.rwgpsRedirect()}, &tok)
	if err != nil || tok.AccessToken == "" {
		log.Printf("rwgps: connecting member %d: %v", m.ID, err)
		http.Redirect(w, r, "/my-routes?err=rwgps-failed", http.StatusSeeOther)
		return
	}
	l := RWGPSMember{Member: m.ID, User: tok.UserID, Token: tok.AccessToken, Connected: time.Now().UTC()}
	if err := a.store.SetRWGPSMember(l); err != nil {
		http.Redirect(w, r, "/my-routes?err=rwgps-failed", http.StatusSeeOther)
		return
	}
	log.Printf("rwgps: member %d connected Ride with GPS", m.ID)
	a.syncRWGPSSoon(l)
	if to := safeNext(string(ret)); to != "" && !strings.Contains(to, "?") { // back to the ride form
		http.Redirect(w, r, to+"?ok=rwgps", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/my-routes?ok=rwgps", http.StatusSeeOther)
}

// disconnectRWGPS ends a member's connection, and asks Ride with GPS to
// forget the token.
func (a *App) disconnectRWGPS(w http.ResponseWriter, r *http.Request) {
	m, ok := a.signedIn(r)
	switch {
	case !sameOrigin(r):
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	case !ok:
		http.Redirect(w, r, "/signin?next=/my-routes", http.StatusSeeOther)
		return
	}
	if l, ok := a.store.RWGPSMember(m.ID); ok {
		id, secret := a.rwgpsOAuth()
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		if _, err := rwgpsPost(ctx, "/oauth/revoke.json", map[string]string{"client_id": id, "client_secret": secret, "token": l.Token}, nil); err != nil {
			log.Printf("rwgps: revoking member %d's token: %v", m.ID, err)
		}
		cancel()
	}
	a.store.DropRWGPSMember(m.ID)
	http.Redirect(w, r, "/my-routes?ok=rwgps-off", http.StatusSeeOther)
}

// saveRWGPSApp saves the OAuth client on Connections. A blank secret keeps
// the one there.
func (a *App) saveRWGPSApp(w http.ResponseWriter, r *http.Request) {
	const to = connectionsPage
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	p := RWGPSApp{}
	if r.FormValue("remove") == "" {
		_, secret := a.rwgpsOAuth()
		p.ClientID = strings.TrimSpace(r.FormValue("client_id"))
		p.Secret = or(strings.TrimSpace(r.FormValue("secret")), secret)
		if p.ClientID == "" || p.Secret == "" {
			back(w, r, to+"?err=rwgps-app#rwgps")
			return
		}
		p.By, _ = a.adminName(r)
		p.At = time.Now()
	}
	if err := a.store.SetRWGPSApp(p); err != nil {
		back(w, r, to+"?err=save#rwgps")
		return
	}
	back(w, r, to+"?ok=rwgps-app#rwgps")
}
