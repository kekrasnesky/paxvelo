package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The admin's navigation, grouped by job so it fits on a phone: a short bar
// of groups, and under it the screens of the current group. Admins, used
// rarely, sits in the corner by Log out. Every screen keeps its own address.

type adminSection struct{ Tab, Label, Href string }

type adminGroup struct {
	Label, Href string
	Sections    []adminSection
}

var adminGroups = []adminGroup{
	{"Home", "/admin", []adminSection{{"attention", "Overview", "/admin"}, {"guide", "How the site works", "/admin/guide"}}},
	{"Members", "/admin/members", []adminSection{{"members", "Members", "/admin/members"}, {"waivers", "Waivers", "/admin/waivers"}}},
	{"Email", "/admin/email/overview", []adminSection{{"email-overview", "Overview", "/admin/email/overview"}, {"email", "Write", "/admin/email"}, {"auto", "Automations", "/admin/email/auto"}, {"newsletter", "Newsletter", "/admin/newsletter"}, {"rsvp", "RSVPs", "/admin/rsvp"}, {"surveys", "Surveys", "/admin/surveys"}}},
	{"Rides", "/admin/calendar", []adminSection{{"calendar", "Calendar", "/admin/calendar"}, {"rides", "Weekly rides", "/admin/rides"}, {"history", "History", "/admin/history"}, {"starts", "Start maps", "/admin/starts"}, {"loaners", "Loaner bikes", "/admin/loaners"}, {"signs", "Signs to print", "/admin/signs"}}},
	{"Website", "/admin/pages", []adminSection{{"pages", "Pages", "/admin/pages"}, {"home-photos", "Home photos", "/admin/home-photos"}, {"gallery", "Gallery", "/admin/gallery"}, {"submitted", "Photos to review", "/admin/submitted"},
		{"board", "Board", "/admin/board"}, {"instagram", "Instagram", "/admin/instagram"}, {"minutes", "Minutes", "/admin/minutes"}, {"kit", "Club kit", "/admin/kit"}}},
	{"Treasurer", "/admin/treasurer", []adminSection{{"expenses", "Expenses", "/admin/treasurer"}, {"requests", "Requests", "/admin/treasurer/requests"}, {"income", "Income", "/admin/treasurer/income"},
		{"payments", "Payments", "/admin/treasurer/payments"}, {"budget", "Budget", "/admin/treasurer/budget"}, {"reports", "Reports", "/admin/treasurer/reports"}}},
	{"Stats", "/admin/stats", []adminSection{{"stats", "Stats", "/admin/stats"}}},
}

// securityGroup is who can get in and how: admin accounts, the club PIN and
// backups. It sits in the corner of the bar rather than with the others.
var securityGroup = adminGroup{"Security", "/admin/admins", []adminSection{
	{"admins", "Admins", "/admin/admins"}, {"security", "Club PIN & access", "/admin/security"}, {"connections", "Connections", "/admin/connections"}}}

type adminNav struct {
	Groups   []navGroup
	Sections []navSection // the current group's screens, when it has more than one
	Security navSection   // the Security group, in the corner
}

type navGroup struct {
	Label, Href string
	Current     bool
	Badge       int // things needing attention, on Home
}

type navSection struct {
	Label, Href string
	Current     bool
	Badge       int
}

// moneyGroup is the Treasurer group, shown only to board members.
const moneyGroup = "Treasurer"

