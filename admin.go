package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const sessionCookie = "pv_admin"

type adminView struct {
	Title, Tab, Flash, Error, SiteURL string
	Me                                string // the logged-in admin's name
	CanRefund                         bool
	IsBoard                           bool   // on the board or president (permissions.go)
	IsPresident                       bool   // the president or the setup password
	AudiencePick                      string // Send an email's Send to, picked by a link (?to=)
	AboutEvents                       bool   // and its About: rides and events
	Nav                               adminNav
	InApp                             bool             // the admin app's frame: its Home bar, not the menu bar (appframe.go)
	Dashboard                         *dashboardView   // Home
	App                               *adminAppView    // the admin phone app's home (adminapp.go)
	Jobs                              *appJobsView     // the app's phone jobs: Rides today, Approvals, Mark paid (appjobs.go)
	Guide                             *guideView       // the How the site works page
	Stats                             *statsView       // the Stats page
	Money                             *moneyView       // the Treasurer tab (treasureradmin.go)
	Answer                            *answerView      // a spending request answered from the email (requestanswer.go)
	Kit                               *kitAdminView    // Website → Club kit (kitadmin.go)
	RSVP                              *rsvpAdminView   // Email → RSVPs (rsvpadmin.go)
	Surveys                           *surveyAdminView // Email → Surveys (surveyadmin.go)
	EmailPieces                       []autoPiece      // Send an email: the {pieces} filled in for each member
	CSS                               template.CSS
	PhotoJS                           template.JS // photos.js (photos shrink before they upload) and ridestarts.js
	Year                              int
	// Members tab
	Q, Dues       string // search text; standing filter: "", "paid", "unpaid", "list" (memberstanding.go), "unconfirmed"
	Members       []Member
	MemberPage    *memberView  // one member's page
	Signed        map[int]bool // members who signed their own waiver for Year
	Active, Unsub int          // Email tab: on the email list / unsubscribed
	Paid, Unpaid  int          // members paid for Year / paid before or joined, not paid yet
	List, Total   int          // Members tab: never paid; everyone on the list
	Unconfirmed   int          // Members tab: email not confirmed yet
	Allowance     emailAllowance
	// Waivers tab: Year's signed waivers, and who hasn't signed: active
	// members and the adults on their Family plans
	Waivers     []Waiver
	Unsigned    []unsignedRider
	WaiverYears []int
	Show        string // "", "signed", "unsigned"
	Waiver      *Waiver
	WaiverHTML  template.HTML // the text that Waiver's member signed
	RideWaivers []RideWaiver  // Waivers tab, First rides: Year's ride waivers
	RideWaiver  *RideWaiver   // one signed ride waiver
	RideMember  *Member       // the member it's tied to
	// Rides → Loaner bikes: the fleet, and requests waiting, confirmed for
	// rides coming up, and the latest others.
	LoanerBikes                                []LoanerBike
	LoanersWaiting, LoanersComing, LoanersPast []LoanerRequest
	// Photos to review and Gallery tabs
	Batches   []submittedBatch // with photos waiting for review
	Reviewed  []submittedBatch
	Albums    []Album
	AlbumList *albumListView
	ClubPIN   string
	APIOn     bool // the calendar API key is set
	Album     *albumAdmin
	// CanManage: the logged-in admin may delete members and remove admins
	// (the president, or whoever has the server's setup password).
	CanManage bool
	// CanNamePresident: the logged-in admin may choose who is president.
	CanNamePresident bool
	// Email tab
	EmailOverview *emailOverview // Email → Overview (emailoverview.go)
	Alerts        *alertsView    // Email → Write → Phone alert (pushalerts.go)
	IssueSends    []Campaign     // the times a newsletter issue was emailed
	Audiences     []audienceOption
	Busy          []Campaign // emails to members waiting for their time, sending or paused, on Write
	Draft         EmailDraft
	Welcome       WelcomeEmail
	Moved         EmailDraft // the site-move email (moved.go)
	MovedOn       bool       // the site-move email hasn't been deleted: its buttons show
	Auto          *autoView  // Email → Automations (automations.go)
	TestTo        string
	Live, Sending bool
	// Newsletter tab
	Issues       []Issue
	Issue        Issue
	MonthLive    *Issue        // another issue already published for Issue's month
	IssueRides   ridesView     // what the issue's rides block shows right now
	EventChoices []eventChoice // what its Event blocks can show
	Months       []monthOption
	NewMonth     int
	NewYear      int
	// Minutes tab
	Minutes    []Minutes
	CanConvert bool // LibreOffice is on the server, so Word files become PDFs
	// Instagram tab
	Instagram     []string
	InstagramText string
	InstagramLink *InstagramLink
	InstaFeed     []InstaPost
	// Pages and Board tabs
	Pages    []pageRow
	Links    []editorLink // the page editor's and email editor's link box
	Page     pageRow
	PageText string
	Board    []BoardMember
	// Home photos tab
	HomePhotos    []HomePhoto
	MaxHomePhotos int
	Hero          HeroPhoto
	Video         *heroVideoAdmin // Home photos → Top video (herovideo.go)
	// Rides tab
	Series       []RideSeries
	Upcoming     []RideOcc
	Weekdays     []monthOption
	Held         []RideOcc // rides added on the website, waiting for approval
	NextRideCard string    // who gets the home page's next ride card (nextride.go)
	// Rides → Start maps (startpinadmin.go)
	StartsNone, StartsPinned []startRow
	StravaReady              bool
	StravaLink               *StravaLink
	RWGPS                    *rwgpsAdminView  // the Ride with GPS keys (rwgpsadmin.go)
	Garmin                   *garminAdminView // the Garmin app (garmin.go)
	Connections              *connectionsView // Security → Connections (connections.go)
	PaySetup                 *paySetupView    // Stripe and PayPal, on Connections
	APIEnabled               bool
	SeriesForm               seriesForm
	ClubRoutes               []Route      // the Route box's list on ride forms (rideroute.go)
	Signs                    []qrSign     // Signs to print (signs.go)
	History                  *historyView // the ride history page
	// Calendar tab and ride pages
	Month    calMonth
	RideForm rideForm
	// Admins tab, login, and password pages
	Admins     []AdminUser
	AdminRoles map[int]string // each admin's roles on the Board page (boardroles.go)
	BoardPick  []boardChoice  // Board page: members to tie each person to
	Account    AdminUser      // the logged-in admin, or whose password is being set
	SetupLogin bool           // no accounts yet, so the setup password logs in
	Email      string         // typed on the login form
	Token      string         // the password link's secret
	TestLink   string         // in test mode, the password link that would have been emailed
}

// ---- Sessions ----
// Admins log in with their own account (see admins.go), so the newsletter and
// the calendar can show who did what. A login cookie is a signed expiry time
// and the account (or, for the setup password, the name typed at login).
// Changing ADMIN_PASSWORD logs everyone out, since the signing key includes it.

