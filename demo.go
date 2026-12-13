package main

// A made-up club for trying the site on a computer: `go run . -demo` fills an
// empty DATA_DIR with members in every state, rides (weekly, one-off,
// waiting, virtual, community, an event), riders, an invitation with
// answers, a public survey and a members-only one, a loaner request, treasurer lines, card payments, a spending request and two shared
// photos, made-up Stats counts and ride joins, and months of sent email with open and click
// counts (Email → Overview), so every admin screen has something on it. Names are invented and every
// address is at example.com, which can't receive mail.
//
// It refuses to touch a data folder that holds anything but a demo club, to
// run with an email server set (SMTP_HOST) or on a real address (SITE_URL),
// so it can't reach real members or send real email.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// demoCheck says whether -demo may run with this config: an empty data
// folder or one it filled before, no email server, a local site address.
func demoCheck(cfg Config) error {
	if cfg.SMTPHost != "" {
		return errors.New("-demo won't run with SMTP_HOST set: it would email invented addresses")
	}
	if !localSite(cfg.SiteURL) {
		return fmt.Errorf("-demo only runs on this computer (SITE_URL is %s)", cfg.SiteURL)
	}
	if _, err := os.Stat(filepath.Join(cfg.DataDir, "paxvelo.json")); err == nil {
		s, err := openStore(cfg.DataDir)
		if err != nil {
			return err
		}
		if !s.d.Demo {
			return fmt.Errorf("-demo won't touch %s: it holds real club data; point DATA_DIR at an empty folder", cfg.DataDir)
		}
	}
	return nil
}

