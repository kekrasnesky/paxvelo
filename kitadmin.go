package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Website → Club kit (board): the store's items, the order window and the
// orders, with the totals by size for Jakroo (kit.go).

type kitAdminView struct {
	Shop      KitShop
	Round     int // the round shown
	Current   bool
	Open      bool
	Orders    []KitOrder
	Tally     []KitTally
	Total     int64
	PaidTotal int64
	Subsidy   int64 // what the club pays toward the round's orders
	Paid      int
	Removed   *KitItem
	Edit      int      // the item whose box opens
	Surveys   []Survey // to pick the one that takes money off
	Card      bool     // orders are paid by card (kitcard.go)
	CardIn    int64    // paid by card, card fees and all
	CardFees  int64    // what Stripe kept of that
}

// Stages are a paid order's statuses, for its status box.
func (kitAdminView) Stages() []struct{ Key, Label string } { return kitStages }

// kitItemForm is an item's edit box: the item, and the pieces it can share
// its member-price limit with.
type kitItemForm struct {
	KitItem
	ShareWith []KitItem
}

// Form is the edit box for an item, or for a new one (nil).
func (v kitAdminView) Form(it *KitItem) kitItemForm {
	var f kitItemForm
	if it != nil {
		f.KitItem = *it
	}
	for _, o := range v.Shop.Items {
		if o.ID != f.ID && (o.Shares == 0 || o.ID == f.Shares) {
			f.ShareWith = append(f.ShareWith, *o)
		}
	}
	return f
}

func (a *App) kitAdmin(w http.ResponseWriter, r *http.Request) {
	shop := a.store.Kit()
	v := kitAdminView{Shop: shop, Round: shop.Round, Open: shop.IsOpen(time.Now())}
	if justRemoved(r) {
		v.Removed = shop.Removed
	}
	if n, err := strconv.Atoi(r.URL.Query().Get("round")); err == nil && n > 0 {
		v.Round = n
	}
	v.Current = v.Round == shop.Round
	v.Edit, _ = strconv.Atoi(r.URL.Query().Get("item"))
	v.Surveys, v.Card = a.store.Surveys(), a.kitCardOn()
	v.Orders = shop.RoundOrders(v.Round)
	v.Tally = shop.Tally(v.Orders)
	for _, o := range v.Orders {
		v.Total += o.Total()
		v.Subsidy += o.Subsidy()
		in, fees := o.CardCents()
		v.CardIn += in
		v.CardFees += fees
		if o.Paid() {
			v.PaidTotal += o.Total()
			v.Paid++
		}
	}
	flash, errMsg := flashFrom(r)
	a.renderAdmin(w, r, http.StatusOK, "kit", adminView{Title: "Club kit", Tab: "kit", Flash: flash, Error: errMsg, Kit: &v})
}

func (a *App) saveKitShop(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	closes := strings.TrimSpace(r.FormValue("closes"))
	if closes != "" {
		if _, err := time.Parse("2006-01-02", closes); err != nil {
			back(w, r, "/admin/kit?err=kit-date")
			return
		}
	}
	open := r.FormValue("open") != ""
	switch {
	case open && closes == "":
		back(w, r, "/admin/kit?err=kit-noclose")
		return
	case open && closes < time.Now().In(clubTZ).Format("2006-01-02"):
		back(w, r, "/admin/kit?err=kit-past")
		return
	}
	pay := strings.TrimSpace(r.FormValue("pay_url"))
	if _, sent := r.Form["pay_url"]; !sent { // paid by card: the form has no PayPal box, so keep the link
		pay = a.store.KitWindow().PayURL
	}
	if pay != "" {
		if u, err := url.Parse(pay); err != nil || u.Scheme != "https" || u.Host == "" {
			back(w, r, "/admin/kit?err=kit-pay")
			return
		}
	}
	survey, _ := strconv.Atoi(r.FormValue("survey"))
	var off int64
	if t := strings.TrimSpace(r.FormValue("survey_off")); t != "" {
		c, ok := parseMoney(t)
		if !ok || c < 0 {
			back(w, r, "/admin/kit?err=kit-off")
			return
		}
		off = c
	}
	name := cleanLine(r.FormValue("name"), 80)
	on := r.FormValue("survey_on") != ""
	if on && (survey == 0 || off == 0) {
		back(w, r, "/admin/kit?err=kit-survey")
		return
	}
	if err := a.store.SetKitShop(name, open, closes, pay, on, survey, off); err != nil {
		back(w, r, "/admin/kit?err=save")
		return
	}
	if _, sent := r.Form["pickup"]; sent {
		if err := a.store.SetKitPickup(cleanLine(r.FormValue("pickup"), 80)); err != nil {
			back(w, r, "/admin/kit?err=save")
			return
		}
	}
	back(w, r, "/admin/kit?ok=kit-saved")
}

