package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// "Join ride": anyone says they're coming to a group ride from its page, with
// their name, and the club's RSVPs move off Strava. No account: the
// browser keeps a random code in a cookie (pv_rider) so the page knows it's
// them, offers "Can't make it", and fills in their name next time. An email
// is optional, for word if the ride is cancelled or put back on. "First club
// ride" tells the club inbox and points them to the ride waiver.
//
// The ride page shows who's going as first name and last initial; emails are
// for admins only, and are dropped 30 days after the ride.

// RideRider is one person who said they're coming.
type RideRider struct {
	EmailCheck string    `json:"email_check,omitempty"` // pending confirmation hash
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Email      string    `json:"email,omitempty"`
	Group      string    `json:"group,omitempty"`
	First      bool      `json:"first,omitempty"` // their first club ride
	Device     string    `json:"device,omitempty"`
	Member     int       `json:"member,omitempty"` // joined signed in (signin.go)
	Added      time.Time `json:"added"`
	Photo      string    `json:"-"` // their member photo, for a signed-in viewer (memberphoto.go)
}

// isMe is whether a rider entry is the signed-in member's, or this device's.
// A device never owns a member's entry; a member owns the entry this device
// made before they signed in (Join ride claims it).
func (r RideRider) isMe(device string, member int) bool {
	if r.Member != 0 {
		return r.Member == member
	}
	return device != "" && r.Device == device
}

// ShortName is how the public page names them: "Sam R.".
func (r RideRider) ShortName() string { return shortName(r.Name) }

// Initials are the rider's first and last initials, for the small circles
// on the phone's Join ride bar: "Pat Rivera" → "PR".
func (r RideRider) Initials() string {
	var out []rune
	f := strings.Fields(r.Name)
	for i, w := range f {
		if i == 0 || i == len(f)-1 {
			out = append(out, []rune(strings.ToUpper(w))[0])
		}
	}
	return string(out)
}

const (
	maxRiders     = 100
	riderCookie   = "pv_rider"
	riderKeepDays = 30 // emails and device codes go this long after the ride
)

var (
	errRideFull = errors.New("this ride is full on the website")
	errClosed   = errors.New("this ride isn't taking riders")
)

// riderDevice is this browser's code, hashed with the site's secret so the
// data file never holds the cookie itself; "" when it has none.
func (a *App) riderDevice(r *http.Request) string {
	c, err := r.Cookie(riderCookie)
	if err != nil || len(c.Value) != 32 {
		return ""
	}
	return a.deviceHash(c.Value)
}

func (a *App) deviceHash(code string) string {
	sum := sha256.Sum256([]byte("rider\x00" + a.store.Secret() + "\x00" + code))
	return hex.EncodeToString(sum[:12])
}

// ensureRiderCookie gives the browser a code if it has none, and returns
// its hash.
func (a *App) ensureRiderCookie(w http.ResponseWriter, r *http.Request) string {
	if d := a.riderDevice(r); d != "" {
		return d
	}
	code := randHex(16)
	http.SetCookie(w, &http.Cookie{Name: riderCookie, Value: code, Path: "/calendar", MaxAge: 400 * 24 * 3600,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(a.cfg.SiteURL, "https://")})
	return a.deviceHash(code)
}

// toldKeys are how Told remembers a rider: the device, and the member when
// signed in (another of their devices counts as them).
func toldKeys(device string, member int) []string {
	var k []string
	if device != "" {
		k = append(k, device)
	}
	if member != 0 {
		k = append(k, "m"+strconv.Itoa(member))
	}
	return k
}

// tell records a rider as announced, and says whether they were new to it.
func (c *CalRide) tell(device string, member int) bool {
	keys, fresh := toldKeys(device, member), true
	for _, k := range keys {
		if slices.Contains(c.Told, k) {
			fresh = false
		}
	}
	for _, k := range keys {
		if !slices.Contains(c.Told, k) {
			c.Told = append(slices.Clone(c.Told), k)
		}
	}
	return fresh
}

// joinAlertWait: a new rider's admin alert and first-ride email wait this
// long, so a tap taken back at once (Can't make it) tells no one.
const joinAlertWait = 30 * time.Second

// tellJoined sends a new rider's alerts after a.joinWait, if they're still
// on the ride then, with what their entry says by then. Gone by then, they
// are forgotten from Told, so joining again later tells the admins.
func (a *App) tellJoined(key, device string, member int) {
	send := func() {
		o, ok := a.store.Ride(key)
		if !ok {
			return
		}
		r := riderOf(o.CalRide, device, member)
		if r == nil {
			a.store.UpdateRide(key, func(c *CalRide) error {
				keys := toldKeys(device, member)
				c.Told = slices.DeleteFunc(slices.Clone(c.Told), func(k string) bool { return slices.Contains(keys, k) })
				return nil
			})
			return
		}
		a.alertRiderIn(o, r.Name, r.First)
		if r.First {
			body := fmt.Sprintf("**%s** said they're coming to %s, their first club ride.", r.Name, rideWhen(o))
			if r.Group != "" {
				body += "\n\n- **Group:** " + r.Group
			}
			if r.Email != "" {
				body += "\n- **Email:** " + r.Email
			}
			a.notifyRide("First ride: "+r.Name+" on "+o.Name+", "+shortDate(o.Date), body, o, "", false)
		}
	}
	if a.joinWait <= 0 {
		send()
		return
	}
	time.AfterFunc(a.joinWait, send)
}

