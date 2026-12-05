package main

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The weather over a whole ride, not just its start: each hour from the
// start to its likely finish (the ride page's hour strip), and chips for
// what's worth a warning during those hours (a National Weather Service
// alert, thunderstorms, below-freezing wind chill, heat, strong wind).
// Everything comes from the forecast weather.go has already read.

// RideWeather is a ride's forecast. The embedded Forecast is the start
// hour, as on ride cards and in the ride email.
type RideWeather struct {
	Forecast
	Hours []Forecast    // the start hour through the likely finish
	Flags []WeatherFlag // what's worth a warning, most serious first
}

// WeatherFlag is one warning chip.
type WeatherFlag struct {
	Kind  string // alert, storm, cold, hot, wind
	Level string // warn, or err for a severe alert, storms, extreme heat
	Text  string // "Wind Advisory", "Feels 26°"
	Title string // the tooltip
}

// Icon is the chip's icon (icons.go).
func (f WeatherFlag) Icon() string {
	return map[string]string{"alert": "alert", "storm": "zap", "cold": "thermometer", "hot": "thermometer", "wind": "wind"}[f.Kind]
}

// weatherAlert is a National Weather Service alert for a place.
type weatherAlert struct {
	Event    string // "Wind Advisory"
	Headline string
	Severe   bool // Severe or Extreme
	From, To time.Time
}

// Warnings start here.
const (
	coldFeels  = 32 // wind chill at or below freezing
	hotFeels   = 95 // heat index
	hotterFeel = 105
	windyMPH   = 20 // sustained wind, the top of the forecast's range
)

// weatherLength is how many hours the strip covers: the ride's length in a
// calendar (ridelength.go), at most 6.
func weatherLength(o RideOcc) time.Duration { return min(o.Length(), 6*time.Hour) }

var windNumRE = regexp.MustCompile(`\d+`)

// windTop is the top of the forecast's wind: 15 for "5 to 15 mph".
func windTop(s string) int {
	top := 0
	for _, m := range windNumRE.FindAllString(s, -1) {
		if n, _ := strconv.Atoi(m); n > top {
			top = n
		}
	}
	return top
}

// WindTop is the top of the hour's wind speed, for the hour strip.
func (f Forecast) WindTop() int { return windTop(f.Wind) }

var compass = []string{"N", "NNE", "NE", "ENE", "E", "ESE", "SE", "SSE", "S", "SSW", "SW", "WSW", "W", "WNW", "NW", "NNW"}

// WindTo is which way the wind blows, in degrees clockwise from north (a
// SW wind blows to the NE: 45), for the hour strip's arrow; -1 when the
// forecast gives no direction.
func (f Forecast) WindTo() int {
	for i, c := range compass {
		if c == f.WindDir {
			return (i*45/2 + 180) % 360
		}
	}
	return -1
}

// Feels is the feels-like temperature: wind chill at 50°F and under, heat
// index from 80°F (NWS formulas); else the temperature.
func (f Forecast) Feels() int {
	if f.Unit != "F" {
		return f.Temp
	}
	t, v := float64(f.Temp), float64(windTop(f.Wind))
	switch {
	case t <= 50 && v >= 3:
		p := math.Pow(v, 0.16)
		return int(math.Round(35.74 + 0.6215*t - 35.75*p + 0.4275*t*p))
	case t >= 80 && f.Humidity > 0:
		rh := float64(f.Humidity)
		hi := 0.5 * (t + 61 + (t-68)*1.2 + rh*0.094)
		if (hi+t)/2 >= 80 {
			hi = -42.379 + 2.04901523*t + 10.14333127*rh - 0.22475541*t*rh - 0.00683783*t*t -
				0.05481717*rh*rh + 0.00122874*t*t*rh + 0.00085282*t*rh*rh - 0.00000199*t*t*rh*rh
		}
		return int(math.Round(hi))
	}
	return f.Temp
}

// wettest is the highest chance of rain during the ride.
func (w RideWeather) wettest() int {
	r := w.Rain
	for _, h := range w.Hours {
		r = max(r, h.Rain)
	}
	return r
}

