package main

import (
	"bytes"
	"fmt"
	"html/template"
	"log"
	"math"
	"slices"
	"strings"
)

// Ride cards: the home page's Next Rides and the calendar's Coming up, as
// rows of a ride board. Each has the day (Sat over 12) down the left, the
// name and start, what it is top right (an event's icon, the Zwift logo or
// the bike), a line of Start · Distance · Weather, then the pace bar, how
// many are going and Join ride. A cell with nothing to show (no time, no
// known distance, no forecast) is left out.

// cardIcon is one of cardIcons as an inline SVG.
func cardIcon(name string) template.HTML {
	p, ok := cardIcons[name]
	if !ok {
		return ""
	}
	return template.HTML(`<svg class="rc-ic" viewBox="0 0 256 256" fill="currentColor" aria-hidden="true">` + p + `</svg>`)
}

// zwiftLogo is the Zwift mark, as on the calendar.
const zwiftLogo = `<svg class="rc-ic" viewBox="0 0 980 908" aria-hidden="true"><path fill="#fa6618" d="M144 0L114 4L74 20L47 40L23 70L9 100L2 134L3 173L11 204L19 222L37 248L60 269L93 287L133 297L257 299L257 301L19 689L6 720L0 754L1 778L9 809L23 838L42 863L64 882L87 895L112 903L143 907L731 906L750 903L776 895L799 883L823 863L837 846L851 821L858 802L864 769L863 734L857 708L846 683L831 661L814 644L794 630L754 614L733 610L607 608L607 606L980 0Z"/></svg>`

// kindIcons are the card icons for events that aren't rides.
var kindIcons = map[string]string{"meeting": "users", "social": "social", "clinic": "clinic"}

// Mark is the square top right of a ride's card, saying what it is: an
// event's icon, the Zwift logo, or the bike it's ridden on (bikes.go).
func (o RideOcc) Mark() template.HTML {
	if !o.IsRide() {
		name := kindIcons[o.Kind]
		if name == "" {
			name = "event"
		}
		return template.HTML(`<span class="rc-mark rc-mark-event" title="`+template.HTMLEscapeString(o.KindName())+`">`) + cardIcon(name) + `</span>`
	}
	if o.IsVirtual() && o.OnZwift() {
		return template.HTML(`<span class="rc-mark rc-mark-zwift" title="On Zwift">` + zwiftLogo + `</span>`)
	}
	if b := o.BikeType(); b != nil {
		return template.HTML(`<span class="rc-mark rc-mark-bike" title="`+b.Name+`">`) + b.Svg() + `</span>`
	}
	return ""
}

// StartClock and StartAMPM split the start time for the card: "8:00", "am".
func (o RideOcc) StartClock() string {
	c, _, _ := strings.Cut(timeLabel(o.Time), " ")
	return c
}

func (o RideOcc) StartAMPM() string {
	_, ap, _ := strings.Cut(timeLabel(o.Time), " ")
	return strings.ToLower(ap)
}

// MilesRounded is the ride's distance to the nearest mile, 0 when unknown
// or for an event.
func (o RideOcc) MilesRounded() int {
	if !o.IsRide() {
		return 0
	}
	return int(math.Round(o.Miles()))
}

// GoingCount is how many are coming: the RSVP's head count on an event that
// has one, else who tapped Join ride here, else who joined on Strava.
func (o RideOcc) GoingCount() int {
	switch {
	case o.Cancelled:
		return 0
	case o.RSVP != nil:
		return o.RSVP.Count.Coming
	}
	return o.AllGoing()
}

// Faces are the first four riders' circles on a ride card, only once one of
// them has a member photo: photos are added for signed-in viewers alone
// (memberphoto.go), so everyone else, and the home page, keep the icon.
func (o RideOcc) Faces() []RideRider {
	if !slices.ContainsFunc(o.Riders, func(r RideRider) bool { return r.Photo != "" }) {
		return nil
	}
	return o.Riders[:min(len(o.Riders), 4)]
}

// AllGoing is how many are riding: who tapped Join ride here and who joined the
// Strava event, counting someone who did both once (matched by first name
// and last initial, or first name alone when that's all they typed).
func (o RideOcc) AllGoing() int {
	n := len(o.Riders)
	if o.Strava == nil {
		return n
	}
	strava := o.Strava.Going
	used := make([]bool, len(o.Strava.Names))
	for _, r := range o.Riders {
		for i, s := range o.Strava.Names {
			if !used[i] && sameRider(r.Name, s) {
				used[i] = true
				strava--
				break
			}
		}
	}
	return n + max(strava, 0)
}