// seedDemo fills a new store with the made-up club. A store that already
// is a demo club is left as it is, so changes made while trying the site
// survive a restart.
func seedDemo(s *Store, loc *time.Location) error {
	s.mu.Lock()
	done := s.d.Demo || len(s.d.Members) > 0
	s.mu.Unlock()
	if done {
		return nil
	}
	now := time.Now().In(loc)
	year := now.Year()
	day := func(n int) string { return now.AddDate(0, 0, n).Format("2006-01-02") }
	mail := func(name string) string { return name + "@example.com" }

	type demoMember struct {
		name, email, plan, phone string
		joined                   time.Time
		paid                     bool
		webJoin, unsub           bool
		seen                     int // days since last on the site signed in; 0 never
	}
	people := []demoMember{
		{name: "Avery Lindqvist", email: mail("avery"), plan: "individual", phone: "301-555-0101", joined: now.AddDate(-3, 0, 0), paid: true, seen: 2},
		{name: "Jordan Okafor", email: mail("jordan.okafor"), plan: "family", phone: "301-555-0102", joined: now.AddDate(-2, -4, 0), paid: true, seen: 1},
		{name: "Sam Ritter", email: mail("sam"), plan: "individual", phone: "240-555-0103", joined: now.AddDate(-1, -2, 0), paid: true, seen: 12},
		{name: "Priya Natarajan", email: mail("priya"), plan: "individual", joined: now.AddDate(0, -5, 0), paid: true, seen: 40},
		{name: "Theodora Montgomery-Fitzwilliam", email: mail("theodora.montgomery-fitzwilliam.cycling"), plan: "individual", phone: "301-555-0105", joined: now.AddDate(0, -14, 0)}, // lapsed, long name and email
		{name: "Marcus Bell", email: mail("marcus"), plan: "individual", joined: now.AddDate(0, 0, -3), webJoin: true},                                                               // joined on the website, not paid or confirmed
		{name: "Lena Park", email: mail("lena"), plan: "family", joined: now.AddDate(0, 0, -1), webJoin: true},
		{name: "Chris Delgado", email: mail("chris"), joined: now.AddDate(-2, 0, 0)},                 // email list only
		{name: "Robin Achterberg", email: mail("robin"), joined: now.AddDate(-1, 0, 0), unsub: true}, // unsubscribed
		{name: "Gabe Murphy-Ellis", email: mail("gabe"), plan: "individual", joined: now.AddDate(-4, 0, 0), paid: true, seen: 5},
		// Joined on the website in the last two months, for Stats → Joining.
		{name: "Noor Haddad", email: mail("noor"), plan: "individual", joined: now.AddDate(0, 0, -9), paid: true, webJoin: true, seen: 3},
		{name: "Eli Brandt", email: mail("eli"), plan: "individual", joined: now.AddDate(0, 0, -16), paid: true, webJoin: true},
		{name: "Ana Ruiz", email: mail("ana"), plan: "family", joined: now.AddDate(0, 0, -24), paid: true, webJoin: true},
		{name: "Tom Kessler", email: mail("tom"), plan: "individual", joined: now.AddDate(0, 0, -38), paid: true, webJoin: true},
		{name: "Ruth Okonjo", email: mail("ruth"), plan: "individual", joined: now.AddDate(0, 0, -45), webJoin: true},
	}
	var list []Member
	for _, p := range people {
		m := Member{Name: p.name, Email: p.email, Plan: p.plan, Phone: p.phone, Joined: p.joined}
		if p.paid {
			m.PaidYears = []int{year}
		}
		if p.unsub {
			t := now.AddDate(0, -2, 0)
			m.Unsubscribed = &t
		}
		list = append(list, m)
	}
	if _, _, err := s.Import(list); err != nil {
		return err
	}
	s.mu.Lock()
	for _, p := range people {
		if m := s.byEmail(p.email); m != nil {
			if p.webJoin {
				m.Level = "new"
				m.TermsAgreed = &p.joined
				if !p.paid {
					m.WelcomePending, m.Unconfirmed = true, true
				}
			}
			if p.seen > 0 {
				m.LastSeen = now.AddDate(0, 0, -p.seen).UTC()
			}
			if p.paid {
				m.PaidOn = map[int]time.Time{year: p.joined.AddDate(year-p.joined.Year(), 0, 0)}
			}
			if p.phone != "" {
				m.EmergencyName, m.EmergencyPhone = "Pat "+p.name[len(p.name)-1:], "301-555-0199"
			}
		}
	}
	s.d.Demo = true
	s.d.NextRideCard = nextRideAll // the home page's next ride card shows in a preview (nextride.go)
	err := s.save()
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if jordan, ok := s.MemberByEmail(mail("jordan.okafor")); ok {
		if _, err := s.AddHousehold(jordan.ID, []HouseholdAdult{{Name: "Casey Okafor", Email: mail("casey.okafor")}}, true); err != nil {
			return err
		}
	}

	// A signed waiver with a long name and email, for the signed copy's page.
	if theo, ok := s.MemberByEmail(mail("theodora.montgomery-fitzwilliam.cycling")); ok {
		text := waiverText{HTML: "<p>Made-up waiver text for the demo club.</p>", Version: "demo"}
		if _, _, err := s.SignWaiver(Waiver{MemberID: theo.ID, Year: year, Signature: theo.Name, Where: "Join form", IP: "127.0.0.1"}, text); err != nil {
			return err
		}
	}

	// Three made-up routes, so ride cards show route shapes.
	for _, r := range demoRoutes {
		s.saveRoute(Route{ID: r.id, Name: r.name, Distance: r.miles * 1609.344, Elevation: r.feet / 3.28084, Checked: now.UTC(), Line: encodePolyline(r.line)})
	}
	// Avery (a ride leader) has them on My routes (myroutes.go).
	if avery, ok := s.MemberByEmail(mail("avery")); ok {
		for _, r := range demoRoutes {
			if err := s.SaveRoute(avery.ID, r.id, false); err != nil {
				return err
			}
		}
	}

	// Rides: two weekly ones, then a fortnight of one-offs in every state.
	if _, err := s.AddSeries(RideSeries{Name: "Tuesday Night Ride", Weekday: 2, Time: "18:00", Place: "Leonardtown Square", RouteID: "9001", Groups: []string{"A group", "B group"}, Details: "Two pace groups, regroup at the church."}); err != nil {
		return err
	}
	if _, err := s.AddSeries(RideSeries{Name: "Saturday Social", Weekday: 6, Time: "08:30", Place: "Hollywood Volunteer Fire Department", Level: "social"}); err != nil {
		return err
	}
	rides := []CalRide{
		{Date: day(1), Time: "07:30", Name: "Early Coffee Spin", Place: "St. Mary's College, Lot P", RouteID: "9002", Details: "Easy 25 miles to the coffee shop and back."},
		{Date: day(2), Time: "18:00", Name: "Zwift Tuesday Spin", Details: "On Zwift, Watopia Flat route. Join from your trainer."},
		{Date: day(4), Time: "09:00", Name: "Point Lookout Century", Place: "Leonardtown Square, 22745 Washington Street, Leonardtown MD", RouteID: "9003", Groups: []string{"Fast", "Social", "Beginner"}, Details: "100 miles to Point Lookout and back. Rest stop at mile 50."},
		{Date: day(5), Time: "10:00", Name: "Mountain bike at Myrtle Point", Place: "Myrtle Point Park", Unofficial: true},
		{Date: day(6), Time: "08:00", Name: "Gravel Explorer", Place: "Chancellor's Run Park", Held: true, Details: "Mixed gravel and back roads. Posted without the club PIN."},
		{Date: day(9), Time: "19:00", Name: "December Club Meeting", Place: "Leonardtown Library", Kind: "meeting"},
	}
	keys := map[string]string{}
	for _, c := range rides {
		o, err := s.AddRide(c)
		if err != nil {
			return err
		}
		keys[c.Name] = o.Key
	}
	_, err = s.UpdateRide(keys["Point Lookout Century"], func(c *CalRide) error {
		c.Leaders = []Leader{{Group: "Social", Name: "Avery Lindqvist"}}
		c.Riders = []RideRider{
			{ID: randHex(6), Name: "Sam Ritter", Group: "Fast", Added: now.UTC()},
			{ID: randHex(6), Name: "Theodora Montgomery-Fitzwilliam", Email: mail("theodora.montgomery-fitzwilliam.cycling"), Group: "Social", Added: now.UTC()},
			{ID: randHex(6), Name: "Dana Newcomb", Email: mail("dana.newcomb"), Group: "Beginner", First: true, Added: now.UTC()},
		}
		return nil
	})
	if err != nil {
		return err
	}
	if _, err := s.UpdateRide(keys["Early Coffee Spin"], func(c *CalRide) error {
		c.Riders = []RideRider{{ID: randHex(6), Name: "Priya Natarajan", Added: now.UTC()}}
		return nil
	}); err != nil {
		return err
	}

	// Comments (ridecomments.go), already emailed, on two coming rides.
	said := func(email, text string, ago time.Duration) RideComment {
		m, _ := s.MemberByEmail(mail(email))
		return RideComment{ID: randHex(6), Member: m.ID, Name: shortName(m.Name), Text: text, Added: now.Add(-ago).UTC()}
	}
	comments := map[string][]RideComment{
		"Point Lookout Century": {
			said("avery", "Social group regroups at every turn. Bring two bottles, the rest stop is at mile 50.", 26*time.Hour),
			said("sam", "Anyone driving down from Lexington Park? I have room for one bike.", 5*time.Hour),
			said("priya", "Count me in for the ride over.\nI'll be at the Park & Ride by 8:15.", 3*time.Hour),
		},
		"Early Coffee Spin": {said("jordan.okafor", "Coffee shop opens at 7, so we can grab one before rolling out.", 2*time.Hour)},
	}
	for name, cs := range comments {
		if _, err := s.UpdateRide(keys[name], func(c *CalRide) error {
			c.Comments, c.CommentsMailed = cs, cs[len(cs)-1].Added
			return nil
		}); err != nil {
			return err
		}
	}

	// ride joins on the weekly rides of the last 12 weeks, for Stats.
	names := []string{"Sam Ritter", "Priya Natarajan", "Avery Lindqvist", "Jordan Okafor", "Gabe Murphy-Ellis", "Noor Haddad", "Eli Brandt", "Ana Ruiz", "Kim Alvarez", "Lee Tran"}
	s.mu.Lock()
	for _, se := range s.d.Series {
		for back := 1; back <= 84; back++ {
			d := now.AddDate(0, 0, -back)
			if !se.runsOn(d) {
				continue
			}
			r, err := s.ride(seriesKey(se.ID, d.Format(time.DateOnly)), true)
			if err != nil {
				continue
			}
			n := 2 + (back*7+se.ID*3)%6
			for i := range n {
				r.Riders = append(r.Riders, RideRider{ID: randHex(6), Name: names[(i+back)%len(names)], First: i == n-1 && back%3 == 0, Added: d.AddDate(0, 0, -(i % 3)).UTC()})
			}
		}
	}
	err = s.save()
	s.mu.Unlock()
	if err != nil {
		return err
	}

	// A loaner bike request waiting for an answer.
	for _, b := range s.LoanerBikes() {
		if b.Ready {
			o, _ := s.Ride(keys["Early Coffee Spin"])
			if _, err := s.RequestLoaner(LoanerRequest{Bike: b.ID, RideKey: o.Key, RideName: o.Name, RideDate: o.Date, RideTime: o.Time, Name: "Dana Newcomb", Email: mail("dana.newcomb")}); err != nil {
				return err
			}
			break
		}
	}

	// The meeting's invitation, with answers.
	rid, err := s.SaveRSVPEvent(RSVPEvent{Title: "December Club Meeting", Date: day(9), Time: "19:00", Place: "Leonardtown Library, 23250 Hollywood Road, Leonardtown MD", AskBringing: true, Ride: keys["December Club Meeting"], Created: now.UTC()})
	if err != nil {
		return err
	}
	for _, a := range []struct{ email, answer, bringing string }{{mail("avery"), "yes", "Cookies"}, {mail("sam"), "maybe", ""}, {mail("priya"), "no", ""}} {
		if m, ok := s.MemberByEmail(a.email); ok {
			if err := s.AnswerRSVP(rid, m, RSVPReply{Name: m.Name, Email: m.Email, Answer: a.answer, Bringing: a.bringing}, now); err != nil {
				return err
			}
		}
	}

	// Two surveys: a public one with answers from members and not, and a
	// members-only vote.
	pub, err := s.SaveSurvey(Survey{Title: "Saturday ride times", Details: "Help us plan next season’s Saturday rides.", Questions: []SurveyQuestion{
		{Kind: qOne, Text: "Best start time on Saturdays?", Options: []string{"7:30 am", "8:00 am", "9:00 am"}, Required: true},
		{Kind: qMany, Text: "Which rides would you come to?", Options: []string{"Road", "Gravel", "No-drop social", "Mountain bike"}},
		{Kind: qRating, Text: "How was your last club ride?"},
		{Kind: qLong, Text: "Anything else?"},
	}})
	if err != nil {
		return err
	}
	for i, x := range []struct {
		email, name, start, rating, note string
		rides                            []string
	}{
		{email: mail("avery"), start: "8:00 am", rating: "5", rides: []string{"Road", "Gravel"}, note: "More gravel please!"},
		{email: mail("sam"), start: "9:00 am", rating: "4", rides: []string{"No-drop social"}},
		{name: "Jordan from Lexington Park", start: "8:00 am", rating: "4", rides: []string{"Road", "No-drop social"}, note: "First ride was great, thanks."},
		{start: "7:30 am", rating: "3", rides: []string{"Mountain bike"}},
	} {
		var m Member
		if x.email != "" {
			m, _ = s.MemberByEmail(x.email)
		}
		picks := map[int][]string{1: {x.start}, 2: x.rides, 3: {x.rating}}
		if x.note != "" {
			picks[4] = []string{x.note}
		}
		if err := s.AnswerSurvey(pub, m, "demo-device-"+strconv.Itoa(i), SurveyAnswer{Name: x.name, Picks: picks}, now); err != nil {
			return err
		}
	}
	// The kit vote: three made-up jersey designs to pick from.
	kitDir := filepath.Join(filepath.Dir(s.path), "media")
	if err := os.MkdirAll(kitDir, 0o755); err != nil {
		return err
	}
	designs := []struct {
		name         string
		body, stripe color.RGBA
	}{
		{"Classic red", color.RGBA{0x9a, 0x2b, 0x29, 0xff}, color.RGBA{0xf5, 0xf2, 0xec, 0xff}},
		{"Navy and red", color.RGBA{0x1f, 0x2f, 0x4f, 0xff}, color.RGBA{0xc0, 0x39, 0x2b, 0xff}},
		{"Black", color.RGBA{0x22, 0x22, 0x22, 0xff}, color.RGBA{0xd9, 0xa4, 0x41, 0xff}},
	}
	var designNames, photos []string
	for i, d := range designs {
		img := image.NewRGBA(image.Rect(0, 0, 600, 600))
		draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{0xee, 0xea, 0xe2, 0xff}}, image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(170, 90, 430, 540), &image.Uniform{d.body}, image.Point{}, draw.Src)    // the body
		draw.Draw(img, image.Rect(70, 90, 530, 230), &image.Uniform{d.body}, image.Point{}, draw.Src)     // the sleeves
		draw.Draw(img, image.Rect(170, 280, 430, 340), &image.Uniform{d.stripe}, image.Point{}, draw.Src) // the stripe
		var b bytes.Buffer
		if err := jpeg.Encode(&b, img, nil); err != nil {
			return err
		}
		name := fmt.Sprintf("demo-kit-%d.jpg", i+1)
		if err := os.WriteFile(filepath.Join(kitDir, name), b.Bytes(), 0o644); err != nil {
			return err
		}
		designNames, photos = append(designNames, d.name), append(photos, "/media/"+name)
	}
	vote, err := s.SaveSurvey(Survey{Title: "2027 club kit", MembersOnly: true, Closes: day(20), Questions: []SurveyQuestion{
		{Kind: qPics, Text: "Pick next year’s jersey", Options: designNames, Photos: photos, Required: true},
		{Kind: qShort, Text: "Your size"},
	}})
	if err != nil {
		return err
	}
	for _, x := range []struct{ email, pick, size string }{{mail("priya"), "Navy and red", "M"}, {mail("avery"), "Navy and red", "L"}, {mail("sam"), "Classic red", ""}} {
		if m, ok := s.MemberByEmail(x.email); ok {
			picks := map[int][]string{1: {x.pick}}
			if x.size != "" {
				picks[2] = []string{x.size}
			}
			if err := s.AnswerSurvey(vote, m, "", SurveyAnswer{Picks: picks}, now); err != nil {
				return err
			}
		}
	}

	// An ended survey, so members see its results (/surveys).
	past, err := s.SaveSurvey(Survey{Title: "Winter ride day", Questions: []SurveyQuestion{
		{Kind: qOne, Text: "Which day suits a winter ride?", Options: []string{"Saturday", "Sunday", "Either"}, Required: true},
		{Kind: qRating, Text: "How was the 2026 season?"},
	}})
	if err != nil {
		return err
	}
	for _, x := range []struct{ email, day, rating string }{{mail("jordan.okafor"), "Sunday", "5"}, {mail("priya"), "Saturday", "4"}, {mail("avery"), "Sunday", "5"}, {mail("sam"), "Either", "4"}} {
		if m, ok := s.MemberByEmail(x.email); ok {
			if err := s.AnswerSurvey(past, m, "", SurveyAnswer{Picks: map[int][]string{1: {x.day}, 2: {x.rating}}}, now); err != nil {
				return err
			}
		}
	}
	if err := s.SetSurveyClosed(past, true); err != nil {
		return err
	}

	// Treasurer: a few lines, and a spending request waiting for answers.
	for _, e := range []LedgerEntry{
		{Kind: "expense", Date: day(-12), Cents: 18450, Category: "Club Rides & Promotional Items", What: "Water bottles for the century rest stop", Who: "Avery Lindqvist"},
		{Kind: "expense", Date: day(-30), Cents: 9900, Category: "Insurance", What: "League club insurance", Paid: day(-26), PaidBy: "Demo"},
		{Kind: "expense", Date: day(-60), Cents: 10600, Category: "Office Expenses:PO Box Rental", What: "PO Box, half year", Who: "Sam Ritter"},
		{Kind: "income", Date: day(-20), Cents: 50000, Category: "Sponsorships", What: "Bike shop sponsorship"},
	} {
		e.AddedBy, e.Added = "Demo", now.UTC()
		if _, err := s.AddLedgerEntry(e); err != nil {
			return err
		}
	}
	if _, err := s.AddSpendRequest(SpendRequest{Kind: reqReport, Date: day(-1), Cents: 4599, Category: "Club Rides & Promotional Items", What: "Snacks for the first-timer welcome ride", By: "Sam Ritter", ByEmail: mail("sam"), Status: reqWaiting}); err != nil {
		return err
	}
	// Card payments (stripe.go, test mode): one new member, one renewal, and
	// a website joiner who left the card payment page without paying.
	s.mu.Lock()
	for i, c := range []struct {
		email   string
		renewed bool
		ago     int
	}{{mail("priya"), false, 9}, {mail("gabe"), true, 2}} {
		m := s.byEmail(c.email)
		if m == nil {
			continue
		}
		at := now.AddDate(0, 0, -c.ago).UTC()
		cents := int64(3500)
		sess := fmt.Sprintf("cs_test_demo%d", i+1)
		s.d.Payments = append(s.d.Payments, StripePayment{Session: sess, Member: m.ID, Name: m.Name, Plan: m.Plan, Year: m.LastPaid(), Cents: cents,
			Fee: stripeFeeGuess(cents), FeeSure: true, At: at, Intent: fmt.Sprintf("pi_test_demo%d", i+1), Email: m.Email, Renewed: c.renewed, Via: "webhook", Mode: "test"})
		s.d.Checkouts = append(s.d.Checkouts, StripeCheckout{Session: sess, Member: m.ID, Cents: cents, Started: at.Add(-3 * time.Minute), From: "pay", Paid: true})
		m.ownPaidOn()
		m.PaidOn[m.LastPaid()] = at
		// Yearly auto-renew (stripesub.go): Priya's is on; Gabe's was turned
		// off without a Stripe key, so it isn't finished (renewstop.go).
		sub := fmt.Sprintf("sub_test_demo%d", i+1)
		s.d.Payments[len(s.d.Payments)-1].Sub, m.StripeSub = sub, sub
		if c.renewed {
			m.RenewOffAt = now.Add(-time.Hour).UTC()
			m.RenewStop = &RenewStop{At: m.RenewOffAt, Left: []StopItem{{ID: sub, Why: "nokey"}}, Reason: "nokey"}
		}
	}
	if m := s.byEmail(mail("marcus")); m != nil {
		s.d.Checkouts = append(s.d.Checkouts, StripeCheckout{Session: "cs_test_demo3", Member: m.ID, Cents: 3500, Started: now.Add(-26 * time.Hour).UTC(), From: "join"})
	}
	err = s.save()
	s.mu.Unlock()
	if err != nil {
		return err
	}
	album, err := s.AddAlbum("Fall Century 2026", day(-40))
	if err != nil {
		return err
	}

	// Two photos sent in for that album, waiting to be looked at.
	dir := filepath.Join(filepath.Dir(s.path), "submitted")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var shared []SubmittedPhoto
	for i, c := range []color.RGBA{{0x4a, 0x7a, 0x5c, 0xff}, {0xc8, 0x8a, 0x3a, 0xff}} {
		img := image.NewRGBA(image.Rect(0, 0, 640, 480))
		draw.Draw(img, img.Bounds(), &image.Uniform{c}, image.Point{}, draw.Src)
		var b bytes.Buffer
		if err := jpeg.Encode(&b, img, nil); err != nil {
			return err
		}
		name := fmt.Sprintf("demo-%d.jpg", i+1)
		if err := os.WriteFile(filepath.Join(dir, name), b.Bytes(), 0o644); err != nil {
			return err
		}
		shared = append(shared, SubmittedPhoto{File: name, Caption: []string{"Rest stop at mile 50", ""}[i]})
	}
	if _, err := s.AddSubmitted(shared, SubmittedPhoto{Name: "Priya Natarajan", Email: mail("priya"), Note: "From the century", Album: album.ID}); err != nil {
		return err
	}

	// An album on the website with photos in it (their narrower copies are
	// made at startup).
	coffee, err := s.AddAlbum("Saturday Coffee Ride", day(-12))
	if err != nil {
		return err
	}
	media := filepath.Join(filepath.Dir(s.path), "media")
	if err := os.MkdirAll(media, 0o755); err != nil {
		return err
	}
	for i, c := range []color.RGBA{{0x9a, 0x2b, 0x29, 0xff}, {0x3a, 0x6e, 0x8f, 0xff}, {0x6b, 0x8e, 0x4e, 0xff}, {0xd9, 0xa4, 0x41, 0xff}, {0x5c, 0x4b, 0x7d, 0xff}, {0x8a, 0x8a, 0x8a, 0xff}} {
		img := image.NewRGBA(image.Rect(0, 0, 900, 600))
		draw.Draw(img, img.Bounds(), &image.Uniform{c}, image.Point{}, draw.Src)
		var b bytes.Buffer
		if err := jpeg.Encode(&b, img, nil); err != nil {
			return err
		}
		name := fmt.Sprintf("demo-coffee-%d.jpg", i+1)
		if err := os.WriteFile(filepath.Join(media, name), b.Bytes(), 0o644); err != nil {
			return err
		}
		by := []string{"Sam Ritter", "Priya Natarajan"}[i%2]
		if err := s.AddGallery(GalleryPhoto{Album: coffee.ID, Src: "/media/" + name, By: by, Caption: []string{"Rolling out", "", "Coffee stop", "", "", "Back at the start"}[i]}); err != nil {
			return err
		}
	}

	// An open kit order: the jersey (by gender and fit) $50 off on one per
	// member, the bibs at cost, and orders from paid-up members (one past
	// the limit; three paid: ready to pick up, on order, just paid).
	return seedDemoKit(s, day)
}

