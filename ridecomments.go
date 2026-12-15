package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Ride comments: a signed-in member writes a short comment on a ride's page
// (or on the home page's next ride card); anyone can read them, by short
// name ("Karl K."). The ride's leaders and the riders going who left an
// email hear about new ones in one email per few minutes, never about their
// own; each email can stop them for that ride. Everything goes 30 days
// after the ride (docs/rides.md, Ride comments).

// RideComment is one comment on a ride.
type RideComment struct {
	ID     string    `json:"id"`
	Member int       `json:"member"`
	Name   string    `json:"name"` // their short name when they wrote it
	Text   string    `json:"text"`
	Added  time.Time `json:"added"`
	// Hidden: its author is shadowbanned, so only they see it.
	Hidden bool  `json:"hidden,omitempty"`
	Likes  []int `json:"likes,omitempty"` // member IDs, never included in a public response
}

// SetCommentsHidden shadowbans a member, or lifts it: their comments on
// every ride, past and to come, show only to them.
func (s *Store) SetCommentsHidden(id int, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.byID(id)
	if m == nil {
		return errors.New("no such member")
	}
	m.CommentsHidden = on
	for _, c := range s.d.CalRides {
		if !slices.ContainsFunc(c.Comments, func(x RideComment) bool { return x.Member == id && x.Hidden != on }) {
			continue
		}
		c.Comments = slices.Clone(c.Comments)
		for i := range c.Comments {
			if c.Comments[i].Member == id {
				c.Comments[i].Hidden = on
			}
		}
	}
	return s.save()
}

// shadowban is POST /admin/members/{id}/shadowban (on=1 or 0), from a
// ride's Comments card or the member's page; it goes back where it came from.
// The president and the setup password only.
func (a *App) shadowban(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	on := r.FormValue("on") == "1"
	to := "/admin/members/" + strconv.Itoa(id)
	if key := r.FormValue("ride"); key != "" {
		to = "/admin/rides/" + url.PathEscape(key)
	}
	if err := a.store.SetCommentsHidden(id, on); err != nil {
		back(w, r, to+"?err=no-member")
		return
	}
	ok := "?ok=unbanned"
	if on {
		ok = "?ok=shadowbanned"
	}
	if strings.HasPrefix(to, "/admin/rides/") {
		ok += "#comments"
	}
	back(w, r, to+ok)
}

const (
	maxCommentRunes = 500
	maxComments     = 200             // per ride
	commentMailWait = 5 * time.Minute // after the newest comment, its email goes
)

var (
	errCommentsClosed = errors.New("comments are closed")
	errCommentsFull   = errors.New("too many comments")
	errNotYourComment = errors.New("not their comment")
	errNoNewComments  = errors.New("nothing new to email")
)

var blankRun = regexp.MustCompile(`\n{3,}`)

// cleanComment trims a comment, keeps its line breaks, turns a run of
// blank lines into one (three at most in all) and cuts it to 500 letters.
func cleanComment(s string) string {
	s = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\t", " ").Replace(s)
	s = strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRightFunc(l, unicode.IsSpace)
	}
	s = blankRun.ReplaceAllString(strings.TrimSpace(strings.Join(lines, "\n")), "\n\n")
	if paras := strings.Split(s, "\n\n"); len(paras) > 4 { // past three blank lines, plain line breaks
		s = strings.Join(paras[:4], "\n\n") + "\n" + strings.Join(paras[4:], "\n")
	}
	if utf8.RuneCountInString(s) > maxCommentRunes {
		s = strings.TrimSpace(string([]rune(s)[:maxCommentRunes]))
	}
	return s
}

// commentCut is the last ride date that still has comments.
func (a *App) commentCut() string {
	return a.today().AddDate(0, 0, -riderKeepDays).Format("2006-01-02")
}

// commentsOpen says whether a ride takes comments: on the calendar (not
// waiting for approval), and not more than 30 days past. Cancelled rides
// take them too.
func (a *App) commentsOpen(c CalRide) bool {
	return !c.Held && c.Date >= a.commentCut()
}

// commentView is one comment as the ride page draws it.
type commentView struct {
	ID, Name, Initials, Photo string
	Text                      template.HTML // escaped, line breaks as <br>
	When, Full, ISO           string        // "Dec 10, 3:04 PM", the whole date, RFC 3339
	Mine                      bool          // the viewer wrote it, so may delete it
	Key, Token                string
	Likes                     int
	Liked                     bool
}

