package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The public ride calendar: /calendar (a month), /calendar/ride/{key} (one
// ride, where people sign up to lead), and /calendar/new (add a ride). Pages
// show who's signed in, so they're rendered for each visit.

type calDay struct {
	Date                 string
	Day                  int
	InMonth, Today, Past bool
	Rides                []RideOcc
}

type calView struct {
	MonthLabel, Prev, Next string
	Weeks                  [][]calDay
	Days                   []calDay  // days of the month that have rides, for phones
	NoDays                 string    // what the phone list says when Days is empty
	Upcoming               []RideOcc // the next few rides, whatever month is shown
	UpcomingNote           string    // what to say when there are none
	Flash, Error           string
	ClubURL                string
	PINOn                  bool   // the club PIN is set
	SignedName             string // the member signed in on this device (signin.go)
	GarminOn               bool   // the Garmin app is set up: the route has Send to Garmin (garmin.go)
	Trusted                bool   // signed in with dues paid: rides they add skip review
	LeadAs                 string // the name they lead this ride under, signed in
	RWGPSConnect           bool   // signed in, and could connect Ride with GPS (rwgpsconnect.go)
	Here                   string // this page, to come back to after signing in or connecting
	Token                  string // form token, for spam checks

	// One ride
	Ride       RideOcc
	Spots      []spotView
	Series     bool
	Past       bool
	CanManage  bool          // open, with a leader, so a leader can step down or cancel with the club PIN
	CanLead    bool          // some spot can be taken now
	LeadPIN    bool          // taking a community ride's spot asks for the club PIN (not signed in and paid up)
	Loaners    []bikeChoice  // ready loaner bikes, while the ride takes requests (loaners.go)
	RSVP       *rsvpView     // the event's invitation, when it has one (rsvpcal.go)
	Directions string        // the event's Directions button, with an invitation
	CanJoin    bool          // the ride takes "Join ride" (imin.go)
	Me         *RideRider    // this browser's "Join ride", if any
	RiderName  string        // the name it used last time, for the form
	ClubRoutes []Route       // the Route box's list (rideroute.go)
	Starts     string        // Add to the Calendar's starting values by weekday (ridestarts.go)
	Fresh      bool          // that form not typed in yet
	Forecast   *RideWeather  // the weather over the ride (rideweather.go)
	StartMap   string        // a map of the start, for a ride with no route picture (startpin.go)
	Mail       *mailView     // the leader's club email (ridemail.go)
	Comments   []commentView // ridecomments.go
	CanComment bool          // the ride takes comments (signed in or not)
	CommentMsg string        // a comment's ok or error, shown by the comments
	CommentErr string

	Sub *subView // the Subscribe page (calfeed.go)

	// Adding a ride
	Form         CalRide
	FormName     string
	FormOfficial string // "yes" or "no" to "PaxVelo event?", as answered
}

var calFlash = map[string]string{
	"led":         "You’re signed up to lead. Thanks!",
	"stepped":     "Done. That spot needs a new leader now.",
	"added":       "Ride added to the calendar. The club has been emailed.",
	"held":        "Thanks! A club admin will look at your ride and approve it, and then it shows on the calendar. The club has been emailed.",
	"cancelled":   "Ride cancelled.",
	"restored":    "Ride back on the calendar.",
	"on":          "Marked as on. Thanks!",
	"in":          "You’re in. See you there!",
	"infirst":     "You’re in. Welcome to your first club ride!",
	"out":         "Got it. You’re off the list.",
	"strava":      "Strava event link saved.",
	"route":       "Route saved.",
	"rwgps":       "Ride with GPS connected. Your routes are coming in.",
	"mailwait":    "Club email ready.",
	"mailsaved":   "Saved.",
	"mailsent":    "Club email sent.",
	"mailstopped": "Not sent.",
	"mailgone":    "That club email isn’t waiting anymore.",
	"rsvplink":    "If that email is on our list, your RSVP link is on its way.",
	"commented":   "Comment posted.",
	"uncommented": "Comment deleted.",
	"garmin":      "Sent to Garmin. It’s in Courses once your device syncs.",
}

var calError = map[string]string{
	"pin":       pinWrong,
	"pinlimit":  pinLimit,
	"pinneeded": "Type the club PIN. Don’t have it? Ask a club admin.",
	"taken":     "Someone else just took that spot. Only an admin can change its leader now.",
	"noride":    "That ride (or pace group) isn’t on the calendar anymore.",
	"already":   "You’re already leading a group on this ride. Step down from it first to switch.",
	"name":      "Type your name, so riders know who’s leading.",
	"expired":   "This page was open a long time. Try again.",
	"limit":     "Too many sign-ups from your connection. Wait a bit and try again.",
	"past":      "That ride has already happened.",
	"notyours":  "That name isn’t leading this ride. Type it the way you signed up, or ask a club admin.",
	"form":      "Add at least a date and a name for the ride.",
	"link":      "Paste the event’s Strava link, starting with https://www.strava.com/.",
	"route":     routeProblem,
	"rsvpemail": "Type the email you get club emails at.",
	"ridername": "Type your name.",
	"email":     "That email doesn’t look right.",
	"full":      "This ride is full.",
	"mailsent":  "This ride’s club email has already gone.",
	"mailride":  "This ride can’t email the club.",
	"nomail":    "That club email isn’t waiting anymore.",
	"mailtime":  "Pick a start time.",
	"rsvplimit": "Too many links sent. Try again in an hour.",
	// Answering a public RSVP on the calendar (rsvpcal.go).
	"rsvpname":    "Type your name.",
	"rsvppick":    "Pick whether you can come.",
	"rsvpexpired": "This page was open a long time. Try again.",
	"rsvpbusy":    "Too many answers from your connection. Wait a bit and try again.",
	"rsvpclosed":  "RSVPs are closed.",
	"rsvpfull":    "This RSVP is full on the website. Email the club.",
	// Ride comments (ridecomments.go).
	"commentsignin":  "Sign in to comment.",
	"commentexpired": "This page was open a long time. Try again.",
	"commenttext":    "Type a comment.",
	"commentlimit":   "Too many comments. Wait a bit and try again.",
	"commentlikes":   "Too many likes. Try again later.",
	"commentsave":    "Couldn’t save your change. Try again.",
	"commentclosed":  "Comments are closed on this ride.",
	// Send to Garmin (garmin.go).
	"garmin-route":  "This ride has no route to send.",
	"garmin-gpx":    "Couldn’t get the route’s file. Try again later.",
	"garmin-long":   "This route is too long for a Garmin course.",
	"garmin-perm":   "Garmin didn’t allow courses. Send it again and tick Courses on Garmin’s page.",
	"garmin-no":     "Not connected to Garmin.",
	"garmin-failed": "Garmin didn’t take it. Try again.",
	"garmin-limit":  "Too many sent. Try again in an hour.",
	"commentfull":   "This ride has too many comments.",
	"commentgone":   "That comment isn’t there anymore.",
}

func (a *App) calBase(r *http.Request) calView {
	v := calView{ClubURL: a.cfg.StravaURL, Token: a.formToken(), PINOn: a.store.ClubPIN() != "",
		Flash: calFlash[r.URL.Query().Get("ok")], Error: calError[r.URL.Query().Get("err")]}
	v.Here = r.URL.Path
	if m, ok := a.signedIn(r); ok {
		v.SignedName, v.Trusted = m.Name, m.Paid()
		if id, _ := a.rwgpsOAuth(); id != "" {
			l, connected := a.store.RWGPSMember(m.ID)
			v.RWGPSConnect = !connected || l.Broken
		}
	}
	return v
}

func (a *App) renderCal(w http.ResponseWriter, status int, name, path, title string, v calView) {
	var buf bytes.Buffer
	page := a.site.view(path, title+" — "+siteName, v)
	if name == "calendar" {
		page.LD = a.site.ridesLD(v.Upcoming)
	}
	if err := a.site.dynamic[name].ExecuteTemplate(&buf, "layout", page); err != nil {
		log.Printf("calendar %s: %v", name, err)
		http.Error(w, "Something went wrong.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

func (a *App) today() time.Time {
	now := time.Now().In(a.cfg.Location)
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

// clock is today's date and the time ("15:04") in the club's time zone.
func (a *App) clock() (today, now string) {
	t := time.Now().In(a.cfg.Location)
	return t.Format(time.DateOnly), t.Format("15:04")
}

// rolledOut is whether a ride on date at time at ("15:04", or "" for no set
// time) is behind us: an earlier day, or earlier today. A ride with no time
// lasts all day.
func rolledOut(date, at, today, now string) bool {
	return date < today || date == today && at != "" && at <= now
}

// calMonth is one month of the calendar, Sunday to Saturday, with every ride.
// The public calendar and the admin's Calendar tab both show it.
type calMonth struct {
	MonthLabel, Prev, Next string
	Weeks                  [][]calDay
	Days                   []calDay // days of the month that have rides, for phones
	NoDays                 string   // what the phone list says when Days is empty
}

// month builds the month given as "2006-01", or the current one.
func (a *App) month(m string) calMonth {
	today := a.today()
	first := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	if t, err := time.Parse("2006-01", m); err == nil && t.Year() > 2000 && t.Year() < 2100 {
		first = t
	}
	start := first.AddDate(0, 0, -int(first.Weekday()))
	last := first.AddDate(0, 1, -1)
	end := last.AddDate(0, 0, 6-int(last.Weekday()))

	// Once the club's past Strava events are on the calendar, a weekly ride's
	// past date only shows if it was on Strava or someone signed up for it or
	// changed it, so past months show the rides that happened.
	hidePast, todayS := a.store.HasHistory(), today.Format("2006-01-02")
	byDate := map[string][]RideOcc{}
	for _, o := range a.store.Rides(start, end) {
		if hidePast && o.ID == 0 && o.SeriesID != 0 && o.Date < todayS {
			continue
		}
		byDate[o.Date] = append(byDate[o.Date], o)
	}
	cm := calMonth{MonthLabel: first.Format("January 2006"),
		Prev: first.AddDate(0, -1, 0).Format("2006-01"), Next: first.AddDate(0, 1, 0).Format("2006-01")}
	thisMonth := first.Year() == today.Year() && first.Month() == today.Month()
	switch {
	case first.Before(today) && !thisMonth:
		cm.NoDays = "No rides this month."
	case thisMonth: // said below, once it's clear nothing's left this month
	default:
		cm.NoDays = "No rides on the calendar this month yet."
	}
	var week []calDay
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		date := d.Format("2006-01-02")
		day := calDay{Date: date, Day: d.Day(), InMonth: d.Month() == first.Month(), Today: d.Equal(today), Past: d.Before(today), Rides: byDate[date]}
		week = append(week, day)
		// The phone list skips days already gone in the current month.
		if day.InMonth && len(day.Rides) > 0 && !(thisMonth && day.Past) {
			cm.Days = append(cm.Days, day)
		}
		if len(week) == 7 {
			cm.Weeks, week = append(cm.Weeks, week), nil
		}
	}
	if thisMonth && len(cm.Days) == 0 {
		cm.NoDays = "Nothing else on the calendar this month."
	}
	return cm
}

// personalCookies are the ones a calendar page may show something of the
// visitor's for: their name, their Join ride entry, an email waiting to send.
var personalCookies = []string{signinCookie, signedInMark, riderCookie, rideMailCookie, memberCookie, sessionCookie}

// sameForAll marks a calendar or ride page that's the same for every visitor
// (none of personalCookies), so the home screen app (sw.js) may keep it for
// offline; any other gets renderCal's no-store.
func sameForAll(w http.ResponseWriter, r *http.Request) {
	for _, name := range personalCookies {
		if _, err := r.Cookie(name); err == nil {
			return
		}
	}
	w.Header().Set("Cache-Control", "no-cache")
}

// calendarPage shows a month, Sunday to Saturday, with every ride.
func (a *App) calendarPage(w http.ResponseWriter, r *http.Request) {
	sameForAll(w, r)
	v := a.calBase(r)
	m := a.month(r.URL.Query().Get("m"))
	a.withRSVPsMonth(&m)
	a.withJoinMonth(&m)
	v.MonthLabel, v.Prev, v.Next, v.Weeks, v.Days, v.NoDays = m.MonthLabel, m.Prev, m.Next, m.Weeks, m.Days, m.NoDays
	v.Upcoming, v.UpcomingNote = a.upcomingRides()
	for i := range v.Upcoming { // their photos, for a signed-in viewer (memberphoto.go)
		v.Upcoming[i].Riders = a.ridersWithPhotos(r, v.Upcoming[i].Riders)
	}
	if m.MonthLabel == a.today().Format("January 2006") {
		v.Days = skipUpcoming(v.Days, v.Upcoming)
		if len(v.Days) == 0 {
			v.NoDays = "Nothing else on the calendar this month."
		}
	}
	a.renderCal(w, http.StatusOK, "calendar", "/calendar", "Club Calendar", v)
}

// skipUpcoming leaves out of the phone's day list the rides Coming up
// already shows just above it, so this month's list carries on from there
// instead of starting with the same rides. Days left empty go.
func skipUpcoming(days []calDay, up []RideOcc) []calDay {
	shown := map[string]bool{}
	for _, o := range up {
		shown[o.Key] = true
	}
	var out []calDay
	for _, d := range days {
		var rest []RideOcc
		for _, o := range d.Rides {
			if !shown[o.Key] {
				rest = append(rest, o)
			}
		}
		if len(rest) > 0 {
			d.Rides = rest
			out = append(out, d)
		}
	}
	return out
}

// upcomingRides returns the next few rides that aren't cancelled. A ride
// cancelled for today or tomorrow stays in the list, marked, so riders see
// it's off (ridestatus.go). When there are none soon, it says when the next
// one is (a weekly ride can be out of season for months).
func (a *App) upcomingRides() ([]RideOcc, string) {
	const soon = 4
	today := a.today()
	// A ride from earlier today has rolled out, so it isn't upcoming anymore.
	now := time.Now().In(a.cfg.Location).Format("15:04")
	todayS, tomorrow := today.Format("2006-01-02"), today.AddDate(0, 0, 1).Format("2006-01-02")
	var out []RideOcc
	live := 0
	for _, o := range a.store.Rides(today, today.AddDate(0, 0, 120)) {
		if o.Date == todayS && o.Time != "" && o.Time <= now {
			continue
		}
		switch {
		case len(out) >= soon:
		case !o.Cancelled:
			out, live = append(out, o), live+1
		case o.Date <= tomorrow:
			out = append(out, o)
		}
	}
	if live == 0 {
		out = nil // only cancellations: say when the next ride is instead
	}
	if len(out) > 0 {
		a.withRSVPs(out)
		a.withWeather(out)
		a.withJoin(out)
		return out, ""
	}
	for _, o := range a.store.Rides(today.AddDate(0, 0, 121), today.AddDate(0, 0, 400)) {
		if !o.Cancelled {
			return nil, "No rides until " + o.DateLabel() + "."
		}
	}
	return nil, "No rides are scheduled yet."
}

// upcomingTpl is the next rides wherever a page says {upcoming-rides}: the
// same ride cards as the calendar's Coming up (ridecard.go). Phones show
// three (site.css). The home page has {coming-up} instead.
var upcomingTpl = template.Must(template.New("").Funcs(template.FuncMap{"rideCard": rideCard}).Parse(`<div class="next-rides">
{{if .Rides}}<ul class="ride-cards">
{{range .Rides}}<li>{{rideCard .}}</li>
{{end}}</ul>{{else}}<p class="cal-none">{{.Note}}</p>{{end}}
<p class="more"><a href="/calendar">Full ride calendar</a></p>
</div>`))

func upcomingWidget(rides []RideOcc, note string) template.HTML {
	var b bytes.Buffer
	upcomingTpl.Execute(&b, struct {
		Rides []RideOcc
		Note  string
	}{rides, note})
	return template.HTML(b.String())
}

// comingUpRides is how many rides the home page's Coming up shows.
const comingUpRides = 2

// comingUpTpl is the home page's Coming up, wherever a page says
// {coming-up}: Full calendar, then the next two rides as rows of a board
// (day, name and start, time, weather, pace), each a link to its ride.
var comingUpTpl = template.Must(template.New("").Funcs(template.FuncMap{"wxWord": wxWord}).Parse(`<p class="coming-more"><a href="/calendar">Full calendar</a></p>
{{if .Rides}}<ol class="coming">
{{range .Rides}}<li><a class="cu-ride{{if .Cancelled}} cu-off{{end}}" href="/calendar/ride/{{.Key}}">
<span class="cu-day"><span>{{.Badge.Wday}}</span><b>{{.Badge.Day}}</b></span>
<span class="cu-main"><span class="cu-name">{{.Name}}</span>{{if .Cancelled}} <span class="cu-flag">Cancelled</span>{{else if .IsOn}} <span class="cu-flag cu-on">On</span>{{end}}
<span class="cu-place">{{with .Place}}{{.}}{{else}}{{if .IsVirtual}}Virtual{{end}}{{end}}</span>{{if .IsOn}}{{with .StatusNote}}<span class="cu-note">{{.}}</span>{{end}}{{end}}</span>
<span class="cu-time">{{if .Time}}{{.StartClock}}<small>{{.StartAMPM}}</small>{{end}}</span>
<span class="cu-wx">{{with .Weather}}<span title="{{.Line}}">{{.Temp}}°<em>{{wxWord .Forecast}}</em></span>{{else}}{{if and .IsVirtual .OnZwift}}<span class="cu-virtual">Zwift</span>{{end}}{{end}}</span>
<span class="cu-pace">{{with .Pace}}{{.}}{{else}}<span class="cu-kind">{{.KindName}}</span>{{end}}</span>
</a></li>
{{end}}</ol>{{else}}<p class="cal-none">{{.Note}}</p>{{end}}`))

func comingUpWidget(rides []RideOcc, note string) template.HTML {
	var b bytes.Buffer
	if err := comingUpTpl.Execute(&b, struct {
		Rides []RideOcc
		Note  string
	}{rides[:min(len(rides), comingUpRides)], note}); err != nil {
		log.Printf("drawing Coming up: %v", err)
	}
	return template.HTML(b.String())
}

// wxWord is the forecast in a word or two, under the temperature.
func wxWord(f Forecast) string {
	switch f.Kind() {
	case "storm":
		return "Storms"
	case "snow":
		return "Snow"
	case "rain":
		return "Rain"
	case "fog":
		return "Fog"
	case "cloud":
		return "Cloudy"
	case "clear":
		if f.Night {
			return "Clear"
		}
		return "Sunny"
	}
	return "Partly cloudy"
}

// upcomingLoop keeps the home page's Coming up (and any {upcoming-rides})
// current. The content pages are drawn ahead of time, so once a minute it
// draws them again if the list has changed: a ride added or cancelled, a
// leader signed up, a ride rolled out, a new forecast, or a new day.
func (a *App) upcomingLoop(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	key := func() template.HTML {
		return template.HTML(a.today().Format("2006-01-02")) + upcomingWidget(a.upcomingRides())
	}
	last := key()
	for {
		select {
		case <-t.C:
			if now := key(); now != last {
				last = now
				if err := a.rebuildContent(); err != nil {
					log.Printf("redrawing the pages for the next rides: %v", err)
				}
			}
		case <-ctx.Done():
			return
		}
	}
}

// ridePage shows one ride and what the visitor can do with it.
func (a *App) ridePage(w http.ResponseWriter, r *http.Request) {
	o, ok := a.store.Ride(r.PathValue("key"))
	if !ok || (o.Held && !a.loggedIn(r)) { // a ride waiting for approval isn't public yet
		a.site.notFound(w, r)
		return
	}
	o.Riders = a.ridersWithPhotos(r, o.Riders) // memberphoto.go: signed-in viewers only
	v := a.calBase(r)
	a.rideRights(&v, o)
	if v.LeadAs = a.leaderAs(r, o.CalRide); v.LeadAs != "" {
		for i := range v.Spots { // nobody leads two groups of a ride
			v.Spots[i].CanLead = false
		}
	}
	if v.CanManage {
		v.ClubRoutes = a.store.ClubRoutes()
	}
	v.Mail = a.rideMailView(r, o, v.CanManage && (v.PINOn || v.LeadAs != ""))
	if f, ok := a.forecastFor(o); ok {
		v.Forecast = &f
	}
	v.StartMap = a.startMapFor(o)
	v.GarminOn = a.garminOn()
	if v.CanJoin = a.takesImIn(o); v.CanJoin || len(o.Riders) > 0 { // imin.go
		device := a.riderDevice(r)
		m, _ := a.signedIn(r)
		v.Me = riderOf(o.CalRide, device, m.ID)
		if prev, ok := a.store.RiderByDevice(device); ok {
			v.RiderName = prev.Name
		}
	}
	v.Comments, v.CanComment = a.commentViews(r, o), a.commentsOpen(o.CalRide) // ridecomments.go
	if q := r.URL.Query(); strings.Contains(q.Get("ok"), "commented") || strings.HasPrefix(q.Get("err"), "comment") {
		v.CommentMsg, v.CommentErr, v.Flash, v.Error = v.Flash, v.Error, "", ""
	}
	if v.RSVP = a.calRSVP(r, o); v.RSVP != nil {
		if v.RSVP.LinkSent = r.URL.Query().Get("ok") == "rsvplink"; v.RSVP.LinkSent {
			v.Flash = ""
		}
		if m := calError[r.URL.Query().Get("err")]; strings.HasPrefix(r.URL.Query().Get("err"), "rsvp") {
			v.RSVP.Message, v.Error = m, ""
		}
		switch {
		case v.RSVP.Directions() != "": // the invitation's place, from a member's link
			v.Directions = v.RSVP.Directions()
		case o.Place != "" && v.RSVP.Apple:
			v.Directions = mapsLink("apple", o.Place)
		default:
			v.Directions = o.Directions()
		}
		if r.URL.Query().Get("t") != "" {
			w.Header().Set("Referrer-Policy", "same-origin") // the link is theirs
		}
	}
	if v.RSVP == nil {
		sameForAll(w, r)
	}
	a.renderCal(w, http.StatusOK, "ride", "/calendar", o.Name, v)
}

// rideICS is one ride as a calendar file, for "Add to my calendar": phones
// open it straight into their calendar app. A ride without a start time is
// an all-day event; one with a time lasts as long as its distance needs
// (RideOcc.Length).
func (a *App) rideICS(w http.ResponseWriter, r *http.Request) {
	o, ok := a.store.Ride(r.PathValue("key"))
	if !ok || (o.Held && !a.loggedIn(r)) {
		a.site.notFound(w, r)
		return
	}
	ev := a.rideEvent(o, false) // calfeed.go
	if ev == nil {
		a.site.notFound(w, r)
		return
	}
	lines := append([]string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//PaxVelo//Ride calendar//EN", "METHOD:PUBLISH"}, ev...)
	writeICS(w, "paxvelo-ride.ics", append(lines, "END:VCALENDAR"))
}

// spotView is one leader's spot on the ride page.
type spotView struct {
	Slot
	CanLead bool
}

// rideRights works out what the visitor can do. Anyone can take an empty
// spot on a club ride by typing their name; on a community ride only a club
// member can (signed in with dues paid, or with the club PIN). A leader
// steps down, cancels, or adds the Strava link by typing their name and the
// club PIN; anything else about a filled spot is for the admin portal.
func (a *App) rideRights(v *calView, o RideOcc) {
	v.Ride, v.Series = o, o.SeriesID != 0
	v.Past = o.Date < a.today().Format("2006-01-02")
	open := !v.Past && !o.Cancelled && !o.Held && o.IsRide()
	if o.Unofficial {
		open = open && (v.Trusted || v.PINOn)
		v.LeadPIN = !v.Trusted
	}
	for _, s := range o.Slots() {
		v.Spots = append(v.Spots, spotView{Slot: s, CanLead: open && s.Leader == nil})
		v.CanLead = v.CanLead || (open && s.Leader == nil)
	}
	v.CanManage = !v.Past && len(o.Leaders) > 0 && o.IsRide() // an event's host is set on the admin portal
	if a.loanerOpen(o) {
		v.Loaners = a.store.LoanerChoices(o.Key)
	}
}

// sameLeader reports whether a leader is this person, by name.
func sameLeader(l Leader, name string) bool {
	return strings.EqualFold(strings.TrimSpace(l.Name), strings.TrimSpace(name))
}

// signupPost checks a sign-up or add-a-ride form and returns the name typed.
// The same spam checks as the join form apply: a hidden field only bots fill
// in, a form token that must be a couple of seconds old, and a cap per
// connection.
func (a *App) signupPost(r *http.Request) (string, string) {
	if r.FormValue("website") != "" || !a.validFormToken(r.FormValue("ft")) {
		return "", "expired"
	}
	name := cleanName(r.FormValue("leader_name"))
	if m, ok := a.signedIn(r); ok { // signed in: their name (signin.go)
		name = m.Name
	}
	if name == "" {
		return "", "name"
	}
	if !a.limit.Allow("signup:"+clientIP(r), 20, time.Hour) {
		return "", "limit"
	}
	return name, ""
}

// back to a ride's page with a message.
func rideBack(w http.ResponseWriter, r *http.Request, key, query string) {
	http.Redirect(w, r, "/calendar/ride/"+url.PathEscape(key)+"?"+query, http.StatusSeeOther)
}

// leaderPost checks a leader's form on a ride page (step down, Strava link,
// cancel): posted from this site, with the club PIN and the name they lead
// under. It answers with an error code, or "" and the name.
func (a *App) leaderPost(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return "", "", false
	}
	if o, ok := a.store.Ride(r.PathValue("key")); ok {
		if name := a.leaderAs(r, o.CalRide); name != "" { // signed in, and leading it (signin.go)
			return name, "", true
		}
	}
	name := cleanName(r.FormValue("leader_name"))
	used, problem := a.checkPIN(r, r.FormValue("pin"))
	switch {
	case name == "":
		return "", "name", true
	case !used:
		return "", "pinneeded", true
	case problem == pinLimit:
		return "", "pinlimit", true
	case problem != "":
		return "", "pin", true
	}
	return name, "", true
}

// leadRide puts someone in an empty spot by name. Changing a filled spot is
// for the admin portal. Nobody leads more than one group of a ride. The club
// isn't emailed about leaders.
func (a *App) leadRide(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	name, code := a.signupPost(r)
	if code != "" {
		rideBack(w, r, key, "err="+code)
		return
	}
	group := strings.TrimSpace(r.FormValue("group"))
	me, _ := a.signedIn(r)
	if o, ok := a.store.Ride(key); ok && o.Unofficial && !me.Paid() { // a community ride: club members only
		used, problem := a.checkPIN(r, r.FormValue("pin"))
		switch {
		case !used:
			code = "pinneeded"
		case problem == pinLimit:
			code = "pinlimit"
		case problem != "":
			code = "pin"
		}
		if code != "" {
			rideBack(w, r, key, "err="+code)
			return
		}
	}
	_, err := a.store.UpdateRide(key, func(c *CalRide) error {
		current := c.leaderFor(group)
		switch {
		case c.Date < a.today().Format("2006-01-02"):
			return errPastRide
		case c.Cancelled || c.Held || !c.IsRide() || !c.hasGroup(group):
			return errNoRide
		case current != nil && sameLeader(*current, name):
			return nil
		case current != nil:
			return errHasLeader
		}
		if _, leading := c.groupOf(name); leading {
			return errAlreadyLeading
		}
		c.setLeader(group, &Leader{Name: name, Member: me.ID, Since: time.Now().UTC()})
		return nil
	})
	if code := rideErrCode(err); code != "" {
		rideBack(w, r, key, "err="+code)
		return
	}
	rideBack(w, r, key, "ok=led")
}

// stepDown empties the spot a leader leads, given their name and the club PIN.
func (a *App) stepDown(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	name, code, ok := a.leaderPost(w, r)
	if !ok {
		return
	}
	if code != "" {
		rideBack(w, r, key, "err="+code)
		return
	}
	_, err := a.store.UpdateRide(key, func(c *CalRide) error {
		g, leading := c.groupOf(name)
		if !leading {
			return errNotYours
		}
		c.setLeader(g, nil)
		return nil
	})
	if code := rideErrCode(err); code != "" {
		rideBack(w, r, key, "err="+code)
		return
	}
	rideBack(w, r, key, "ok=stepped")
}

// setRideStrava saves the link to the ride's Strava event: one of its
// leaders, with the club PIN.
func (a *App) setRideStrava(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	name, code, ok := a.leaderPost(w, r)
	if !ok {
		return
	}
	link := strings.TrimSpace(r.FormValue("strava_url"))
	if code == "" && link != "" && !stravaLink(link) {
		code = "link"
	}
	if code != "" {
		rideBack(w, r, key, "err="+code)
		return
	}
	_, err := a.store.UpdateRide(key, func(c *CalRide) error {
		if _, leading := c.groupOf(name); !leading {
			return errNotYours
		}
		c.StravaURL = link
		return nil
	})
	if code := rideErrCode(err); code != "" {
		rideBack(w, r, key, "err="+code)
		return
	}
	rideBack(w, r, key, "ok=strava")
}

func stravaLink(u string) bool {
	return strings.HasPrefix(u, "https://www.strava.com/") || strings.HasPrefix(u, "https://strava.app.link/")
}

// cancelRide takes a ride off (or puts it back on) the calendar: one of its
// leaders, with the club PIN (ridestatus.go). Admins also can on the admin
// portal.
func (a *App) cancelRide(w http.ResponseWriter, r *http.Request) { a.rideStatus(w, r) }

// newRidePage is the form for adding a ride: just a date, a time, and a name.
func (a *App) newRidePage(w http.ResponseWriter, r *http.Request) {
	v := a.calBase(r)
	v.Form = CalRide{Date: r.URL.Query().Get("date"), Time: "08:00"}
	if _, err := time.Parse("2006-01-02", v.Form.Date); err != nil {
		v.Form.Date = a.today().Format("2006-01-02")
	}
	if id, ok := parseRoute(r.URL.Query().Get("route")); ok { // back from My routes with a route just added
		v.Form.RouteID = id
	}
	v.ClubRoutes = a.store.ClubRoutes()
	v.Starts, v.Fresh = a.rideStarts(), true
	a.renderCal(w, http.StatusOK, "ride-new", "/calendar", "Add to the Calendar", v)
}

func (a *App) addRide(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	name, code := a.signupPost(r)
	place, placeLink := splitPlaceLink(r.FormValue("place")) // startpin.go
	c := CalRide{
		Date: strings.TrimSpace(r.FormValue("date")), Time: strings.TrimSpace(r.FormValue("time")),
		Name: cleanName(r.FormValue("name")), Place: place,
		// No Strava event box (Karl, 2026-12-11: it made people post on Strava
		// first): the hourly import links a matching Strava event by itself.
		Details: cleanName(r.FormValue("details")), AddedBy: name,
		Groups: groupsFor(r.FormValue("pace"), nil), Kind: kindFor(r.FormValue("kind")), Bike: cleanBike(r.FormValue("bike")),
		Virtual: r.FormValue("virtual_set"), ZwiftLogo: r.FormValue("zwift_set"),
		Unofficial: r.FormValue("official") == "no", HostedBy: cleanHost(r.FormValue("hosted_by")),
		// Anyone can type a name here, so unless they typed the club PIN
		// (which says they're in the club) an admin approves the ride first.
		Held: true,
	}
	if !c.IsRide() { // nobody leads pace groups at a meeting or a party, or rides a bike there
		c.Groups, c.Bike = nil, ""
	}
	for _, s := range []*string{&c.Virtual, &c.ZwiftLogo} {
		if *s != "yes" && *s != "no" {
			*s = ""
		}
	}
	c.Virtual = readVirtual(r, c.Virtual, c.Name, c.Place, c.Details)
	c.ZwiftLogo = readZwiftLogo(r, c.ZwiftLogo, c.Name, c.Place, c.Details)
	route, routeOK := parseRoute(r.FormValue("route")) // rideroute.go
	c.RouteID = route
	if !c.Unofficial { // a PaxVelo event: the club hosts it, so the form hides Hosted by and Event website
		c.HostedBy = ""
		r.Form.Set("event_url", "")
	}
	if r.FormValue("virtual") != "" { // ticked Virtual: the form hides Start and Route
		c.Place, c.RouteID, routeOK = "", "", true
	}
	eventURL, eventOK := eventLink(r.FormValue("event_url")) // hostedby.go
	c.EventURL = eventURL
	if !eventOK {
		c.EventURL = strings.TrimSpace(r.FormValue("event_url")) // shown again to fix
	}
	v := a.calBase(r)
	v.Form, v.FormName, v.FormOfficial = c, r.FormValue("leader_name"), r.FormValue("official")
	v.ClubRoutes, v.Starts = a.store.ClubRoutes(), a.rideStarts()
	var pinProblem string
	me, signed := a.signedIn(r)
	if code == "" && signed && me.Paid() { // a paid-up member, signed in (signin.go)
		c.Held = false
	} else if code == "" {
		var viaPIN bool
		viaPIN, pinProblem = a.checkPIN(r, r.FormValue("pin"))
		c.Held = !viaPIN || pinProblem != ""
	}
	_, dateErr := time.Parse("2006-01-02", c.Date)
	_, timeErr := time.Parse("15:04", c.Time)
	switch {
	case code != "":
		v.Error = calError[code]
	case dateErr != nil || c.Name == "":
		v.Error = calError["form"]
	case v.FormOfficial != "yes" && v.FormOfficial != "no":
		v.Error = "Say whether it’s a PaxVelo event."
	case c.Time != "" && timeErr != nil:
		v.Error = "Pick a start time, or leave it empty."
	case c.Date < a.today().Format("2006-01-02"):
		v.Error = "Pick today or a date coming up."
	case c.StravaURL != "" && !stravaLink(c.StravaURL):
		v.Error = calError["link"]
	case !routeOK:
		v.Error = routeProblem
	case !eventOK:
		v.Error = eventLinkProblem
	case pinProblem != "":
		v.Error = pinProblem
	}
	if v.Error != "" {
		a.renderCal(w, http.StatusBadRequest, "ride-new", "/calendar", "Add to the Calendar", v)
		return
	}
	lead := r.FormValue("lead") != ""
	if lead {
		c.setLeader(c.groupNames()[0], &Leader{Name: name, Member: me.ID, Since: time.Now().UTC()})
	}
	o, err := a.store.AddRide(c)
	if err == nil && !o.Held { // an approved one only: a visitor's guess shouldn't pin a start for every ride from there
		a.pinFromLink(r.Context(), o.Place, placeLink)
	}
	a.readRouteSoon(c.RouteID)
	a.useRoute(r, c.RouteID) // on their shelf (myroutes.go)
	if err != nil {
		v.Error = "Couldn’t save it. Try again."
		a.renderCal(w, http.StatusInternalServerError, "ride-new", "/calendar", "Add to the Calendar", v)
		return
	}
	if o.Held {
		a.alertHeldRide(o, name) // adminpush.go
		a.clubNotice(fmt.Sprintf("%s waiting for approval: %s on %s", strings.ToUpper(o.Noun()[:1])+o.Noun()[1:], o.Name, shortDate(o.Date)),
			fmt.Sprintf("%s added %s on %s without the club PIN.%s It isn't on the calendar until an admin approves it: %s/admin/rides/%s\n\nTo delete it instead, open it there.",
				mailLiteral(name), mailLiteral(o.Name), mailLiteral(rideWhen(o)), heldNote(o), a.cfg.SiteURL, o.Key), a.soon(o.Date)) // summary.go
		http.Redirect(w, r, "/calendar?ok=held", http.StatusSeeOther)
		return
	}
	body := fmt.Sprintf("%s added %s to the calendar: %s on %s.", name, map[bool]string{true: "a ride", false: "an event"}[o.IsRide()], o.Name, rideWhen(o))
	if o.Unofficial {
		body += " It’s not a PaxVelo event, so it shows as a community " + o.Noun() + "."
	}
	if len(o.Groups) > 0 {
		body += " Pace groups: " + strings.Join(o.Groups, ", ") + "."
	}
	if lead && !o.IsRide() {
		body += fmt.Sprintf(" %s is hosting.", name)
	} else if lead {
		if g := c.groupNames()[0]; g != "" {
			body += fmt.Sprintf(" %s is leading the %s.", name, g)
		} else {
			body += fmt.Sprintf(" %s is leading it.", name)
		}
	}
	a.notifyRide(fmt.Sprintf("New %s: %s on %s", o.Noun(), o.Name, shortDate(o.Date)), body, o, c.groupNames()[0], false)
	rideBack(w, r, o.Key, "ok=added")
}

// parseGroups reads pace groups typed as a list ("A, B" or one per line).
func parseGroups(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, g := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == '\n' }) {
		g = cleanName(g)
		if g != "" && !seen[g] && len(out) < 8 {
			seen[g] = true
			out = append(out, g)
		}
	}
	return out
}

var (
	errPastRide       = errors.New("past")
	errNotYours       = errors.New("not yours")
	errAlreadyLeading = errors.New("already leading")
)

func rideErrCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errHasLeader):
		return "taken"
	case errors.Is(err, errPastRide):
		return "past"
	case errors.Is(err, errNotYours):
		return "notyours"
	case errors.Is(err, errAlreadyLeading):
		return "already"
	case errors.Is(err, errNoRide):
		return "noride"
	}
	log.Printf("ride: %v", err)
	return "signin"
}

