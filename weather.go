package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// The forecast for a ride's start, from the US National Weather Service
// (api.weather.gov: free, no account). Every 30 minutes the site reads the
// hourly forecast and the active alerts for the starts of the rides in the
// next six days: the start's map pin from its Strava event, or the club's
// home (Leonardtown) when it has none. Ride pages show it from what was
// read, so a slow or down weather service never slows a page. Virtual and
// cancelled rides get none. rideweather.go turns it into the ride's hours
// and warnings.

const (
	weatherAhead = 6 * 24 * time.Hour // the hourly forecast reaches about a week
	weatherEvery = 30 * time.Minute
	homeLat      = 38.2912 // Leonardtown, MD: where most club rides start
	homeLng      = -76.6355
)

// Forecast is the weather for one hour.
type Forecast struct {
	At       time.Time
	Temp     int
	Unit     string // F
	Short    string // "Partly Sunny"
	Rain     int    // chance of rain, percent
	Wind     string // "5 to 10 mph"
	WindDir  string // "SW"
	Night    bool   // after dark: a moon instead of a sun on ride cards
	Humidity int    // relative humidity, percent, for the heat index
}

// Line is the forecast in a few words: "62°F · Partly Sunny · 10% rain ·
// wind SW 5 to 10 mph".
func (f Forecast) Line() string {
	parts := []string{fmt.Sprintf("%d°%s", f.Temp, f.Unit)}
	if f.Short != "" {
		parts = append(parts, f.Short)
	}
	if f.Rain > 0 {
		parts = append(parts, fmt.Sprintf("%d%% rain", f.Rain))
	}
	if f.Wind != "" {
		w := "wind " + f.Wind
		if f.WindDir != "" {
			w = "wind " + f.WindDir + " " + f.Wind
		}
		parts = append(parts, w)
	}
	return strings.Join(parts, " · ")
}

// Hour is when it's for: "8 AM".
func (f Forecast) Hour() string { return f.At.In(clubTZ).Format("3 PM") }

type weatherService struct {
	Base   string       // https://api.weather.gov; a test server in tests
	Client *http.Client // nil: one with a timeout
	agent  string

	mu     sync.Mutex
	points map[string]string       // "38.29,-76.64" → its hourly forecast address
	hourly map[string]hourlyResult // hourly forecast address → what it said
	alerts map[string]alertResult  // place → its active alerts
}

type alertResult struct {
	Alerts []weatherAlert
	Read   time.Time
}

type hourlyResult struct {
	Periods []Forecast
	Read    time.Time
}

func newWeather(siteURL string) *weatherService {
	return &weatherService{Base: "https://api.weather.gov", agent: "PaxVelo club calendar (" + siteURL + ")",
		points: map[string]string{}, hourly: map[string]hourlyResult{}, alerts: map[string]alertResult{}}
}

// spotKey rounds a place to about a kilometre, which is finer than the
// forecast's own grid.
func spotKey(lat, lng float64) string { return fmt.Sprintf("%.2f,%.2f", lat, lng) }

// rideSpot is where a ride's forecast is for, and false for one that gets
// none (virtual).
func rideSpot(o RideOcc) (lat, lng float64, ok bool) {
	if o.IsVirtual() {
		return 0, 0, false
	}
	if lat, lng, ok := o.Spot(); ok { // the start's map pin, else the Strava event's (startpin.go)
		return lat, lng, true
	}
	return homeLat, homeLng, true
}

// rideStart is when a ride starts; a ride with no time, 9 am.
func (a *App) rideStart(o RideOcc) (time.Time, bool) {
	t, err := time.ParseInLocation("2006-01-02 15:04", o.Date+" "+or(o.Time, "09:00"), a.cfg.Location)
	return t, err == nil
}

// forecastFor is the forecast over a ride, from what's been read: its start
// hour, each hour to its likely finish (weatherLength) and the warnings.
func (a *App) forecastFor(o RideOcc) (RideWeather, bool) {
	if a.weather == nil || o.Cancelled {
		return RideWeather{}, false
	}
	lat, lng, ok := rideSpot(o)
	at, okT := a.rideStart(o)
	if !ok || !okT || at.Before(time.Now().Add(-time.Hour)) || at.After(time.Now().Add(weatherAhead)) {
		return RideWeather{}, false
	}
	end := at.Add(weatherLength(o))
	hours, alerts := a.weather.between(spotKey(lat, lng), at, end)
	if len(hours) == 0 {
		return RideWeather{}, false
	}
	return RideWeather{Forecast: hours[0], Hours: hours, Flags: weatherFlags(hours, alerts, at, end)}, true
}

// between is the forecast for each hour from the one holding from to the
// one holding the last minute before to, and the place's alerts; nothing
// when what was read is over 6 hours old or doesn't reach the start.
func (w *weatherService) between(spot string, from, to time.Time) ([]Forecast, []weatherAlert) {
	w.mu.Lock()
	defer w.mu.Unlock()
	h, ok := w.hourly[w.points[spot]]
	if !ok || time.Since(h.Read) > 6*time.Hour {
		return nil, nil
	}
	var out []Forecast
	for _, p := range h.Periods {
		if p.At.Add(time.Hour).After(from) && p.At.Before(to) {
			out = append(out, p)
		}
	}
	if len(out) == 0 || out[0].At.After(from) {
		return nil, nil
	}
	var alerts []weatherAlert
	if a, ok := w.alerts[spot]; ok && time.Since(a.Read) < 6*time.Hour {
		alerts = a.Alerts
	}
	return out, alerts
}

