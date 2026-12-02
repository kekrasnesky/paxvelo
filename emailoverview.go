package main

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Email → Overview: a card per question. How did the emails to members do
// (opens and clicks, counts only, never whose), how many can still go today
// under the provider's daily limit, did anything fail, and what each
// automation sent; then the sent log (emaillog.go) to search. Every admin
// sees the counts; who an email went to (the sent log, the failures' names
// and addresses) and the links to Automations are the board's.

type emailOverview struct {
	Camps           []emailRow // newest first
	Open, Click     int        // percent of the last 4 emails to members that were opened / had a link clicked
	OpenChg, ClkChg statsChange
	Each            int // members per email, on average, for those 4
	Sending         bool
	Today           emailAllowance
	Days            []emailDayBar // the last 28 days, oldest first, today last
	Top             int           // the chart's top: the busiest day, or the daily limit when a day came near it
	CapPct          int           // where the limit line sits, percent from the bottom; 0 when it's off the chart
	Week, WeekFails int
	Fails           []sentEmail // the failures in the last 7 days, newest first (at most 5)
	MoreFails       int
	Autos           []autoCount
	Log             *sentLogView // nil for a website admin
	Board           bool         // names and addresses, the log, links to Automations
}

type emailDayBar struct {
	Label  string
	N      int
	Height int // percent of Top
	Today  bool
}

// autoCount is one automation and what it sent in the last 4 weeks.
type autoCount struct {
	Key, Name      string
	Paused, Manual bool
	N, Width       int
}

// emailRows are the emails to members with their opens and clicks, newest
// first, at most 20.
func (a *App) emailRows() []emailRow {
	var out []emailRow
	site := strings.TrimRight(a.cfg.SiteURL, "/")
	for i, c := range a.store.Campaigns() { // newest first
		if i == 20 {
			break
		}
		e := a.stats.Email(c.ID)
		row := emailRow{Campaign: c, Opened: e.Opened, Clicked: e.Clicked}
		if c.Sent > 0 {
			row.OpenPct, row.ClickPct = min(100, e.Opened*100/c.Sent), min(100, e.Clicked*100/c.Sent)
		}
		for _, l := range e.Links {
			row.Links = append(row.Links, statsRow{Label: strings.TrimPrefix(l.URL, site), Href: l.URL, Visitors: l.People})
		}
		sort.SliceStable(row.Links, func(i, j int) bool { return row.Links[i].Visitors > row.Links[j].Visitors })
		out = append(out, row)
	}
	return out
}

// pctOf is opened (or clicked) of sent, as a percent, for a group of emails.
func pctOf(rows []emailRow, clicks bool) (pct, sent int) {
	n := 0
	for _, r := range rows {
		sent += r.Sent
		if clicks {
			n += r.Clicked
		} else {
			n += r.Opened
		}
	}
	if sent == 0 {
		return 0, 0
	}
	return min(100, n*100/sent), sent
}

// pointsChange is a percentage next to the one before, in points.
func pointsChange(now, before int) statsChange {
	c := changeOf(now, before)
	if c.Text != "" {
		d := now - before
		if d < 0 {
			d = -d
		}
		c.Text = strconv.Itoa(d) + " pts"
	}
	return c
}

func (a *App) emailOverviewPage(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	v := &emailOverview{Camps: a.emailRows(), Today: emailAllowance{Limit: a.cfg.EmailLimit}, Board: a.isBoard(r)}
	var done []emailRow // finished sending, for the tiles
	for _, c := range v.Camps {
		switch c.Status {
		case "scheduled", "sending", "paused":
			v.Sending = v.Sending || c.Status == "sending"
		default:
			if c.Sent > 0 {
				done = append(done, c)
			}
		}
	}
	last, before := done[:min(4, len(done))], done[min(4, len(done)):min(8, len(done))]
	var sent int
	v.Open, sent = pctOf(last, false)
	v.Click, _ = pctOf(last, true)
	if len(last) > 0 {
		v.Each = sent / len(last)
	}
	if len(before) > 0 {
		bo, _ := pctOf(before, false)
		bc, _ := pctOf(before, true)
		v.OpenChg, v.ClkChg = pointsChange(v.Open, bo), pointsChange(v.Click, bc)
	}

	// Emails a day, on the provider's day (emailcount.go): what went, or in
	// test mode what would have.
	all := a.mailer.log.All()
	today := emailDay(now)
	days := map[string]int{}
	from := now.UTC().AddDate(0, 0, -27)
	for _, e := range all {
		if e.Failed() {
			if now.Sub(e.Time) < 7*24*time.Hour {
				v.WeekFails++
				if len(v.Fails) < 5 {
					v.Fails = append(v.Fails, e)
				}
			}
			continue
		}
		if now.Sub(e.Time) < 7*24*time.Hour {
			v.Week++
		}
		days[emailDay(e.Time)]++
	}
	v.MoreFails = v.WeekFails - len(v.Fails)
	v.Today.Sent = days[today]
	if a.mailer.live() {
		v.Today.Sent = max(v.Today.Sent, a.store.EmailsToday())
	}
	for i := 0; i < 28; i++ {
		d := from.AddDate(0, 0, i)
		k := emailDay(d)
		v.Top = max(v.Top, days[k], 1)
		v.Days = append(v.Days, emailDayBar{Label: d.Format("Jan 2"), N: days[k], Today: k == today})
	}
	// The limit line shows once a day reached half of it; till then the
	// bars fill the chart, so a quiet month still reads.
	if l := v.Today.Limit; l > 0 && v.Top*2 >= l {
		v.Top = max(v.Top, l)
		v.CapPct = l * 100 / v.Top
	}
	for i := range v.Days {
		if n := v.Days[i].N; n > 0 {
			v.Days[i].Height = max(1, n*100/v.Top)
		}
	}

	v.Autos = a.autoCounts(all, now)
	if v.Board {
		v.Log = a.sentLog(r, all)
	} else {
		for i := range v.Fails { // when, what kind and why, not who
			v.Fails[i].To, v.Fails[i].Name = "", ""
		}
	}
	av := adminView{Title: "Email", Tab: "email-overview", EmailOverview: v, Live: a.mailer.live()}
	av.Flash, av.Error = flashFrom(r)
	a.renderAdmin(w, r, http.StatusOK, "email-overview", av)
}

// autoCounts is what each automation sent in the last 4 weeks, from the
// sent log: the built-in ones by their kind of email, the ones admins made
// by their number (logged since the log kept it).
func (a *App) autoCounts(all []sentEmail, now time.Time) []autoCount {
	kinds := map[string]string{"confirm": mailConfirm, "welcome": mailWelcome, "rsvp-reminder": mailRSVPReminder, summaryKey: mailSummary, "moved": mailMoved}
	n := map[string]int{}
	for _, e := range all {
		if e.Failed() || now.Sub(e.Time) >= 28*24*time.Hour {
			continue
		}
		if e.Kind == mailAuto && e.Campaign > 0 {
			n["auto:"+strconv.Itoa(e.Campaign)]++
		} else {
			n[e.Kind]++
		}
	}
	autos, manual := a.autoRows(false)
	var out []autoCount
	most := 1
	for _, r := range append(autos, manual...) {
		k := kinds[r.Key]
		if k == "" {
			k = "auto:" + r.Key
		}
		c := autoCount{Key: r.Key, Name: r.Name, Paused: r.Paused, Manual: r.Manual, N: n[k]}
		most = max(most, c.N)
		out = append(out, c)
	}
	for i := range out {
		out[i].Width = out[i].N * 100 / most
	}
	return out
}