func (a *App) sessionKey() []byte {
	k := sha256.Sum256([]byte("admin\x00" + a.store.Secret() + "\x00" + a.cfg.AdminPassword))
	return k[:]
}

// adminName returns the logged-in admin's name, or false if nobody is logged in.
func (a *App) adminName(r *http.Request) (string, bool) {
	u, ok := a.currentAdmin(r)
	return u.Name, ok
}

// sessionValue returns what the login cookie holds, if it's valid.
func (a *App) sessionValue(r *http.Request) (string, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return "", false
	}
	exp, rest, _ := strings.Cut(c.Value, ".")
	enc, sig, ok := strings.Cut(rest, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(sign(a.sessionKey(), exp+"."+enc))) {
		return "", false
	}
	n, err := strconv.ParseInt(exp, 10, 64)
	name, err2 := base64.RawURLEncoding.DecodeString(enc)
	if err != nil || err2 != nil || time.Now().Unix() >= n {
		return "", false
	}
	return string(name), true
}

func (a *App) loggedIn(r *http.Request) bool {
	_, ok := a.adminName(r)
	return ok
}

// setSession logs someone in: who is an account (accountSession) or, for
// the setup password, a name.
func (a *App) setSession(w http.ResponseWriter, who string, maxAge int) {
	exp := strconv.FormatInt(time.Now().Add(time.Duration(maxAge)*time.Second).Unix(), 10)
	enc := base64.RawURLEncoding.EncodeToString([]byte(who))
	value := exp + "." + enc + "." + sign(a.sessionKey(), exp+"."+enc)
	if maxAge < 0 {
		value = ""
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/admin", MaxAge: maxAge,
		HttpOnly: true, Secure: strings.HasPrefix(a.cfg.SiteURL, "https://"), SameSite: http.SameSiteLaxMode,
	})
}

// sameOrigin blocks form posts coming from other websites.
func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		o = r.Header.Get("Referer")
	}
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	return err == nil && u.Host == r.Host
}

func (a *App) auth(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.loggedIn(r) {
			if r.Method == http.MethodGet {
				http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
			} else {
				http.Error(w, "Your login expired. Log in again.", http.StatusUnauthorized)
			}
			return
		}
		if r.Method == http.MethodPost && !sameOrigin(r) {
			http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		h(w, r)
	})
}