// sameRider reports whether a name typed for Join ride is the Strava rider
// shown as "Pat R.".
func sameRider(typed, strava string) bool {
	t, s := strings.Fields(strings.ToLower(typed)), strings.Fields(strings.ToLower(strava))
	if len(t) == 0 || len(s) == 0 || t[0] != s[0] {
		return false
	}
	if len(t) == 1 || len(s) == 1 {
		return true
	}
	return []rune(t[len(t)-1])[0] == []rune(s[len(s)-1])[0]
}

// withWeather adds the forecast over each ride, where there is one (the
// next six days, not virtual or cancelled; weather.go, rideweather.go).
func (a *App) withWeather(rides []RideOcc) {
	for i := range rides {
		if f, ok := a.forecastFor(rides[i]); ok {
			rides[i].Weather = &f
		}
	}
}

// rainyAt is the chance of rain from which the card shows it instead of the
// wind.
const rainyAt = 30

// Kind is the forecast's look, for its icon and color.
func (f Forecast) Kind() string {
	s := strings.ToLower(f.Short)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(s, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("thunder"):
		return "storm"
	case has("snow", "sleet", "flurr", "ice", "wintry"):
		return "snow"
	case has("rain", "shower", "drizzle"):
		return "rain"
	case has("fog", "haze", "smoke", "mist"):
		return "fog"
	case has("mostly cloudy", "overcast") || s == "cloudy":
		return "cloud"
	case has("partly", "mostly sunny", "mostly clear"):
		return "part"
	case has("sunny", "clear", "fair"):
		return "clear"
	}
	return "part"
}

// Icon is the forecast's icon, with a moon at night.
func (f Forecast) Icon() template.HTML {
	name := map[string]string{"storm": "cloud-lightning", "snow": "cloud-snow", "rain": "cloud-rain", "fog": "cloud-fog", "cloud": "cloud", "part": "cloud-sun", "clear": "sun"}[f.Kind()]
	if f.Night {
		switch name {
		case "sun":
			name = "moon"
		case "cloud-sun":
			name = "cloud-moon"
		}
	}
	return cardIcon(name)
}

// Rainy says whether rain is likely enough to put on the card.
func (f Forecast) Rainy() bool { return f.Rain >= rainyAt }

// Note is the short line under the temperature: the chance of rain when
// it's likely, else the wind ("NW 5–10 mph").
func (f Forecast) Note() string {
	if f.Rainy() {
		return fmt.Sprintf("%d%% rain", f.Rain)
	}
	if f.Wind == "" {
		return ""
	}
	return strings.TrimSpace(f.WindDir + " " + strings.ReplaceAll(f.Wind, " to ", "–"))
}

var rideCardTpl = template.Must(template.New("card").Funcs(template.FuncMap{"cardIcon": cardIcon, "icon": icon}).Parse(`<div class="ride-card {{.Status}}">
{{with .Badge}}<span class="rc-day" aria-hidden="true"><span>{{.Wday}}</span><b>{{.Day}}</b></span>{{end}}
<span class="rc-head">
<span class="rc-when"><span class="sr">{{.ShortDate}}</span>{{if .Cancelled}} <span class="rc-off">{{.LeaderSummary}}</span>{{else if .IsOn}} <span class="rc-on">On</span>{{end}}</span>
<span class="rc-name"><a class="rc-link" href="/calendar/ride/{{.Key}}">{{.Name}}</a>{{if .Unofficial}} <span class="community-tag" title="Not a PaxVelo event: no club waiver or insurance">Community</span>{{end}}</span>
{{with .Place}}<span class="rc-place">{{.}}</span>{{else}}{{if .IsVirtual}}<span class="rc-place">Virtual</span>{{end}}{{end}}
{{if .IsOn}}{{with .StatusNote}}<span class="rc-status">{{.}}</span>{{end}}{{end}}
</span>{{.Mark}}
{{if or .Time .MilesRounded .Weather}}<span class="rc-nums">
{{if .Time}}<span class="rc-num"><span class="rc-k">Start</span><span class="rc-v">{{.StartClock}}<small>{{.StartAMPM}}</small></span></span>{{end}}
{{with .MilesRounded}}<span class="rc-num"><span class="rc-k">Distance</span><span class="rc-v">{{.}}<small>mi</small></span></span>{{end}}
{{with .Weather}}<span class="rc-num rc-wx wx-{{.Kind}}{{if .Night}} wx-night{{end}}{{if .Rainy}} wx-wet{{end}}" title="{{.Line}}"><span class="rc-k">Weather</span><span class="rc-v">{{.Icon}}{{.Temp}}°</span>{{with .CardFlag}}<span class="rc-sub rc-flag flag-{{.Level}}">{{.Text}}</span>{{else}}{{with .Note}}<span class="rc-sub">{{if not $.Weather.Rainy}}{{cardIcon "wind"}}{{end}}{{.}}</span>{{end}}{{end}}</span>{{end}}
</span>{{end}}
<span class="rc-foot">{{.Pace}}{{if and .Joinable (not .RSVP)}}<span class="rc-going" data-in{{if not .GoingCount}} hidden{{end}}>{{template "who" .}}{{.GoingCount}} going</span>{{else}}{{with .GoingCount}}<span class="rc-going">{{template "who" $}}{{.}} going</span>{{end}}{{end}}{{with .CommentCount}}<span class="rc-count" title="{{.}} {{if eq . 1}}comment{{else}}comments{{end}}">{{icon "message"}}{{.}}</span>{{end}}</span>{{if .Joinable}}{{template "rc-in" .}}{{end}}
</div>
{{- define "who"}}{{with .Faces}}<span class="rc-faces" aria-hidden="true">{{range .}}{{if .Photo}}<img src="{{.Photo}}" alt="">{{else}}<span>{{.Initials}}</span>{{end}}{{end}}</span>{{else}}{{cardIcon "users"}}{{end}}{{end}}
{{- define "rc-in"}}<a class="rc-in" href="/calendar/ride/{{.Key}}#going" data-key="{{.Key}}">{{icon "check"}}<span>Join ride</span></a>{{end}}`))

