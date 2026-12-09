package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Sign-in for the MCP connector (mcp.go), so the president can use the club's
// numbers from Claude.
//
// It's OAuth 2.1 with PKCE, the way Claude's custom connectors sign in:
//
//	GET  /.well-known/oauth-protected-resource   where to sign in for /mcp
//	GET  /.well-known/oauth-authorization-server the endpoints below
//	POST /oauth/register                         Claude registers itself (no secret)
//	GET  /admin/connect                          the president presses Allow
//	POST /oauth/token                            a code or refresh token → an access token
//
// Nothing is stored. Client IDs, codes and tokens are signed with a key made
// from the admin login key (sessionKey), so changing ADMIN_PASSWORD ends them
// all, and each token holds the president's account and password generation,
// so a new password (or handing on the presidency) ends theirs. Only the
// president's own account can connect, never the setup password, and only
// Claude's own sign-in callbacks may receive a code.

const (
	mcpScope       = "club.read"
	mcpCodeLife    = 5 * time.Minute
	mcpAccessLife  = time.Hour
	mcpRefreshLife = 30 * 24 * time.Hour
	connectCookie  = "pv_connect" // the Allow page to go back to after logging in
)

// mcpRedirects are the only addresses a sign-in code may be sent to: Claude's.
var mcpRedirects = map[string]bool{
	"https://claude.ai/api/mcp/auth_callback":  true,
	"https://claude.com/api/mcp/auth_callback": true,
}

// mcpGrant is what a client ID, code or token says, signed.
type mcpGrant struct {
	Kind      string   `json:"k"`           // client, code, access, refresh
	Redirects []string `json:"r,omitempty"` // client: its callback addresses
	Name      string   `json:"n,omitempty"` // client: the name it gave
	Client    string   `json:"c,omitempty"` // which client (mcpClientRef)
	Redirect  string   `json:"u,omitempty"` // code: where it was sent
	Challenge string   `json:"x,omitempty"` // code: the PKCE challenge
	Nonce     string   `json:"o,omitempty"` // code: so it's used once
	Admin     int      `json:"a,omitempty"`
	Gen       int      `json:"g,omitempty"`
	Exp       int64    `json:"e,omitempty"`
}

func (a *App) mcpKey() []byte {
	m := hmac.New(sha256.New, a.sessionKey())
	m.Write([]byte("mcp-oauth"))
	return m.Sum(nil)
}

func (a *App) mcpSign(g mcpGrant) string {
	b, _ := json.Marshal(g)
	body := base64.RawURLEncoding.EncodeToString(b)
	return "pv1." + body + "." + sign(a.mcpKey(), g.Kind+"."+body)
}

// mcpOpen checks a signed value is ours, of the kind wanted, and not expired.
func (a *App) mcpOpen(s, kind string) (mcpGrant, bool) {
	rest, ok := strings.CutPrefix(s, "pv1.")
	body, sig, ok2 := strings.Cut(rest, ".")
	if !ok || !ok2 || len(s) > 4096 || !hmac.Equal([]byte(sig), []byte(sign(a.mcpKey(), kind+"."+body))) {
		return mcpGrant{}, false
	}
	b, err := base64.RawURLEncoding.DecodeString(body)
	var g mcpGrant
	if err != nil || json.Unmarshal(b, &g) != nil || g.Kind != kind {
		return mcpGrant{}, false
	}
	if g.Exp != 0 && time.Now().Unix() >= g.Exp {
		return mcpGrant{}, false
	}
	return g, true
}

// mcpClientRef is a short stand-in for a client ID inside codes and tokens.
func mcpClientRef(clientID string) string {
	s := sha256.Sum256([]byte(clientID))
	return hex.EncodeToString(s[:12])
}

// mcpPresident is the account a grant was given by, while it's still the
// president's with the same password.
func (a *App) mcpPresident(g mcpGrant) (AdminUser, bool) {
	if g.Admin == 0 {
		return AdminUser{}, false
	}
	u, ok := a.store.Admin(g.Admin)
	if !ok || u.Gen != g.Gen || !u.President {
		return AdminUser{}, false
	}
	return u, true
}

// Codes are used once. Kept in memory: a restart only forgets codes that
// expire within minutes anyway.
var mcpUsed = struct {
	sync.Mutex
	m map[string]int64
}{m: map[string]int64{}}

func mcpUseOnce(nonce string, exp int64) bool {
	mcpUsed.Lock()
	defer mcpUsed.Unlock()
	now := time.Now().Unix()
	for k, e := range mcpUsed.m {
		if e < now {
			delete(mcpUsed.m, k)
		}
	}
	if _, seen := mcpUsed.m[nonce]; seen {
		return false
	}
	mcpUsed.m[nonce] = exp
	return true
}

func (a *App) mcpResource() string { return a.cfg.SiteURL + "/mcp" }

// ---- Discovery ----

