package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// commentApp is a club with a coming ride and two signed-in members.
func commentApp(t *testing.T) (*App, http.Handler, *http.Cookie, RideOcc, Member, *http.Cookie, Member, *http.Cookie) {
	t.Helper()
	a, h, admin := testApp(t)
	o, err := a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, 2).Format("2006-01-02"), Time: "08:00", Name: "Coffee Spin"})
	if err != nil {
		t.Fatal(err)
	}
	karl, _, _ := a.store.Join(memberDetails{Name: "Karl Krasnesky", Email: "karl@example.com", Plan: "individual"}, time.Now().Year())
	sam, _, _ := a.store.Join(memberDetails{Name: "Sam Ritter", Email: "sam@example.com", Plan: "individual"}, time.Now().Year())
	return a, h, admin, o, karl, signIn(t, a, h, karl, ""), sam, signIn(t, a, h, sam, "")
}

// comment posts a comment as c (nil: signed out) and returns the redirect.
func comment(t *testing.T, a *App, h http.Handler, c *http.Cookie, key, text string, extra url.Values) string {
	t.Helper()
	v := url.Values{"text": {text}, "ft": {a.formToken()}}
	for k, x := range extra {
		v[k] = x
	}
	ct, body := form(v)
	return do(t, h, c, "POST", "/calendar/ride/"+key+"/comment", ct, body).Header().Get("Location")
}

func rideComments(a *App, key string) []RideComment {
	o, _ := a.store.Ride(key)
	return o.Comments
}