func (w *weatherService) get(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", w.agent)
	req.Header.Set("Accept", "application/geo+json")
	c := w.Client
	if c == nil {
		c = &http.Client{Timeout: 20 * time.Second}
	}
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", u, res.Status)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// read updates the hourly forecast for one place, if it's over half an
// hour old.
func (w *weatherService) read(ctx context.Context, lat, lng float64) error {
	spot := spotKey(lat, lng)
	w.mu.Lock()
	hourlyURL := w.points[spot]
	fresh := hourlyURL != "" && time.Since(w.hourly[hourlyURL].Read) < weatherEvery-time.Minute
	w.mu.Unlock()
	if fresh {
		return nil
	}
	if hourlyURL == "" {
		var pt struct {
			Properties struct {
				ForecastHourly string `json:"forecastHourly"`
			} `json:"properties"`
		}
		if err := w.get(ctx, fmt.Sprintf("%s/points/%.4f,%.4f", strings.TrimRight(w.Base, "/"), lat, lng), &pt); err != nil {
			return err
		}
		if hourlyURL = pt.Properties.ForecastHourly; hourlyURL == "" {
			return fmt.Errorf("no hourly forecast for %s", spot)
		}
		w.mu.Lock()
		w.points[spot] = hourlyURL
		w.mu.Unlock()
	}
	var fc struct {
		Properties struct {
			Periods []struct {
				StartTime       time.Time `json:"startTime"`
				Temperature     int       `json:"temperature"`
				TemperatureUnit string    `json:"temperatureUnit"`
				ShortForecast   string    `json:"shortForecast"`
				WindSpeed       string    `json:"windSpeed"`
				WindDirection   string    `json:"windDirection"`
				IsDaytime       bool      `json:"isDaytime"`
				Precip          struct {
					Value *int `json:"value"`
				} `json:"probabilityOfPrecipitation"`
				Humidity struct {
					Value *int `json:"value"`
				} `json:"relativeHumidity"`
			} `json:"periods"`
		} `json:"properties"`
	}
	if err := w.get(ctx, hourlyURL, &fc); err != nil {
		return err
	}
	res := hourlyResult{Read: time.Now()}
	for _, p := range fc.Properties.Periods {
		f := Forecast{At: p.StartTime, Temp: p.Temperature, Unit: or(p.TemperatureUnit, "F"), Short: p.ShortForecast, Wind: p.WindSpeed, WindDir: p.WindDirection, Night: !p.IsDaytime}
		if p.Precip.Value != nil {
			f.Rain = *p.Precip.Value
		}
		if p.Humidity.Value != nil {
			f.Humidity = *p.Humidity.Value
		}
		res.Periods = append(res.Periods, f)
	}
	w.mu.Lock()
	w.hourly[hourlyURL] = res
	w.mu.Unlock()
	return w.readAlerts(ctx, lat, lng)
}

// readAlerts reads the place's active alerts (heat advisory, winter storm
// warning…).
func (w *weatherService) readAlerts(ctx context.Context, lat, lng float64) error {
	var res struct {
		Features []struct {
			Properties struct {
				Event     string     `json:"event"`
				Headline  string     `json:"headline"`
				Severity  string     `json:"severity"`
				Effective *time.Time `json:"effective"`
				Onset     *time.Time `json:"onset"`
				Ends      *time.Time `json:"ends"`
				Expires   *time.Time `json:"expires"`
			} `json:"properties"`
		} `json:"features"`
	}
	if err := w.get(ctx, fmt.Sprintf("%s/alerts/active?point=%.4f,%.4f", strings.TrimRight(w.Base, "/"), lat, lng), &res); err != nil {
		return err
	}
	out := alertResult{Read: time.Now()}
	for _, f := range res.Features {
		p := f.Properties
		if p.Event == "" {
			continue
		}
		a := weatherAlert{Event: p.Event, Headline: p.Headline, Severe: p.Severity == "Severe" || p.Severity == "Extreme"}
		if a.From = firstTime(p.Onset, p.Effective); a.From.IsZero() {
			a.From = out.Read
		}
		a.To = firstTime(p.Ends, p.Expires)
		out.Alerts = append(out.Alerts, a)
	}
	w.mu.Lock()
	w.alerts[spotKey(lat, lng)] = out
	w.mu.Unlock()
	return nil
}

// firstTime is the first of the times that's set.
func firstTime(ts ...*time.Time) time.Time {
	for _, t := range ts {
		if t != nil && !t.IsZero() {
			return *t
		}
	}
	return time.Time{}
}

// readWeather reads the forecast for every place a ride starts in the next
// six days.
func (a *App) readWeather(ctx context.Context) {
	today := a.today()
	seen := map[string]bool{}
	for _, o := range a.store.Rides(today, today.Add(weatherAhead)) {
		lat, lng, ok := rideSpot(o)
		if !ok || o.Cancelled || seen[spotKey(lat, lng)] {
			continue
		}
		seen[spotKey(lat, lng)] = true
		if err := a.weather.read(ctx, lat, lng); err != nil {
			log.Printf("weather: %v", err)
		}
	}
}

// localSite says the site is a copy running on someone's computer
// (SITE_URL on localhost), which doesn't read the forecast.
func localSite(siteURL string) bool {
	u, err := url.Parse(siteURL)
	if err != nil {
		return true
	}
	h := u.Hostname()
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || strings.HasSuffix(h, ".localhost")
}

func (a *App) weatherLoop(ctx context.Context) {
	for {
		c, cancel := context.WithTimeout(ctx, 2*time.Minute)
		a.readWeather(c)
		cancel()
		select {
		case <-time.After(weatherEvery):
		case <-ctx.Done():
			return
		}
	}
}
