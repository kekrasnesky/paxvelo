package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Both frames use the same directory. The sidebar opens a group's first
// permitted screen, and the phone menu links to every permitted screen.
type adminSection struct{ Tab, Label, Href string }

type adminGroup struct {
	Label, Icon string
	Sections    []adminSection
}

var adminGroups = []adminGroup{
	{"Home", "home", []adminSection{
		{"attention", "Overview", "/admin"}, {"app-approvals", "Approvals", appApprovalsPath}, {"guide", "How the site works", "/admin/guide"},
	}},
	{"Rides & events", "bike", []adminSection{
		{"calendar", "Calendar", "/admin/calendar"}, {"app-today", "Rides today", appTodayPath}, {"rides", "Weekly rides", "/admin/rides"},
		{"rsvp", "RSVPs", "/admin/rsvp"}, {"loaners", "Loaner bikes", "/admin/loaners"}, {"starts", "Start maps", "/admin/starts"},
		{"history", "History", "/admin/history"}, {"signs", "Signs to print", "/admin/signs"},
	}},
	{"Members", "users", []adminSection{
		{"members", "Members", "/admin/members"}, {"waivers", "Waivers", "/admin/waivers"}, {"app-paid", "Mark paid", appPaidPath}, {"kit", "Club kit", "/admin/kit"},
	}},
	{"Communications", "mail", []adminSection{
		{"email-overview", "Overview", "/admin/email/overview"}, {"email", "Write email", "/admin/email"}, {"alerts", "Phone alert", "/admin/email/alerts"},
		{"newsletter", "Newsletter", "/admin/newsletter"}, {"surveys", "Surveys", "/admin/surveys"}, {"auto", "Automations", "/admin/email/auto"},
	}},
	{"Website", "globe", []adminSection{
		{"pages", "Pages", "/admin/pages"}, {"home-photos", "Home photos", "/admin/home-photos"}, {"gallery", "Gallery", "/admin/gallery"},
		{"submitted", "Photos to review", "/admin/submitted"}, {"board", "Board", "/admin/board"}, {"instagram", "Instagram", "/admin/instagram"}, {"minutes", "Minutes", "/admin/minutes"},
	}},
	{"Treasurer", "wallet", []adminSection{
		{"expenses", "Expenses", "/admin/treasurer"}, {"requests", "Requests", requestsPath}, {"income", "Income", "/admin/treasurer/income"},
		{"payments", "Payments", "/admin/treasurer/payments"}, {"budget", "Budget", "/admin/treasurer/budget"}, {"reports", "Reports", "/admin/treasurer/reports"},
	}},
	{"Stats", "chart", []adminSection{{"stats", "Stats", "/admin/stats"}}},
	{"Security", "settings", []adminSection{
		{"admins", "Admins", "/admin/admins"}, {"security", "Club PIN & access", "/admin/security"}, {"connections", "Connections", "/admin/connections"},
	}},
}

type adminNav struct {
	Groups    []navGroup
	Sections  []navSection
	Home      string
	Active    string
	Approvals int
}

type navGroup struct {
	Label, Href, Icon string
	Current           bool
	Badge             int
	Sections          []navSection
}

type navSection struct {
	Label, Href string
	Current     bool
	Badge       int
}

func (a *App) adminNavFor(v *adminView, items []attentionItem, requests int) adminNav {
	tab := v.Tab
	nav := adminNav{Home: "/admin"}
	if tab == "app" {
		tab = "attention"
	}
	if v.InApp || v.Tab == "app" {
		nav.Home = adminAppPath
	}
	if v.Alerts != nil {
		tab = "alerts"
	}
	for _, it := range items {
		if len(it.Acts) > 0 {
			nav.Approvals++
		}
	}
	badges := map[string]int{"requests": requests, "app-approvals": nav.Approvals}
	if d := v.Dashboard; d != nil {
		badges["app-today"] = d.TodayCount
		badges["app-paid"] = len(d.Members.Signups) + d.Members.MoreSignups
		badges["calendar"] = len(a.store.HeldRides())
		badges["loaners"] = a.store.WaitingLoaners(a.clock())
		badges["submitted"] = a.store.NewSubmitted()
		if v.IsBoard {
			badges["kit"] = a.store.KitUnpaid()
			for _, u := range a.unsignedRiders(a.cfg.ThisYear()) {
				if u.Member.Paid() {
					badges["waivers"]++
				}
			}
		}
	}
	for _, g := range adminGroups {
		ng := navGroup{Label: g.Label, Icon: g.Icon}
		for _, s := range g.Sections {
			if (!v.IsBoard && boardTabs[s.Tab]) || (!v.IsPresident && presidentTabs[s.Tab]) || (s.Tab == "app-paid" && a.cardOnly()) {
				continue
			}
			if s.Tab == "attention" {
				s.Href = nav.Home
				ng.Badge = len(items)
			}
			if s.Tab == tab {
				ng.Current, nav.Active = true, g.Icon
			}
			ng.Sections = append(ng.Sections, navSection{Label: s.Label, Href: s.Href, Current: s.Tab == tab, Badge: badges[s.Tab]})
		}
		if len(ng.Sections) == 0 {
			continue
		}
		ng.Href = ng.Sections[0].Href
		if len(ng.Sections) == 1 {
			ng.Label = ng.Sections[0].Label
		}
		if ng.Current && len(ng.Sections) > 1 && tab != "attention" {
			nav.Sections = ng.Sections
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
}

// guidePage explains the whole site to admins: who uses it, the signup
// flow, every email it sends, and where rides come from. Its text lives in
// the "guide" template, so change it there when the site changes.
func (a *App) guidePage(w http.ResponseWriter, r *http.Request) {
	a.seenGuide(r) // and Home stops pointing them here
	g := guideView{DuesIndividual: a.cfg.DuesIndividual, DuesFamily: a.cfg.DuesFamily, RidesEmail: a.cfg.RidesEmail}
	a.renderAdmin(w, r, http.StatusOK, "guide", adminView{Title: "How the site works", Tab: "guide", Guide: &g})
}

// ---- Needs attention ----

// attentionItem is one thing an admin should look at, linking to where it's
// done. Acts are buttons that do it right there on the list.
type attentionItem struct {
	Text, Href, Link string
	Acts             []attentionAct
}

// Icon identifies the area an item belongs to in the mixed Home list.
func (it attentionItem) Icon() string {
	switch {
	case strings.HasPrefix(it.Href, requestsPath):
		return "receipt"
	case strings.HasPrefix(it.Href, "/admin/loaners"):
		return "bike"
	case strings.HasPrefix(it.Href, "/admin/rides/"):
		return "calendar"
	case strings.HasPrefix(it.Href, "/admin/waivers"):
		return "shield"
	case strings.HasPrefix(it.Href, "/admin/submitted"):
		return "images"
	case strings.HasPrefix(it.Href, "/admin/newsletter"):
		return "newspaper"
	default:
		return "mail"
	}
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