// riderOf is this device's entry on a ride, if any.
func riderOf(c CalRide, device string, member int) *RideRider {
	for i := range c.Riders {
		if c.Riders[i].isMe(device, member) {
			r := c.Riders[i]
			return &r
		}
	}
	return nil
}

// RiderByDevice is the newest entry this device made on any ride, to fill
// in the form.
func (s *Store) RiderByDevice(device string) (RideRider, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var best RideRider
	for _, c := range s.d.CalRides {
		for _, r := range c.Riders {
			if r.Member == 0 && device != "" && r.Device == device && r.Added.After(best.Added) {
				best = r
			}
		}
	}
	return best, best.Name != ""
}

// canJoin says the ride takes "Join ride": anything on the calendar, a ride or
// an event (Karl's choice, 2026-12-10), not cancelled, waiting or over. It
// never touches the store's lock, so it's safe inside UpdateRide; an event
// with an invitation takes RSVPs instead (takesImIn).
func (a *App) canJoin(c CalRide) bool {
	return !c.Cancelled && !c.Held && c.Date >= a.today().Format("2006-01-02")
}

// takesImIn is canJoin, less an event tied to an invitation (rsvpcal.go),
// whose page has the RSVP instead. It reads the store: never call it inside
// UpdateRide.
func (a *App) takesImIn(o RideOcc) bool {
	if !a.canJoin(o.CalRide) {
		return false
	}
	_, rsvp := a.rsvpForRide(o.Key)
	return !rsvp
}

// riderToken checks Join ride's form token. A signed-in member's genuine token
// counts at any age (the next ride card's Join ride is often tapped within the
// two seconds a bot gets caught by); anyone else's must be two seconds old.
func (a *App) riderToken(tok string, member bool) bool {
	if !member {
		return a.validFormToken(tok)
	}
	_, ok := a.formTokenAge(tok)
	return ok
}

// imIn adds (or updates) this browser's rider on a ride.
func (a *App) imIn(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	// Signed in: their name, and their member email for changes.
	m, member := a.signedIn(r)
	if r.FormValue("website") != "" || !a.riderToken(r.FormValue("ft"), member) {
		rideBack(w, r, key, "err=expired#going")
		return
	}
	name, email := m.Name, m.Email
	if !member {
		name = cleanName(r.FormValue("rider_name"))
	}
	if name == "" {
		rideBack(w, r, key, "err=ridername#going")
		return
	}
	if e := strings.TrimSpace(r.FormValue("email")); e != "" && !member {
		var ok bool
		if email, ok = cleanEmail(e); !ok {
			rideBack(w, r, key, "err=email#going")
			return
		}
	}
	if !a.limit.Allow("imin:"+clientIP(r), 20, time.Hour) {
		rideBack(w, r, key, "err=limit#going")
		return
	}
	device, mine := "", a.riderDevice(r) // mine: an entry this phone made before signing in
	if !member {
		device = a.ensureRiderCookie(w, r)
		mine = device
	}
	group, first := strings.TrimSpace(r.FormValue("group")), r.FormValue("first") == "1"
	if o, ok := a.store.Ride(key); ok {
		if !o.AsksWaiver() {
			first = false // no club waiver to sign for an event, a virtual or a community ride
		}
		if !a.takesImIn(o) {
			rideBack(w, r, key, "err=noride#going")
			return
		}
	}
	var check string
	if !member && email != "" {
		check = randHex(24)
	}
	tell, added := false, false
	o, err := a.store.UpdateRide(key, func(c *CalRide) error {
		if !a.canJoin(*c) {
			return errClosed
		}
		if group != "" && !c.hasGroup(group) {
			group = ""
		}
		for i := range c.Riders {
			if c.Riders[i].isMe(mine, m.ID) {
				if c.Riders[i].Email == email && (c.Riders[i].EmailCheck == "" || check == "" || !a.mailer.canMailUnverified(email)) {
					check = "" // confirmed, or a resend the mail guard would hold: the link sent keeps working
				} else { // a new address, or one still waiting: (another) confirmation
					c.Riders[i].EmailCheck = rideCheckHash(check)
				}
				c.Riders[i].Name, c.Riders[i].Email, c.Riders[i].Group, c.Riders[i].First = name, email, group, first
				c.Riders[i].Device, c.Riders[i].Member = device, m.ID
				return nil
			}
		}
		if len(c.Riders) >= maxRiders {
			return errRideFull
		}
		tell, added = c.tell(device, m.ID), true
		c.Riders = append(c.Riders, RideRider{ID: randHex(6), Name: name, Email: email, EmailCheck: rideCheckHash(check), Group: group, First: first, Device: device, Member: m.ID, Added: time.Now().UTC()})
		return nil
	})
	switch {
	case errors.Is(err, errRideFull):
		rideBack(w, r, key, "err=full#going")
		return
	case errors.Is(err, errClosed):
		rideBack(w, r, key, "err=noride#going")
		return
	case err != nil:
		rideBack(w, r, key, "err="+or(rideErrCode(err), "noride")+"#going")
		return
	}
	if check != "" {
		a.checkRideEmail(email, check, "ride updates")
	}
	if added && r.FormValue("from") == "card" && a.stats != nil { // the next ride card (nextride.go): a count, nothing else
		a.stats.CardIn(time.Now())
	}
	if tell { // once per person per ride, however often they change their mind
		a.tellJoined(key, device, m.ID)
	}
	if wantsJSON(r) && member {
		a.attendanceReply(w, r, o, m)
		return
	}
	if first {
		rideBack(w, r, key, "ok=infirst#going")
		return
	}
	rideBack(w, r, key, "ok=in#going")
}