func seedDemoKit(s *Store, day func(int) string) error {
	k := s.Kit()
	if len(k.Items) < 2 {
		return nil
	}
	jersey, bibs := *k.Items[0], *k.Items[1]
	jersey.MemberPrice, jersey.Price, jersey.Limit = 5000, 10000, 1
	jersey.Options = []KitOption{{Name: "Gender", Choices: []string{"Men", "Women"}}, {Name: "Fit", Choices: []string{"Standard", "Relaxed", "Slim"}}}
	bibs.MemberPrice, bibs.Price = 13000, 13000
	for _, it := range []KitItem{jersey, bibs} {
		if _, err := s.SaveKitItem(it); err != nil {
			return err
		}
	}
	vote := 0 // the kit vote: $10 off for answering it
	for _, sv := range s.Surveys() {
		if sv.Title == "2027 club kit" {
			vote = sv.ID
		}
	}
	if err := s.SetKitShop("Club kit order", true, day(12), "https://paypal.me/example", true, vote, 1000); err != nil {
		return err
	}
	now := time.Now()
	n := 0
	for _, m := range s.Members() {
		if !m.Paid() || n == 5 {
			continue
		}
		want := map[int]map[string]int{jersey.ID: {kitKey([]string{"Men, Standard", "Women, Relaxed", "Men, Slim"}[n%3], []string{"M", "L", "S", "XL", "M"}[n]): 1 + n%3/2}}
		if n%2 == 0 {
			want[bibs.ID] = map[string]int{[]string{"M", "L", "S", "XL", "M"}[n]: 1}
		}
		o, err := s.PlaceKitOrder(m, want, "", now)
		if err != nil {
			return err
		}
		if n < 3 {
			s.SetKitPaid(o.ID, true, now)
			s.SetKitStage(o.ID, []string{"ready", "ordered", ""}[n])
		}
		n++
	}
	return nil
}

