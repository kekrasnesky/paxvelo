package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// A ride leader emails the whole club about their ride: on the ride page,
// with their name and the club PIN, an optional message and the address
// replies go to. The email waits rideMailDelay, so the leader can fix a
// mistake first (the message, and on a ride made on the website its start
// time and place; a ride from Strava is read from Strava again just before
// it goes), send it at once, or not send it. It's put together from the
// ride as it is when it goes, sent to members who get calendar emails as
// "Pat Rivera via PaxVelo", and once per ride. The admins get an alert with
// Don't send while it waits.
//
// The browser that pressed Email the club keeps a code in a cookie (only its
// hash is stored) that lets it change, send or stop the email without the
// PIN again. An admin can do the same from the ride's admin page.

const (
	rideMailDelay  = 10 * time.Minute
	maxMailNote    = 600
	rideMailCookie = "pv_mail"
)

// RideMail is a leader's email to the club about a ride.
type RideMail struct {
	By      string    `json:"by"`
	Note    string    `json:"note,omitempty"`
	ReplyTo string    `json:"reply_to,omitempty"` // dropped once it's sent
	At      time.Time `json:"at"`                 // when it goes
	Code    string    `json:"code,omitempty"`     // the leader's browser, hashed, while it waits
	Sent    time.Time `json:"sent,omitzero"`
	To      int       `json:"to,omitempty"` // how many members it went to
}

// Waiting reports whether the email hasn't gone yet.
func (m *RideMail) Waiting() bool { return m != nil && m.Sent.IsZero() }

var (
	errMailSent = errors.New("this ride's club email has gone")
	errNoMail   = errors.New("no club email is waiting")
	errMailRide = errors.New("this ride can't email the club")
)

// canMail says whether a ride can have a club email: a club ride or event
// coming up, on the calendar.
func (a *App) canMail(c CalRide) bool {
	return !c.Unofficial && !c.Cancelled && !c.Held && c.Date >= a.today().Format("2006-01-02")
}

// mailEditsRide says whether the leader can fix the ride's start time and
// place with the email: a one-off ride made on the website. A weekly ride's
// time is the series', and a Strava ride's comes from Strava.
func mailEditsRide(o RideOcc) bool {
	return o.Custom && (o.External == "" || o.Linked)
}

func (a *App) mailCodeHash(code string) string {
	sum := sha256.Sum256([]byte("ridemail\x00" + a.store.Secret() + "\x00" + code))
	return hex.EncodeToString(sum[:12])
}

// mailHolder reports whether this browser started the ride's waiting email.
func (a *App) mailHolder(r *http.Request, m *RideMail) bool {
	c, err := r.Cookie(rideMailCookie)
	if err != nil || !m.Waiting() || m.Code == "" || len(c.Value) != 32 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a.mailCodeHash(c.Value)), []byte(m.Code)) == 1
}

func cleanMailNote(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	for utf8.RuneCountInString(s) > maxMailNote {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	return strings.TrimSpace(s)
}

// mailReplyTo reads the Replies to box: "" for none, false when it isn't an
// email address.
func mailReplyTo(r *http.Request) (string, bool) {
	e := strings.TrimSpace(r.FormValue("reply_to"))
	if e == "" {
		return "", true
	}
	return cleanEmail(e)
}

// ---- The leader's buttons ----

// startRideMail is Email the club, from the leader's box on the ride page.
func (a *App) startRideMail(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	name, code, ok := a.leaderPost(w, r)
	if !ok {
		return
	}
	if code != "" {
		rideBack(w, r, key, "err="+code+"")
		return
	}
	reply, okReply := mailReplyTo(r)
	if !okReply {
		rideBack(w, r, key, "err=email")
		return
	}
	if !a.limit.Allow("ridemail:"+clientIP(r), 10, time.Hour) {
		rideBack(w, r, key, "err=limit")
		return
	}
	cookie := randHex(16)
	hash := a.mailCodeHash(cookie) // before the store is locked: it reads the store's secret
	note := cleanMailNote(r.FormValue("mail_note"))
	o, err := a.store.UpdateRide(key, func(c *CalRide) error {
		if _, leading := c.groupOf(name); !leading {
			return errNotYours
		}
		switch {
		case !a.canMail(*c):
			return errMailRide
		case c.ClubMail != nil && !c.ClubMail.Waiting():
			return errMailSent
		case c.ClubMail != nil: // waiting, from another browser: this one takes it over
			c.ClubMail.By, c.ClubMail.Note, c.ClubMail.ReplyTo, c.ClubMail.Code = name, note, reply, hash
		default:
			c.ClubMail = &RideMail{By: name, Note: note, ReplyTo: reply, At: time.Now().Add(rideMailDelay).UTC(), Code: hash}
		}
		return nil
	})
	if err != nil {
		rideBack(w, r, key, "err="+mailErrCode(err)+"")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: rideMailCookie, Value: cookie, Path: "/calendar/ride/" + key, MaxAge: 2 * 3600,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(a.cfg.SiteURL, "https://")})
	a.alertRideMail(o)
	rideBack(w, r, key, "ok=mailwait")
}

