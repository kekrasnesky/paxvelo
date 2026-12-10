package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// mineAnswer is GET /calendar/mine's JSON.
type mineAnswer struct {
	FT     string   `json:"ft"`
	In     []string `json:"in"`
	Waiver []string `json:"waiver"`
	Signed bool     `json:"signed"`
}

func getMine(t *testing.T, h http.Handler, c *http.Cookie) mineAnswer {
	t.Helper()
	w := do(t, h, c, "GET", "/calendar/mine", "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("/calendar/mine: %d", w.Code)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control %q", cc)
	}
	var m mineAnswer
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil || m.In == nil {
		t.Fatalf("/calendar/mine: %v %s", err, w.Body.String())
	}
	return m
}

// /calendar/mine says which rides this device or signed-in member is on,
// and nothing else about them; a signed-in member's tap on a card's I'm in
// posts with its token.
func TestMyRides(t *testing.T) {
	a, h, m, in, day := nextRideApp(t)
	hills, _ := a.store.AddRide(CalRide{Date: day(2), Time: "09:00", Name: "Hills"})
	zwift, _ := a.store.AddRide(CalRide{Date: day(3), Time: "18:00", Name: "Zwift Social", Virtual: "yes"})

	if got := getMine(t, h, nil); len(got.In) != 0 || got.Signed || got.FT != "" || len(got.Waiver) != 0 {
		t.Errorf("signed out, no cookie: %+v", got)
	}
	got := getMine(t, h, in)
	if !got.Signed || got.FT == "" || len(got.In) != 0 || !slices.Equal(got.Waiver, []string{hills.Key}) {
		t.Errorf("signed in, on nothing: %+v", got)
	}

	// I'm in from a card: the endpoint's token, at once.
	post := func(c *http.Cookie, key, what string, v url.Values) string {
		ct, b := form(v)
		return do(t, h, c, "POST", "/calendar/ride/"+key+"/"+what, ct, b).Header().Get("Location")
	}
	if loc := post(in, zwift.Key, "in", url.Values{"ft": {got.FT}, "website": {""}}); !strings.Contains(loc, "ok=in") {
		t.Fatalf("card I'm in: %q", loc)
	}
	if r, _ := a.store.Ride(zwift.Key); len(r.Riders) != 1 || r.Riders[0].Member != m.ID {
		t.Fatalf("riders: %+v", r.Riders)
	}
	if got = getMine(t, h, in); !slices.Equal(got.In, []string{zwift.Key}) {
		t.Errorf("after I'm in: %+v", got)
	}
	if raw := do(t, h, in, "GET", "/calendar/mine", "", nil).Body.String(); strings.Contains(raw, "Nora") || strings.Contains(raw, "@") {
		t.Errorf("only keys: %s", raw)
	}
	if loc := post(in, zwift.Key, "out", url.Values{"ft": {got.FT}, "website": {""}}); !strings.Contains(loc, "ok=out") {
		t.Fatalf("card Can't make it: %q", loc)
	}
	if got = getMine(t, h, in); len(got.In) != 0 {
		t.Errorf("after Can't make it: %+v", got)
	}
	// An event with an invitation takes RSVPs: never in the list, and no waiver.
	meeting, _ := a.store.AddRide(CalRide{Date: day(4), Time: "19:00", Name: "Board Meeting", Kind: "meeting"})
	a.store.SaveRSVPEvent(RSVPEvent{Title: "Board Meeting", Date: meeting.Date, Ride: meeting.Key, Public: true})
	if loc := post(in, meeting.Key, "in", url.Values{"ft": {got.FT}}); !strings.Contains(loc, "err=noride") {
		t.Errorf("I'm in on an RSVP event: %q", loc)
	}
	if got = getMine(t, h, in); slices.Contains(got.In, meeting.Key) || slices.Contains(got.Waiver, meeting.Key) {
		t.Errorf("RSVP event: %+v", got)
	}
	signedWaiver(a, m, hills.Date)
	if got = getMine(t, h, in); len(got.Waiver) != 0 {
		t.Errorf("waiver signed: %+v", got)
	}

	// Signed out, the device that said I'm in on the ride page: its keys, no token.
	w := do(t, h, nil, "POST", "/calendar/ride/"+hills.Key+"/in", "application/x-www-form-urlencoded",
		strings.NewReader(url.Values{"ft": {oldToken(a)}, "rider_name": {"Pat Rider"}}.Encode()))
	rider := cookieNamed(w, riderCookie)
	if rider == nil {
		t.Fatalf("no rider cookie: %q", w.Header().Get("Location"))
	}
	if got = getMine(t, h, rider); !slices.Equal(got.In, []string{hills.Key}) || got.Signed || got.FT != "" {
		t.Errorf("rider cookie: %+v", got)
	}
}

