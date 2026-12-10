package main

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Strava's lines use Google's polyline format; this is Google's own example.
func TestDecodePolyline(t *testing.T) {
	got := decodePolyline("_p~iF~ps|U_ulLnnqC_mqNvxq`@")
	want := [][2]float64{{38.5, -120.2}, {40.7, -120.95}, {43.252, -126.453}}
	if len(got) != len(want) {
		t.Fatalf("points: %v", got)
	}
	for i := range want {
		if math.Abs(got[i][0]-want[i][0]) > 1e-9 || math.Abs(got[i][1]-want[i][1]) > 1e-9 {
			t.Errorf("point %d = %v, want %v", i, got[i], want[i])
		}
	}
	if enc := encodePolyline(want); enc != "_p~iF~ps|U_ulLnnqC_mqNvxq`@" {
		t.Errorf("encode = %q", enc)
	}
	if pts := decodePolyline("_p~iF~ps|U_ul"); len(pts) != 1 {
		t.Errorf("a broken line keeps the points read: %v", pts)
	}
}

// The small shape (My routes) fills its box without touching the edges,
// north up; a single point has none.
func TestRouteShape(t *testing.T) {
	line := encodePolyline([][2]float64{{38.30, -76.50}, {38.35, -76.45}, {38.30, -76.40}, {38.30, -76.50}})
	path, _, _, ok := shapePath(line)
	if !ok {
		t.Fatal("no shape")
	}
	for _, m := range regexp.MustCompile(`[ML](-?[\d.]+) (-?[\d.]+)`).FindAllStringSubmatch(path, -1) {
		x, _ := strconv.ParseFloat(m[1], 64)
		y, _ := strconv.ParseFloat(m[2], 64)
		if x < shapePad-0.1 || x > shapeBox-shapePad+0.1 || y < shapePad-0.1 || y > shapeBox-shapePad+0.1 {
			t.Errorf("point %v,%v is outside the box", x, y)
		}
	}
	if !strings.HasPrefix(path, "M7.0 ") {
		t.Errorf("the widest side should reach the padding: %s", path)
	}
	if _, _, _, ok := shapePath(encodePolyline([][2]float64{{38.3, -76.5}})); ok {
		t.Error("one point has no shape")
	}
}

func TestForecastOnCard(t *testing.T) {
	for short, kind := range map[string]string{
		"Sunny": "clear", "Mostly Clear": "part", "Partly Cloudy": "part", "Mostly Cloudy": "cloud", "Cloudy": "cloud",
		"Chance Light Rain": "rain", "Slight Chance Rain Showers": "rain", "Chance Showers And Thunderstorms": "storm",
		"Light Snow Likely": "snow", "Patchy Fog": "fog",
	} {
		if got := (Forecast{Short: short}).Kind(); got != kind {
			t.Errorf("%q: kind %q, want %q", short, got, kind)
		}
	}
	if (Forecast{Short: "Clear", Night: true}).Icon() != cardIcon("moon") || (Forecast{Short: "Sunny"}).Icon() != cardIcon("sun") {
		t.Error("a clear night gets the moon, a sunny day the sun")
	}
	if n := (Forecast{Rain: 70, Wind: "10 mph", WindDir: "E"}).Note(); n != "70% rain" {
		t.Errorf("rainy note: %q", n)
	}
	if n := (Forecast{Rain: 10, Wind: "5 to 10 mph", WindDir: "NW"}).Note(); n != "NW 5–10 mph" {
		t.Errorf("windy note: %q", n)
	}
}

