package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// The enhanced forms use the same POST routes as the plain HTML forms.
func rideAction(h http.Handler, c *http.Cookie, path string, v url.Values) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", path, strings.NewReader(v.Encode()))
	r.Header.Set("Accept", "application/json")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if c != nil {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestCommentLikes(t *testing.T) {
	a, h, _, o, _, author, sam, viewer := commentApp(t)
	a.store.SetNextRideCard(nextRideAll)
	comment(t, a, h, author, o.Key, "Coffee?", nil)
	base := "/calendar/ride/" + o.Key
	id := rideComments(a, o.Key)[0].ID
	path := base + "/comment/" + id + "/like"
	v := url.Values{"ft": {a.formToken()}, "on": {"1"}}
	for range 2 {
		w := rideAction(h, viewer, path, v)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || strings.TrimSpace(w.Body.String()) != `{"count":1,"liked":true}` {
			t.Fatalf("like: %d %s", w.Code, w.Body)
		}
	}
	reopened, err := openStore(a.cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	saved, _ := reopened.Ride(o.Key)
	if !slices.Equal(saved.Comments[0].Likes, []int{sam.ID}) {
		t.Fatal("like did not persist exactly once")
	}
	for _, p := range []string{base, "/calendar/next?after=" + o.Key} {
		for _, who := range []*http.Cookie{viewer, author} {
			page := do(t, h, who, "GET", p, "", nil).Body.String()
			pressed := "false"
			if who == viewer {
				pressed = "true"
			}
			if !strings.Contains(page, `action="`+path+`"`) || !strings.Contains(page, `aria-pressed="`+pressed+`" aria-label="Like comment`) || !strings.Contains(page, `>1 like</span>`) {
				t.Errorf("%s: wrong button state, want %s", p, pressed)
			}
		}
	}
	public := do(t, h, nil, "GET", base, "", nil).Body.String()
	if strings.Contains(public, path) || !strings.Contains(public, `class="heart"`) || strings.Contains(public, sam.Email) {
		t.Fatal("signed out should see only the total")
	}
	ct, body := form(v)
	w := do(t, h, author, "POST", path, ct, body)
	if w.Code != 303 || w.Header().Get("Location") != base+"#c-"+id {
		t.Fatal("plain form must return to its comment")
	}
	before := rideComments(a, o.Key)
	v.Set("on", "0")
	for range 2 {
		w = rideAction(h, viewer, path, v)
		if strings.TrimSpace(w.Body.String()) != `{"count":1,"liked":false}` {
			t.Fatalf("unlike: %s", w.Body)
		}
	}
	if len(before[0].Likes) != 2 || len(rideComments(a, o.Key)[0].Likes) != 1 {
		t.Fatal("unlike changed another reader's snapshot")
	}
}

func TestCommentLikeGuards(t *testing.T) {
	a, h, _, o, m, author, _, viewer := commentApp(t)
	comment(t, a, h, author, o.Key, "Hello", nil)
	path := "/calendar/ride/" + o.Key + "/comment/" + rideComments(a, o.Key)[0].ID + "/like"
	v := url.Values{"ft": {a.formToken()}, "on": {"1"}}
	rejected := func(c *http.Cookie, body url.Values) {
		t.Helper()
		w := rideAction(h, c, path, body)
		if w.Code < 400 || !strings.Contains(w.Body.String(), `"error"`) || len(rideComments(a, o.Key)[0].Likes) != 0 {
			t.Fatalf("unexpected like: %d %s", w.Code, w.Body)
		}
	}
	rejected(nil, v)
	rejected(viewer, url.Values{"on": {"1"}})
	rejected(viewer, url.Values{"ft": {a.formToken()}, "on": {"invalid"}})
	r := httptest.NewRequest("POST", path, strings.NewReader(v.Encode()))
	r.Header.Set("Origin", "https://elsewhere.example")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(viewer)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("accepted a cross-origin like")
	}
	old := a.store.path
	a.store.path = t.TempDir() + "/missing/store"
	rejected(viewer, v)
	a.store.path = old
	a.store.SetCommentsHidden(m.ID, true)
	rejected(viewer, v)
	a.store.SetCommentsHidden(m.ID, false)
	a.store.UpdateRide(o.Key, func(c *CalRide) error { c.Held = true; return nil })
	rejected(viewer, v)
	a.store.UpdateRide(o.Key, func(c *CalRide) error { c.Held = false; c.Date = "2000-01-01"; return nil })
	rejected(viewer, v)
}

func TestInPlaceRideActions(t *testing.T) {
	a, h, _, o, _, author, _, _ := commentApp(t)
	a.store.SetNextRideCard(nextRideAll)
	base := "/calendar/ride/" + o.Key
	post := func(path string, v url.Values) string {
		t.Helper()
		v.Set("ft", a.formToken())
		w := rideAction(h, author, base+path, v)
		var result struct {
			HTML, Foot string
			Count      int
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || w.Header().Get("Location") != "" {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return result.HTML + result.Foot
	}
	if got := post("/in", url.Values{"foot": {"1"}}); !strings.Contains(got, `class="mr-out"`) || strings.Contains(got, "mr-cform") {
		t.Fatal("expected only the updated attendance row")
	}
	if got := post("/out", url.Values{"foot": {"1"}}); !strings.Contains(got, "mr-waiver") && !strings.Contains(got, "mr-join") {
		t.Fatal("expected a new attendance action")
	}
	if got := post("/comment", url.Values{"text": {"<hello>"}}); !strings.Contains(got, "&lt;hello&gt;") || !strings.Contains(got, "rc-del") {
		t.Fatal(got)
	}
	for range 2 {
		comment(t, a, h, author, o.Key, "Second", nil)
	}
	if got := post("/comment", url.Values{"text": {"Last"}, "from": {"card"}}); strings.Count(got, "comment-like") != recentComments || strings.Contains(got, "hello") || !strings.Contains(got, "Last") {
		t.Fatal(got)
	}
	if got := post("/comment/"+rideComments(a, o.Key)[0].ID+"/delete", url.Values{}); strings.Contains(got, "hello") || !strings.Contains(got, "rc-list") {
		t.Fatal(got)
	}
}