// requests is the number of spending requests waiting for this admin's
// answer, shown on Requests.
func adminNavFor(tab string, attention int, board, president bool, requests int) adminNav {
	nav := adminNav{Security: navSection{Label: securityGroup.Label, Href: securityGroup.Href}}
	for _, g := range append(adminGroups, securityGroup) {
		if !board { // website admins: only the screens they can open
			var keep []adminSection
			for _, s := range g.Sections {
				if !boardTabs[s.Tab] && !presidentTabs[s.Tab] {
					keep = append(keep, s)
				}
			}
			if len(keep) == 0 {
				continue
			}
			if len(keep) < len(g.Sections) {
				g.Sections, g.Href = keep, keep[0].Href
			}
		}
		if !president { // the board: all but the president's own screens
			var keep []adminSection
			for _, s := range g.Sections {
				if !presidentTabs[s.Tab] {
					keep = append(keep, s)
				}
			}
			g.Sections = keep
		}
		ng := navGroup{Label: g.Label, Href: g.Href}
		if g.Label == "Home" {
			ng.Badge = attention
		}
		for _, s := range g.Sections {
			if s.Tab == tab {
				ng.Current = true
			}
		}
		if ng.Current && len(g.Sections) > 1 {
			for _, s := range g.Sections {
				ns := navSection{Label: s.Label, Href: s.Href, Current: s.Tab == tab}
				if s.Tab == "requests" {
					ns.Badge = requests
				}
				nav.Sections = append(nav.Sections, ns)
			}
		}
		if g.Label == securityGroup.Label {
			nav.Security.Current = ng.Current
			continue
		}
		nav.Groups = append(nav.Groups, ng)
	}
	return nav
}

// ---- How the site works ----

// guideView is what the How the site works page fills in from the settings,
// so its sketches show the club's real dues and inbox.
type guideView struct {
	DuesIndividual, DuesFamily int
	RidesEmail                 string
	Stripe                     bool // card payments are on (stripe.go)
}

// guidePage explains the whole site to admins: who uses it, the signup
// flow, every email it sends, and where rides come from. Its text lives in
// the "guide" template, so change it there when the site changes.
func (a *App) guidePage(w http.ResponseWriter, r *http.Request) {
	a.seenGuide(r) // and Home stops pointing them here
	g := guideView{DuesIndividual: a.cfg.DuesIndividual, DuesFamily: a.cfg.DuesFamily, RidesEmail: a.cfg.RidesEmail, Stripe: a.cardOn()}
	a.renderAdmin(w, r, http.StatusOK, "guide", adminView{Title: "How the site works", Tab: "guide", Guide: &g})
}

// ---- Needs attention ----

// attentionItem is one thing an admin should look at, linking to where it's
// done. Acts are buttons that do it right there on the list.
type attentionItem struct {
	Text, Href, Link string
	Acts             []attentionAct
}

// attentionAct is a button on a Needs you line that does the job without
// opening its page: a POST to Action with Fields, which comes back to the
// list it was pressed on (Return, see homeReturn).
type attentionAct struct {
	Label, Action, Icon string
	Fields              map[string]string
	Quiet               bool   // the second choice, like Decline
	Board               bool   // board members only
	Return              string // the list it's on (listReturns), set by withReturn
}

// withReturn sends each button back to the list it's on.
func withReturn(items []attentionItem, path string) []attentionItem {
	for i := range items {
		for j := range items[i].Acts {
			items[i].Acts[j].Return = path
		}
	}
	return items
}

// homeReturn is where an action pressed on a Needs you list goes back to:
// that list, with the action's ok= or err= message, instead of the page the
// action usually returns to.
func homeReturn(r *http.Request, to string) string {
	ret := r.FormValue("return")
	if !listReturns[ret] {
		return to
	}
	if u, err := url.Parse(to); err == nil && u.RawQuery != "" {
		return ret + "?" + u.RawQuery
	}
	return ret
}