func TestRideCard(t *testing.T) {
	ride := RideOcc{Key: "r1", CalRide: CalRide{Date: "2026-12-05", Time: "08:00", Name: "Saturday Long Ride", Place: "Riverside Park", Details: "38 miles"}}
	ride.Weather = &RideWeather{Forecast: Forecast{Temp: 48, Unit: "F", Short: "Sunny", Wind: "5 to 10 mph", WindDir: "NW"}}
	ride.Riders = []RideRider{{Name: "Pat R."}, {Name: "Sam K."}}
	card := string(rideCard(ride))
	for _, want := range []string{
		`href="/calendar/ride/r1"`, `<span class="rc-name"><a class="rc-link" href="/calendar/ride/r1">Saturday Long Ride</a></span>`, `<span class="rc-place">Riverside Park</span>`,
		`<span class="rc-v">8:00<small>am</small></span>`, `<span class="rc-v">38<small>mi</small></span>`,
		`class="rc-num rc-wx wx-clear" title="48°F · Sunny · wind NW 5 to 10 mph"`, `48°</span>`, `NW 5–10 mph</span>`,
		`2 going</span>`,
	} {
		if !strings.Contains(card, want) {
			t.Errorf("card is missing %q:\n%s", want, card)
		}
	}
	if strings.Contains(card, "leader") {
		t.Errorf("a card never asks for a leader:\n%s", card)
	}

	// An event: its icon in the corner, no distance, never "needs a leader".
	meeting := RideOcc{Key: "r2", CalRide: CalRide{Date: "2026-12-10", Time: "19:00", Name: "Board Meeting", Kind: "meeting", Details: "about 40 miles of agenda"}}
	card = string(rideCard(meeting))
	if !strings.Contains(card, `rc-mark-event" title="Club meeting"`) || strings.Contains(card, "Distance") || strings.Contains(card, "cal-need") || strings.Contains(card, "Weather") {
		t.Errorf("meeting card:\n%s", card)
	}

	// A Zwift ride with no time: the logo, and no Start cell.
	zwift := RideOcc{Key: "r3", CalRide: CalRide{Date: "2026-12-16", Name: "Watopia Spin", Virtual: "yes", Unofficial: true}}
	card = string(rideCard(zwift))
	if !strings.Contains(card, `rc-mark-zwift`) || strings.Contains(card, "Start") || !strings.Contains(card, `<span class="rc-place">Virtual</span>`) {
		t.Errorf("zwift card:\n%s", card)
	}

	// Cancelled: the note in its pill, nobody counted as going.
	off := ride
	off.Cancelled, off.StatusNote, off.Weather = true, "Rain", nil
	card = string(rideCard(off))
	if !strings.Contains(card, `<span class="rc-off">Cancelled · Rain</span>`) || strings.Contains(card, "going") || !strings.Contains(card, `class="ride-card cancelled"`) {
		t.Errorf("cancelled card:\n%s", card)
	}
}

// A ride's levels show as a pace bar: all three segments, the ride's own lit,
// a short name and the speeds in the tooltip; the ride page adds the range.
func TestPaceBar(t *testing.T) {
	one := RideOcc{Key: "r1", CalRide: CalRide{Date: "2026-12-05", Name: "Spin", Level: "social"}}
	if got := string(one.Pace()); got != `<span class="pace" title="Social 16–18 mph"><span class="pace-bar" aria-hidden="true"><i class="lvl-social on"></i><i class="lvl-intermediate"></i><i class="lvl-elite"></i></span><span class="pace-name">Social</span></span>` {
		t.Errorf("one level: %s", got)
	}
	for level, want := range map[string][2]string{
		"social":                    {"Social", "16–18 mph"},
		"intermediate elite":        {"Intermediate–Elite", "18+ mph"},
		"social intermediate":       {"Social–Intermediate", "16–20 mph"},
		"social elite":              {"Social, Elite", "16+ mph"},
		"social intermediate elite": {"All levels", "16+ mph"},
	} {
		o := RideOcc{CalRide: CalRide{Name: "Spin", Level: level}}
		if !strings.Contains(string(o.Pace()), `<span class="pace-name">`+want[0]+`</span>`) || o.PaceMPH() != want[1] {
			t.Errorf("%s: %s, %q", level, o.Pace(), o.PaceMPH())
		}
	}
	if event := (RideOcc{CalRide: CalRide{Name: "Board Meeting", Kind: "meeting"}}); event.Pace() != "" || event.PaceMPH() != "" {
		t.Error("an event has no pace")
	}
	if card := string(rideCard(one)); !strings.Contains(card, `<span class="rc-day" aria-hidden="true"><span>Sat</span><b>5</b></span>`) || !strings.Contains(card, `<span class="sr">Sat, Dec 5</span>`) || !strings.Contains(card, `class="pace"`) || strings.Contains(card, `class="lvl `) {
		t.Errorf("card: the day down the left, the date for screen readers, the pace bar and no level chips:\n%s", card)
	}
}