// newKitRound starts next year's order.
func (a *App) newKitRound(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	name := cleanLine(r.FormValue("name"), 80)
	if name == "" {
		name = strconv.Itoa(time.Now().In(clubTZ).Year()+1) + " club kit order"
	}
	if err := a.store.NewKitRound(name); err != nil {
		back(w, r, "/admin/kit?err=save")
		return
	}
	back(w, r, "/admin/kit?ok=kit-round")
}

// saveKitItem adds or changes one item, with its photos (front and back) and 3D files.
func (a *App) saveKitItem(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 3*maxPhoto+maxKitModel+(1<<20)) // photo, back photo, print file and 3D model
	allowSlowUpload(w)
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		back(w, r, "/admin/kit?err=save")
		return
	}
	id, _ := strconv.Atoi(r.FormValue("id"))
	it := KitItem{ID: id}
	if id != 0 {
		for _, old := range a.store.Kit().Items {
			if old.ID == id {
				it = *old
			}
		}
	}
	it.Name = cleanLine(r.FormValue("name"), 80)
	it.Desc = cleanLine(r.FormValue("desc"), 300)
	it.Hidden = r.FormValue("hidden") != ""
	if it.Name == "" {
		back(w, r, "/admin/kit?err=name#items")
		return
	}
	var ok1, ok2 bool
	it.MemberPrice, ok1 = parseMoney(or(strings.TrimSpace(r.FormValue("member_price")), "0"))
	it.Price, ok2 = parseMoney(or(strings.TrimSpace(r.FormValue("price")), "0"))
	if !ok1 || !ok2 || it.MemberPrice < 0 || it.Price < 0 {
		back(w, r, "/admin/kit?err=kit-amount&item="+strconv.Itoa(id)+"#items")
		return
	}
	it.Limit, _ = strconv.Atoi(strings.TrimSpace(r.FormValue("limit")))
	it.Limit = max(0, min(it.Limit, maxKitQty))
	it.Shares, _ = strconv.Atoi(r.FormValue("shares"))
	it.Sizes = nil
	for _, s := range strings.Split(r.FormValue("sizes"), ",") {
		if s = cleanLine(s, 12); s != "" && !containsFold(it.Sizes, s) {
			it.Sizes = append(it.Sizes, s)
		}
	}
	if len(it.Sizes) == 0 {
		it.Sizes = []string{"One size"}
	}
	it.Options = parseKitOptions(r.FormValue("options"))
	if r.FormValue("photo_remove") != "" {
		it.Photo = ""
	}
	if src, err := a.savePhoto(r, "photo"); err != nil {
		back(w, r, "/admin/kit?err=kit-photo#items")
		return
	} else if src != "" {
		it.Photo = src
	}
	if r.FormValue("back_remove") != "" {
		it.Back = ""
	}
	if src, err := a.savePhoto(r, "back"); err != nil {
		back(w, r, "/admin/kit?err=kit-photo#items")
		return
	} else if src != "" {
		it.Back = src
	}
	if r.FormValue("3d_remove") != "" {
		it.Model, it.Print = "", ""
	}
	if src, err := a.saveKitModel(r, "model"); err != nil {
		back(w, r, "/admin/kit?err=kit-model&item="+strconv.Itoa(id)+"#items")
		return
	} else if src != "" {
		it.Model = src
	}
	if src, err := a.saveKitPrint(r, "print"); err != nil {
		back(w, r, "/admin/kit?err=kit-print&item="+strconv.Itoa(id)+"#items")
		return
	} else if src != "" {
		it.Print = src
	}
	saved, err := a.store.SaveKitItem(it)
	if err != nil {
		back(w, r, "/admin/kit?err=save")
		return
	}
	back(w, r, "/admin/kit?ok=kit-item#item-"+strconv.Itoa(saved))
}

// parseKitOptions reads the Options box: one option a line, "Fit:
// Standard, Relaxed, Slim". A line with no name is called Option.
func parseKitOptions(text string) []KitOption {
	var out []KitOption
	for _, line := range strings.Split(text, "\n") {
		name, list, ok := strings.Cut(line, ":")
		if !ok {
			name, list = "Option", line
		}
		o := KitOption{Name: cleanLine(name, 30)}
		for _, c := range strings.Split(list, ",") {
			if c = cleanLine(c, 20); c != "" && !containsFold(o.Choices, c) {
				o.Choices = append(o.Choices, c)
			}
		}
		if o.Name != "" && len(o.Choices) > 0 && len(out) < 3 {
			out = append(out, o)
		}
	}
	return out
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// cleanLine is s on one line, trimmed and cut to n characters.
func cleanLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}