func mailErrCode(err error) string {
	switch {
	case errors.Is(err, errMailSent):
		return "mailsent"
	case errors.Is(err, errMailRide):
		return "mailride"
	case errors.Is(err, errNoMail):
		return "nomail"
	}
	return or(rideErrCode(err), "noride")
}

// holderPost checks a change to the waiting email from the browser that
// started it.
func (a *App) holderPost(w http.ResponseWriter, r *http.Request) (RideOcc, bool) {
	key := r.PathValue("key")
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return RideOcc{}, false
	}
	o, ok := a.store.Ride(key)
	if !ok || !a.mailHolder(r, o.ClubMail) {
		rideBack(w, r, key, "err=nomail")
		return RideOcc{}, false
	}
	return o, true
}

// editRideMail is Save on the waiting email.
func (a *App) editRideMail(w http.ResponseWriter, r *http.Request) {
	o, ok := a.holderPost(w, r)
	if !ok {
		return
	}
	if code := a.saveRideMail(r, o); code != "" {
		rideBack(w, r, o.Key, "err="+code)
		return
	}
	rideBack(w, r, o.Key, "ok=mailsaved")
}

// saveRideMail saves the waiting email's message and replies address, and
// on a ride made on the website its start time and place, from the form. It
// answers with an error code, or "".
func (a *App) saveRideMail(r *http.Request, o RideOcc) string {
	reply, okReply := mailReplyTo(r)
	if !okReply {
		return "email"
	}
	edits := mailEditsRide(o) && r.Form.Has("time")
	start, place := strings.TrimSpace(r.FormValue("time")), strings.Join(strings.Fields(r.FormValue("place")), " ")
	if edits && start != "" {
		if _, err := time.Parse("15:04", start); err != nil {
			return "mailtime"
		}
	}
	note := cleanMailNote(r.FormValue("mail_note"))
	changed := ""
	_, err := a.store.UpdateRide(o.Key, func(c *CalRide) error {
		if !c.ClubMail.Waiting() {
			return errNoMail
		}
		c.ClubMail.Note, c.ClubMail.ReplyTo = note, reply
		if edits {
			if start != c.Time {
				changed += fmt.Sprintf("\n- **Start time:** %s → %s", or(timeLabel(c.Time), "none"), or(timeLabel(start), "none"))
				c.Time = start
			}
			if place != "" && place != c.Place && utf8.RuneCountInString(place) <= 120 {
				changed += fmt.Sprintf("\n- **Start:** %s → %s", mailLiteral(or(c.Place, "none")), mailLiteral(place))
				c.Place = place
			}
		}
		return nil
	})
	if err != nil {
		return mailErrCode(err)
	}
	if changed != "" {
		a.notifyRide(fmt.Sprintf("%s on %s has changed", o.Name, shortDate(o.Date)),
			fmt.Sprintf("%s changed %s with their club email:%s", mailLiteral(o.ClubMail.By), mailLiteral(o.Name), changed), o, "", false)
	}
	return ""
}

// sendRideMailNow is Send now: what's in the form is saved first.
func (a *App) sendRideMailNow(w http.ResponseWriter, r *http.Request) {
	o, ok := a.holderPost(w, r)
	if !ok {
		return
	}
	if r.ParseForm() == nil && r.Form.Has("mail_note") {
		if code := a.saveRideMail(r, o); code != "" {
			rideBack(w, r, o.Key, "err="+code)
			return
		}
	}
	rideBack(w, r, o.Key, "ok="+a.sendRideMail(o.Key))
}

// stopRideMail is Don't send.
func (a *App) stopRideMail(w http.ResponseWriter, r *http.Request) {
	o, ok := a.holderPost(w, r)
	if !ok {
		return
	}
	a.dropRideMail(o.Key)
	rideBack(w, r, o.Key, "ok=mailstopped")
}