func (a *App) renderAdmin(w http.ResponseWriter, r *http.Request, status int, name string, v adminView) {
	v.CSS, v.SiteURL, v.PhotoJS = a.site.adminCSS, a.cfg.SiteURL, a.site.photoJS
	v.Me, _ = a.adminName(r)
	if v.Tab == "kit" || v.Tab == "payments" {
		v.CanRefund = a.canRemoveMoney(r)
	}
	v.IsBoard, v.IsPresident = a.isBoard(r), a.level(r) == levelPresident
	v.MovedOn = !a.store.BuiltinRemoved("moved")
	v.InApp = inApp(r)
	if name == "ride" || name == "series" || name == "rides" {
		v.ClubRoutes = a.store.ClubRoutes() // the Route box's list (rideroute.go)
	}
	if v.Tab != "" {
		items, requests := a.attentionFor(r)
		v.Nav = a.adminNavFor(&v, items, requests)
		if v.Dashboard != nil {
			v.Dashboard.Items = withReturn(items, v.Nav.Home)
		}
	}
	var buf bytes.Buffer
	if err := a.site.admin.ExecuteTemplate(&buf, name, v); err != nil {
		log.Printf("admin template %s: %v", name, err)
		http.Error(w, "Something went wrong.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	a.setSession(w, "", -1)
	http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
}

// ---- Flash messages (passed as short codes in the URL after an action) ----

var flashText = map[string]string{
	"added":                "Member added.",
	"exists":               "That email is already on the list.",
	"deleted":              "Member deleted.",
	"record-saved":         "Membership record saved.",
	"renewed":              "Renewed for another year.",
	"moved-saved":          "Site-move email saved.",
	"member-saved":         "Changes saved.",
	"family-added":         "Added to the family plan. They’ll get club emails, and their waiver link once the dues are paid.",
	"family-saved":         "Saved.",
	"family-removed":       "Removed from the family plan.",
	"sending":              "Sending now. It keeps going in the background, so you can close this page.",
	"stopped":              "Sending stopped.",
	"resumed":              "Sending resumed.",
	"welcome":              "Welcome email saved.",
	"auto-saved":           "Saved.",
	"auto-paused":          "Paused: it won’t send until you resume it.",
	"auto-resumed":         "Resumed: it sends again.",
	"auto-removed":         "Removed.",
	"auto-restored":        "Put back.",
	"paid":                 "Marked as paid.",
	"paid-welcome":         "Marked as paid, and their welcome email is on its way.",
	"paid-wait":            "Marked as paid. Their welcome email goes once they confirm their email, from the link we sent them.",
	"paid-wait-links":      "Marked as paid, and the other adults on their family membership were emailed links to sign their waivers. Their welcome email goes once they confirm their email, from the link we sent them.",
	"paid-links":           "Marked as paid. The other adults on their family membership were emailed links to sign their waivers.",
	"paid-welcome-links":   "Marked as paid. Their welcome email is on its way, and the other adults on their family membership were emailed links to sign their waivers.",
	"unpaid":               "Marked as not paid.",
	"loggedin":             "",
	"discarded":            "Draft discarded.",
	"reused":               "Copied into the draft below.",
	"drafted":              "An email about the newsletter is ready below. Check it, send yourself a test, then send it.",
	"kit-drafted":          "The kit email is ready below, with each member’s own order link as a button. Pick who gets it, send yourself a test, then send it.",
	"kit-saved":            "Saved.",
	"rsvp-saved":           "Saved.",
	"rsvp-drafted":         "The invitation is ready below, with each member’s own RSVP link as the button. Pick who gets it, send yourself a test, then send it.",
	"rsvp-closed":          "No more RSVPs: the page now says they’re closed.",
	"rsvp-opened":          "Taking RSVPs again.",
	"rsvp-restored":        "Put back.",
	"survey-saved":         "Saved.",
	"survey-closed":        "Closed: the page no longer takes answers.",
	"survey-opened":        "Taking answers again.",
	"survey-restored":      "Put back.",
	"kit-item":             "Saved.",
	"kit-restored":         "Put back.",
	"kit-round":            "Next year’s order is ready. Last year’s orders are under Orders.",
	"kit-paid":             "Marked as paid.",
	"kit-unpaid":           "Marked as not paid.",
	"kit-stage":            "Saved.",
	"copied":               "This is a new draft copied from the other one. Edit away: the original is unchanged.",
	"instagram":            "Saved. Pages with Instagram posts show these now.",
	"page-saved":           "Saved. The page is updated on the website.",
	"page-reset":           "Done. The page is back to the GitHub version.",
	"page-created":         "Page added, and it’s live at the address above. Replace the sample text with your own and save.",
	"page-deleted":         "Page deleted.",
	"board":                "Saved. The board page is updated.",
	"home-photos":          "Saved. The home page is updated.",
	"hero":                 "Saved. The top photo on the home page is updated.",
	"video-added":          "Uploaded. It’s live.",
	"video-removed":        "Removed.",
	"submitted-rejected":   "Rejected. They’re deleted in 30 days; until then they’re under Already reviewed, where you can put them back.",
	"submitted-restored":   "Put back, ready to review.",
	"submitted-unapproved": "Taken back out of the gallery, ready to review again.",
	"photos-restored":      "Put back.",
	"album-new":            "Album started. Upload photos into it below, or approve shared photos into it on Photos to review.",
	"album-saved":          "Saved.",
	"album-cover":          "That photo is the album’s cover now.",
	"album-feature":        "This is the featured album now: it shows first, and big, on the gallery page.",
	"album-unfeature":      "This album isn’t featured any more.",
	"album-hide":           "Hidden from the website. Its photos can still go in the newsletter.",
	"album-show":           "On the website again.",
	"album-undone":         "Undone.",
	"album-deleted":        "Album deleted.",
	"photos-moved":         "Moved to the other album.",
	"pin-saved":            "Saved. Members who type this PIN skip the review for photos and rides.",
	"pin-off":              "The PIN is off. Shared photos and rides added without Strava wait for review.",
	"waiver-deleted":       "Waiver deleted.",
	"mail-stopped":         "Not sent.",
	"mail-sent":            "Club email sent.",
	"loaner-confirmed":     "Confirmed. The rider has been emailed.",
	"loaner-declined":      "Declined. The rider has been emailed.",
	"loaner-cancelled":     "Cancelled. The rider has been emailed, and the bike is free for that ride.",
	"bike-saved":           "Saved.",
	"bike-removed":         "Bike removed.",
	"connected":            "Strava is connected, and the club’s events are on the calendar.",
	"connected-error":      "Strava is connected, but reading the club’s events didn’t work. See the error below.",
	"disconnected":         "Strava disconnected. Events already imported stay on the calendar.",
	"synced":               "The club’s Strava events are up to date.",
	"igconnected":          "Instagram is connected. Pages with Instagram posts show the club’s posts in the site’s own layout now.",
	"igconnected-error":    "Instagram is connected, but reading the posts didn’t work. See the error below.",
	"igdisconnected":       "Instagram feed removed. Picked posts use Instagram’s embed again.",
	"igsynced":             "The club’s Instagram posts are up to date.",
	"series-added":         "Weekly ride added to the calendar.",
	"series-saved":         "Weekly ride saved. Its dates from today on are updated.",
	"ride-saved":           "Saved. The club is emailed about a new date, time, or start, but not about leaders.",
	"ride-added":           "Added to the calendar. The club has been emailed.",
	"weekly-added":         "Added. It repeats every week, and the club has been emailed. To change every date at once, use “change every week” below.",
	"ride-deleted":         "Ride deleted.",
	"mappin-saved":         "Map pin saved.",
	"ride-approved":        "Approved. The ride is on the calendar now.",
	"cancelled":            "Ride cancelled. The club has been emailed.",
	"restored":             "Ride is back on the calendar.",
	"on":                   "Marked as on.",
	"rider-removed":        "Removed from the ride.",
	"comment-removed":      "Comment removed.",
	"shadowbanned":         "Shadowbanned.",
	"unbanned":             "Unbanned.",
	"next-ride-saved":      "Saved.",
	"setup":                "You’re logged in with the setup password. Add yourself and the other admins below: each gets an email to choose their own password, and from then on everyone logs in with their email.",
	"invited":              "Added. They’ve been emailed a link to choose their password.",
	"link-sent":            "A new password link is on its way.",
	"admin-removed":        "Admin removed. They can’t log in anymore.",
	"money-added":          "Added.",
	"money-saved":          "Saved.",
	"money-paid":           "Marked paid.",
	"money-restored":       "Put back.",
	"money-dues":           "Saved.",
	"money-budget":         "Saved.",
	"money-report-saved":   "Saved for the meeting.",
	"request-sent":         "Sent for approval.",
	"request-ok":           "Approved.",
	"request-approved":     "Approved. It’s on Expenses now.",
	"request-rejected":     "Rejected.",
	"request-bought":       "Saved. The line on Expenses is updated.",
	"president":            "Saved. The president is marked below, and is the one admin who can remove admins, delete members and remove automated emails.",
	"password-set":         "Your password is set. Next time, log in with your email and this password.",
	"paypal-saved":         "Saved.",
	"password-changed":     "Password changed. Any other devices you were logged in on are logged out.",
	"series-deleted":       "Weekly ride removed. Dates that already had a leader stay on the calendar.",
	"leader":               "Saved.",
	"pay-setup":            "Saved.",
	"rwgps":                "Saved.",
	"strava-app":           "Saved.",
	"rwgps-app":            "Saved.",
	"garmin-app":           "Saved.",
	"minutes-added":        "Minutes uploaded.",
	"minutes-converted":    "Uploaded, and turned into a PDF so anyone can read it in their browser. The Word file is kept too.",
	"minutes-word":         "Uploaded as a Word file: the server can’t turn it into a PDF yet, so people need Word to open it.",
	"minutes-deleted":      "Minutes deleted.",
	"created":              "New draft started. Replace the text and photos, then preview and publish.",
	"saved":                "Saved. It isn’t public until you publish it.",
	"updated":              "Saved. The live newsletter is updated.",
	"published":            "Published. It’s live on the website now.",
	"unpublished":          "Unpublished. It’s hidden from the website.",
	"issue-deleted":        "Issue deleted.",
}

var errorText = map[string]string{
	"mail-gone":         "That club email isn’t waiting anymore.",
	"none-ticked":       "Tick the photos first.",
	"photo-gone":        "That photo is already gone. Reload the page.",
	"name":              "Enter a name.",
	"email":             "Enter a valid email address.",
	"phone":             "Enter a phone number with its area code, like 301-555-0123.",
	"emergency":         "Enter the emergency contact’s name.",
	"emergency-phone":   "Enter the emergency contact’s phone number, with its area code.",
	"president-only":    "Only the president can do that.",
	"refund":            "Refund could not be confirmed. Check the payment in Stripe before retrying.",
	"treasurer-only":    "Only the treasurer or the president can remove that.",
	"pay-secret":        "A Stripe secret key starts with sk_ or rk_.",
	"pay-secret-no":     "Stripe didn’t accept that secret key.",
	"pay-webhook":       "A Stripe signing secret starts with whsec_.",
	"pay-paypal":        "A PayPal link starts with https://.",
	"rwgps-both":        "Enter both the API key and the auth token.",
	"strava-app":        "Enter the Client ID (a number) and the Client Secret.",
	"rwgps-app":         "Enter the Client ID and the Client Secret.",
	"garmin-app":        "Enter the Client ID and the Client Secret.",
	"rwgps-no":          "Ride with GPS didn’t accept that key and token.",
	"rwgps-blocked":     "Ride with GPS is turning the server away. Ask developers@ridewithgps.com to allow it.",
	"rwgps-down":        "Ride with GPS didn’t answer. Try again in a few minutes.",
	"board-only":        "Only board members can do that.",
	"loaner-answered":   "That request was already answered.",
	"bike-size":         "Enter the bike’s size.",
	"bike-booked":       "That bike is held for a ride coming up. Cancel the request first.",
	"bike-held-off":     "Saved as not available. It’s still reserved for a ride coming up: cancel that request.",
	"money-gone":        "That was removed.",
	"money-meeting":     "Pick the meeting date.",
	"money-fee":         "Type the fee like 3.49 and 0.49.",
	"request-not-yours": "That isn’t waiting for you.",
	"request-reason":    "Say why it’s rejected.",
	"paypal-email":      "Type the whole PayPal email, like name@example.com.",
	"request-limit":     "Type the amount, like 50.",
	"bad-years":         "Type the years paid as four-digit years, like 2024, 2025.",
	"bad-date":          "That join date isn’t a date.",
	"file":              "Choose a CSV file to import.",
	"csv":               "That file couldn’t be read as a CSV. Export it from your spreadsheet as “CSV” and try again.",
	"nocol":             "Couldn’t find an email column in that file.",
	"no-orders":         "That orders file has no paid membership orders in it.",
	"empty":             "Add a subject and a message first.",
	"welcome":           "The welcome email needs a subject and a message.",
	"save":              "Couldn’t save. Check the server log.",
	"autorenew":         "Auto-renew isn’t fully off.",
	"autorenew-delete":  "Not deleted: their auto-renew isn’t fully off.",
	"autorenew-kept":    "Some weren’t deleted: their auto-renew isn’t fully off.",
	"kit-date":          "Enter the last day as a date.",
	"kit-noclose":       "Pick a last day to order before taking orders.",
	"kit-past":          "That last day has passed. Pick a later one.",
	"rsvp-title":        "Give the invitation a name.",
	"rsvp-date":         "Enter the dates as dates.",
	"rsvp-gone":         "That invitation isn’t here any more.",
	"survey-title":      "Give the survey a name.",
	"survey-date":       "Enter the last day as a date.",
	"survey-gone":       "That survey isn’t here any more.",
	"survey-blank":      "Saved. Some questions still need words, or two choices or more.",
	"survey-photo":      "That picture didn’t upload. Use a JPG, PNG or WebP photo under 20 MB.",
	"rsvp-draft":        "There’s already an unsent email here, so the invitation didn’t replace it. Send it, or press Discard draft, then try again.",
	"kit-pay":           "The pay link should start with https://, like https://paypal.me/paxvelo.",
	"kit-off":           "The survey thank-you should be an amount, like 10.",
	"kit-survey":        "Pick a survey and an amount for the survey thank-you.",
	"kit-amount":        "Enter prices in dollars, like 70 or 69.50.",
	"kit-photo":         "That photo couldn’t be used. Try a JPG or PNG.",
	"kit-model":         "That 3D model couldn’t be used. Upload the .glb file.",
	"kit-print":         "That print file couldn’t be used. Try a PNG or JPG under 20 MB.",
	"reuse-draft":       "There’s already an unsent email here, so the old one didn’t replace it. Send it, or press Discard draft, then try again.",
	"kit-draft":         "There’s already an unsent email here, so the kit email didn’t replace it. Send it, or press Discard draft, then try again.",
	"test-to":           "Type the email address to send the test to.",
	"test-failed":       "The test didn’t send. The sent log on Email → Overview says why.",
	"not-published":     "Publish the issue first: the email links to it on the website.",
	"nobody":            "Nobody is in that group, so nothing was sent.",
	"send-at":           "Pick a date and time still to come (Eastern) to send it.",
	"no-member":         "That member isn’t on the list anymore.",
	"email-taken":       "Another member already has that email. Nothing was changed.",
	"not-family":        "Other adults can only be added to a Family plan.",
	"family-full":       "A family membership has room for " + strconv.Itoa(maxHousehold) + " more adults.",
	"adult-listed":      "That adult is already on this family plan.",
	"adult-name":        "Enter the first and last name of the adult.",
	"adult-email":       "Enter the adult’s email address.",
	"adult-self":        "That’s the member’s own email. Use the adult’s own address.",
	"month":             "Choose a month and year.",
	"series":            "A weekly ride needs a name, a day, and a start time.",
	"ends":              "The last date has to be a date after the weekly ride starts, or empty.",
	"route":             routeProblem,
	"mappin":            pinProblem,
	"event-link":        eventLinkProblem,
	"connect":           "Connecting to Strava didn’t work. Try again.",
	"sync":              "Reading the club’s events from Strava didn’t work. See the error below.",
	"nostrava":          "Add the Strava API settings to paxvelo.conf first (docs/rides.md, “Strava import”).",
	"igfeed":            "That isn’t a Behold feed link. Copy it from the feed in Behold; it starts with https://feeds.behold.so/.",
	"igconnect":         "Reading that feed didn’t work. Check the link in Behold and try again.",
	"igsync":            "Reading the Instagram posts didn’t work. See the error below.",
	"season":            "Pick both season dates, or neither.",
	"noride":            "That ride isn’t on the calendar anymore.",
	"page-title":        "Give the new page a title.",
	"page-address":      "The address can only use lowercase letters, numbers, and dashes, like group-ride-etiquette.",
	"page-taken":        "That address is already used. Pick a different title or address.",
	"admin-exists":      "There’s already an admin with that email.",
	"invite":            "Added, but the email didn’t send. Check the email settings, then press “Send a new link” next to their name.",
	"remove-self":       "You can’t remove yourself. Ask another admin to.",
	"current":           "Your current password isn’t right, so it wasn’t changed.",
	"short":             "Use at least 10 characters for your new password.",
	"mismatch":          "The two new passwords don’t match.",
	"date":              "Enter the meeting date.",
	"nofile":            "Choose the minutes file to upload.",
	"bigfile":           "That file is too big. Minutes can be up to 20 MB.",
	"bigphotos":         "Those photos are too big together. Add a few at a time.",
	"video-upload":      "The upload didn’t go through. Try again.",
	"video-type":        "That isn’t a video file.",
	"video-none":        "Pick a video to upload.",
	"video-bad":         "That file isn’t a video ffmpeg can read.",
	"video-codec":       "That video isn’t AV1. Export it as AV1 in an MP4.",
	"video-wide":        "The computer video has to be wider than it is tall.",
	"video-tall":        "The phone video has to be taller than it is wide.",
	"video-noff":        "ffmpeg isn’t installed on the server.",
	"gone":              "That issue was deleted.",
	"gallery-date":      "That date isn’t right. Fix it or clear it, then try again.",
	"album-title":       "Give the album a name.",
	"album-photos":      "Choose what happens to the album’s photos first.",
	"pin-short":         "Make the PIN 4 to 40 characters.",
	"album-pick":        "Pick an album for the photos, or type a name for a new one.",
	"album-gone":        "That album was deleted.",
	"gallery-by":        "Say who took the photos.",
	"none-chosen":       "Choose some photos first.",
	"toomany":           "Upload up to 200 photos at a time.",
	"bigupload":         "Those photos are too big to send together. Upload fewer at a time.",
	"diskfull":          "The server is nearly out of space (under 2 GB free), so uploads are stopped. Delete some photos or ask whoever runs the server to add space.",
	"draft":             "There’s already an unsent email here, so the newsletter announcement didn’t replace it. Send it, or press Discard draft, then try “Email members about it” again.",
}

func flashFrom(r *http.Request) (flash, errMsg string) {
	q := r.URL.Query()
	if code := q.Get("ok"); code == "imported" {
		n, _ := strconv.Atoi(q.Get("n"))
		d, _ := strconv.Atoi(q.Get("d"))
		b, _ := strconv.Atoi(q.Get("b"))
		flash = fmt.Sprintf("Imported %d new %s.", n, plural(n, "member", "members"))
		if d > 0 {
			flash += fmt.Sprintf(" %d already on the list.", d)
		}
		if b > 0 {
			flash += fmt.Sprintf(" %d %s skipped (no valid email).", b, plural(b, "row", "rows"))
		}
	} else if code == "issue-tested" {
		flash = "Test sent to " + q.Get("to") + ". Check that inbox: it’s the email members get, marked [Test]."
	} else if code == "scheduled" {
		flash = "Scheduled for " + q.Get("at") + ". Stop it below to cancel."
	} else if code == "issue-scheduled" {
		flash = "Newsletter scheduled for " + q.Get("at") + ". Stop it to cancel."
	} else if code == "issue-sending" {
		n, _ := strconv.Atoi(q.Get("n"))
		flash = fmt.Sprintf("Sending the newsletter to %d %s. It keeps going in the background; follow it below or on Email → Overview.", n, plural(n, "member", "members"))
	} else if code == "paid-many" {
		n, _ := strconv.Atoi(q.Get("n"))
		welcomes, _ := strconv.Atoi(q.Get("w"))
		flash = fmt.Sprintf("Marked %d %s as paid.", n, plural(n, "member", "members"))
		if welcomes > 0 {
			flash += fmt.Sprintf(" %d welcome %s on the way.", welcomes, plural(welcomes, "email is", "emails are"))
		}
	} else if code == "moved" {
		n, _ := strconv.Atoi(q.Get("n"))
		flash = fmt.Sprintf("Sent the site-move email to %d %s. Anyone not paid up was marked paid.", n, plural(n, "member", "members"))
	} else if code == "deleted-many" {
		n, _ := strconv.Atoi(q.Get("n"))
		flash = fmt.Sprintf("Deleted %d %s.", n, plural(n, "person", "people"))
	} else if code == "event-added" {
		flash = "The event is in this issue, after the rides. Add a few words if you like, then save."
	} else if code == "newsletter-added" {
		flash = newsletterAdded(q)
	} else if code == "gallery-added" {
		flash = galleryAdded(q)
	} else if code == "gallery-uploaded" {
		flash = galleryUploaded(q)
	} else if code == "home-photos" {
		added, _ := strconv.Atoi(q.Get("added"))
		removed, _ := strconv.Atoi(q.Get("removed"))
		flash = homePhotosSaved(added, removed)
	} else {
		flash = flashText[code]
	}
	return flash, errorText[q.Get("err")]
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func back(w http.ResponseWriter, r *http.Request, to string) {
	if r.Header.Get(alertActionHeader) == "1" {
		// A button on an admin alert (sw.js): where it would have gone, so
		// the phone can tell it worked (ok=) or open the page (err=).
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(map[string]string{"to": to})
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// alertActionHeader marks a post from a button on an admin alert.
const alertActionHeader = "X-Alert-Action"

// ---- Members ----

func (a *App) membersPage(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	dues := r.URL.Query().Get("dues")
	v := adminView{Title: "Members", Tab: "members", Q: q, Dues: dues, Year: a.cfg.ThisYear(), CanManage: a.isBoard(r)}
	v.Signed = a.store.SignedWaivers(v.Year)
	v.Flash, v.Error = flashFrom(r)
	if kept := r.URL.Query().Get("kept"); kept != "" && r.URL.Query().Get("err") == "autorenew-kept" {
		var names []string
		for _, id := range splitInts(kept) {
			if m, ok := a.store.MemberByID(id); ok {
				names = append(names, m.Name)
			}
		}
		if len(names) > 0 {
			v.Error = "Not deleted, auto-renew not fully off: " + strings.Join(names, ", ") + "."
		}
	}
	if r.URL.Query().Get("ok") == "orders" {
		v.Flash = a.ordersFlash(r)
	}
	lq := strings.ToLower(q)
	for _, m := range a.store.Members() {
		st, pending := m.Standing(), m.pendingNews()
		if m.Unconfirmed {
			v.Unconfirmed++
		}
		if !pending { // the other tabs' counts leave out newsletter signups never confirmed
			v.Total++
			switch st {
			case standPaid:
				v.Paid++
			case standUnpaid:
				v.Unpaid++
			default:
				v.List++
			}
			if !m.Active() {
				v.Unsub++
			}
		}
		if lq != "" && !m.matches(lq) {
			continue
		}
		// A newsletter signup never confirmed (often a bot's) shows only under
		// Not confirmed, or in a search, until tidyUnconfirmedNews drops it.
		show := (dues == "" || dues == st) && (!pending || lq != "")
		if dues == "unconfirmed" {
			show = m.Unconfirmed
		}
		if show {
			v.Members = append(v.Members, m)
		}
	}
	a.renderAdmin(w, r, http.StatusOK, "members", v)
}

// matches reports whether a member's name, email, or phone number contains
// the (lowercase) search text.
func (m Member) matches(lq string) bool {
	digits := phoneDigits(lq)
	return strings.Contains(strings.ToLower(m.Name), lq) || strings.Contains(m.Email, lq) ||
		(len(digits) >= 3 && strings.Contains(phoneDigits(m.Phone), digits))
}

// markPaid records (or undoes) this year's dues for a member, usually right
// after PayPal emails the club about a payment.
func (a *App) markPaid(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	paid := r.FormValue("paid") == "1"
	code, err := "unpaid", error(nil)
	switch {
	case r.FormValue("paid") == "renew": // paid up already, paying for the next year early
		code = "renewed"
		_, err = a.store.Pay(id, true)
	case paid:
		code, err = a.payMember(id)
	default:
		err = a.store.Unpay(id)
	}
	if err != nil {
		back(w, r, "/admin/members?err=save")
		return
	}
	to := "/admin/members?ok=" + code
	// Back to Home or the member's page, or keep the admin's search and filter in place.
	if ret := r.FormValue("return"); listReturns[ret] {
		to = ret + "?ok=" + code
	} else if ret == "/admin/members/"+strconv.Itoa(id) {
		to = ret + "?ok=" + code
	} else if ret != "" {
		if u, err := url.Parse(ret); err == nil {
			q := u.Query()
			q.Set("ok", code)
			to = "/admin/members?" + q.Encode()
		}
	}
	back(w, r, to)
}

func (a *App) addMember(w http.ResponseWriter, r *http.Request) {
	d, problem := joinDetails(r, false)
	if problem != "" {
		back(w, r, "/admin/members?err="+problem)
		return
	}
	year := a.cfg.ThisYear()
	m, res, err := a.store.Join(d, year)
	if err == nil && r.FormValue("paid") != "" {
		_, err = a.store.Pay(m.ID, false)
	}
	switch {
	case err != nil:
		back(w, r, "/admin/members?err=save")
	case res == AlreadyMember:
		back(w, r, "/admin/members?ok=exists")
	default:
		back(w, r, "/admin/members?ok=added")
	}
}

// deleteMember takes someone off the list for good. Only the board can.
func (a *App) deleteMember(w http.ResponseWriter, r *http.Request) {
	if !a.isBoard(r) {
		back(w, r, "/admin/members?err=board-only")
		return
	}
	id, _ := strconv.Atoi(r.PathValue("id"))
	if _, kept := a.stopAutoRenews([]int{id}); len(kept) > 0 {
		back(w, r, "/admin/members/"+strconv.Itoa(id)+"?err=autorenew-delete#dues")
		return
	}
	if err := a.store.DeleteMember(id); err != nil {
		back(w, r, "/admin/members?err=save")
		return
	}
	a.dropUnusedMemberPhotos()
	back(w, r, "/admin/members?ok=deleted")
}

func (a *App) exportCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="paxvelo-members-`+time.Now().In(a.cfg.Location).Format("2006-01-02")+`.csv"`)
	cw := csv.NewWriter(w)
	cw.Write([]string{"Name", "Email", "Phone", "Emergency contact", "Emergency phone", "Plan", "Riding", "Dues paid up", "Years paid", "Joined", "Status"})
	for _, m := range a.store.Members() {
		status := "Active"
		if !m.Active() {
			status = "Unsubscribed"
		}
		paid := "No"
		if m.Paid() {
			paid = "Yes"
		}
		years := make([]string, len(m.PaidYears))
		for i, y := range m.PaidYears {
			years[i] = strconv.Itoa(y)
		}
		cw.Write([]string{csvSafe(m.Name), csvSafe(m.Email), csvSafe(m.Phone), csvSafe(m.EmergencyName), csvSafe(m.EmergencyPhone), csvSafe(m.PlanName()), csvSafe(m.LevelName()), paid, strings.Join(years, " "),
			m.Joined.In(a.cfg.Location).Format("2006-01-02"), status})
	}
	cw.Flush()
}

func (a *App) importCSV(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
	f, _, err := r.FormFile("file")
	if err != nil {
		back(w, r, "/admin/members?err=file")
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		back(w, r, "/admin/members?err=file")
		return
	}
	// A Squarespace orders export sets dues from payment dates (orders.go).
	if records, err := readCSV(bytes.NewReader(data)); err == nil && len(records) > 0 && isOrdersExport(records[0]) {
		a.importOrders(w, r, records)
		return
	}
	rows, bad, err := parseImport(bytes.NewReader(data))
	if err != nil {
		code := "csv"
		if errors.Is(err, errNoEmailColumn) {
			code = "nocol"
		}
		back(w, r, "/admin/members?err="+code)
		return
	}
	// Optionally bring over only people with a membership, now or in the past.
	who := r.FormValue("who")
	var list []Member
	for _, row := range rows {
		if (who == "current" && !row.membership) || (who == "members" && !row.membership && !row.paidBefore) {
			continue
		}
		list = append(list, row.Member)
	}
	added, dup, err := a.store.Import(list)
	if err != nil {
		back(w, r, "/admin/members?err=save")
		return
	}
	back(w, r, fmt.Sprintf("/admin/members?ok=imported&n=%d&d=%d&b=%d", added, dup, bad))
}

var errNoEmailColumn = errors.New("no email column")

// importRow is one person from an uploaded spreadsheet.
type importRow struct {
	Member
	membership bool // the file says they hold a membership now
	paidBefore bool // the file shows past dues payments
}

var yearRe = regexp.MustCompile(`\b(20\d\d)\b`)

// importDate understands Squarespace dates ("October 7, 2025 at 7:49:38 AM EDT")
// and plain ones ("2025-10-07").
func importDate(s string) time.Time {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, " at "); i > 0 {
		s = s[:i]
	}
	for _, layout := range []string{"January 2, 2006", "2006-01-02", "1/2/2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Add(12 * time.Hour).UTC()
		}
	}
	return time.Time{}
}

// parseImport reads a member list exported from Squarespace, a spreadsheet,
// or this site's own export. It needs an email column and picks up whatever
// else it recognizes: names, phone numbers, emergency contacts, plan, years
// paid, join date, and opt-outs.
func parseImport(r io.Reader) (rows []importRow, bad int, err error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	cr.TrimLeadingSpace = true
	records, err := cr.ReadAll()
	if err != nil {
		return nil, 0, err
	}
	if len(records) == 0 {
		return nil, 0, errNoEmailColumn
	}
	names := map[string]string{
		"email": "email", "email address": "email", "e-mail": "email", "email_address": "email",
		"name": "name", "full name": "name", "full_name": "name", "fullname": "name", "member name": "name",
		"first name": "first", "first_name": "first", "firstname": "first", "first": "first",
		"last name": "last", "last_name": "last", "lastname": "last", "last": "last", "surname": "last",
		"plan": "plan", "membership": "plan", "membership type": "plan", "member areas": "plan",
		"phone": "phone", "phone number": "phone", "mobile": "phone", "cell": "phone", "cell phone": "phone",
		"billing phone number": "phone2", "shipping phone number": "phone2",
		"emergency contact": "ename", "emergency contact name": "ename",
		"emergency phone": "ephone", "emergency contact phone": "ephone",
		"years paid": "years", "last order date": "lastorder",
		"customer since": "firstorder", "order count": "orders",
		"joined": "joined", "member since": "joined", "created on": "created",
		"status": "status", "accepts email marketing": "consent",
	}
	col := map[string]int{}
	header := make([]string, len(records[0]))
	for i, h := range records[0] {
		header[i] = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))
		if key := names[header[i]]; key != "" {
			if _, taken := col[key]; !taken {
				col[key] = i
			}
		}
	}
	if _, ok := col["email"]; !ok {
		for i, h := range header {
			if strings.Contains(h, "email") {
				col["email"] = i
				break
			}
		}
	}
	start := 1
	if _, ok := col["email"]; !ok {
		// No header row: use whichever column holds an email address.
		start = 0
		for i, v := range records[0] {
			if strings.Contains(v, "@") {
				col["email"] = i
				break
			}
		}
		if _, ok := col["email"]; !ok {
			return nil, 0, errNoEmailColumn
		}
		for i := range records[0] {
			if i != col["email"] {
				col["name"] = i
				break
			}
		}
	}
	for _, rec := range records[start:] {
		get := func(key string) string {
			if i, ok := col[key]; ok && i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		email, ok := cleanEmail(get("email"))
		if !ok {
			if strings.TrimSpace(strings.Join(rec, "")) != "" {
				bad++
			}
			continue
		}
		name := get("name")
		if name == "" {
			name = get("first") + " " + get("last")
		}
		row := importRow{Member: Member{
			Name: cleanName(name), Email: email,
			Phone:         cleanPhone(or(get("phone"), get("phone2"))),
			EmergencyName: cleanName(get("ename")), EmergencyPhone: cleanPhone(get("ephone")),
		}}
		plan := strings.ToLower(get("plan"))
		row.Plan = "individual"
		if strings.Contains(plan, "family") {
			row.Plan = "family"
		}
		row.membership = plan != ""
		seen := map[int]bool{}
		for _, y := range yearRe.FindAllString(get("years")+" "+get("lastorder")+" "+get("firstorder"), -1) {
			n, _ := strconv.Atoi(y)
			if !seen[n] {
				seen[n] = true
				row.PaidYears = append(row.PaidYears, n)
			}
		}
		sort.Ints(row.PaidYears)
		// Squarespace gives only the first and last order dates, but members
		// pay once a year: when the order count covers every year between
		// them, each of those years was paid.
		if n, _ := strconv.Atoi(get("orders")); len(row.PaidYears) > 0 {
			first, last := row.PaidYears[0], row.PaidYears[len(row.PaidYears)-1]
			if n == last-first+1 && n > len(row.PaidYears) {
				row.PaidYears = row.PaidYears[:0]
				for y := first; y <= last; y++ {
					row.PaidYears = append(row.PaidYears, y)
				}
			}
		}
		row.paidBefore = len(row.PaidYears) > 0
		if row.Joined = importDate(get("joined")); row.Joined.IsZero() {
			row.Joined = importDate(get("created"))
		}
		if strings.EqualFold(get("status"), "unsubscribed") || strings.EqualFold(get("consent"), "false") {
			now := time.Now().UTC()
			row.Unsubscribed = &now
		}
		rows = append(rows, row)
	}
	return rows, bad, nil
}

// backup downloads all the club data, including every member's contact
// details and the admins' password hashes, so only the president can.
func (a *App) backup(w http.ResponseWriter, r *http.Request) {
	if !a.canManage(r) {
		back(w, r, "/admin/security?err=president-only")
		return
	}
	b, err := a.store.Snapshot()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="paxvelo-backup-`+time.Now().In(a.cfg.Location).Format("2006-01-02")+`.json"`)
	w.Write(b)
}

// ---- Email ----

func (a *App) emailView(r *http.Request) adminView {
	v := adminView{
		Title: "Send an email", Tab: "email", Draft: a.store.Draft(),
		Welcome: a.store.Welcome(), Moved: a.store.MovedEmail(), TestTo: a.cfg.AdminEmail, Live: a.mailer.live(), Year: a.cfg.ThisYear(),
		Allowance:   emailAllowance{Sent: a.store.EmailsToday(), Limit: a.cfg.EmailLimit},
		EmailPieces: append(slices.Clone(piecesMember), a.rsvpPieces()...),
	}
	for _, m := range a.store.Members() {
		if !m.Active() {
			continue
		}
		v.Active++
		if m.Paid() {
			v.Paid++
		} else {
			v.Unpaid++
		}
	}
	for _, c := range a.store.Campaigns() {
		if c.Status == "scheduled" || c.Status == "sending" || c.Status == "paused" {
			v.Busy = append(v.Busy, c)
			v.Sending = v.Sending || c.Status == "sending"
		}
	}
	v.Audiences, v.Links = a.store.emailAudiences(v.Year, ""), a.editorLinks()
	// An invitation's people (rsvpmail.go); Email them on its RSVP page
	// picks one, about rides and events.
	v.AudiencePick = r.URL.Query().Get("to")
	if r.Method == http.MethodPost {
		// A test message or validation error must keep the chosen recipients.
		v.AudiencePick = r.FormValue("audience")
	}
	v.Audiences = append(v.Audiences, a.store.rsvpAudiences(time.Now(), v.AudiencePick)...)
	v.AboutEvents = isRSVPAudience(v.AudiencePick)
	if r.Method == http.MethodPost {
		v.AboutEvents = r.FormValue("topic") == "events"
	}
	v.Flash, v.Error = flashFrom(r)
	return v
}

func (a *App) emailPage(w http.ResponseWriter, r *http.Request) {
	v := a.emailView(r)
	// Ride shortcuts start an editable update only when the shared draft is
	// empty. Opening the composer never writes the draft or sends mail.
	if key := r.URL.Query().Get("ride"); key != "" {
		if o, ok := a.store.Ride(key); !ok || o.Held {
			v.Error = "This ride is unavailable."
		} else if v.Draft != (EmailDraft{}) {
			v.Error = "A saved email is open. Finish or discard it before starting a ride update."
		} else {
			v.AboutEvents = true
			name := strings.ReplaceAll(o.Name, "{", "{\u200b")
			v.Draft.Subject = name + " · " + o.ShortDate()
			when := o.DateLabel()
			if o.Time != "" {
				when += " · " + o.TimeLabel()
			}
			v.Draft.Body = when + "\n\n[View " + o.Noun() + " details](" + a.rideLink(o.Key) + ")"
		}
	}
	a.renderAdmin(w, r, http.StatusOK, "email", v)
}

func (a *App) emailStatus(w http.ResponseWriter, r *http.Request) {
	type row struct {
		ID       int    `json:"id"`
		Progress string `json:"progress"`
		Status   string `json:"status"`
		Error    string `json:"error"`
	}
	var out []row
	for _, c := range a.store.Campaigns() {
		out = append(out, row{c.ID, progress(c), statusLabel(c.Status), c.LastError})
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

func draftFrom(r *http.Request) EmailDraft {
	return EmailDraft{Subject: strings.TrimSpace(r.FormValue("subject")), Body: strings.TrimSpace(r.FormValue("body"))}
}

// emailPreview answers with the email as a member would see it, for the
// preview beside the message box. It fills in the {placeholders} for a
// sample member named Pat.
func (a *App) emailPreview(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	d := draftFrom(r)
	pat := Member{Name: "Pat Rider", Plan: "individual", Level: "some", PaidYears: []int{a.cfg.ThisYear()}, Joined: time.Date(a.cfg.ThisYear()-2, time.March, 14, 12, 0, 0, 0, time.UTC)}
	page, err := a.site.renderEmail(a.mailer.personalize(d.Subject, pat), a.mailer.personalize(d.Body, pat), memberLinks{Mine: "#", Unsub: "#"}, "")
	if err != nil {
		http.Error(w, "The preview couldn’t be made.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	io.WriteString(w, page)
}

func (a *App) sendTest(w http.ResponseWriter, r *http.Request) {
	d := draftFrom(r)
	a.store.SetDraft(d) // keep what was typed, so "Send to everyone" is one click after the test
	v := a.emailView(r)
	v.Draft = d
	to, ok := cleanEmail(r.FormValue("test_to"))
	switch {
	case d.Subject == "" || d.Body == "":
		v.Error = errorText["empty"]
	case !ok:
		v.Error = "Enter a valid email address to send the test to."
	default:
		v.TestTo = to
		if err := a.mailer.SendTest(to, d.Subject, d.Body); err != nil {
			v.Error = "The test email didn’t send: " + err.Error()
		} else if a.mailer.live() {
			v.Flash = "Test sent to " + to + ". Check that inbox, then send to everyone."
		} else {
			v.Flash = "Test mode: the email was written to the server log instead of being sent."
		}
	}
	a.renderAdmin(w, r, http.StatusOK, "email", v)
}

func (a *App) sendAll(w http.ResponseWriter, r *http.Request) {
	d := draftFrom(r)
	if d.Subject == "" || d.Body == "" {
		a.store.SetDraft(d)
		back(w, r, "/admin/email?err=empty")
		return
	}
	topic := r.FormValue("topic")
	if !a.isBoard(r) {
		topic = "events" // website admins email about rides and events only
	}
	if _, err := a.store.StartCampaignAbout(topic, d.Subject, d.Body, r.FormValue("audience"), a.cfg.ThisYear()); err != nil {
		a.store.SetDraft(d)
		v := a.emailView(r)
		v.Draft, v.Error = d, err.Error()
		a.renderAdmin(w, r, http.StatusOK, "email", v)
		return
	}
	a.mailer.Wake()
	back(w, r, "/admin/email?ok=sending")
}

// sendAtFrom reads the date and time typed for a scheduled email (club time,
// Eastern unless TIMEZONE says otherwise) and checks it is still to come.
func (a *App) sendAtFrom(r *http.Request) (time.Time, error) {
	at, err := time.ParseInLocation("2006-01-02T15:04", strings.TrimSpace(r.FormValue("send_at")), a.cfg.Location)
	switch {
	case err != nil:
		return time.Time{}, errors.New("Pick the date and time to send it.")
	case at.Before(time.Now().Add(time.Minute)):
		return time.Time{}, errors.New("That time has already passed. Pick one still to come.")
	case at.After(time.Now().AddDate(1, 0, 0)):
		return time.Time{}, errors.New("Pick a time within the next year.")
	}
	return at, nil
}

// scheduleAll queues the email to go out at a later time, instead of now.
func (a *App) scheduleAll(w http.ResponseWriter, r *http.Request) {
	d := draftFrom(r)
	if d.Subject == "" || d.Body == "" {
		a.store.SetDraft(d)
		back(w, r, "/admin/email?err=empty")
		return
	}
	topic := r.FormValue("topic")
	if !a.isBoard(r) {
		topic = "events"
	}
	at, err := a.sendAtFrom(r)
	if err == nil {
		_, err = a.store.ScheduleCampaign(0, topic, d.Subject, d.Body, r.FormValue("audience"), a.cfg.ThisYear(), at)
	}
	if err != nil {
		a.store.SetDraft(d)
		v := a.emailView(r)
		v.Draft, v.Error = d, err.Error()
		a.renderAdmin(w, r, http.StatusOK, "email", v)
		return
	}
	back(w, r, "/admin/email?ok=scheduled&at="+url.QueryEscape(at.In(a.cfg.Location).Format("Mon, Jan 2, 3:04 PM MST")))
}

func (a *App) stopCampaign(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	a.store.StopCampaign(id)
	back(w, r, emailReturn(r)+"?ok=stopped")
}

func (a *App) resumeCampaign(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	a.store.ResumeCampaign(id)
	a.mailer.Wake()
	back(w, r, emailReturn(r)+"?ok=resumed")
}

// emailReturn is where Stop and Resume go back to: the Overview when
// pressed there, else Write.
func emailReturn(r *http.Request) string {
	if r.FormValue("from") == "overview" {
		return "/admin/email/overview"
	}
	return "/admin/email"
}

// reuseCampaign copies a sent email's subject and text into the draft, to
// change and send again. It never writes over an unsent draft.
func (a *App) reuseCampaign(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	var c *Campaign
	for _, x := range a.store.Campaigns() {
		if x.ID == id {
			c = &x
			break
		}
	}
	if c == nil {
		http.NotFound(w, r)
		return
	}
	if d := a.store.Draft(); d.Subject != "" || d.Body != "" {
		back(w, r, "/admin/email?err=reuse-draft")
		return
	}
	if err := a.store.SetDraft(EmailDraft{Subject: c.Subject, Body: c.Body}); err != nil {
		back(w, r, "/admin/email?err=save")
		return
	}
	back(w, r, "/admin/email?ok=reused")
}

// saveDraft keeps the email being written, a couple of seconds after each
// change, so leaving the page or a lost connection doesn't lose it.
func (a *App) saveDraft(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	if err := a.store.SetDraft(draftFrom(r)); err != nil {
		http.Error(w, "Couldn’t save the draft.", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// discardDraft empties the saved email draft.
func (a *App) discardDraft(w http.ResponseWriter, r *http.Request) {
	if err := a.store.SetDraft(EmailDraft{}); err != nil {
		back(w, r, "/admin/email?err=save")
		return
	}
	back(w, r, "/admin/email?ok=discarded")
}

func (a *App) saveWelcome(w http.ResponseWriter, r *http.Request) {
	we := WelcomeEmail{
		Enabled: r.FormValue("enabled") != "",
		Subject: strings.TrimSpace(r.FormValue("subject")),
		Body:    strings.TrimSpace(r.FormValue("body")),
		Tips:    map[string]string{},
	}
	for _, c := range riderLevels {
		// Advice left as the built-in text isn't saved, so it follows any
		// later change to the built-in advice.
		t := strings.TrimSpace(strings.ReplaceAll(r.FormValue("tips_"+c.Value), "\r\n", "\n"))
		if t != "" && t != levelAdvice[c.Value] {
			we.Tips[c.Value] = t
		}
	}
	if we.Subject == "" || we.Body == "" {
		back(w, r, "/admin/email/auto/welcome?err=welcome")
		return
	}
	if err := a.store.SetWelcome(we); err != nil {
		back(w, r, "/admin/email/auto/welcome?err=save")
		return
	}
	back(w, r, "/admin/email/auto?ok=welcome#a-welcome")
}