// demoRoutes are the demo club's routes: a loop, a short out-and-back with
// a loop at the end, and a long run down the peninsula.
var demoRoutes = []struct {
	id, name    string
	miles, feet float64
	line        [][2]float64
}{
	{"9001", "Leonardtown Loop", 28, 900, [][2]float64{{38.291, -76.635}, {38.31, -76.66}, {38.34, -76.66}, {38.36, -76.63}, {38.35, -76.59}, {38.33, -76.57}, {38.30, -76.58}, {38.29, -76.61}, {38.291, -76.635}}},
	{"9002", "Coffee Run", 25, 650, [][2]float64{{38.19, -76.43}, {38.21, -76.45}, {38.24, -76.46}, {38.26, -76.44}, {38.27, -76.41}, {38.25, -76.39}, {38.24, -76.42}, {38.24, -76.46}, {38.21, -76.45}, {38.19, -76.43}}},
	{"9003", "Point Lookout", 100, 2400, [][2]float64{{38.291, -76.635}, {38.24, -76.58}, {38.18, -76.52}, {38.12, -76.44}, {38.06, -76.36}, {38.04, -76.32}, {38.05, -76.34}, {38.10, -76.40}, {38.17, -76.47}, {38.23, -76.53}, {38.28, -76.60}, {38.291, -76.635}}},
}