// Rainy says whether rain is likely enough at some point in the ride to
// put on its card.
func (w RideWeather) Rainy() bool { return w.wettest() >= rainyAt }

// Note is the short line under the card's temperature: the ride's highest
// chance of rain when it's likely, else the wind at the start.
func (w RideWeather) Note() string {
	f := w.Forecast
	f.Rain = w.wettest()
	return f.Note()
}

// CardFlag is the warning a ride card shows in place of its note: an alert,
// storms, cold or heat. Wind stays on the ride page: the card's note
// already gives it.
func (w RideWeather) CardFlag() *WeatherFlag {
	for i, f := range w.Flags {
		if f.Kind != "wind" {
			return &w.Flags[i]
		}
	}
	return nil
}

// Line adds the warnings to the start's forecast, for the ride email.
func (w RideWeather) Line() string {
	s := w.Forecast.Line()
	for _, f := range w.Flags {
		s += " · " + f.Text
	}
	return s
}

// skipAlert says whether an alert doesn't matter on a bike (marine and
// beach ones, which a point on land rarely gets anyway).
func skipAlert(event string) bool {
	switch event {
	case "Storm Warning", "Special Marine Warning", "Hurricane Force Wind Warning":
		return true
	}
	for _, w := range []string{"Small Craft", "Gale", "Marine", "Rip Current", "Beach", "Hydrologic Outlook", "Low Water", "Brisk Wind"} {
		if strings.Contains(event, w) {
			return true
		}
	}
	return false
}

// weatherFlags are the warnings for a ride's hours and the alerts that
// overlap them, most serious first.
func weatherFlags(hours []Forecast, alerts []weatherAlert, from, to time.Time) []WeatherFlag {
	var out []WeatherFlag
	seen := map[string]bool{}
	for _, sev := range []bool{true, false} {
		for _, a := range alerts {
			if a.Severe != sev || seen[a.Event] || skipAlert(a.Event) || !a.From.Before(to) || (!a.To.IsZero() && !a.To.After(from)) {
				continue
			}
			seen[a.Event] = true
			lvl := "warn"
			if a.Severe {
				lvl = "err"
			}
			out = append(out, WeatherFlag{Kind: "alert", Level: lvl, Text: a.Event, Title: or(a.Headline, a.Event)})
		}
	}
	if len(hours) == 0 {
		return out
	}
	for _, h := range hours {
		if h.Kind() == "storm" {
			out = append(out, WeatherFlag{Kind: "storm", Level: "err", Text: "Storms", Title: h.Short + " from " + h.Hour()})
			break
		}
	}
	cold, hot, windy := hours[0], hours[0], hours[0]
	freezing := false
	for _, h := range hours {
		if h.Feels() < cold.Feels() {
			cold = h
		}
		if h.Feels() > hot.Feels() {
			hot = h
		}
		if windTop(h.Wind) > windTop(windy.Wind) {
			windy = h
		}
		freezing = freezing || (h.Unit == "F" && h.Temp <= 32)
	}
	if cold.Unit == "F" && cold.Feels() <= coldFeels {
		title := fmt.Sprintf("Feels like %d°F at %s", cold.Feels(), cold.Hour())
		if freezing {
			title = "Below freezing: watch for ice. " + title
		}
		out = append(out, WeatherFlag{Kind: "cold", Level: "warn", Text: fmt.Sprintf("Feels %d°", cold.Feels()), Title: title})
	}
	if hot.Unit == "F" && hot.Feels() >= hotFeels {
		lvl := "warn"
		if hot.Feels() >= hotterFeel {
			lvl = "err"
		}
		out = append(out, WeatherFlag{Kind: "hot", Level: lvl, Text: fmt.Sprintf("Feels %d°", hot.Feels()), Title: fmt.Sprintf("Heat index %d°F at %s", hot.Feels(), hot.Hour())})
	}
	if n := windTop(windy.Wind); n >= windyMPH {
		out = append(out, WeatherFlag{Kind: "wind", Level: "warn", Text: fmt.Sprintf("Wind %d mph", n), Title: strings.TrimSpace("Wind " + windy.WindDir + " " + windy.Wind + " at " + windy.Hour())})
	}
	return out
}