func (a *App) moveKitItem(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	by := 1
	if r.FormValue("dir") == "up" {
		by = -1
	}
	a.store.MoveKitItem(id, by)
	back(w, r, "/admin/kit#item-"+strconv.Itoa(id))
}

func (a *App) removeKitItem(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	if _, err := a.store.RemoveKitItem(id); err != nil {
		back(w, r, "/admin/kit?err=save")
		return
	}
	back(w, r, "/admin/kit?undo=1#items")
}

func (a *App) restoreKitItem(w http.ResponseWriter, r *http.Request) {
	if err := a.store.RestoreKitItem(); err != nil {
		back(w, r, "/admin/kit?err=save")
		return
	}
	back(w, r, "/admin/kit?ok=kit-restored#items")
}

func (a *App) kitPaid(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	r.ParseForm()
	paid := r.FormValue("paid") == "1"
	if err := a.store.SetKitPaid(id, paid, time.Now()); err != nil {
		back(w, r, "/admin/kit?err=save")
		return
	}
	code := "kit-paid"
	if paid {
		a.sendKitReceipt(id)
	} else {
		code = "kit-unpaid"
	}
	back(w, r, "/admin/kit?ok="+code+"#o"+strconv.Itoa(id))
}

// kitStage moves one paid order to the status picked (Paid, On order,
// Ready to pick up, Picked up).
func (a *App) kitStage(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	r.ParseForm()
	if err := a.store.SetKitStage(id, r.FormValue("stage")); err != nil {
		back(w, r, "/admin/kit?err=save#o"+strconv.Itoa(id))
		return
	}
	back(w, r, "/admin/kit?ok=kit-stage#o"+strconv.Itoa(id))
}

// kitStageAll moves every paid order this year up to On order or Ready to
// pick up (never back), for when the board orders and when the kit comes in.
func (a *App) kitStageAll(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	if _, err := a.store.MoveKitStages(r.FormValue("stage")); err != nil {
		back(w, r, "/admin/kit?err=save#orders")
		return
	}
	back(w, r, "/admin/kit?ok=kit-stage#orders")
}

// kitEmail writes an email about the open order into the Email members
// draft, with each member's own order link as a button.
func (a *App) kitEmail(w http.ResponseWriter, r *http.Request) {
	shop := a.store.Kit()
	if d := a.store.Draft(); d.Subject != "" || d.Body != "" {
		back(w, r, "/admin/email?err=kit-draft")
		return
	}
	name := or(shop.Name, "The club kit order")
	var b strings.Builder
	b.WriteString("Hi {first_name},\n\n")
	b.WriteString("The club’s kit order is open")
	if l := shop.ClosesLabel(); l != "" {
		b.WriteString(" until " + l)
	}
	b.WriteString(". We order together once a year, and as a member you get the club price:\n\n")
	for _, it := range shop.Items {
		if !it.Shown() {
			continue
		}
		line := "- **" + it.Name + ":** " + money(it.MemberPrice)
		if l := it.LimitLabel(); l != "" {
			line += " " + l
		}
		if it.Saving() > 0 {
			line += " (regular price " + money(it.Price) + ")"
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\nUse your personal link to pick your pieces and sizes. You can edit your cart until you pay and place another order while the shop is open.\n\n")
	b.WriteString("[[Reserve my kit]({kit_link})]\n\n")
	if sv, off, ok := a.store.KitSurvey(0); ok && sv.IsOpen(time.Now()) {
		b.WriteString("Answer the [" + sv.Title + " survey](" + a.cfg.SiteURL + sv.Path() + ") and get " + money(off) + " more off your order.\n\n")
	}
	if a.kitCardOn() {
		b.WriteString("Once you’ve reserved, the page has a button to pay by card. Your order goes in once it’s paid.\n\n")
	} else if shop.PayURL != "" {
		b.WriteString("Once you’ve reserved, the page has a button to pay with PayPal. Your order goes in once it’s paid.\n\n")
	}
	b.WriteString("Once the kit arrives, pick it up at " + shop.PickupPlace() + ". We’ll email you when it’s ready.\n\n")
	b.WriteString("Not sure of your size? Ask on Discord: plenty of members have been through it.\n\nSee you on the road!\nPaxVelo")
	if err := a.store.SetDraft(EmailDraft{Subject: name + " is open", Body: b.String()}); err != nil {
		back(w, r, "/admin/email?err=save")
		return
	}
	back(w, r, "/admin/email?ok=kit-drafted")
}
