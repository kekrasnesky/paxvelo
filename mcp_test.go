package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const mcpCallback = "https://claude.ai/api/mcp/auth_callback"

// mcpAccount adds an admin with a password and returns them and a login cookie.
func mcpAccount(t *testing.T, a *App, name, email string, president bool) (AdminUser, *http.Cookie) {
	t.Helper()
	u, err := a.store.AddAdmin(name, email, "")
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := hashPassword(name + " has a password")
	u, _ = a.store.SetAdminPassword(u.ID, hash)
	if president {
		a.store.SetPresident(u.ID)
		u, _ = a.store.Admin(u.ID)
	}
	rec := httptest.NewRecorder()
	a.setSession(rec, accountSession(u), 3600)
	return u, rec.Result().Cookies()[0]
}

func mcpRegister(t *testing.T, h http.Handler) string {
	t.Helper()
	w := do(t, h, nil, "POST", "/oauth/register", "application/json", strings.NewReader(`{"client_name":"Claude","redirect_uris":["`+mcpCallback+`"]}`))
	var out struct {
		ClientID string `json:"client_id"`
	}
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.ClientID == "" {
		t.Fatalf("register: %d %s", w.Code, w.Body)
	}
	return out.ClientID
}

func pkce(verifier string) string {
	s := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(s[:])
}

func connectQuery(client, challenge string) url.Values {
	return url.Values{"response_type": {"code"}, "client_id": {client}, "redirect_uri": {mcpCallback},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"}, "state": {"xyz"}}
}

// mcpAllow presses Allow as the given login and returns the code sent back.
func mcpAllow(t *testing.T, h http.Handler, c *http.Cookie, client, challenge string) string {
	t.Helper()
	vals := connectQuery(client, challenge)
	vals.Set("do", "allow")
	ct, body := form(vals)
	w := do(t, h, c, "POST", "/admin/connect", ct, body)
	loc, err := url.Parse(w.Header().Get("Location"))
	if w.Code != http.StatusSeeOther || err != nil || !strings.HasPrefix(loc.String(), mcpCallback+"?") {
		t.Fatalf("allow: %d %q", w.Code, w.Header().Get("Location"))
	}
	if loc.Query().Get("state") != "xyz" || loc.Query().Get("code") == "" {
		t.Fatalf("allow sent back %q", loc)
	}
	return loc.Query().Get("code")
}

type mcpTokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Error   string `json:"error"`
}