// attention lists what needs an admin: rides waiting for approval, rides this
// week without a leader, an email send that stopped, and unpublished
// newsletter drafts for this month or later.
func (a *App) attention() []attentionItem {
	var out []attentionItem
	for _, o := range a.store.HeldRides() {
		out = append(out, attentionItem{
			Text: fmt.Sprintf("%s, %s, is waiting for approval.", o.Name, o.DateLabel()),
			Href: "/admin/rides/" + o.Key, Link: "Open",
			Acts: []attentionAct{{Label: "Approve", Icon: "check", Action: "/admin/rides/" + o.Key + "/approve"}},
		})
	}

	today := a.today()
	todayS, clock := a.clock()
	for _, q := range a.store.LoanerRequests() {
		if q.Status != loanWaiting || rolledOut(q.RideDate, q.RideTime, todayS, clock) {
			continue
		}
		act := fmt.Sprintf("/admin/loaners/%d/", q.ID)
		out = append(out, attentionItem{
			Text: fmt.Sprintf("Loaner bike for %s, %s: %s (%s).", q.RideName, q.RideLabel(), q.RiderName(), q.BikeLabel),
			Href: fmt.Sprintf("/admin/loaners#q%d", q.ID), Link: "Open",
			Acts: []attentionAct{{Label: "Confirm", Icon: "check", Action: act + "confirm"}, {Label: "Decline", Icon: "x", Action: act + "decline", Quiet: true}},
		})
	}

	if n := a.store.NewSubmitted(); n > 0 {
		out = append(out, attentionItem{
			Text: fmt.Sprintf("%d new %s to review.", n, plural(n, "photo", "photos")),
			Href: "/admin/submitted", Link: "Look at them",
		})
	}

	// Members riding on this year's dues, and the adults on their Family
	// plans, need this year's waiver for the insurance.
	year := a.cfg.ThisYear()
	unsigned := 0
	for _, u := range a.unsignedRiders(year) {
		if u.Member.Paid() {
			unsigned++
		}
	}
	if unsigned > 0 {
		out = append(out, attentionItem{
			Text: fmt.Sprintf("%d %s on paid %d memberships %s signed this year’s insurance waiver.", unsigned, plural(unsigned, "rider", "riders"), year, plural(unsigned, "hasn’t", "haven’t")),
			Href: "/admin/waivers?show=unsigned", Link: "See who",
		})
	}

	for _, o := range a.store.Rides(today, today.AddDate(0, 0, 6)) {
		if o.Cancelled || !o.IsRide() || o.Unofficial || rolledOut(o.Date, o.Time, todayS, clock) { // a community ride isn't the club's to lead; one that's left needs nobody now
			continue
		}
		var open []string
		for _, s := range o.Slots() {
			if s.Leader == nil {
				open = append(open, s.Group)
			}
		}
		if len(open) == 0 {
			continue
		}
		need := "needs a leader"
		if open[0] != "" {
			need = "needs a leader for the " + andList(open)
			// Groups from Strava or the API can be called anything, like "Fast"
			if !strings.Contains(strings.ToLower(strings.Join(open, " ")), "group") {
				need += map[bool]string{true: " group", false: " groups"}[len(open) == 1]
			}
		}
		out = append(out, attentionItem{
			Text: fmt.Sprintf("%s, %s, %s.", o.Name, o.DateLabel(), need),
			Href: "/admin/rides/" + o.Key, Link: "Open",
		})
	}

	if n := a.mailer.log.FailedSince(time.Now().Add(-7 * 24 * time.Hour)); n > 0 {
		out = append(out, attentionItem{
			Text: fmt.Sprintf("%d %s didn’t send in the last 7 days.", n, plural(n, "email", "emails")),
			Href: "/admin/email/overview?result=failed#log", Link: "See which",
		})
	}

	for _, c := range a.store.Campaigns() {
		if c.Status != "paused" && c.Status != "sending" {
			continue
		}
		state := "is still sending"
		if c.Status == "paused" {
			state = "is paused"
		}
		out = append(out, attentionItem{
			Text: fmt.Sprintf("The email “%s” %s: %d of %d sent.", c.Subject, state, c.Sent, c.Total),
			Href: "/admin/email", Link: "Check",
		})
	}

	now := time.Now().In(a.cfg.Location)
	thisMonth := now.Year()*12 + int(now.Month())
	published := map[int]bool{}
	for _, is := range a.store.Issues() {
		if is.Published != nil {
			published[is.Year*12+is.Month] = true
		}
	}
	for _, is := range a.store.Issues() {
		if m := is.Year*12 + is.Month; is.Published == nil && m >= thisMonth && !published[m] {
			published[m] = true // one reminder per month, for its newest draft
			out = append(out, attentionItem{
				Text: fmt.Sprintf("The %s %d newsletter is a draft, not published yet.", time.Month(is.Month), is.Year),
				Href: fmt.Sprintf("/admin/newsletter/%d", is.ID), Link: "Edit",
			})
		}
	}
	return out
}