func TestRideCommentsPostAndRead(t *testing.T) {
	a, h, _, o, _, karl, _, sam := commentApp(t)

	// Signed out: refused, nothing saved; the page shows Sign in to comment.
	if loc := comment(t, a, h, nil, o.Key, "Hello", nil); !strings.Contains(loc, "err=commentsignin") || len(rideComments(a, o.Key)) != 0 {
		t.Fatalf("signed out: %q %v", loc, rideComments(a, o.Key))
	}
	page := do(t, h, nil, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String()
	if !strings.Contains(page, `id="comments"`) || !strings.Contains(page, `href="/signin?next=/calendar/ride/`+o.Key+`%23comments"`) || strings.Contains(page, `class="rc-form"`) {
		t.Errorf("signed out page:\n%s", page)
	}

	// Signed in: saved under the short name, shown escaped with line breaks.
	loc := comment(t, a, h, karl, o.Key, "  See you <b>there</b>!\r\n\r\n\r\n\r\nBring lights  ", nil)
	if !strings.Contains(loc, "ok=commented#comments") {
		t.Fatalf("posting: %q", loc)
	}
	cs := rideComments(a, o.Key)
	if len(cs) != 1 || cs[0].Name != "Karl K." || cs[0].Text != "See you <b>there</b>!\n\nBring lights" || cs[0].Member == 0 {
		t.Fatalf("saved: %+v", cs)
	}
	for _, c := range []*http.Cookie{nil, sam} { // everyone reads them
		page = do(t, h, c, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String()
		if !strings.Contains(page, `<p class="rc-text">See you &lt;b&gt;there&lt;/b&gt;!<br><br>Bring lights</p>`) || !strings.Contains(page, "<b>Karl K.</b>") || !strings.Contains(page, `<span class="rc-n">1</span>`) {
			t.Errorf("comment shown:\n%s", page)
		}
		if strings.Contains(page, "/comment/"+cs[0].ID+"/delete") {
			t.Error("only its author sees Delete")
		}
	}
	page = do(t, h, karl, "GET", "/calendar/ride/"+o.Key+"?ok=commented", "", nil).Body.String()
	if !strings.Contains(page, "/comment/"+cs[0].ID+"/delete") || !strings.Contains(page, `class="rc-form"`) || !strings.Contains(page, "Comment posted.") {
		t.Errorf("author's page:\n%s", page)
	}

	// 500 letters at most; the honeypot and an empty comment are refused.
	comment(t, a, h, sam, o.Key, strings.Repeat("é", 700), nil)
	if cs = rideComments(a, o.Key); len(cs) != 2 || utf8.RuneCountInString(cs[1].Text) != maxCommentRunes {
		t.Errorf("cap: %d comments, %d letters", len(cs), utf8.RuneCountInString(cs[len(cs)-1].Text))
	}
	if loc := comment(t, a, h, sam, o.Key, "Buy now", url.Values{"website": {"x"}}); !strings.Contains(loc, "err=commentexpired") || len(rideComments(a, o.Key)) != 2 {
		t.Errorf("honeypot: %q", loc)
	}
	if loc := comment(t, a, h, sam, o.Key, " \n ", nil); !strings.Contains(loc, "err=commenttext") {
		t.Errorf("empty: %q", loc)
	}

	// A weekly ride's date keeps them like its riders.
	d := a.today()
	for d.Weekday() != time.Tuesday {
		d = d.AddDate(0, 0, 1)
	}
	weekly := seriesKey(1, d.Format("2006-01-02"))
	comment(t, a, h, sam, weekly, "Tuesday!", nil)
	if cs := rideComments(a, weekly); len(cs) != 1 || cs[0].Name != "Sam R." {
		t.Errorf("weekly ride: %+v", cs)
	}
}

func TestCleanComment(t *testing.T) {
	got := cleanComment("a\n\n\n\nb\n\nc\n\nd\n\ne\n\nf")
	if want := "a\n\nb\n\nc\n\nd\ne\nf"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRideCommentsDelete(t *testing.T) {
	a, h, admin, o, _, karl, _, sam := commentApp(t)
	comment(t, a, h, karl, o.Key, "First", nil)
	comment(t, a, h, sam, o.Key, "Second", nil)
	cs := rideComments(a, o.Key)

	// Another member can't delete Karl's.
	if loc := do(t, h, sam, "POST", "/calendar/ride/"+o.Key+"/comment/"+cs[0].ID+"/delete", "", nil).Header().Get("Location"); !strings.Contains(loc, "err=commentgone") || len(rideComments(a, o.Key)) != 2 {
		t.Errorf("someone else's: %q", loc)
	}
	if loc := do(t, h, nil, "POST", "/calendar/ride/"+o.Key+"/comment/"+cs[0].ID+"/delete", "", nil).Header().Get("Location"); len(rideComments(a, o.Key)) != 2 {
		t.Errorf("signed out: %q", loc)
	}
	// Its author can.
	if loc := do(t, h, karl, "POST", "/calendar/ride/"+o.Key+"/comment/"+cs[0].ID+"/delete", "", nil).Header().Get("Location"); !strings.Contains(loc, "ok=uncommented#comments") || len(rideComments(a, o.Key)) != 1 {
		t.Errorf("author: %q", loc)
	}
	// An admin removes any from the ride's admin page, which lists them.
	if page := do(t, h, admin, "GET", "/admin/rides/"+o.Key, "", nil).Body.String(); !strings.Contains(page, `id="comments"`) || !strings.Contains(page, "/comments/"+cs[1].ID+"/remove") {
		t.Errorf("admin page:\n%s", page)
	}
	do(t, h, admin, "POST", "/admin/rides/"+o.Key+"/comments/"+cs[1].ID+"/remove", "", nil)
	if len(rideComments(a, o.Key)) != 0 {
		t.Error("admin remove")
	}
}

func TestRideCommentsDroppedAfter30Days(t *testing.T) {
	a, h, _, o, _, karl, _, _ := commentApp(t)
	comment(t, a, h, karl, o.Key, "Thanks all", nil)
	old, _ := a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, -31).Format("2006-01-02"), Name: "Long Ago"})
	a.store.UpdateRide(old.Key, func(c *CalRide) error {
		c.Comments = []RideComment{{ID: "x1", Member: 1, Name: "Pat R.", Text: "Old", Added: time.Now().AddDate(0, 0, -31)}}
		c.CommentStops = []string{"abc"}
		return nil
	})
	if loc := comment(t, a, h, karl, old.Key, "Late", nil); !strings.Contains(loc, "err=commentclosed") {
		t.Errorf("past 30 days: %q", loc)
	}
	if err := a.store.TidyComments(time.Now().In(a.cfg.Location)); err != nil { // the clock the ride's date is on
		t.Fatal(err)
	}
	if o2, _ := a.store.Ride(old.Key); len(o2.Comments) != 0 || len(o2.CommentStops) != 0 {
		t.Errorf("old ride keeps %+v", o2.Comments)
	}
	if len(rideComments(a, o.Key)) != 1 {
		t.Error("a coming ride's comments stay")
	}
	// A ride 20 days ago still takes them ("thanks all").
	recent, _ := a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, -20).Format("2006-01-02"), Name: "Last Month"})
	if loc := comment(t, a, h, karl, recent.Key, "Thanks all", nil); !strings.Contains(loc, "ok=commented") {
		t.Errorf("20 days ago: %q", loc)
	}
}