// commentViews are a ride's comments for the page, oldest first, with
// members' photos for a signed-in viewer only (like ridersWithPhotos).
func (a *App) commentViews(r *http.Request, o RideOcc) []commentView {
	if len(o.Comments) == 0 || o.Date < a.commentCut() {
		return nil
	}
	m, in := a.signedIn(r)
	var photos map[int]string
	var token string
	if in {
		photos = a.store.memberPhotos()
		if a.commentsOpen(o.CalRide) {
			token = a.formToken()
		}
	}
	out := make([]commentView, 0, len(o.Comments))
	for _, c := range o.Comments {
		if c.Hidden && (!in || c.Member != m.ID) {
			continue // shadowbanned: only its author sees it
		}
		t := c.Added.In(a.cfg.Location)
		v := commentView{ID: c.ID, Name: c.Name, Initials: initials(c.Name), Photo: photos[c.Member],
			Key: o.Key, Token: token, Likes: len(c.Likes), Liked: in && slices.Contains(c.Likes, m.ID),
			Text: commentHTML(c.Text), When: t.Format("Jan 2, 3:04 PM"), Full: t.Format("Monday, January 2, 2006 at 3:04 PM"), ISO: t.Format(time.RFC3339),
			Mine: in && c.Member != 0 && c.Member == m.ID}
		out = append(out, v)
	}
	return out
}

// commentHTML escapes a comment and keeps its line breaks. No links are made.
func commentHTML(s string) template.HTML {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = template.HTMLEscapeString(l)
	}
	return template.HTML(strings.Join(lines, "<br>"))
}

// CommentCount is how many comments a ride has, for its card: the ones
// everyone sees.
func (o RideOcc) CommentCount() int {
	n := 0
	for _, c := range o.Comments {
		if !c.Hidden {
			n++
		}
	}
	return n
}

// commentError keeps the ordinary form redirect for browsers without scripts.
func commentError(w http.ResponseWriter, r *http.Request, code string) {
	if !wantsJSON(r) {
		rideBack(w, r, r.PathValue("key"), "err="+code+"#comments")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusBadRequest)
	json.NewEncoder(w).Encode(map[string]string{"error": calError[code]})
}