func (a *App) oauthResourceMeta(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	apiJSON(w, http.StatusOK, map[string]any{
		"resource":                 a.mcpResource(),
		"authorization_servers":    []string{a.cfg.SiteURL},
		"scopes_supported":         []string{mcpScope},
		"bearer_methods_supported": []string{"header"},
		"resource_name":            "PaxVelo",
	})
}

func (a *App) oauthServerMeta(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	apiJSON(w, http.StatusOK, map[string]any{
		"issuer":                                a.cfg.SiteURL,
		"authorization_endpoint":                a.cfg.SiteURL + "/admin/connect",
		"token_endpoint":                        a.cfg.SiteURL + "/oauth/token",
		"registration_endpoint":                 a.cfg.SiteURL + "/oauth/register",
		"scopes_supported":                      []string{mcpScope},
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
	})
}

// ---- Registration ----

func oauthError(w http.ResponseWriter, status int, code, msg string) {
	apiJSON(w, status, map[string]string{"error": code, "error_description": msg})
}

func (a *App) oauthRegister(w http.ResponseWriter, r *http.Request) {
	if !a.limit.Allow("oauth-reg:"+clientIP(r), 20, time.Hour) {
		oauthError(w, http.StatusTooManyRequests, "slow_down", "too many registrations; wait a bit")
		return
	}
	var in struct {
		RedirectURIs []string `json:"redirect_uris"`
		ClientName   string   `json:"client_name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "send JSON client metadata")
		return
	}
	if len(in.RedirectURIs) == 0 || len(in.RedirectURIs) > 4 {
		oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", "give one to four redirect_uris")
		return
	}
	for _, u := range in.RedirectURIs {
		if !mcpRedirects[u] {
			oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", "only Claude's sign-in callback can connect")
			return
		}
	}
	name := cleanName(in.ClientName)
	if len([]rune(name)) > 60 {
		name = string([]rune(name)[:60])
	}
	id := a.mcpSign(mcpGrant{Kind: "client", Redirects: in.RedirectURIs, Name: name})
	apiJSON(w, http.StatusCreated, map[string]any{
		"client_id":                  id,
		"client_id_issued_at":        time.Now().Unix(),
		"client_name":                name,
		"redirect_uris":              in.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
		"scope":                      mcpScope,
	})
}

// ---- The Allow page ----

// connectRequest is an authorization request, checked.
type connectRequest struct {
	ClientID, ClientName, Redirect, State, Challenge string
}

// connectFrom reads an authorization request. bad is set when the client or
// its callback can't be trusted, so nothing may be sent back to it; otherwise
// oauthErr names what's wrong, to send back to the callback.
func (a *App) connectFrom(v url.Values) (req connectRequest, bad bool, oauthErr string) {
	client, ok := a.mcpOpen(v.Get("client_id"), "client")
	redirect := v.Get("redirect_uri")
	if !ok || !mcpRedirects[redirect] || !containsStr(client.Redirects, redirect) {
		return req, true, ""
	}
	req = connectRequest{ClientID: v.Get("client_id"), ClientName: or(client.Name, "Claude"), Redirect: redirect, State: v.Get("state"), Challenge: v.Get("code_challenge")}
	switch {
	case v.Get("response_type") != "code":
		return req, false, "unsupported_response_type"
	case v.Get("code_challenge_method") != "S256" || len(req.Challenge) < 43 || len(req.Challenge) > 128:
		return req, false, "invalid_request"
	case v.Get("resource") != "" && v.Get("resource") != a.mcpResource() && v.Get("resource") != a.cfg.SiteURL:
		return req, false, "invalid_target"
	case len(req.State) > 500:
		return req, false, "invalid_request"
	}
	return req, false, ""
}

// connectBack sends the browser to Claude's callback with these values.
func connectBack(w http.ResponseWriter, r *http.Request, req connectRequest, vals url.Values) {
	if req.State != "" {
		vals.Set("state", req.State)
	}
	http.Redirect(w, r, req.Redirect+"?"+vals.Encode(), http.StatusSeeOther)
}

func (a *App) connectPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	req, bad, oerr := a.connectFrom(r.URL.Query())
	if bad {
		http.Error(w, "This sign-in link isn’t from Claude.", http.StatusBadRequest)
		return
	}
	if oerr != "" {
		connectBack(w, r, req, url.Values{"error": {oerr}})
		return
	}
	u, ok := a.currentAdmin(r)
	if !ok {
		http.SetCookie(w, &http.Cookie{Name: connectCookie, Value: url.QueryEscape(r.URL.RequestURI()), Path: "/admin", MaxAge: 600,
			HttpOnly: true, Secure: strings.HasPrefix(a.cfg.SiteURL, "https://"), SameSite: http.SameSiteLaxMode})
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	v := adminView{Title: "Connect Claude", Connect: &req}
	if !u.President || u.ID == 0 {
		v.Error = "Only the president’s own login can connect Claude."
		a.renderAdmin(w, r, http.StatusForbidden, "connect", v)
		return
	}
	a.renderAdmin(w, r, http.StatusOK, "connect", v)
}

func (a *App) connectAnswer(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	req, bad, oerr := a.connectFrom(r.PostForm)
	if bad {
		http.Error(w, "This sign-in link isn’t from Claude.", http.StatusBadRequest)
		return
	}
	if oerr != "" {
		connectBack(w, r, req, url.Values{"error": {oerr}})
		return
	}
	u, _ := a.currentAdmin(r)
	if !u.President || u.ID == 0 || r.PostForm.Get("do") != "allow" {
		connectBack(w, r, req, url.Values{"error": {"access_denied"}})
		return
	}
	code := a.mcpSign(mcpGrant{Kind: "code", Client: mcpClientRef(req.ClientID), Redirect: req.Redirect, Challenge: req.Challenge,
		Nonce: randHex(16), Admin: u.ID, Gen: u.Gen, Exp: time.Now().Add(mcpCodeLife).Unix()})
	connectBack(w, r, req, url.Values{"code": {code}})
}

// connectAfterLogin is where login sends someone who came from the Allow page.
func connectAfterLogin(w http.ResponseWriter, r *http.Request) (string, bool) {
	c, err := r.Cookie(connectCookie)
	if err != nil {
		return "", false
	}
	http.SetCookie(w, &http.Cookie{Name: connectCookie, Path: "/admin", MaxAge: -1})
	next, err := url.QueryUnescape(c.Value)
	if err != nil || !strings.HasPrefix(next, "/admin/connect?") {
		return "", false
	}
	return next, true
}

// ---- Tokens ----

func (a *App) oauthToken(w http.ResponseWriter, r *http.Request) {
	if !a.limit.Allow("oauth-token:"+clientIP(r), 120, time.Hour) {
		oauthError(w, http.StatusTooManyRequests, "slow_down", "too many requests; wait a bit")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "send a form")
		return
	}
	client := mcpClientRef(r.PostForm.Get("client_id"))
	if _, ok := a.mcpOpen(r.PostForm.Get("client_id"), "client"); !ok {
		oauthError(w, http.StatusUnauthorized, "invalid_client", "unknown client_id")
		return
	}
	var g mcpGrant
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		code, ok := a.mcpOpen(r.PostForm.Get("code"), "code")
		verifier := r.PostForm.Get("code_verifier")
		sum := sha256.Sum256([]byte(verifier))
		if !ok || code.Client != client || code.Redirect != r.PostForm.Get("redirect_uri") ||
			len(verifier) < 43 || len(verifier) > 128 || base64.RawURLEncoding.EncodeToString(sum[:]) != code.Challenge ||
			!mcpUseOnce(code.Nonce, code.Exp) {
			oauthError(w, http.StatusBadRequest, "invalid_grant", "the code is wrong, used or expired")
			return
		}
		g = code
	case "refresh_token":
		ref, ok := a.mcpOpen(r.PostForm.Get("refresh_token"), "refresh")
		if !ok || ref.Client != client {
			oauthError(w, http.StatusBadRequest, "invalid_grant", "the refresh token is wrong or expired")
			return
		}
		g = ref
	default:
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "use authorization_code or refresh_token")
		return
	}
	if _, ok := a.mcpPresident(g); !ok {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "the president's login changed; connect again")
		return
	}
	now := time.Now()
	access := a.mcpSign(mcpGrant{Kind: "access", Client: client, Admin: g.Admin, Gen: g.Gen, Exp: now.Add(mcpAccessLife).Unix()})
	refresh := a.mcpSign(mcpGrant{Kind: "refresh", Client: client, Admin: g.Admin, Gen: g.Gen, Exp: now.Add(mcpRefreshLife).Unix()})
	w.Header().Set("Pragma", "no-cache")
	apiJSON(w, http.StatusOK, map[string]any{
		"access_token":  access,
		"token_type":    "Bearer",
		"expires_in":    int(mcpAccessLife.Seconds()),
		"refresh_token": refresh,
		"scope":         mcpScope,
	})
}

// mcpBearer checks the access token on a /mcp request, answering 401 with
// where to sign in when it's missing or no longer good.
func (a *App) mcpBearer(w http.ResponseWriter, r *http.Request) bool {
	given, hasBearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	g, ok := a.mcpOpen(strings.TrimSpace(given), "access")
	if ok {
		_, ok = a.mcpPresident(g)
	}
	if ok {
		return true
	}
	challenge := `Bearer resource_metadata="` + a.cfg.SiteURL + `/.well-known/oauth-protected-resource", scope="` + mcpScope + `"`
	if hasBearer {
		challenge += `, error="invalid_token"`
	}
	w.Header().Set("WWW-Authenticate", challenge)
	apiError(w, http.StatusUnauthorized, "sign in to use the PaxVelo connector")
	return false
}