// imOut takes this browser's rider off a ride.
func (a *App) imOut(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	device := a.riderDevice(r)
	m, _ := a.signedIn(r)
	if device == "" && m.ID == 0 {
		rideBack(w, r, key, "#going")
		return
	}
	o, err := a.store.UpdateRide(key, func(c *CalRide) error {
		c.Riders = dropRiders(c.Riders, func(x RideRider) bool { return x.isMe(device, m.ID) })
		return nil
	})
	if err != nil {
		rideBack(w, r, key, "err=noride#going")
		return
	}
	if wantsJSON(r) && m.ID != 0 {
		a.attendanceReply(w, r, o, m)
		return
	}
	rideBack(w, r, key, "ok=out#going")
}

// Signed-in ride cards share the count. If the membership card is showing
// this ride too, include its new buttons and faces in the same round trip.
func (a *App) attendanceReply(w http.ResponseWriter, r *http.Request, o RideOcc, m Member) {
	var foot bytes.Buffer
	if r.FormValue("foot") == "1" && a.nextRideFor(m) {
		if v := a.nextRideOf(r, m, o.Key); v != nil {
			if err := a.site.dynamic["membership"].ExecuteTemplate(&foot, "mr-foot", v); err != nil {
				log.Printf("ride buttons: %v", err)
				foot.Reset()
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(map[string]any{"count": o.GoingCount(), "foot": foot.String()})
}

// removeRiderAdmin takes someone off a ride from its admin page.
func (a *App) removeRiderAdmin(w http.ResponseWriter, r *http.Request) {
	key, id := r.PathValue("key"), r.PathValue("id")
	a.store.UpdateRide(key, func(c *CalRide) error {
		c.Riders = dropRiders(c.Riders, func(x RideRider) bool { return x.ID == id })
		return nil
	})
	back(w, r, "/admin/rides/"+key+"?ok=rider-removed#riders")
}

func dropRiders(rs []RideRider, gone func(RideRider) bool) []RideRider {
	var out []RideRider
	for _, x := range rs {
		if !gone(x) {
			out = append(out, x)
		}
	}
	return out
}

// mailRiders tells the riders who left an email that their ride was
// cancelled or put back on (ridestatus.go).
func (a *App) mailRiders(o RideOcc, status string, wasCancelled bool) {
	if o.Date < a.today().Format("2006-01-02") {
		return
	}
	var subject, intro string
	switch {
	case status == statusCancel && !wasCancelled:
		subject, intro = "Cancelled: "+o.Name+", "+shortDate(o.Date), fmt.Sprintf("**%s** on %s is cancelled.", o.Name, rideWhen(o))
		if o.StatusNote != "" {
			intro += "\n\n" + o.StatusNote
		}
		intro += fmt.Sprintf("\n\n[Find another %s](%s/calendar)", o.Noun(), a.cfg.SiteURL)
	case status != statusCancel && wasCancelled:
		subject, intro = "Back on: "+o.Name+", "+shortDate(o.Date), fmt.Sprintf("**%s** on %s is back on.\n\n[Details](%s)", o.Name, rideWhen(o), a.rideLink(o.Key))
	default:
		return
	}
	for _, rd := range o.Riders {
		if rd.Email == "" || rd.EmailCheck != "" {
			continue
		}
		rd := rd
		body := "Hi " + strings.Fields(rd.Name + " there")[0] + ",\n\n" + intro + "\n\nYou got this because you said you're coming on the PaxVelo website."
		a.mailer.Go(func() {
			if err := a.mailer.SendDirect(mailRider, rd.Name, rd.Email, subject, body); err != nil {
				log.Printf("rider email %s: %v", rd.Email, err)
			}
		})
	}
}

// tidyRiders drops riders' emails and device codes from rides more than
// riderKeepDays ago, and their comments; names and counts stay. At startup.
func (s *Store) tidyRiders(now time.Time) {
	cut := now.AddDate(0, 0, -riderKeepDays).Format("2006-01-02")
	for _, c := range s.d.CalRides {
		if c.Date >= cut {
			continue
		}
		for i := range c.Riders {
			c.Riders[i].Email, c.Riders[i].Device, c.Riders[i].EmailCheck = "", "", ""
		}
		c.Told = nil
	}
	s.tidyComments(now) // ridecomments.go
}