func shortDate(date string) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	return t.Format("Mon Jan 2")
}

func rideWhen(o RideOcc) string {
	s := o.DateLabel()
	if o.Time != "" {
		s += " at " + o.TimeLabel()
	}
	if o.Place != "" {
		s += " from " + o.Place
	}
	return s
}

// notifyRide emails the club about a change to a ride, now when urgent or
// the ride is today or tomorrow, else in the morning summary (summary.go).
// When the leader just added (in group) can't post events on Strava, it says
// so and how to fix it.
func (a *App) notifyRide(subject, body string, o RideOcc, group string, urgent bool) {
	body += "\n\nRide page: " + a.cfg.SiteURL + "/calendar/ride/" + o.Key
	if o.StravaURL != "" {
		body += "\nStrava event: " + o.StravaURL
	}
	var lines []string
	for _, s := range o.Slots() {
		if o.Unofficial && s.Leader == nil { // a community ride never asks for a leader
			continue
		}
		name := "needs a leader"
		if s.Leader != nil {
			name = s.Leader.Name
		}
		if s.Group != "" {
			lines = append(lines, "  "+s.Group+": "+name)
		}
	}
	if len(lines) > 0 {
		body += "\n\nLeaders now:\n" + strings.Join(lines, "\n")
	}
	if l := o.leaderFor(group); l != nil && l.StravaID == 0 && l.SetBy == "" && o.StravaURL == "" {
		body += fmt.Sprintf("\n\n%s signed up on the website. If riders should RSVP on Strava, make sure the ride is posted there (%s).", l.Name, a.cfg.StravaURL)
	}
	a.clubNotice(subject, body, urgent || a.soon(o.Date))
}

// icsText escapes words for a calendar file.
func icsText(s string) string {
	return strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", "").Replace(s)
}

// icsFold ends a calendar file line, folding it every 75 bytes as the format
// asks, without splitting a character.
func icsFold(l string) string {
	var b strings.Builder
	n := 0
	for _, c := range l {
		if k := len(string(c)); n+k > 75 {
			b.WriteString("\r\n ")
			n = 1
		}
		b.WriteRune(c)
		n += len(string(c))
	}
	b.WriteString("\r\n")
	return b.String()
}

// heldNote tells the admins approving a ride that its poster said it isn't
// a PaxVelo event.
func heldNote(o RideOcc) string {
	if !o.Unofficial {
		return ""
	}
	return " They said it's not a PaxVelo event, so it shows as a community " + o.Noun() + "."
}