// rideCard is the {{rideCard .}} template function. The card isn't one
// link: its name is (stretched over the card by site.css), so the Join ride
// button beside it can be a link of its own (cardin.go).
func rideCard(o RideOcc) template.HTML {
	var b bytes.Buffer
	if err := rideCardTpl.Execute(&b, o); err != nil {
		log.Printf("drawing the card for ride %s: %v", o.Key, err)
	}
	return template.HTML(b.String())
}

// Pace is the ride's levels as a pace bar: three segments, Social ·
// Intermediate · Elite, the ride's own lit in their colours, and its name
// beside them ("Social", "Intermediate–Elite", "All levels"); each level's
// speed in the tooltip. Empty for an event.
func (o RideOcc) Pace() template.HTML { return paceBar(o.Levels()) }

func paceBar(lv []rideLevel) template.HTML {
	if len(lv) == 0 {
		return ""
	}
	var tips []string
	for _, l := range lv {
		tips = append(tips, l.Name+" "+l.MPH)
	}
	var b strings.Builder
	b.WriteString(`<span class="pace" title="` + template.HTMLEscapeString(strings.Join(tips, ", ")) + `"><span class="pace-bar" aria-hidden="true">`)
	for _, l := range rideLevels {
		on := ""
		if slices.ContainsFunc(lv, func(x rideLevel) bool { return x.Key == l.Key }) {
			on = " on"
		}
		b.WriteString(`<i class="lvl-` + l.Key + on + `"></i>`)
	}
	b.WriteString(`</span><span class="pace-name">` + template.HTMLEscapeString(paceName(lv)) + `</span></span>`)
	return template.HTML(b.String())
}

// paceName names a ride's levels in a few words: one level's name, all
// three as "All levels", two side by side as "Intermediate–Elite".
func paceName(lv []rideLevel) string {
	idx := func(key string) int {
		return slices.IndexFunc(rideLevels, func(l rideLevel) bool { return l.Key == key })
	}
	switch {
	case len(lv) == len(rideLevels):
		return "All levels"
	case len(lv) == 2 && idx(lv[1].Key)-idx(lv[0].Key) == 1:
		return lv[0].Name + "–" + lv[1].Name
	}
	var names []string
	for _, l := range lv {
		names = append(names, l.Name)
	}
	return strings.Join(names, ", ")
}

// PaceMPH is the speed the ride's levels cover, from the slowest one's low
// end to the fastest one's top: "16–20 mph" for Social–Intermediate, "18+
// mph" for Intermediate–Elite.
func (o RideOcc) PaceMPH() string {
	lv := o.Levels()
	switch len(lv) {
	case 0:
		return ""
	case 1:
		return lv[0].MPH
	}
	low, _, _ := strings.Cut(strings.TrimSuffix(lv[0].MPH, " mph"), "–")
	low = strings.TrimSuffix(low, "+")
	if _, high, ok := strings.Cut(strings.TrimSuffix(lv[len(lv)-1].MPH, " mph"), "–"); ok {
		return low + "–" + high + " mph"
	}
	return low + "+ mph"
}