// demoForecast fills the forecast with made-up weather for the coming week
// at Leonardtown, so a demo preview's ride cards and pages show it (the real
// forecast isn't read when SITE_URL is localhost): a cold day, a windy one
// with a Wind Advisory, rain that builds through the morning, storms.
func (w *weatherService) demoForecast() {
	looks := []struct {
		short string
		rain  int
		wind  string
		temp  int // added to the day's usual
	}{{"Sunny", 0, "5 to 10 mph", 0}, {"Partly Cloudy", 10, "10 to 15 mph", -16}, {"Showers And Thunderstorms Likely", 70, "10 to 15 mph", 8},
		{"Chance Light Rain", 60, "5 to 10 mph", 0}, {"Mostly Cloudy", 20, "15 to 25 mph", 0}, {"Mostly Sunny", 0, "5 mph", 0}, {"Patchy Fog", 10, "0 to 5 mph", 0}}
	res := hourlyResult{Read: time.Now()}
	alerts := alertResult{Read: time.Now()}
	start := time.Now().Truncate(time.Hour)
	today := time.Now().In(clubTZ).YearDay()
	for h := 0; h < 24*7; h++ {
		at := start.Add(time.Duration(h) * time.Hour)
		day := (at.In(clubTZ).YearDay() - today + 366) % 366 % len(looks) // tomorrow is cold, then storms, rain, wind
		l := looks[day]
		hour := at.In(clubTZ).Hour()
		rain := l.rain
		if rain >= 30 { // builds to its worst at noon
			rain = max(0, rain-5*abs(hour-12))
		}
		res.Periods = append(res.Periods, Forecast{At: at, Temp: 38 + 12 - abs(hour-14) + l.temp, Unit: "F", Short: l.short, Rain: rain, Wind: l.wind,
			WindDir: compass[(day*5+hour/4)%len(compass)], Night: hour < 7 || hour >= 17, Humidity: 70})
		if l.wind == "15 to 25 mph" && hour == 6 {
			alerts.Alerts = append(alerts.Alerts, weatherAlert{Event: "Wind Advisory", Headline: "Wind Advisory from 6 AM to 8 PM", From: at, To: at.Add(14 * time.Hour)})
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.points[spotKey(homeLat, homeLng)] = "demo"
	w.hourly["demo"] = res
	w.alerts[spotKey(homeLat, homeLng)] = alerts
}

// seedDemoStats makes up 26 weeks of page counts for the Stats screen, so a
// demo preview has something to show. A stats file that already has weeks is
// left alone.
func seedDemoStats(st *Stats, s *Store, now time.Time) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.d.Weeks) > 0 {
		return
	}
	rides := s.Rides(now.AddDate(0, 0, -7*27), now.AddDate(0, 0, 14))
	pages := []struct {
		path  string
		share int // percent of visitors who look at it
	}{{"/", 80}, {"/calendar", 45}, {"/rides", 28}, {"/join", 14}, {"/membership", 9}, {"/gallery", 12}, {"/contact", 5}, {"/committee", 4}, {"/kit", 6}, {"/bike-safety", 3}}
	from := []struct {
		site  string
		share int
	}{{"instagram.com", 18}, {"google.com", 14}, {"facebook.com", 7}, {"strava.com", 5}}
	start, _ := time.Parse(time.DateOnly, st.weekOf(now))
	for i := 25; i >= 0; i-- {
		id := start.AddDate(0, 0, -7*i).Format(time.DateOnly)
		// Busier in spring and summer, a little noise week to week.
		season := 60 + 50*int(start.AddDate(0, 0, -7*i).Month()%12)/12
		visitors := season + (i*37)%23 - 11
		if i == 0 { // this week, part done
			visitors = visitors * (int(now.Weekday()+6)%7 + 1) / 7
		}
		w := &weekStats{Visitors: visitors, Phones: visitors * (60 + i%9) / 100, Pages: map[string]*pageStats{}, From: map[string]int{}}
		for j, p := range pages {
			v := visitors * p.share / 100
			if v == 0 {
				continue
			}
			views := v + v*((i+j)%5)/4
			w.Pages[p.path] = &pageStats{Views: views, Visitors: v}
			w.Views += views
		}
		for _, o := range rides { // each ride's page, looked at the week before it
			d, _ := time.ParseInLocation(time.DateOnly, o.Date, now.Location())
			if st.weekOf(d.AddDate(0, 0, -3)) != id {
				continue
			}
			v := 6 + len(o.Riders)*3 + (len(o.Key)*5+i)%9
			w.Pages["/calendar/ride/"+o.Key] = &pageStats{Views: v + v/3, Visitors: v}
			w.Views += v + v/3
		}
		for j, f := range from {
			if n := visitors * f.share / 100 * (3 + (i+j)%3) / 4; n > 0 {
				w.From[f.site] = n
			}
		}
		if i < 12 { // ride joins from the next ride card, since it came in
			w.CardIns = (i*7)%5 + 1
		}
		if i < 6 { // ride comments, since they came in
			w.Comments = (i*5)%7 + 2
		}
		st.d.Weeks[id] = w
	}
	st.dirty = true
}