// previewRideMail shows the email as it would go now.
func (a *App) previewRideMail(w http.ResponseWriter, r *http.Request) {
	o, ok := a.store.Ride(r.PathValue("key"))
	if !ok || !o.ClubMail.Waiting() || !(a.mailHolder(r, o.ClubMail) || a.loggedIn(r)) {
		a.site.notFound(w, r)
		return
	}
	subject, body := a.rideMailText(o)
	page, err := a.site.renderEmail(subject, body, memberLinks{Mine: "#", Unsub: "#"}, "")
	if err != nil {
		http.Error(w, "Couldn’t show the email.", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Robots-Tag", "noindex")
	h.Set("Content-Security-Policy", "default-src 'none'; img-src https: data: 'self'; style-src 'unsafe-inline'; font-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'self'")
	w.Write([]byte(page))
}

// ---- Admins ----

func (a *App) adminStopRideMail(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	a.dropRideMail(key)
	back(w, r, "/admin/rides/"+key+"?ok=mail-stopped")
}

func (a *App) adminSendRideMail(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	switch a.sendRideMail(key) {
	case "mailsent":
		back(w, r, "/admin/rides/"+key+"?ok=mail-sent")
	default:
		back(w, r, "/admin/rides/"+key+"?err=mail-gone")
	}
}

// alertRideMail tells the admins' phones a club email is waiting, with
// Don't send.
func (a *App) alertRideMail(o RideOcc) {
	m := o.ClubMail
	a.alertAdmins("rides", pushMsg{
		Title: "Club email at " + m.At.In(clubTZ).Format("3:04 PM") + ": " + o.Name,
		Body:  o.ShortDate() + " · from " + m.By,
		URL:   "/admin/rides/" + o.Key + "#club-email", Tag: "mail-" + o.Key,
		Actions: []pushAction{{Action: "do", Title: "Don’t send", Post: "/admin/rides/" + o.Key + "/mail/stop", Done: "Not sent: " + o.Name}, {Action: "open", Title: "Look first"}},
	}, rideMailDelay, nil)
}

// ---- Sending ----

func (a *App) dropRideMail(key string) {
	a.store.UpdateRide(key, func(c *CalRide) error {
		if !c.ClubMail.Waiting() {
			return errNoMail
		}
		c.ClubMail = nil
		return nil
	})
}

// rideMailLoop sends club emails whose time has come.
// It also sends ride comments' emails once due, and drops old comments
// once a day (ridecomments.go).
func (a *App) rideMailLoop(ctx context.Context) {
	tidied := ""
	for {
		for _, key := range a.store.DueRideMails(time.Now()) {
			a.sendRideMail(key)
		}
		a.mailComments(time.Now())
		if day := a.today().Format(time.DateOnly); day != tidied {
			tidied = day
			if err := a.store.TidyComments(time.Now()); err != nil {
				log.Printf("dropping old ride comments: %v", err)
			}
		}
		select {
		case <-time.After(20 * time.Second):
		case <-ctx.Done():
			return
		}
	}
}

// DueRideMails lists the rides whose club email should go now.
func (s *Store) DueRideMails(now time.Time) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var keys []string
	for _, c := range s.d.CalRides {
		if c.ClubMail.Waiting() && !c.ClubMail.At.After(now) {
			keys = append(keys, occOf(c).Key)
		}
	}
	return keys
}

// sendRideMail sends a ride's waiting club email now, and answers with a
// flash code: mailsent, or mailgone when there was nothing to send.
func (a *App) sendRideMail(key string) string {
	a.rideMailMu.Lock()
	defer a.rideMailMu.Unlock()
	o, ok := a.store.Ride(key)
	if !ok || !o.ClubMail.Waiting() {
		return "mailgone"
	}
	if strings.HasPrefix(o.External, "strava:") && !o.Linked { // fixed on Strava in the meantime?
		if _, linked := a.store.StravaLink(); linked {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			a.syncStrava(ctx)
			cancel()
			if o, ok = a.store.Ride(key); !ok || !o.ClubMail.Waiting() {
				return "mailgone"
			}
		}
	}
	if !a.canMail(o.CalRide) {
		a.dropRideMail(key)
		return "mailgone"
	}
	subject, body := a.rideMailText(o)
	m := o.ClubMail
	c, err := a.store.StartRideCampaign(key, m.By+" via "+or(a.cfg.FromName, siteName), m.ReplyTo, subject, body)
	if err != nil {
		log.Printf("ride email %s: %v", key, err)
	}
	a.store.UpdateRide(key, func(r *CalRide) error {
		if r.ClubMail == nil {
			r.ClubMail = &RideMail{By: m.By}
		}
		r.ClubMail.Sent, r.ClubMail.To, r.ClubMail.ReplyTo, r.ClubMail.Code = time.Now().UTC(), c.Total, "", ""
		return nil
	})
	a.mailer.Wake()
	return "mailsent"
}

// rideMailText is the email: the ride's route map, name, when and where,
// level, distance and forecast, the leader's message, and Join ride.
func (a *App) rideMailText(o RideOcc) (subject, body string) {
	m := o.ClubMail
	when := o.ShortDate()
	if o.Time != "" {
		when += ", " + o.TimeLabel()
	}
	subject = o.Name + " · " + when
	link := a.rideLink(o.Key)
	var b strings.Builder
	line := func(s string) { b.WriteString(s + "\n") }
	if o.Route != nil && strings.HasPrefix(o.Route.Map, "https://") {
		line("![Route map](" + o.Route.Map + ")\n")
	}
	line("^^ New " + o.Noun() + "\n")
	line("## " + mailLiteral(o.Name) + "\n")
	day := o.DateLabel()
	if o.Time != "" {
		day += " · " + o.TimeLabel()
	}
	line("**" + day + "**")
	if o.Place != "" {
		place := mailLiteral(o.Place)
		if d := o.Directions(); d != "" {
			place += " · [Directions](" + d + ")"
		}
		line(place)
	}
	line("")
	var facts []string
	if lv := o.Levels(); len(lv) > 0 {
		var names []string
		for _, l := range lv {
			names = append(names, l.Name+" ("+l.MPH+")")
		}
		facts = append(facts, "- **Level:** "+strings.Join(names, " or "))
	}
	if o.Route != nil && o.Route.Distance > 0 {
		facts = append(facts, "- **Distance:** "+o.Route.Stats())
	}
	if f, ok := a.forecastFor(o); ok {
		facts = append(facts, "- **Weather:** "+f.Hour()+" · "+f.Line())
	}
	if len(facts) > 0 {
		line(strings.Join(facts, "\n") + "\n")
	}
	if m != nil && m.Note != "" {
		line(strings.ReplaceAll(mailLiteral(strings.ReplaceAll(m.Note, "{", "{​")), "\n\n", "\n") + "\n")
		line("*" + mailLiteral(m.By) + ", ride leader*\n")
	}
	if a.canJoin(o.CalRide) {
		line("[[Join ride](" + link + "#going)]\n")
	}
	foot := "[Route and details](" + link + ")"
	if n := len(o.Riders); n > 0 {
		foot = strconv.Itoa(n) + " going · " + foot
	}
	if o.AsksWaiver() {
		foot += " · First club ride? [Sign the ride waiver](" + a.cfg.SiteURL + "/ride-waiver)"
	}
	line(foot)
	return subject, b.String()
}

// mailView is the club email part of a ride page.
type mailView struct {
	Waiting  *RideMail // the email this browser started, while it waits
	Sent     *RideMail
	Members  int  // how many it goes to
	Edits    bool // the leader can fix the start time and place here
	CanStart bool
	Secs     int64 // seconds before it goes, for the countdown
}

func (a *App) rideMailView(r *http.Request, o RideOcc, canManage bool) *mailView {
	m := o.ClubMail
	v := &mailView{Members: a.store.EmailableFor(topicEvents), Edits: mailEditsRide(o)}
	switch {
	case m != nil && !m.Waiting():
		v.Sent = m
	case a.mailHolder(r, m):
		v.Waiting, v.Secs = m, max(0, int64(time.Until(m.At).Seconds()))
	case canManage && a.canMail(o.CalRide):
		v.CanStart = true
	default:
		return nil
	}
	return v
}

// When is when a club email goes or went, in club time.
func (m *RideMail) When() string {
	t := m.At
	if !m.Sent.IsZero() {
		t = m.Sent
	}
	return t.In(clubTZ).Format("Mon, Jan 2, 3:04 PM")
}

// Left is the time left before it goes, as 9:12.
func (m *RideMail) Left() string {
	d := time.Until(m.At).Round(time.Second)
	if d < 0 {
		d = 0
	}
	return fmt.Sprintf("%d:%02d", int(d.Minutes()), int(d.Seconds())%60)
}
