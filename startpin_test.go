package main

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A Google Maps link gives the place's own pin (!3d…!4d…), before where the
// map was looking (@…); typed coordinates work too; other sites don't.
func TestPinFromLink(t *testing.T) {
	long := "https://www.google.com/maps/place/Salem+State+Forest+Lot+1/@38.2815931,-76.5555225,17z/data=!3m1!4b1!4m6!3m5!1s0x89b766b248fdb123:0x629da14ab09befa3!8m2!3d38.2815931!4d-76.5529476!16s%2Fg%2F11c2np0mtk?entry=tts"
	for _, c := range []struct {
		in       string
		lat, lng float64
	}{
		{long, 38.2815931, -76.5529476},
		{"38.2815, -76.5529", 38.2815, -76.5529},
		{"https://maps.google.com/?q=38.29,-76.63", 38.29, -76.63},
		{"https://www.google.com/maps/dir/?api=1&destination=38.291200,-76.635500", 38.2912, -76.6355},
	} {
		p, err := resolvePin(t.Context(), c.in)
		if err != nil || p.Lat != c.lat || p.Lng != c.lng {
			t.Errorf("%s: %+v %v", c.in, p, err)
		}
	}
	for _, bad := range []string{"", "Salem lot 1", "https://example.com/maps/@38.2,-76.5,17z", "https://www.google.com/search?q=38.2,-76.5"} {
		if _, err := resolvePin(t.Context(), bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}

// A Google Maps link pasted after the start's name in Start is taken off the
// name and becomes the start's pin (on a public form, an approved ride only).
func TestPlaceLink(t *testing.T) {
	for _, c := range []struct{ in, place, link string }{
		{"Indian Head Rail Trail Parking, White Plains https://maps.app.goo.gl/n3m4HNKfVWqNMVS66?g_st=ac", "Indian Head Rail Trail Parking, White Plains", "https://maps.app.goo.gl/n3m4HNKfVWqNMVS66?g_st=ac"},
		{"Salem lot 1 (https://maps.google.com/?q=38.29,-76.63)", "Salem lot 1", "https://maps.google.com/?q=38.29,-76.63)"},
		{"  Leonardtown   Square ", "Leonardtown Square", ""},
		{"https://maps.app.goo.gl/abc", "https://maps.app.goo.gl/abc", ""},
	} {
		if place, link := splitPlaceLink(c.in); place != c.place || link != c.link {
			t.Errorf("%q: %q %q", c.in, place, link)
		}
	}
	// The pin draws its map in the background: no real tiles, and done
	// before the next test changes tileBase.
	tiles := httptest.NewServer(http.NotFoundHandler())
	defer tiles.Close()
	old := tileBase
	tileBase = tiles.URL
	defer func() { mapsDrawing.Wait(); tileBase = old }()
	a, _, _ := testApp(t)
	a.pinFromLink(t.Context(), "Salem lot 1", "https://maps.google.com/?q=38.29,-76.63")
	if p, ok := a.store.StartPin("salem lot 1"); !ok || p.Lat != 38.29 || p.Lng != -76.63 {
		t.Errorf("pin from the link: %+v %v", p, ok)
	}
	a.pinFromLink(t.Context(), "Salem lot 1", "https://maps.google.com/?q=1,1") // a pin already there stays
	if p, _ := a.store.StartPin("Salem lot 1"); p.Lat != 38.29 {
		t.Errorf("kept pin: %+v", p)
	}
	r, _ := http.NewRequest("POST", "/", strings.NewReader(url.Values{"place": {"Salem lot 1 https://maps.google.com/?q=38.3,-76.6"}, "map_pin": {""}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if place := placeFromForm(r); place != "Salem lot 1" || r.FormValue("map_pin") != "https://maps.google.com/?q=38.3,-76.6" {
		t.Errorf("admin form: %q, map pin %q", place, r.FormValue("map_pin"))
	}
}

// An admin's Map pin on a weekly ride is kept for its start place, so every
// ride from there (any case or spacing) gets Directions to it and, with no
// route, a map of the start drawn from the tiles.
func TestStartPinMap(t *testing.T) {
	var tile bytes.Buffer
	png.Encode(&tile, image.NewRGBA(image.Rect(0, 0, 256, 256)))
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.Header.Get("User-Agent") == "" || !strings.HasPrefix(r.URL.Path, "/15/") {
			http.Error(w, "no", 400)
			return
		}
		w.Write(tile.Bytes())
	}))
	defer srv.Close()
	mapsDrawing.Wait() // nothing earlier still reading tileBase
	old := tileBase
	tileBase = srv.URL
	defer func() { mapsDrawing.Wait(); tileBase = old }() // maps drawn in the background still read it

	a, h, _ := testApp(t)
	admin := adminCookie(a)
	ct, body := form(url.Values{"name": {"MoNR"}, "weekday": {"1"}, "time": {"18:00"}, "pace": {""}, "unofficial": {"1"}, "place": {"Salem lot 1"}, "map_pin": {"38.2815931, -76.5529476"}})
	if loc := do(t, h, admin, "POST", "/admin/weekly", ct, body).Header().Get("Location"); !strings.Contains(loc, "ok=series-added") {
		t.Fatalf("adding: %q", loc)
	}
	a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, 3).Format("2006-01-02"), Time: "18:00", Name: "ThONR", Place: "Salem  Lot 1"})
	var ride RideOcc
	for _, o := range a.store.Rides(a.today(), a.today().AddDate(0, 0, 8)) {
		if o.Name == "ThONR" {
			ride = o
		}
	}
	if ride.Pin == nil || !strings.Contains(ride.Directions(), "destination=38.281593,-76.552948") {
		t.Fatalf("the place's pin should reach every ride from it: %+v %q", ride.Pin, ride.Directions())
	}
	if p := do(t, h, admin, "GET", "/admin/rides/"+ride.Key, "", nil).Body.String(); !strings.Contains(p, `name="map_pin" value="38.2815931, -76.5529476"`) {
		t.Error("the admin form should show the place's pin")
	}

	page := func() string { return do(t, h, nil, "GET", "/calendar/ride/"+ride.Key, "", nil).Body.String() }
	page() // starts drawing it
	for i := 0; i < 100 && !strings.Contains(page(), "/map\""); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	p := page()
	if !strings.Contains(p, `<img src="/calendar/ride/`+ride.Key+`/map"`) || !strings.Contains(p, "© OpenStreetMap") {
		t.Fatal("a ride with no route should show its start's map")
	}
	w := do(t, h, nil, "GET", "/calendar/ride/"+ride.Key+"/map", "", nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("the map: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	if img, _, err := image.Decode(w.Body); err != nil || img.Bounds().Dx() != mapW || img.Bounds().Dy() != mapH {
		t.Fatalf("the map picture: %v", err)
	}
	n := asked.Load()
	page()
	do(t, h, nil, "GET", "/calendar/ride/"+ride.Key+"/map", "", nil)
	if asked.Load() != n {
		t.Error("a drawn map is kept, not fetched again")
	}

	// A virtual ride gets none; a bad link says so and keeps the pin.
	ct, body = form(url.Values{"name": {"ThONR"}, "date": {ride.Date}, "time": {"18:00"}, "pace": {""}, "place": {"Salem Lot 1"}, "map_pin": {"https://example.com/x"}})
	if loc := do(t, h, admin, "POST", "/admin/rides/"+ride.Key, ct, body).Header().Get("Location"); !strings.Contains(loc, "err=mappin") {
		t.Errorf("a link that isn't Google Maps: %q", loc)
	}
	if _, ok := a.store.StartPin("salem lot 1"); !ok {
		t.Error("a bad link leaves the pin as it was")
	}
	// Emptying the box takes the pin off the place.
	ct, body = form(url.Values{"name": {"ThONR"}, "date": {ride.Date}, "time": {"18:00"}, "pace": {""}, "place": {"Salem Lot 1"}, "map_pin": {""}})
	do(t, h, admin, "POST", "/admin/rides/"+ride.Key, ct, body)
	if _, ok := a.store.StartPin("Salem Lot 1"); ok {
		t.Error("an emptied box removes the pin")
	}
}