// cardButtons finds every card I'm in button, and fails on one inside
// another link.
func cardButtons(t *testing.T, page string) []string {
	t.Helper()
	var keys []string
	depth := 0
	tag := regexp.MustCompile(`<(/?)a\b[^>]*>`)
	key := regexp.MustCompile(`class="rc-in"[^>]*data-key="([^"]+)"`)
	for _, m := range tag.FindAllStringSubmatch(page, -1) {
		if m[1] == "/" {
			depth--
			continue
		}
		if depth > 0 {
			t.Errorf("a link inside a link: %s", m[0])
		}
		depth++
		if k := key.FindStringSubmatch(m[0]); k != nil {
			keys = append(keys, k[1])
		}
	}
	return keys
}

// A page's Next Rides ({upcoming-rides}), the calendar's Coming up and its
// pop-up cards have I'm in on rides and events that take it (not one with an
// RSVP invitation), never inside the card's link.
func TestCardImInButtons(t *testing.T) {
	a, h, _, _, day := nextRideApp(t)
	pieceOnHome(t, a, "{upcoming-rides}")
	ride, _ := a.store.AddRide(CalRide{Date: day(1), Time: "09:00", Name: "Hills"})
	off, _ := a.store.AddRide(CalRide{Date: day(1), Time: "18:00", Name: "Rained Out", Cancelled: true})
	held, _ := a.store.AddRide(CalRide{Date: day(2), Time: "09:00", Name: "Waiting", Held: true})
	social, _ := a.store.AddRide(CalRide{Date: day(2), Time: "19:00", Name: "Pizza Night", Kind: "social"})
	meeting, _ := a.store.AddRide(CalRide{Date: day(3), Time: "19:00", Name: "Board Meeting", Kind: "meeting"})
	if _, err := a.store.SaveRSVPEvent(RSVPEvent{Title: "Board Meeting", Date: meeting.Date, Ride: meeting.Key, Public: true}); err != nil {
		t.Fatal(err)
	}
	if err := a.rebuildContent(); err != nil {
		t.Fatal(err)
	}
	home := do(t, h, nil, "GET", "/", "", nil).Body.String()
	if got := cardButtons(t, home); !slices.Equal(got, []string{ride.Key, social.Key}) { // not the RSVP event
		t.Errorf("home page buttons: %v", got)
	}
	if !strings.Contains(home, `<a class="rc-in" href="/calendar/ride/`+ride.Key+`#going" data-key="`+ride.Key+`">`) || !strings.Contains(home, `class="rc-link"`) {
		t.Errorf("home page card:\n%s", home)
	}
	cal := do(t, h, nil, "GET", "/calendar?m="+ride.Date[:7], "", nil).Body.String()
	got := cardButtons(t, cal)
	if !slices.Contains(got, ride.Key) || !slices.Contains(got, social.Key) || slices.Contains(got, off.Key) || slices.Contains(got, held.Key) || slices.Contains(got, meeting.Key) {
		t.Errorf("calendar buttons: %v", got)
	}
	if n := strings.Count(cal, `data-key="`+ride.Key+`"`); n != 2 {
		t.Errorf("Coming up and the pop-up card should both have it: %d", n)
	}
}
