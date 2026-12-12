package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// My rides: a calendar address with only the rides one member said they're
// coming to (Join ride or a leader spot while signed in, imin.go,
// calendar.go) and the invitations they
// answered yes to on the calendar (rsvpcal.go), for their phone's calendar
// to subscribe to. It's built fresh on every read, so joining adds a ride and
// Can't make it takes it off at the phone's next refresh; a cancelled ride
// stays as "Cancelled: …", like the club feed.
//
// The club calendar, its feed (calfeed.go) and its Subscribe page are left
// as they are: this is a separate subscription, on /my-calendar (signed in).
//
// The address carries a signed code, not the member's sign-in or link token,
// so it shows their rides and nothing else; New link (Member.FeedGen) turns
// the old address off for everyone using it. An adult on a Family plan
// (household.go) also sees the plan holder's rides on their own page, to
// subscribe to the same address. Nothing is kept about who reads it.

const myFeedPath = "/calendar/my/"

func myFeedKey(store *Store) []byte {
	k := sha256.Sum256([]byte("myfeed\x00" + store.Secret()))
	return k[:]
}

// myFeedSig signs a member's id and link number.
func myFeedSig(store *Store, m Member) string {
	return sign(myFeedKey(store), strconv.Itoa(m.ID)+"."+strconv.Itoa(m.FeedGen))[:24]
}

// myFeedCode is "member.signature", the part of the address after
// /calendar/my/.
func myFeedCode(store *Store, m Member) string {
	return strconv.Itoa(m.ID) + "." + myFeedSig(store, m)
}

// readMyFeedCode checks a code against the member's current link.
func (a *App) readMyFeedCode(code string) (Member, bool) {
	v, sig, ok := strings.Cut(code, ".")
	id, err := strconv.Atoi(v)
	if !ok || err != nil || id <= 0 {
		return Member{}, false
	}
	m, ok := a.store.MemberByID(id)
	if !ok || !hmac.Equal([]byte(sig), []byte(myFeedSig(a.store, m))) {
		return Member{}, false
	}
	return m, true
}

// joinedRides are the rides from two weeks back to a year ahead that a
// member joined or took a leader spot on signed in, or answered yes to.
func (a *App) joinedRides(member int) []RideOcc {
	if member <= 0 {
		return nil
	}
	yes := map[string]bool{} // calendar keys of invitations they said yes to
	for _, e := range a.store.RSVPEvents() {
		if e.Ride == "" {
			continue
		}
		for _, rep := range e.Replies {
			if rep.Member == member && rep.Answer == rsvpYes {
				yes[e.Ride] = true
			}
		}
	}
	today := a.today()
	var out []RideOcc
	for _, o := range a.store.Rides(today.AddDate(0, 0, -feedBack), today.AddDate(0, 0, feedAhead)) {
		if yes[o.Key] || riderOf(o.CalRide, "", member) != nil || leadsRide(o.CalRide, member) {
			out = append(out, o)
		}
	}
	return out
}

// leadsRide is whether the member took a leader spot on the ride signed in.
func leadsRide(c CalRide, member int) bool {
	for _, l := range c.Leaders {
		if l.Member == member {
			return true
		}
	}
	return false
}

// myFeedName is the calendar's name in the phone's list: "PaxVelo: Karl’s rides".
func myFeedName(m Member) string {
	return siteName + ": " + firstName(m.Name) + "’s rides"
}

// myRidesFeed is one member's rides for calendar apps to subscribe to.
func (a *App) myRidesFeed(w http.ResponseWriter, r *http.Request) {
	code, ics := strings.CutSuffix(r.PathValue("code"), ".ics")
	m, ok := a.readMyFeedCode(code)
	if !ics || !ok {
		http.NotFound(w, r)
		return
	}
	name := myFeedName(m)
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//PaxVelo//My rides//EN", "CALSCALE:GREGORIAN", "METHOD:PUBLISH",
		"X-WR-CALNAME:" + icsText(name), "NAME:" + icsText(name), "X-WR-TIMEZONE:" + a.cfg.Location.String(),
		"REFRESH-INTERVAL;VALUE=DURATION:PT1H", "X-PUBLISHED-TTL:PT1H"}
	for _, o := range a.joinedRides(m.ID) {
		lines = append(lines, a.rideEvent(o, true)...)
	}
	lines = append(lines, "END:VCALENDAR")
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(icsFold(l))
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `inline; filename="my-rides.ics"`)
	w.Header().Set("Cache-Control", "private, no-store") // one member's: never kept by a cache on the way
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Write([]byte(b.String()))
}