func TestRideCommentsOnCards(t *testing.T) {
	a, h, _, o, km, karl, _, _ := commentApp(t)
	a.store.SetNextRideCard(nextRideAll)
	a.store.mu.Lock()
	a.store.d.Series = nil
	a.store.mu.Unlock()
	card := do(t, h, karl, "GET", "/calendar/next", "", nil).Body.String()
	if !strings.Contains(card, `class="mr-pill mr-cbtn"`) || !strings.Contains(card, `<form class="mr-cform" method="post" action="/calendar/ride/`+o.Key+`/comment">`) || !strings.Contains(card, `name="from" value="card"`) {
		t.Fatalf("card:\n%s", card)
	}
	comment(t, a, h, karl, o.Key, "On my way", url.Values{"from": {"card"}})
	comment(t, a, h, karl, o.Key, "Me too", nil)
	card = do(t, h, karl, "GET", "/calendar/next", "", nil).Body.String()
	if !strings.Contains(card, `</svg><span>2</span></a>`) {
		t.Errorf("card count:\n%s", card)
	}
	o, _ = a.store.Ride(o.Key)
	if html := string(rideCard(o)); !strings.Contains(html, `<span class="rc-count" title="2 comments">`) {
		t.Errorf("ride card:\n%s", html)
	}
	if page := do(t, h, nil, "GET", "/calendar", "", nil).Body.String(); !strings.Contains(page, `class="rc-count"`) {
		t.Error("calendar's Coming up shows the count")
	}
	// The You're in card has them too.
	a.store.UpdateRide(o.Key, func(c *CalRide) error {
		c.Riders = []RideRider{{ID: "r1", Name: "Karl Krasnesky", Member: km.ID, Added: time.Now()}}
		return nil
	})
	if card := do(t, h, karl, "GET", "/calendar/next?after="+o.Key, "", nil).Body.String(); !strings.Contains(card, "is-in") || !strings.Contains(card, "mr-cbtn") || !strings.Contains(card, "mr-cform") {
		t.Errorf("you're in card:\n%s", card)
	}
}

