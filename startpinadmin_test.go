package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// Rides → Start maps lists the starts the coming rides use, the ones with no
// map pin first (virtual rides and blank starts left out), and its Map pin
// box pins one for every ride from there; emptying it takes the pin off.
func TestStartMapsPage(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler()) // no map tiles drawn in tests
	defer srv.Close()
	old := tileBase
	tileBase = srv.URL
	defer func() { mapsDrawing.Wait(); tileBase = old }() // maps drawn in the background still read it

	a, h, _ := testApp(t)
	admin := adminCookie(a)
	day := func(n int) string { return a.today().AddDate(0, 0, n).Format("2006-01-02") }
	a.store.AddRide(CalRide{Date: day(2), Time: "18:00", Name: "MoNR", Place: "Salem lot 1"})
	a.store.AddRide(CalRide{Date: day(9), Time: "18:00", Name: "MoNR", Place: "Salem  Lot 1"})
	a.store.AddRide(CalRide{Date: day(3), Time: "18:00", Name: "Zwift Spin", Place: "Zwift Island", Virtual: "yes"})
	a.store.AddRide(CalRide{Date: day(4), Time: "09:00", Name: "Coffee", Place: "Old Line Cycles"})
	a.store.SetStartPin("Old Line Cycles", &StartPin{Lat: 38.31, Lng: -76.53, Link: "38.31, -76.53"})

	p := do(t, h, admin, "GET", "/admin/starts", "", nil).Body.String()
	none, pinned, ok := strings.Cut(p, "Pinned</h2>")
	if !ok || !strings.Contains(none, "Salem lot 1</a>") || strings.Contains(pinned, "Salem") {
		t.Fatal("a start with no pin should be under No map pin")
	}
	if !strings.Contains(none, "2 rides · next") {
		t.Error("both spellings are the same start")
	}
	if strings.Contains(p, "Zwift Island") {
		t.Error("virtual rides have no start to pin")
	}
	if !strings.Contains(pinned, "Old Line Cycles</a>") || !strings.Contains(pinned, `value="38.31, -76.53"`) {
		t.Error("a pinned start shows its pin")
	}

	ct, body := form(url.Values{"place": {"Salem lot 1"}, "map_pin": {"38.2815931, -76.5529476"}})
	if loc := do(t, h, admin, "POST", "/admin/starts", ct, body).Header().Get("Location"); !strings.Contains(loc, "ok=mappin-saved") {
		t.Fatalf("saving: %q", loc)
	}
	for _, o := range a.store.Rides(a.today(), a.today().AddDate(0, 0, 10)) {
		if o.Name == "MoNR" && o.Pin == nil {
			t.Errorf("every ride from the start gets the pin: %s", o.Date)
		}
	}
	ct, body = form(url.Values{"place": {"Salem lot 1"}, "map_pin": {"https://example.com/x"}})
	if loc := do(t, h, admin, "POST", "/admin/starts", ct, body).Header().Get("Location"); !strings.Contains(loc, "err=mappin") {
		t.Errorf("a link that isn't Google Maps: %q", loc)
	}
	ct, body = form(url.Values{"place": {"Old Line Cycles"}, "map_pin": {""}})
	do(t, h, admin, "POST", "/admin/starts", ct, body)
	if _, ok := a.store.StartPin("old line cycles"); ok {
		t.Error("an emptied box takes the pin off")
	}
}