func mcpToken(t *testing.T, h http.Handler, vals url.Values) (int, mcpTokens) {
	t.Helper()
	ct, body := form(vals)
	w := do(t, h, nil, "POST", "/oauth/token", ct, body)
	var out mcpTokens
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func mcpCall(t *testing.T, h http.Handler, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestMCPSignInAndTools(t *testing.T) {
	a, h, setup := testApp(t)
	year := a.cfg.ThisYear()
	m, _, _ := a.store.Join(memberDetails{Name: "Private Person", Email: "private.person@example.com", Phone: "301-555-0199"}, year)
	a.store.SetPaid(m.ID, year, true)
	sv := Survey{Title: "Jersey vote", Questions: []SurveyQuestion{{Kind: qOne, Text: "Logo size", Options: []string{"Big", "Small"}}, {Kind: qShort, Text: "Anything else?"}}}
	id, err := a.store.SaveSurvey(sv)
	if err != nil {
		t.Fatal(err)
	}
	sv, _ = a.store.Survey(id)
	if _, err := a.store.SetSurveyQuestions(id, sv.Questions); err != nil {
		t.Fatal(err)
	}
	sv, _ = a.store.Survey(id)

	// Nothing works without signing in, and the answer says where to.
	w := mcpCall(t, h, "", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Header().Get("WWW-Authenticate"), `resource_metadata="`+a.cfg.SiteURL+`/.well-known/oauth-protected-resource"`) {
		t.Fatalf("no token: %d %q", w.Code, w.Header().Get("WWW-Authenticate"))
	}
	if w := mcpCall(t, h, "pv1.junk.junk", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); w.Code != http.StatusUnauthorized || !strings.Contains(w.Header().Get("WWW-Authenticate"), "invalid_token") {
		t.Fatalf("bad token: %d", w.Code)
	}
	var meta map[string]any
	json.Unmarshal(do(t, h, nil, "GET", "/.well-known/oauth-authorization-server", "", nil).Body.Bytes(), &meta)
	if meta["authorization_endpoint"] != a.cfg.SiteURL+"/admin/connect" || meta["registration_endpoint"] != a.cfg.SiteURL+"/oauth/register" {
		t.Fatalf("server metadata: %v", meta)
	}
	json.Unmarshal(do(t, h, nil, "GET", "/.well-known/oauth-protected-resource", "", nil).Body.Bytes(), &meta)
	if meta["resource"] != a.cfg.SiteURL+"/mcp" {
		t.Fatalf("resource metadata: %v", meta)
	}

	// Only Claude's callback can register.
	if w := do(t, h, nil, "POST", "/oauth/register", "application/json", strings.NewReader(`{"redirect_uris":["https://evil.example/cb"]}`)); w.Code != http.StatusBadRequest {
		t.Fatalf("registering another callback: %d", w.Code)
	}
	client := mcpRegister(t, h)
	verifier := strings.Repeat("v", 50)
	challenge := pkce(verifier)

	// A sign-in link that isn't from a registered client sends nothing back.
	bad := connectQuery(client, challenge)
	bad.Set("redirect_uri", "https://evil.example/cb")
	if w := do(t, h, nil, "GET", "/admin/connect?"+bad.Encode(), "", nil); w.Code != http.StatusBadRequest || w.Header().Get("Location") != "" {
		t.Fatalf("wrong callback: %d %q", w.Code, w.Header().Get("Location"))
	}

	// Logged out: log in, then come back to the Allow page.
	q := connectQuery(client, challenge).Encode()
	w = do(t, h, nil, "GET", "/admin/connect?"+q, "", nil)
	if w.Header().Get("Location") != "/admin/login" {
		t.Fatalf("logged out: %d %q", w.Code, w.Header().Get("Location"))
	}
	var back *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == connectCookie {
			back = c
		}
	}
	pres, president := mcpAccount(t, a, "Karl", "karl@example.com", true)
	ct, body := form(url.Values{"email": {"karl@example.com"}, "password": {"Karl has a password"}})
	if w := do(t, h, back, "POST", "/admin/login", ct, body); w.Header().Get("Location") != "/admin/connect?"+q {
		t.Fatalf("after login: %q", w.Header().Get("Location"))
	}

	// Only the president's own account sees Allow. (Once accounts have
	// passwords, the setup password's login has ended: back to Log in.)
	_, sam := mcpAccount(t, a, "Sam", "sam@example.com", false)
	for name, c := range map[string]*http.Cookie{"another admin": sam, "the setup password": setup} {
		if w := do(t, h, c, "GET", "/admin/connect?"+q, "", nil); w.Code == http.StatusOK || strings.Contains(w.Body.String(), "Allow") {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	vals := connectQuery(client, challenge)
	vals.Set("do", "allow")
	ct, body = form(vals)
	if w := do(t, h, sam, "POST", "/admin/connect", ct, body); strings.Contains(w.Header().Get("Location"), "code=") {
		t.Error("another admin got a code")
	}
	if w := do(t, h, president, "GET", "/admin/connect?"+q, "", nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Allow") {
		t.Fatalf("president: %d", w.Code)
	}

	// Cancel sends Claude away with nothing.
	vals.Set("do", "deny")
	ct, body = form(vals)
	if loc := do(t, h, president, "POST", "/admin/connect", ct, body).Header().Get("Location"); !strings.Contains(loc, "error=access_denied") || strings.Contains(loc, "code=") {
		t.Fatalf("cancel: %q", loc)
	}

	// The code needs the right verifier, and works once.
	code := mcpAllow(t, h, president, client, challenge)
	exchange := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {client}, "redirect_uri": {mcpCallback}, "code_verifier": {strings.Repeat("w", 50)}}
	if status, out := mcpToken(t, h, exchange); status != http.StatusBadRequest || out.Error != "invalid_grant" {
		t.Fatalf("wrong verifier: %d %+v", status, out)
	}
	exchange.Set("code_verifier", verifier)
	status, tok := mcpToken(t, h, exchange)
	if status != http.StatusOK || tok.Access == "" || tok.Refresh == "" {
		t.Fatalf("token: %d %+v", status, tok)
	}
	if status, _ := mcpToken(t, h, exchange); status != http.StatusBadRequest {
		t.Fatal("a code worked twice")
	}
	if w := mcpCall(t, h, tok.Refresh, `{"jsonrpc":"2.0","id":1,"method":"ping"}`); w.Code != http.StatusUnauthorized {
		t.Fatal("a refresh token opened /mcp")
	}

	// The tools.
	w = mcpCall(t, h, tok.Access, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`)
	if !strings.Contains(w.Body.String(), `"protocolVersion": "2025-06-18"`) || !strings.Contains(w.Body.String(), `"tools"`) {
		t.Fatalf("initialize: %s", w.Body)
	}
	if w := mcpCall(t, h, tok.Access, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); w.Code != http.StatusAccepted {
		t.Fatalf("notification: %d", w.Code)
	}
	var list struct {
		Result struct {
			Tools []struct {
				Name        string
				Annotations map[string]any
			}
		}
	}
	json.Unmarshal(mcpCall(t, h, tok.Access, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`).Body.Bytes(), &list)
	if len(list.Result.Tools) != len(mcpTools) {
		t.Fatalf("tools/list: %+v", list)
	}
	for _, tl := range list.Result.Tools {
		if tl.Annotations["readOnlyHint"] != true {
			t.Errorf("%s isn't marked read-only", tl.Name)
		}
	}
	a.store.AnswerSurvey(id, m, "", SurveyAnswer{Name: m.Name, Picks: map[int][]string{sv.Questions[0].ID: {"Big"}, sv.Questions[1].ID: {"Go red"}}}, time.Now())
	calls := map[string]string{
		"club_overview":  `{}`,
		"upcoming_rides": `{}`,
		"site_stats":     `{"weeks":2}`,
		"list_surveys":   `{}`,
		"survey_results": `{"id":` + jsonInt(id) + `}`,
	}
	want := map[string]string{"club_overview": `\"paid_this_year\": 1`, "list_surveys": "Jersey vote", "survey_results": `\"count\": 1`}
	for name, args := range calls {
		body := mcpCall(t, h, tok.Access, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"`+name+`","arguments":`+args+`}}`).Body.String()
		if !strings.Contains(body, `"isError": false`) || !strings.Contains(body, want[name]) {
			t.Errorf("%s: %s", name, body)
		}
		for _, private := range []string{"private.person", "Private Person", "555-0199"} {
			if strings.Contains(body, private) {
				t.Errorf("%s gave out %q", name, private)
			}
		}
	}
	if body := mcpCall(t, h, tok.Access, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"site_stats","arguments":{"weeks":99}}}`).Body.String(); !strings.Contains(body, `"isError": true`) {
		t.Errorf("bad arguments: %s", body)
	}
	if body := mcpCall(t, h, tok.Access, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"delete_everything"}}`).Body.String(); !strings.Contains(body, `-32602`) {
		t.Errorf("unknown tool: %s", body)
	}
	if w := do(t, h, nil, "GET", "/mcp", "", nil); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /mcp: %d", w.Code)
	}
	r := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	r.Header.Set("Authorization", "Bearer "+tok.Access)
	r.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	if h.ServeHTTP(rec, r); rec.Code != http.StatusForbidden {
		t.Errorf("another site's page: %d", rec.Code)
	}

	// Refreshing works until the president's password changes.
	refresh := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tok.Refresh}, "client_id": {client}}
	if status, out := mcpToken(t, h, refresh); status != http.StatusOK || out.Access == "" {
		t.Fatalf("refresh: %d %+v", status, out)
	}
	hash, _ := hashPassword("a brand new password")
	a.store.SetAdminPassword(pres.ID, hash)
	if w := mcpCall(t, h, tok.Access, `{"jsonrpc":"2.0","id":1,"method":"ping"}`); w.Code != http.StatusUnauthorized {
		t.Error("a new password didn't end the access token")
	}
	if status, _ := mcpToken(t, h, refresh); status != http.StatusBadRequest {
		t.Error("a new password didn't end the refresh token")
	}
}

func jsonInt(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestMCPSetupPasswordCantConnect(t *testing.T) {
	_, h, setup := testApp(t)
	q := connectQuery(mcpRegister(t, h), pkce(strings.Repeat("v", 50))).Encode()
	if w := do(t, h, setup, "GET", "/admin/connect?"+q, "", nil); w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "Allow") {
		t.Fatalf("setup password: %d", w.Code)
	}
}