func TestRideCommentEmails(t *testing.T) {
	a, h, _, o, karl, karlIn, sam, samIn := commentApp(t)
	var mu sync.Mutex
	got := map[string][]string{}
	a.mailer.onSend = func(to, subject, body string) {
		mu.Lock()
		got[to] = append(got[to], subject+"|"+body)
		mu.Unlock()
	}
	lead, _, _ := a.store.Join(memberDetails{Name: "Avery Lindqvist", Email: "avery@example.com", Plan: "individual"}, time.Now().Year())
	a.store.UpdateRide(o.Key, func(c *CalRide) error {
		c.Leaders = []Leader{{Name: "Avery Lindqvist", Member: lead.ID}}
		c.Riders = []RideRider{
			{ID: "r1", Name: "Dana Newcomb", Email: "dana@example.com", Added: time.Now()},
			{ID: "r2", Name: "Pat Nomail", Added: time.Now()},
			{ID: "r3", Name: "Karl Krasnesky", Email: karl.Email, Member: karl.ID, Added: time.Now()},
			{ID: "r4", Name: "Sam Ritter", Member: sam.ID, Added: time.Now()},
		}
		return nil
	})
	comment(t, a, h, karlIn, o.Key, "Coffee after?", nil)
	comment(t, a, h, karlIn, o.Key, "At the bakery", nil)

	a.mailComments(time.Now()) // too soon: a quick back-and-forth goes together
	a.mailer.bg.Wait()
	if len(got) != 0 {
		t.Fatalf("sent before the wait: %v", got)
	}
	a.mailComments(time.Now().Add(commentMailWait + time.Second))
	a.mailer.bg.Wait()
	for _, to := range []string{"avery@example.com", "dana@example.com", "sam@example.com"} {
		if len(got[to]) != 1 || !strings.Contains(got[to][0], "Comments on Coffee Spin") || !strings.Contains(got[to][0], "**Karl K.**: Coffee after?") || !strings.Contains(got[to][0], "**Karl K.**: At the bakery") || !strings.Contains(got[to][0], "/calendar/ride/"+o.Key+"#comments") {
			t.Errorf("%s got %v", to, got[to])
		}
	}
	if len(got["karl@example.com"]) != 0 || len(got) != 3 {
		t.Errorf("the commenter (or someone else) got one: %v", got)
	}

	// Sent once: nothing more until a new comment, which leaves the
	// writer's own out of their copy.
	a.mailComments(time.Now().Add(time.Hour))
	a.mailer.bg.Wait()
	comment(t, a, h, samIn, o.Key, "Yes!", nil)
	a.mailComments(time.Now().Add(commentMailWait + time.Second))
	a.mailer.bg.Wait()
	if len(got["sam@example.com"]) != 1 || len(got["karl@example.com"]) != 1 || len(got["dana@example.com"]) != 2 || !strings.Contains(got["karl@example.com"][0], "Comment on Coffee Spin") {
		t.Errorf("second round: %v", got)
	}

	// Stop: the link only shows a button; pressing it stops that address.
	body := got["dana@example.com"][1]
	i := strings.Index(body, "/comments/stop?t=")
	if i < 0 {
		t.Fatalf("no stop link: %s", body)
	}
	stop := body[i : i+len("/comments/stop?t=")+24]
	page := do(t, h, nil, "GET", "/calendar/ride/"+o.Key+stop, "", nil)
	if !strings.Contains(page.Body.String(), "Stop them") || !strings.Contains(page.Body.String(), "dana@example.com") {
		t.Fatalf("stop page:\n%s", page.Body.String())
	}
	if o2, _ := a.store.Ride(o.Key); len(o2.CommentStops) != 0 {
		t.Fatal("opening the link stopped them")
	}
	ct, fb := form(url.Values{"t": {stop[len("/comments/stop?t="):]}})
	if page := do(t, h, nil, "POST", "/calendar/ride/"+o.Key+"/comments/stop", ct, fb).Body.String(); !strings.Contains(page, "Comment emails are off") {
		t.Errorf("after Stop:\n%s", page)
	}
	comment(t, a, h, samIn, o.Key, "See you", nil)
	a.mailComments(time.Now().Add(commentMailWait + time.Second))
	a.mailer.bg.Wait()
	if len(got["dana@example.com"]) != 2 || len(got["avery@example.com"]) != 3 {
		t.Errorf("after stopping: %v", got)
	}
	if page := do(t, h, nil, "GET", "/calendar/ride/"+o.Key+"/comments/stop?t=nonsense", "", nil).Body.String(); !strings.Contains(page, "Link not recognized") {
		t.Error("a made-up code")
	}
}

