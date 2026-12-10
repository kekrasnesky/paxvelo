package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// pieceOnHome puts a {piece} line at the end of the home page, as an edit in
// the admin's page editor would, for tests of pieces the home page doesn't
// have itself ({instagram}, {upcoming-rides}), and draws the pages again.
func pieceOnHome(t *testing.T, a *App, piece string) {
	t.Helper()
	src, err := os.ReadFile("content/home.md")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.store.SetPageEdit("home.md", &PageEdit{Text: string(src) + "\n" + piece + "\n", Edited: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := a.rebuildContent(); err != nil {
		t.Fatal(err)
	}
}

// The home page is the same for everyone, in the approved order: the top
// photo (no headline: the title is for screen readers; the tagline, Est.
// 1997, Find a ride and Join the club, which members don't see), All riders
// welcome with the photos, Ride with us / Giving back, Coming up, Become a
// member.
func TestHomePageOrder(t *testing.T) {
	a, h, _ := testApp(t)
	a.rebuildContent()
	home := do(t, h, nil, "GET", "/", "", nil).Body.String()
	order := []string{`<div class="stripes"`, "<h1>PaxVelo</h1>", `<p class="lead">Southern Maryland’s Premier Cycling Club</p>`,
		`<p class="hero-acts"><a href="/calendar" class="btn">Find a ride</a><a href="/join" class="btn btn-line join-link">Join the club</a></p>`, `<ul class="social">`,
		`id="all-riders-welcome"`, `class="mosaic`, `id="ride-with-us"`, `id="giving-back"`, `id="coming-up"`, `<p class="coming-more"><a href="/calendar">Full calendar</a></p>`,
		`id="become-a-member"`, `class="dues"`, `href="/ride-waiver">Sign the waiver</a>`}
	at := 0
	for _, want := range order {
		i := strings.Index(home[at:], want)
		if i < 0 {
			t.Fatalf("home page is missing %q after what comes before it", want)
		}
		at += i
	}
	for _, gone := range []string{`class="hero-next"`, `class="next-rides"`, `class="photo-strip`, `class="insta`, `id="next-rides"`} {
		if strings.Contains(home, gone) {
			t.Errorf("the home page shouldn't have %q any more", gone)
		}
	}
}

// Coming up is the next two rides as rows: day, name and start, time,
// weather, and the pace bar (all three levels for a virtual ride); an event
// says what it is instead; a ride called off soon says so.
func TestComingUp(t *testing.T) {
	a, h, _ := testApp(t)
	a.store.d.Series = nil // no weekly rides: just these
	day := func(n int) string { return a.today().AddDate(0, 0, n).Format("2006-01-02") }
	spin, err := a.store.AddRide(CalRide{Date: day(1), Time: "18:00", Name: "Zwift Spin", Virtual: "yes"})
	if err != nil {
		t.Fatal(err)
	}
	off, _ := a.store.AddRide(CalRide{Date: day(1), Time: "19:00", Name: "Hills", Place: "Leonardtown Square", Level: "elite", Cancelled: true})
	third, _ := a.store.AddRide(CalRide{Date: day(3), Time: "08:30", Name: "Coffee Spin", Place: "Leonardtown Square"})
	if err := a.rebuildContent(); err != nil {
		t.Fatal(err)
	}
	home := do(t, h, nil, "GET", "/", "", nil).Body.String()
	for _, want := range []string{
		`<a class="cu-ride" href="/calendar/ride/` + spin.Key + `">`, `<span class="cu-place">Virtual</span>`, `6:00<small>pm</small>`, `<span class="cu-virtual">Zwift</span>`,
		`<span class="cu-bar" title="Social 16–18 mph, Intermediate 18–20 mph, Elite 20&#43; mph"><i class="lv-social on"></i><i class="lv-intermediate on"></i><i class="lv-elite on"></i></span><span class="cu-level">All levels</span>`,
		`<a class="cu-ride cu-off" href="/calendar/ride/` + off.Key + `">`, `<span class="cu-flag">Cancelled</span>`,
		`<i class="lv-social"></i><i class="lv-intermediate"></i><i class="lv-elite on"></i></span><span class="cu-level">Elite</span>`,
	} {
		if !strings.Contains(home, want) {
			t.Errorf("Coming up is missing %q", want)
		}
	}
	if strings.Contains(home, third.Key) {
		t.Error("Coming up shows two rides")
	}

	// An event that isn't a ride has no pace bar.
	o := RideOcc{CalRide: CalRide{Date: day(2), Name: "Board Meeting", Kind: "meeting"}}
	if got := string(comingUpWidget([]RideOcc{o}, "")); !strings.Contains(got, `<span class="cu-level">Club meeting</span>`) || strings.Contains(got, "cu-bar") {
		t.Errorf("an event: %s", got)
	}
	if got := string(comingUpWidget(nil, "No rides until March.")); !strings.Contains(got, `<p class="cal-none">No rides until March.</p>`) || !strings.Contains(got, "Full calendar") {
		t.Errorf("no rides: %s", got)
	}
	if got := wxWord(Forecast{Short: "Showers And Thunderstorms Likely"}); got != "Storms" {
		t.Errorf("storms: %q", got)
	}
	if got := wxWord(Forecast{Short: "Clear", Night: true}); got != "Clear" {
		t.Errorf("a clear night: %q", got)
	}
}

// The home photos are a mosaic of the first three, each with the width it
// shows at.
func TestHomePhotosMosaic(t *testing.T) {
	var p []HomePhoto
	for range 5 {
		p = append(p, HomePhoto{Photo: "/photos/a.webp"})
	}
	if s := string(homePhotosWidget(p)); !strings.Contains(s, `class="mosaic mosaic-3"`) || strings.Count(s, "<img ") != 3 ||
		!strings.Contains(s, `sizes="(min-width:820px) 36vw, 60vw"`) || !strings.Contains(s, `sizes="(min-width:820px) 24vw, 40vw"`) {
		t.Errorf("five photos: %s", s)
	}
	if s := string(homePhotosWidget(p[:1])); !strings.Contains(s, `class="mosaic mosaic-1"`) || !strings.Contains(s, `sizes="(min-width:820px) 60vw, 100vw"`) {
		t.Errorf("one photo: %s", s)
	}
	if s := string(homePhotosWidget(nil)); s != "" {
		t.Errorf("no photos: %q", s)
	}
}