// After posting or deleting, redraw only the visible thread. Keep the editor
// in the browser so the next draft and keyboard focus survive the update.
func (a *App) commentList(w http.ResponseWriter, r *http.Request, o RideOcc, code string) {
	if !wantsJSON(r) {
		rideBack(w, r, o.Key, "ok="+code+"#comments")
		return
	}
	views := a.commentViews(r, o)
	count, name := len(views), "ride-list"
	if r.PostFormValue("from") == "card" {
		name = "recent-list"
		views = views[max(0, count-recentComments):]
	}
	var buf bytes.Buffer
	if err := a.site.dynamic["ride"].ExecuteTemplate(&buf, name, views); err != nil {
		log.Printf("comment list: %v", err)
		http.Error(w, "Couldn’t display comments.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(map[string]any{"html": buf.String(), "count": count, "message": calFlash[code]})
}

// likeComment sets the requested state, so a repeated POST can't undo a like.
func (a *App) likeComment(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	m, in := a.signedIn(r)
	if !in {
		commentError(w, r, "commentsignin")
		return
	}
	on := r.PostFormValue("on")
	if (on != "1" && on != "0") || r.PostFormValue("website") != "" || !a.riderToken(r.PostFormValue("ft"), true) {
		commentError(w, r, "commentexpired")
		return
	}
	if !a.limit.Allow("like:"+clientIP(r), 360, time.Hour) || !a.limit.Allow("like-m:"+strconv.Itoa(m.ID), 120, time.Hour) {
		commentError(w, r, "commentlikes")
		return
	}
	key, id := r.PathValue("key"), r.PathValue("id")
	count, err := a.store.setCommentLike(key, id, m.ID, on == "1", a.commentCut())
	switch {
	case errors.Is(err, errCommentsClosed):
		commentError(w, r, "commentclosed")
	case errors.Is(err, errNotYourComment), errors.Is(err, errNoRide):
		commentError(w, r, "commentgone")
	case err != nil:
		commentError(w, r, "commentsave")
	case wantsJSON(r):
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(map[string]any{"liked": on == "1", "count": count})
	default:
		http.Redirect(w, r, "/calendar/ride/"+url.PathEscape(key)+"#c-"+url.PathEscape(id), http.StatusSeeOther)
	}
}

// setCommentLike never changes a slice held by another reader. A duplicate
// request is read-only, and a failed write restores the last saved count.
func (s *Store) setCommentLike(key, id string, member int, on bool, cut string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.ride(key, false)
	if err != nil {
		return 0, err
	}
	if r.Held || r.Date < cut {
		return 0, errCommentsClosed
	}
	i := slices.IndexFunc(r.Comments, func(x RideComment) bool {
		return x.ID == id && (!x.Hidden || x.Member == member)
	})
	if i < 0 {
		return 0, errNotYourComment
	}
	likes := r.Comments[i].Likes
	j := slices.Index(likes, member)
	if (j >= 0) == on {
		return len(likes), nil
	}
	if on {
		likes = append(slices.Clone(likes), member)
	} else {
		likes = slices.Delete(slices.Clone(likes), j, j+1)
	}
	old := r.Comments
	r.Comments = slices.Clone(old)
	r.Comments[i].Likes = likes
	if err := s.save(); err != nil {
		r.Comments = old
		return 0, err
	}
	return len(likes), nil
}

// postComment is POST /calendar/ride/{key}/comment, from the ride page or the card.
func (a *App) postComment(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	m, in := a.signedIn(r)
	if !in {
		commentError(w, r, "commentsignin")
		return
	}
	if r.FormValue("website") != "" || !a.riderToken(r.FormValue("ft"), true) {
		commentError(w, r, "commentexpired")
		return
	}
	text := cleanComment(r.FormValue("text"))
	if text == "" {
		commentError(w, r, "commenttext")
		return
	}
	if !a.limit.Allow("comment:"+clientIP(r), 20, time.Hour) || !a.limit.Allow("comment-m:"+strconv.Itoa(m.ID), 10, time.Hour) {
		commentError(w, r, "commentlimit")
		return
	}
	o, err := a.store.UpdateRide(key, func(c *CalRide) error {
		if !a.commentsOpen(*c) {
			return errCommentsClosed
		}
		if len(c.Comments) >= maxComments {
			return errCommentsFull
		}
		c.Comments = append(slices.Clone(c.Comments), RideComment{ID: randHex(6), Member: m.ID, Name: shortName(m.Name), Text: text, Added: time.Now().UTC(), Hidden: m.CommentsHidden})
		return nil
	})
	switch {
	case errors.Is(err, errCommentsFull):
		commentError(w, r, "commentfull")
		return
	case err != nil:
		commentError(w, r, "commentclosed")
		return
	}
	if a.stats != nil {
		a.stats.Comment(time.Now()) // a count only
	}
	a.commentList(w, r, o, "commented")
}

// deleteComment is POST /calendar/ride/{key}/comment/{id}/delete: its
// author, signed in, takes it off. Admins remove any from the ride's admin
// page (their session isn't sent on public pages).
func (a *App) deleteComment(w http.ResponseWriter, r *http.Request) {
	key, id := r.PathValue("key"), r.PathValue("id")
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	m, in := a.signedIn(r)
	if !in {
		commentError(w, r, "commentsignin")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	o, err := a.store.UpdateRide(key, func(c *CalRide) error {
		i := slices.IndexFunc(c.Comments, func(x RideComment) bool { return x.ID == id && x.Member == m.ID })
		if i < 0 {
			return errNotYourComment
		}
		c.Comments = slices.Delete(slices.Clone(c.Comments), i, i+1)
		return nil
	})
	if err != nil {
		commentError(w, r, "commentgone")
		return
	}
	a.commentList(w, r, o, "uncommented")
}

// removeCommentAdmin takes a comment off from the ride's admin page.
func (a *App) removeCommentAdmin(w http.ResponseWriter, r *http.Request) {
	key, id := r.PathValue("key"), r.PathValue("id")
	a.store.UpdateRide(key, func(c *CalRide) error {
		i := slices.IndexFunc(c.Comments, func(x RideComment) bool { return x.ID == id })
		if i < 0 {
			return errNotYourComment
		}
		c.Comments = slices.Delete(slices.Clone(c.Comments), i, i+1)
		return nil
	})
	back(w, r, "/admin/rides/"+key+"?ok=comment-removed#comments")
}

// ---- Emails ----

// commentTo is someone who hears about a ride's new comments.
type commentTo struct {
	Name, Email string
	Members     []int // the members this address belongs to on the ride
}

// commentRecipients are the ride's leaders who took their spot signed in
// (their member email) and the riders going who left an email (a signed-in
// rider's is their member email), each address once.
func (a *App) commentRecipients(o RideOcc) []commentTo {
	var out []commentTo
	at := map[string]int{}
	add := func(name, email string, member int) {
		email = strings.TrimSpace(email)
		if email == "" {
			return
		}
		k := strings.ToLower(email)
		if i, ok := at[k]; ok {
			if member != 0 && !slices.Contains(out[i].Members, member) {
				out[i].Members = append(out[i].Members, member)
			}
			return
		}
		at[k] = len(out)
		c := commentTo{Name: name, Email: email}
		if member != 0 {
			c.Members = []int{member}
		}
		out = append(out, c)
	}
	for _, l := range o.Leaders {
		if l.Member == 0 {
			continue
		}
		if m, ok := a.store.MemberByID(l.Member); ok {
			add(m.Name, m.Email, l.Member)
		}
	}
	for _, rd := range o.Riders {
		if rd.EmailCheck != "" {
			continue
		}
		email := rd.Email
		if email == "" && rd.Member != 0 {
			if m, ok := a.store.MemberByID(rd.Member); ok {
				email = m.Email
			}
		}
		add(rd.Name, email, rd.Member)
	}
	return out
}

// commentStopCode is the code in an address's Stop link for one ride's
// comment emails; the ride keeps the codes of addresses that stopped.
func (a *App) commentStopCode(key, email string) string {
	sum := sha256.Sum256([]byte("comment-stop\x00" + a.store.Secret() + "\x00" + key + "\x00" + strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(sum[:12])
}

// CommentsDue lists rides with comments not emailed yet whose newest is
// commentMailWait old, so a quick back-and-forth goes in one email.
func (s *Store) CommentsDue(now time.Time) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var keys []string
	for _, c := range s.d.CalRides {
		if n := len(c.Comments); n > 0 {
			newest := c.Comments[n-1].Added
			if newest.After(c.CommentsMailed) && !newest.After(now.Add(-commentMailWait)) {
				keys = append(keys, occOf(c).Key)
			}
		}
	}
	return keys
}

// mailComments emails every ride's waiting comments that are due. Held for
// a day the provider's limit is used up (EMAIL_DAILY_LIMIT).
func (a *App) mailComments(now time.Time) {
	if a.cfg.EmailLimit > 0 && a.store.EmailsToday() >= a.cfg.EmailLimit {
		return
	}
	for _, key := range a.store.CommentsDue(now) {
		a.mailRideComments(key)
	}
}

// mailRideComments sends one ride's new comments: one email to each
// leader and rider, leaving out what they wrote themselves (none if that
// leaves nothing), not to addresses that stopped them.
func (a *App) mailRideComments(key string) {
	var batch []RideComment
	o, err := a.store.UpdateRide(key, func(c *CalRide) error {
		batch = nil
		for _, x := range c.Comments {
			if x.Added.After(c.CommentsMailed) {
				batch = append(batch, x)
			}
		}
		if len(batch) == 0 {
			return errNoNewComments
		}
		c.CommentsMailed = batch[len(batch)-1].Added
		return nil
	})
	if err != nil {
		return
	}
	authors := map[int]string{} // member → their email now
	for _, x := range batch {
		if m, ok := a.store.MemberByID(x.Member); ok && x.Member != 0 {
			authors[x.Member] = strings.ToLower(strings.TrimSpace(m.Email))
		}
	}
	link := a.rideLink(o.Key) + "#comments"
	for _, to := range a.commentRecipients(o) {
		code := a.commentStopCode(o.Key, to.Email)
		if slices.Contains(o.CommentStops, code) {
			continue
		}
		var lines []string
		for _, x := range batch {
			if x.Hidden {
				continue // shadowbanned
			}
			if x.Member != 0 && (slices.Contains(to.Members, x.Member) || authors[x.Member] == strings.ToLower(to.Email)) {
				continue // their own
			}
			lines = append(lines, "**"+mailLiteral(x.Name)+"**: "+mailLiteral(strings.ReplaceAll(x.Text, "\n\n", "\n")))
		}
		if len(lines) == 0 {
			continue
		}
		subject := "Comment on " + o.Name + ", " + shortDate(o.Date)
		if len(lines) > 1 {
			subject = "Comments on " + o.Name + ", " + shortDate(o.Date)
		}
		stop := a.cfg.SiteURL + "/calendar/ride/" + o.Key + "/comments/stop?t=" + code
		body := strings.Join(lines, "\n\n") + "\n\n[[See the ride](" + link + ")]\n\n[Stop emails about this ride](" + stop + ")"
		to := to
		a.mailer.Go(func() {
			if err := a.mailer.SendDirect(mailComment, to.Name, to.Email, subject, body); err != nil {
				log.Printf("comment email %s: %v", to.Email, err)
			}
		})
	}
}

// tidyComments drops comments and their Stop codes from rides more than
// riderKeepDays ago, and says whether it dropped any.
func (s *Store) tidyComments(now time.Time) bool {
	cut := now.AddDate(0, 0, -riderKeepDays).Format("2006-01-02")
	changed := false
	for _, c := range s.d.CalRides {
		if c.Date < cut && (len(c.Comments) > 0 || len(c.CommentStops) > 0 || !c.CommentsMailed.IsZero()) {
			c.Comments, c.CommentStops, c.CommentsMailed = nil, nil, time.Time{}
			changed = true
		}
	}
	return changed
}

// TidyComments is tidyComments for the email loop, once a day.
func (s *Store) TidyComments(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.tidyComments(now) {
		return nil
	}
	return s.save()
}

// ---- Stop page ----

type commentStopData struct {
	Key, Ride, Token, Email string
	State                   string // stop (ask), off, invalid
}

// commentStopFor finds whose Stop link a code is on a ride.
func (a *App) commentStopFor(key, code string) (RideOcc, commentTo, bool, bool) {
	o, ok := a.store.Ride(key)
	if !ok || code == "" {
		return o, commentTo{}, false, false
	}
	stopped := slices.Contains(o.CommentStops, code)
	for _, to := range a.commentRecipients(o) {
		if a.commentStopCode(o.Key, to.Email) == code {
			return o, to, true, stopped
		}
	}
	return o, commentTo{}, false, stopped
}

func (a *App) renderCommentStop(w http.ResponseWriter, d commentStopData) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	a.site.render(w, http.StatusOK, "comment-stop", "/calendar", "Comment emails — "+siteName, d)
}

// commentStopPage is GET /calendar/ride/{key}/comments/stop?t=: the Stop
// button. Opening the link changes nothing (email scanners open links).
func (a *App) commentStopPage(w http.ResponseWriter, r *http.Request) {
	key, code := r.PathValue("key"), r.URL.Query().Get("t")
	o, to, found, stopped := a.commentStopFor(key, code)
	d := commentStopData{Key: o.Key, Ride: strings.TrimSuffix(o.Name+", "+shortDate(o.Date), ", "), Token: code, Email: to.Email, State: "invalid"}
	switch {
	case stopped:
		d.State = "off"
	case found:
		d.State = "stop"
	}
	a.renderCommentStop(w, d)
}

// commentStopPost presses Stop: that address gets no more comment emails
// about the ride.
func (a *App) commentStopPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	r.ParseForm()
	key, code := r.PathValue("key"), or(r.PostFormValue("t"), r.URL.Query().Get("t"))
	o, to, found, stopped := a.commentStopFor(key, code)
	d := commentStopData{Key: o.Key, Ride: strings.TrimSuffix(o.Name+", "+shortDate(o.Date), ", "), Email: to.Email, State: "invalid"}
	if found && !stopped {
		_, err := a.store.UpdateRide(key, func(c *CalRide) error {
			if len(c.CommentStops) < maxRiders*2 && !slices.Contains(c.CommentStops, code) {
				c.CommentStops = append(slices.Clone(c.CommentStops), code)
			}
			return nil
		})
		if err == nil {
			stopped = true
		}
	}
	if stopped {
		d.State = "off"
	}
	a.renderCommentStop(w, d)
}