// A shadowbanned member's comments, old and new, show only to them: not on
// the page, cards or counts for anyone else, and in no one's email. Unban
// brings them all back.
func TestRideCommentShadowban(t *testing.T) {
	a, h, admin, o, karl, karlIn, _, samIn := commentApp(t)
	var mu sync.Mutex
	got := map[string][]string{}
	a.mailer.onSend = func(to, subject, body string) {
		mu.Lock()
		got[to] = append(got[to], body)
		mu.Unlock()
	}
	a.store.UpdateRide(o.Key, func(c *CalRide) error {
		c.Riders = []RideRider{{ID: "r1", Name: "Dana Newcomb", Email: "dana@example.com", Added: time.Now()}}
		return nil
	})
	comment(t, a, h, karlIn, o.Key, "Before the ban", nil)
	page := do(t, h, admin, "GET", "/admin/rides/"+o.Key, "", nil).Body.String()
	ban := "/admin/members/" + strconv.Itoa(karl.ID) + "/shadowban"
	if !strings.Contains(page, `action="`+ban+`"`) || !strings.Contains(page, "Shadowban") {
		t.Fatalf("admin ride page has no Shadowban:\n%s", page)
	}
	// Only the president (or the setup password): other admins see no
	// button, and their post changes nothing.
	web, board, _ := adminLevels(t, a)
	for name, c := range map[string]*http.Cookie{"website admin": web, "board": board} {
		if p := do(t, h, c, "GET", "/admin/rides/"+o.Key, "", nil).Body.String(); strings.Contains(p, `action="`+ban+`"`) {
			t.Errorf("%s sees Shadowban", name)
		}
		ct, body := form(url.Values{"on": {"1"}, "ride": {o.Key}})
		do(t, h, c, "POST", ban, ct, body)
		if m, _ := a.store.MemberByID(karl.ID); m.CommentsHidden {
			t.Fatalf("%s shadowbanned them", name)
		}
	}
	ct, body := form(url.Values{"on": {"1"}, "ride": {o.Key}})
	if loc := do(t, h, admin, "POST", ban, ct, body).Header().Get("Location"); loc != "/admin/rides/"+o.Key+"?ok=shadowbanned#comments" {
		t.Errorf("after Shadowban: %q", loc)
	}
	if loc := comment(t, a, h, karlIn, o.Key, "After the ban", nil); !strings.Contains(loc, "ok=commented") {
		t.Fatalf("a shadowbanned post looks refused: %q", loc)
	}
	for _, c := range rideComments(a, o.Key) {
		if !c.Hidden {
			t.Errorf("not hidden: %+v", c)
		}
	}

	for name, c := range map[string]*http.Cookie{"signed out": nil, "another member": samIn} {
		p := do(t, h, c, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String()
		if strings.Contains(p, "the ban") || strings.Contains(p, `class="rc-n"`) {
			t.Errorf("%s sees them:\n%s", name, p)
		}
	}
	p := do(t, h, karlIn, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String()
	if !strings.Contains(p, "Before the ban") || !strings.Contains(p, "After the ban") || !strings.Contains(p, `<span class="rc-n">2</span>`) {
		t.Errorf("the author doesn't see their own:\n%s", p)
	}
	a.store.SetNextRideCard(nextRideAll)
	if card := do(t, h, karlIn, "GET", "/calendar/next?after="+o.Key, "", nil).Body.String(); !strings.Contains(card, `</svg><span>2</span></a>`) || !strings.Contains(card, "After the ban") {
		t.Errorf("the author's card:\n%s", card)
	}
	if card := do(t, h, samIn, "GET", "/calendar/next?after="+o.Key, "", nil).Body.String(); strings.Contains(card, "the ban") || strings.Contains(card, `22Z"/></svg><span>`) { // the Comments pill shows no count
		t.Errorf("another member's card:\n%s", card)
	}
	o, _ = a.store.Ride(o.Key)
	if strings.Contains(string(rideCard(o)), "rc-count") {
		t.Error("the ride card counts hidden comments")
	}

	// Emails leave them out; a member's own comment still goes.
	a.mailComments(time.Now().Add(commentMailWait + time.Second))
	a.mailer.bg.Wait()
	if len(got) != 0 {
		t.Fatalf("hidden comments emailed: %v", got)
	}
	comment(t, a, h, samIn, o.Key, "Count me in", nil)
	a.mailComments(time.Now().Add(commentMailWait + time.Second))
	a.mailer.bg.Wait()
	if d := got["dana@example.com"]; len(d) != 1 || strings.Contains(d[0], "the ban") || !strings.Contains(d[0], "Count me in") {
		t.Errorf("dana got %v", d)
	}

	// Admins see them, marked; the member page has Unban.
	if page := do(t, h, admin, "GET", "/admin/rides/"+o.Key, "", nil).Body.String(); !strings.Contains(page, ">Hidden</span>") || !strings.Contains(page, "Unban") {
		t.Errorf("admin ride page:\n%s", page)
	}
	mp := do(t, h, admin, "GET", "/admin/members/"+strconv.Itoa(karl.ID), "", nil).Body.String()
	if !strings.Contains(mp, ">Shadowbanned</span>") || !strings.Contains(mp, `action="`+ban+`"`) {
		t.Errorf("member page:\n%s", mp)
	}
	ct, body = form(url.Values{"on": {"0"}})
	if loc := do(t, h, admin, "POST", ban, ct, body).Header().Get("Location"); loc != "/admin/members/"+strconv.Itoa(karl.ID)+"?ok=unbanned" {
		t.Errorf("after Unban: %q", loc)
	}
	if p := do(t, h, samIn, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String(); !strings.Contains(p, "Before the ban") || !strings.Contains(p, "After the ban") {
		t.Errorf("unbanned comments still hidden:\n%s", p)
	}
}

// A comment adds to the week's count in stats.json, and nothing else.
func TestRideCommentsCounted(t *testing.T) {
	a, h, _, o, _, karl, _, _ := commentApp(t)
	comment(t, a, h, karl, o.Key, "Hi", nil)
	n := 0
	for _, w := range a.stats.Weeks() {
		n += w.Comments
	}
	if n != 1 {
		t.Errorf("comments counted: %d", n)
	}
}