// seedDemoEmail makes up a few months of email for Email → Overview: emails
// to members with open and click counts, and a sent log of what went out
// each day (those emails, the automations, notices to the club inbox) with
// two failures this week. A club that has emails already is left alone.
func seedDemoEmail(s *Store, st *Stats, l *EmailLog, site string, now time.Time) {
	if len(s.Campaigns()) > 0 || len(l.All()) > 0 {
		return
	}
	var to []Member
	for _, m := range s.Members() {
		if m.Emailable() {
			to = append(to, m)
		}
	}
	if len(to) == 0 {
		return
	}
	at := func(daysAgo, hour int) time.Time {
		d := now.AddDate(0, 0, -daysAgo)
		return time.Date(d.Year(), d.Month(), d.Day(), hour, 7, 0, 0, now.Location()).UTC()
	}
	site = strings.TrimRight(site, "/")
	var entries []sentEmail // sorted by time before it's written, as a real log reads
	emails := []struct {
		subject, audience string
		daysAgo           int
		opened, clicked   int // percent
		links             []string
	}{
		{"Winter group rides start Saturday", "Everyone", 3, 71, 30, []string{"/calendar", "/rides"}},
		{"December club meeting: RSVP", "Everyone", 12, 64, 41, []string{"/rsvp/1"}},
		{"Club kit order closes Friday", "Everyone", 26, 58, 22, []string{"/kit"}},
		{"Fall Century: thank you, volunteers", "Everyone", 40, 60, 8, nil},
		{"Dues for next year are open", "Paid for " + fmt.Sprint(now.Year()), 54, 55, 25, []string{"/membership"}},
		{"New Tuesday evening ride", "Everyone", 68, 57, 18, []string{"/calendar"}},
		{"Summer picnic photos", "Everyone", 85, 66, 35, []string{"/gallery"}},
	}
	s.mu.Lock()
	for i := len(emails) - 1; i >= 0; i-- { // oldest first, like real ones
		e := emails[i]
		id := s.d.NextCampaign
		s.d.NextCampaign++
		t := at(e.daysAgo, 18)
		done := t.Add(time.Duration(len(to)) * 2 * time.Second)
		s.d.Campaigns = append(s.d.Campaigns, &Campaign{ID: id, Subject: e.subject, Body: "Made up for the demo.", Created: t, Finished: &done,
			Status: "sent", Audience: e.audience, Total: len(to), Sent: len(to)})
		es := &emailStats{Opened: len(to) * e.opened / 100, Clicked: len(to) * e.clicked / 100}
		for j, u := range e.links {
			es.Links = append(es.Links, linkStats{URL: site + u, People: max(1, es.Clicked-j*2)})
		}
		st.mu.Lock()
		st.d.Emails[id] = es
		st.dirty = true
		st.mu.Unlock()
		for k, m := range to {
			entries = append(entries, sentEmail{Time: t.Add(time.Duration(k) * 2 * time.Second), Kind: mailCampaign, Campaign: id, To: m.Email, Name: m.Name, Subject: e.subject, Result: "sent"})
		}
	}
	s.saveOrLog()
	s.mu.Unlock()
	st.Save() // now, not in a minute: a demo preview is often stopped sooner

	autoID := map[string]int{}
	for _, au := range s.Automations() {
		autoID[au.Trigger] = au.ID
	}
	// The everyday trickle.
	for d := 60; d >= 0; d-- {
		m := to[d%len(to)]
		add := func(kind string, auto int, subject string, hour int, name, addr string) {
			entries = append(entries, sentEmail{Time: at(d, hour), Kind: kind, Campaign: auto, To: addr, Name: name, Subject: subject, Result: "sent"})
		}
		if d%3 == 0 {
			add(mailSummary, 0, "Since yesterday: "+fmt.Sprint(2+d%4)+" notices", 9, "", "rides@example.com")
		}
		if d%4 == 1 {
			add(mailConfirm, 0, "Confirm your email for PaxVelo", 11, m.Name, m.Email)
		}
		if d%6 == 2 {
			add(mailWelcome, 0, "Welcome to PaxVelo, "+m.FirstName(), 15, m.Name, m.Email)
		}
		if id := autoID["expiring"]; id > 0 && d%5 == 0 {
			add(mailAuto, id, "Your PaxVelo membership runs out soon", 10, m.Name, m.Email)
		}
		if id := autoID["unpaid"]; id > 0 && d%9 == 4 {
			add(mailAuto, id, "Your PaxVelo dues", 10, m.Name, m.Email)
		}
		if id := autoID["renewed"]; id > 0 && d%7 == 3 {
			add(mailAuto, id, "Thanks for renewing", 16, m.Name, m.Email)
		}
		if d%8 == 5 {
			add(mailClub, 0, "Ride cancelled: Saturday Coffee Run", 7, "", "rides@example.com")
		}
		if d == 11 {
			for _, r := range to[:min(8, len(to))] {
				add(mailRSVPReminder, 0, "Tomorrow: December club meeting", 9, r.Name, r.Email)
			}
		}
	}
	pay := to[3%len(to)]
	entries = append(entries, sentEmail{Time: at(2, 10).Add(time.Minute), Kind: mailAuto, Campaign: autoID["unpaid"], To: pay.Email, Name: pay.Name, Subject: "Your PaxVelo dues", Result: "failed", Error: "550 5.2.2 mailbox full"},
		sentEmail{Time: at(4, 18).Add(-time.Minute), Kind: mailMyLink, To: "old.address@example.com", Subject: "Your PaxVelo membership link", Result: "failed", Error: "550 5.1.1 no such user"})
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Time.Before(entries[j].Time) })
	for _, e := range entries {
		if e.Time.Before(time.Now()) {
			l.Add(e)
		}
	}
}
