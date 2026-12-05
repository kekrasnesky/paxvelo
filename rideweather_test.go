package main

import (
	"strings"
	"testing"
	"time"
)

// The warnings over a ride's hours: storms, a freezing wind chill, heat,
// strong wind, and the alerts that overlap the ride, severe first.
func TestWeatherFlags(t *testing.T) {
	at := time.Date(2026, 12, 5, 9, 0, 0, 0, clubTZ)
	hour := func(n int, f Forecast) Forecast {
		f.At, f.Unit = at.Add(time.Duration(n)*time.Hour), "F"
		return f
	}
	texts := func(fs []WeatherFlag) string {
		var s []string
		for _, f := range fs {
			s = append(s, f.Kind+":"+f.Level+":"+f.Text)
		}
		return strings.Join(s, ", ")
	}
	calm := []Forecast{hour(0, Forecast{Temp: 55, Short: "Sunny", Wind: "5 mph"}), hour(1, Forecast{Temp: 58, Short: "Sunny", Wind: "5 to 10 mph"})}
	if fs := weatherFlags(calm, nil, at, at.Add(2*time.Hour)); len(fs) != 0 {
		t.Errorf("a calm, mild ride has no warnings: %s", texts(fs))
	}

	rough := []Forecast{hour(0, Forecast{Temp: 30, Short: "Partly Cloudy", Wind: "10 to 15 mph"}), hour(1, Forecast{Temp: 36, Short: "Chance Showers And Thunderstorms", Wind: "15 to 25 mph", WindDir: "NW"})}
	alerts := []weatherAlert{
		{Event: "Wind Advisory", From: at.Add(-time.Hour), To: at.Add(5 * time.Hour)},
		{Event: "Winter Storm Warning", Severe: true, From: at.Add(time.Hour)},
		{Event: "Dense Fog Advisory", From: at.Add(-5 * time.Hour), To: at}, // over before the start
		{Event: "Small Craft Advisory", From: at},
	}
	fs := weatherFlags(rough, alerts, at, at.Add(2*time.Hour))
	if got, want := texts(fs), "alert:err:Winter Storm Warning, alert:warn:Wind Advisory, storm:err:Storms, cold:warn:Feels 19°, wind:warn:Wind 25 mph"; got != want {
		t.Errorf("warnings:\n got %s\nwant %s", got, want)
	}
	for _, f := range fs {
		if f.Kind == "cold" && !strings.HasPrefix(f.Title, "Below freezing") {
			t.Errorf("30°F says below freezing: %q", f.Title)
		}
		if f.Kind == "storm" && f.Title != "Chance Showers And Thunderstorms from 10 AM" {
			t.Errorf("storm title: %q", f.Title)
		}
	}

	hot := []Forecast{hour(0, Forecast{Temp: 92, Humidity: 60, Short: "Sunny"}), hour(1, Forecast{Temp: 96, Humidity: 55, Short: "Sunny"})}
	if fs := weatherFlags(hot, nil, at, at.Add(2*time.Hour)); len(fs) != 1 || fs[0].Kind != "hot" || fs[0].Level != "err" {
		t.Errorf("96°F at 55%% humidity feels over 105: %s", texts(fs))
	}
	if f := (Forecast{Temp: 96, Unit: "F", Humidity: 55}).Feels(); f < 105 || f > 120 {
		t.Errorf("heat index %d", f)
	}
}

// The card shows the ride's wettest hour and its most serious warning, but
// leaves wind to its note; the strip's wind arrow points downwind.
func TestRideWeatherCard(t *testing.T) {
	w := RideWeather{Forecast: Forecast{Temp: 50, Rain: 0, Wind: "5 mph", WindDir: "W"},
		Hours: []Forecast{{Rain: 0}, {Rain: 40}, {Rain: 60}}}
	if !w.Rainy() || w.Note() != "60% rain" {
		t.Errorf("rain later in the ride: rainy %v, note %q", w.Rainy(), w.Note())
	}
	w.Flags = []WeatherFlag{{Kind: "wind", Text: "Wind 25 mph"}}
	if w.CardFlag() != nil {
		t.Error("wind stays off the card's chip")
	}
	w.Flags = append(w.Flags, WeatherFlag{Kind: "cold", Level: "warn", Text: "Feels 19°"})
	if f := w.CardFlag(); f == nil || f.Text != "Feels 19°" {
		t.Error("the card shows the cold")
	}
	card := string(rideCard(RideOcc{Key: "r1", CalRide: CalRide{Date: "2026-12-05", Time: "09:00", Name: "Cold One"}, Weather: &w}))
	if !strings.Contains(card, `<span class="rc-sub rc-flag flag-warn">Feels 19°</span>`) || !strings.Contains(card, "wx-wet") {
		t.Errorf("card: %s", card)
	}
	for dir, to := range map[string]int{"SW": 45, "N": 180, "S": 0, "ENE": 247, "": -1} {
		if got := (Forecast{WindDir: dir}).WindTo(); got != to {
			t.Errorf("%q blows to %d, want %d", dir, got, to)
		}
	}
}

// A ride's hours run from the one it starts in through the one it likely
// ends in.
func TestWeatherBetween(t *testing.T) {
	w := newWeather("https://example.com")
	start := time.Now().Truncate(time.Hour).Add(24 * time.Hour)
	res := hourlyResult{Read: time.Now()}
	for h := range 8 {
		res.Periods = append(res.Periods, Forecast{At: start.Add(time.Duration(h) * time.Hour), Temp: 50 + h})
	}
	w.points["x"], w.hourly["u"] = "u", res
	hours, _ := w.between("x", start.Add(90*time.Minute), start.Add(210*time.Minute))
	if len(hours) != 3 || hours[0].Temp != 51 || hours[2].Temp != 53 {
		t.Errorf("1:30 to 3:30 is hours 1, 2 and 3: %+v", hours)
	}
	if hours, _ := w.between("x", start.Add(-time.Hour), start.Add(time.Hour)); hours != nil {
		t.Error("a start before the forecast has none")
	}
}