// myFeed is one subscription on /my-calendar: its apps' buttons and its
// address for any other app.
type myFeed struct {
	Name  string
	Apps  []subApp
	Feed  string
	Title string // "PaxVelo: Karl’s rides", what Share link sends it as
	Renew bool   // has New link and Share link: their own, not the plan holder's
}

func (a *App) myFeedView(r *http.Request, m Member, name string) myFeed {
	path := myFeedPath + myFeedCode(a.store, m) + ".ics"
	feed, webcal := a.cfg.SiteURL+path, "webcal://"+a.siteHost()+path
	apple := subApp{"Apple Calendar", template.URL(webcal), false}
	google := subApp{"Google Calendar", template.URL("https://calendar.google.com/calendar/render?cid=" + url.QueryEscape(webcal)), true}
	outlook := subApp{"Outlook", template.URL("https://outlook.live.com/calendar/0/addfromweb?name=" + url.QueryEscape(myFeedName(m)) + "&url=" + url.QueryEscape(feed)), true}
	f := myFeed{Name: name, Title: myFeedName(m), Feed: feed, Apps: []subApp{google, apple, outlook}}
	if appleDevice(r) {
		f.Apps = []subApp{apple, google, outlook}
	}
	return f
}

// myCalendarData is the My Calendar page.
type myCalendarData struct {
	Mine    myFeed
	Family  *myFeed // the plan holder's rides, for an adult on their Family plan
	Club    myFeed  // the whole club calendar, the Subscribe page's buttons
	NewLink bool    // New link was just pressed
}

// myCalendarPage has the signed-in member's own subscription, on a Family
// plan the plan holder's, and the club calendar.
func (a *App) myCalendarPage(w http.ResponseWriter, r *http.Request) {
	m, ok := a.signedIn(r)
	if !ok {
		http.Redirect(w, r, "/signin?next=/my-calendar", http.StatusSeeOther)
		return
	}
	d := myCalendarData{Mine: a.myFeedView(r, m, "My rides"), NewLink: r.URL.Query().Get("ok") == "new"}
	d.Mine.Renew = true
	if m.FamilyOf != 0 {
		if p, ok := a.store.MemberByID(m.FamilyOf); ok {
			f := a.myFeedView(r, p, firstName(p.Name)+"’s rides")
			d.Family = &f
		}
	}
	club := a.subscribeView(r)
	d.Club = myFeed{Name: "Club calendar", Apps: club.Apps, Feed: club.Feed}
	a.site.render(w, http.StatusOK, "mycalendar", "/my-calendar", "My Calendar — "+siteName, d)
}

// newMyFeedLink turns the member's old address off and makes a new one.
func (a *App) newMyFeedLink(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	m, ok := a.signedIn(r)
	switch {
	case !sameOrigin(r):
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	case !ok:
		http.Redirect(w, r, "/signin?next=/my-calendar", http.StatusSeeOther)
		return
	}
	if _, _, err := a.store.NewFeedLink(m.ID); err != nil {
		log.Printf("new calendar link for member %d: %v", m.ID, err)
		http.Error(w, "Something went wrong. Try again.", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/my-calendar?ok=new", http.StatusSeeOther)
}

// NewFeedLink changes a member's My rides address, so the old one stops
// working.
func (s *Store) NewFeedLink(id int) (Member, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.byID(id)
	if m == nil {
		return Member{}, false, nil
	}
	m.FeedGen++
	return *m, true, s.save()
}
