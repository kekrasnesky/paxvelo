package main

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"
)

// The club kit store (Website → Club kit, the public /kit page). Once a year
// the club puts in one bulk order with Jakroo. Members reserve their pieces
// and sizes from their own link (/kit?t=<member token>, sent in a club email
// with {kit_link}), see the member price the club's subsidy brings it down
// to, and pay their total by card (kitcard.go; PayPal while Stripe isn't set
// up, with admins pressing Mark paid), and the totals by size are what goes
// to Jakroo. The team store stays open all year
// at the regular price.
//
// The store is a list of items the board builds (photo, name, prices,
// sizes), so a new piece (gloves, a vest) is a new card, not new code. Each
// bulk order is a round. Members can start another cart after paying.
// Each paid order keeps its own prices, payments and pickup status.

type KitShop struct {
	Name     string      `json:"name,omitempty"`    // "2027 club kit order"
	Open     bool        `json:"open,omitempty"`    // taking orders (until Closes)
	Closes   string      `json:"closes,omitempty"`  // last day to order, 2006-01-02; empty = until it's switched off
	PayURL   string      `json:"pay_url,omitempty"` // a PayPal.me link: the member's total is added to it
	Opened   string      `json:"opened,omitempty"`  // the day orders last opened, 2006-01-02 (for the new-member kit email)
	Round    int         `json:"round"`
	NextItem int         `json:"next_item,omitempty"`
	Items    []*KitItem  `json:"items,omitempty"`
	NextOrd  int         `json:"next_order,omitempty"`
	Orders   []*KitOrder `json:"orders,omitempty"`
	Seeded   bool        `json:"seeded,omitempty"`
	Removed  *KitItem    `json:"removed,omitempty"` // the last item removed, for Undo
	// A thank-you for answering a survey: while SurveyOn, members who've
	// answered it, signed in, get SurveyOff (cents) off their order. Off
	// keeps the survey and amount for next time.
	SurveyOn  bool  `json:"survey_on,omitempty"`
	SurveyID  int   `json:"survey_id,omitempty"`
	SurveyOff int64 `json:"survey_off,omitempty"`
	// Pickup is where members collect their kit once it arrives ("" =
	// kitPickup): the checkout, the paid order, the kit email and the
	// pickup sheet say it.
	Pickup string `json:"pickup,omitempty"`
}

// kitPickup is where kit is picked up unless the board says otherwise.
const kitPickup = "Old Line Cycles"

// PickupPlace is where members pick up their kit.
func (k KitShop) PickupPlace() string { return or(k.Pickup, kitPickup) }

type KitItem struct {
	ID          int         `json:"id"`
	Name        string      `json:"name"`
	Desc        string      `json:"desc,omitempty"`
	Photo       string      `json:"photo,omitempty"`
	Back        string      `json:"back,omitempty"`  // its back: store cards fade to it under the pointer
	Model       string      `json:"model,omitempty"` // a 3D model (.glb) for the 3D view (kit3d.go)
	Print       string      `json:"print,omitempty"` // the flat print file the model wears, made square (kit3d.go)
	MemberPrice int64       `json:"member_price"`    // cents: what a member pays in the bulk order
	Price       int64       `json:"price"`           // cents: the regular price (the team store)
	Limit       int         `json:"limit,omitempty"` // how many each member gets at the member price; more are at the regular price. 0 = no limit
	Sizes       []string    `json:"sizes"`
	Options     []KitOption `json:"options,omitempty"` // like Gender (Men, Women, Youth) and Fit (Standard, Relaxed, Slim), picked with the size
	Hidden      bool        `json:"hidden,omitempty"`
	Shares      int         `json:"shares,omitempty"` // another piece's ID: their member-price limit is one count between them (a women's jersey with the club jersey)
}

// Saving is how much the club's subsidy takes off the regular price.
func (i KitItem) Saving() int64 {
	if i.Price > i.MemberPrice {
		return i.Price - i.MemberPrice
	}
	return 0
}

// Has3D says whether its page offers the 3D view: it needs both files.
func (i KitItem) Has3D() bool { return i.Model != "" && i.Print != "" }

// Shown says whether members see it: not hidden, and priced.
func (i KitItem) Shown() bool { return !i.Hidden && i.MemberPrice > 0 }

// SizeList is its sizes as the admin types them.
func (i KitItem) SizeList() string { return strings.Join(i.Sizes, ", ") }

// KitOption is one choice a member makes besides the size, like Fit.
type KitOption struct {
	Name    string   `json:"name"`
	Choices []string `json:"choices"`
}

// OptionText is its options as the admin types them: "Fit: Standard, Slim",
// one a line.
func (i KitItem) OptionText() string {
	var lines []string
	for _, o := range i.Options {
		lines = append(lines, o.Name+": "+strings.Join(o.Choices, ", "))
	}
	return strings.Join(lines, "\n")
}

// Variants are every mix of its options' choices, like "Men, Slim", in
// order; one "" without options.
func (i KitItem) Variants() []string {
	out := []string{""}
	for _, o := range i.Options {
		var next []string
		for _, v := range out {
			for _, c := range o.Choices {
				if v == "" {
					next = append(next, c)
				} else {
					next = append(next, v+", "+c)
				}
			}
		}
		if len(next) > 0 {
			out = next
		}
	}
	return out
}

// kitKey is how an order asks for a fit and size (just the size without a fit).
func kitKey(opts, size string) string {
	if opts == "" {
		return size
	}
	return opts + "\x00" + size
}

type KitOrder struct {
	ID         int       `json:"id"`
	Round      int       `json:"round"`
	Member     int       `json:"member"`
	Name       string    `json:"name"`
	Email      string    `json:"email"`
	Lines      []KitLine `json:"lines"`
	Note       string    `json:"note,omitempty"`
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`
	ManualPaid bool      `json:"manual_paid,omitempty"`
	PaidOn     string    `json:"paid_on,omitempty"` // 2006-01-02, when an admin marked it paid
	// Off is the survey thank-you (cents): worked out afresh while the order
	// is unpaid, kept as it was once it's paid.
	Off int64 `json:"off,omitempty"`
	// Cards are its card payments (kitcard.go), usually one; OldCard is
	// where one was kept before, moved into Cards when the data loads.
	Cards   []KitCard `json:"cards,omitempty"`
	OldCard *KitCard  `json:"card,omitempty"`
	Receipt string    `json:"receipt,omitempty"` // 2006-01-02, when the receipt email went (kitmail.go)
	// Stage is where a paid order is, set by the board: "" (just paid),
	// then kitStages' ordered, ready, picked.
	Stage string `json:"stage,omitempty"`
}

// KitLine is one piece in one size. Name and Each are kept as they were
// when ordered, so changing an item's price later doesn't change an order.
type KitLine struct {
	Item int    `json:"item"`
	Name string `json:"name"`
	Opts string `json:"opts,omitempty"` // the options picked, like "Men, Slim"
	Size string `json:"size"`
	Qty  int    `json:"qty"`
	Each int64  `json:"each"`           // cents
	Reg  int64  `json:"reg,omitempty"`  // the regular price then, for what the club pays
	Full bool   `json:"full,omitempty"` // past the item's limit: at the regular price
}

// Subsidy is what the club pays toward the line: the regular price less
// what the member pays.
func (l KitLine) Subsidy() int64 {
	if l.Reg > l.Each {
		return int64(l.Qty) * (l.Reg - l.Each)
	}
	return 0
}

func (o KitOrder) Subsidy() int64 {
	t := o.Discount()
	for _, l := range o.Lines {
		t += l.Subsidy()
	}
	return t
}

// LineTotal is the line's price: each × how many.
func (l KitLine) LineTotal() int64 { return int64(l.Qty) * l.Each }

// Total is what the member pays: the pieces less any survey thank-you.
func (o KitOrder) Total() int64 { return o.Pieces() - o.Discount() }

// Pieces is the pieces' prices added up.
func (o KitOrder) Pieces() int64 {
	var t int64
	for _, l := range o.Lines {
		t += int64(l.Qty) * l.Each
	}
	return t
}

// Discount is the survey thank-you, never more than the pieces.
func (o KitOrder) Discount() int64 { return max(0, min(o.Off, o.Pieces())) }

func (o KitOrder) Paid() bool { return o.PaidOn != "" }

// kitStages are a paid order's steps after Paid, in order.
var kitStages = []struct{ Key, Label string }{
	{"", "Paid"},
	{"ordered", "On order"},
	{"ready", "Ready to pick up"},
	{"picked", "Picked up"},
}

// kitStageAt is the stage's place in kitStages, -1 for an unknown one.
func kitStageAt(stage string) int {
	return slices.IndexFunc(kitStages, func(s struct{ Key, Label string }) bool { return s.Key == stage })
}

// StageLabel is where a paid order is: Paid, On order, Ready to pick up,
// Picked up; "" while it isn't paid.
func (o KitOrder) StageLabel() string {
	if !o.Paid() {
		return ""
	}
	if i := kitStageAt(o.Stage); i > 0 {
		return kitStages[i].Label
	}
	return kitStages[0].Label
}

// StageLine is a paid order's status for the member: "" just paid, "On
// order", "Ready to pick up at <place>", "Picked up". The place shows only
// once it's ready.
func (o KitOrder) StageLine(place string) string {
	if !o.Paid() || o.Stage == "" {
		return ""
	}
	if o.Stage == "ready" {
		return o.StageLabel() + " at " + place
	}
	return o.StageLabel()
}

// Choice is the line's options and size: "Men, Slim, M", or "M".
func (l KitLine) Choice() string {
	if l.Opts == "" {
		return l.Size
	}
	return l.Opts + ", " + l.Size
}

// KitPick is one thing in an order, however it's priced: an item in one
// mix of options and size.
type KitPick struct {
	Item        int
	Name, Opts  string
	Size        string
	Qty, AtFull int // how many, and how many of those at the regular price
	Total       int64
}

func (p KitPick) Choice() string { return KitLine{Opts: p.Opts, Size: p.Size}.Choice() }

// Picks are the order's lines put together by item, options and size.
func (o KitOrder) Picks() []KitPick {
	var out []KitPick
	for _, l := range o.Lines {
		i := slices.IndexFunc(out, func(p KitPick) bool { return p.Item == l.Item && p.Opts == l.Opts && p.Size == l.Size })
		if i < 0 {
			out = append(out, KitPick{Item: l.Item, Name: l.Name, Opts: l.Opts, Size: l.Size})
			i = len(out) - 1
		}
		out[i].Qty += l.Qty
		out[i].Total += l.LineTotal()
		if l.Full {
			out[i].AtFull += l.Qty
		}
	}
	return out
}

// Summary is the order on one line: "Club jersey Slim, M ×2, Bib shorts L".
// A size split between member and regular price is one piece of it.
func (o KitOrder) Summary() string {
	type key struct {
		item       int
		name, size string
	}
	var keys []key
	qty := map[key]int{}
	for _, l := range o.Lines {
		k := key{l.Item, l.Name, l.Choice()}
		if qty[k] == 0 {
			keys = append(keys, k)
		}
		qty[k] += l.Qty
	}
	var parts []string
	for _, k := range keys {
		s := k.name + " " + k.size
		if qty[k] > 1 {
			s += fmt.Sprintf(" ×%d", qty[k])
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, ", ")
}

// Qty is how many of an item in a mix of options and size the order has.
func (o *KitOrder) Qty(item int, opts, size string) int {
	if o == nil {
		return 0
	}
	n := 0
	for _, l := range o.Lines {
		if l.Item == item && l.Opts == opts && l.Size == size {
			n += l.Qty
		}
	}
	return n
}

// LimitLabel is the item's limit as the page says it: "Save $75 on your first".
func (i KitItem) LimitLabel() string {
	switch {
	case i.Limit <= 0 || i.Saving() == 0:
		return ""
	case i.Limit == 1:
		return "on your first"
	}
	return fmt.Sprintf("on your first %d", i.Limit)
}

// priced splits how many of an item a member wants in each mix of options
// and size (kitKey) into lines: up to the item's limit at the member price,
// whatever the options, and the rest at the regular price.
func (i KitItem) priced(want map[string]int) []KitLine {
	left := i.Limit
	return i.pricedFrom(want, &left)
}

// pricedFrom is priced with the member-price count left shared with the
// pieces it shares a limit with (Shares), used up in the store's order.
func (i KitItem) pricedFrom(want map[string]int, left *int) []KitLine {
	var lines []KitLine
	limited := i.Limit > 0 && i.Price > i.MemberPrice
	for _, v := range i.Variants() {
		for _, size := range i.Sizes {
			q := min(want[kitKey(v, size)], maxKitQty)
			if q <= 0 {
				continue
			}
			at := q
			if limited {
				at = min(q, *left)
				*left -= at
			}
			l := KitLine{Item: i.ID, Name: i.Name, Opts: v, Size: size, Reg: i.Price}
			if at > 0 {
				l.Qty, l.Each = at, i.MemberPrice
				lines = append(lines, l)
			}
			if q > at {
				l.Qty, l.Each, l.Full = q-at, i.Price, true
				lines = append(lines, l)
			}
		}
	}
	return lines
}

// group is the piece whose member-price limit an item counts against: the
// one it shares with (following a chain, safe from loops), or itself.
func (k KitShop) group(id int) int {
	seen := map[int]bool{}
	for !seen[id] {
		seen[id] = true
		i := slices.IndexFunc(k.Items, func(it *KitItem) bool { return it.ID == id })
		if i < 0 || k.Items[i].Shares == 0 || !slices.ContainsFunc(k.Items, func(it *KitItem) bool { return it.ID == k.Items[i].Shares }) {
			break
		}
		id = k.Items[i].Shares
	}
	return id
}

// SharedWith names the other pieces on show that share an item's
// member-price limit, for the tooltip on its saving.
func (k KitShop) SharedWith(it KitItem) string {
	var names []string
	g := k.group(it.ID)
	for _, o := range k.Items {
		if o.ID != it.ID && o.Shown() && k.group(o.ID) == g {
			names = append(names, o.Name)
		}
	}
	return strings.Join(names, ", ")
}

// Ordering is how many members have ordered in the current round.
func (k KitShop) Ordering() int {
	members := map[int]bool{}
	for _, o := range k.Orders {
		if o.Round == k.Round {
			members[o.Member] = true
		}
	}
	return len(members)
}

// memberOrders lists this round's orders, cart first, then newest paid
// first. A refund or an admin undo can reopen an older order.
func (k KitShop) memberOrders(member int) kitOrders {
	var unpaid, paid kitOrders
	for _, o := range slices.Backward(k.Orders) {
		if o.Round != k.Round || o.Member != member {
			continue
		}
		if o.Paid() {
			paid = append(paid, o)
		} else {
			unpaid = append(unpaid, o)
		}
	}
	return append(unpaid, paid...)
}

type kitOrders []*KitOrder

func (orders kitOrders) cart() *KitOrder {
	if len(orders) > 0 && !orders[0].Paid() {
		return orders[0]
	}
	return nil
}

// reservedLimits counts member-price pieces in the member's other orders.
// A refund or an undo can reopen one while a newer cart is in progress.
// Its pieces still count until they're removed.
func (k KitShop) reservedLimits(member int, cart *KitOrder) map[int]int {
	used := map[int]int{}
	for _, o := range k.Orders {
		if o.Round != k.Round || o.Member != member || o == cart {
			continue
		}
		for _, l := range o.Lines {
			if !l.Full && l.Reg > l.Each {
				used[k.group(l.Item)] += l.Qty
			}
		}
	}
	return used
}

func (k KitShop) surveyUsed(member int) bool {
	return slices.ContainsFunc(k.Orders, func(o *KitOrder) bool {
		return o.Round == k.Round && o.Member == member && o.Paid() && o.Discount() > 0
	})
}

// kitSizes are a new item's sizes until the board changes them.
var kitSizes = []string{"XS", "S", "M", "L", "XL", "2XL", "3XL"}

// maxKitQty keeps a typo (11 jerseys) from going in.
const maxKitQty = 5

// IsOpen says whether members can order today.
func (k KitShop) IsOpen(now time.Time) bool {
	return k.Open && (k.Closes == "" || now.In(clubTZ).Format("2006-01-02") <= k.Closes)
}

// ClosesLabel is the last day to order, like "Sunday, January 31".
func (k KitShop) ClosesLabel() string {
	t, err := time.Parse("2006-01-02", k.Closes)
	if err != nil {
		return ""
	}
	return t.Format("Monday, January 2")
}

// PayLink is where a member pays total: the PayPal.me link with the amount
// on the end, so PayPal fills it in. Any other link is used as it is.
func (k KitShop) PayLink(total int64) string {
	if k.PayURL == "" || total <= 0 {
		return ""
	}
	u, err := url.Parse(k.PayURL)
	if err != nil {
		return ""
	}
	if host := strings.TrimPrefix(strings.ToLower(u.Host), "www."); host == "paypal.me" {
		return strings.TrimRight(k.PayURL, "/") + "/" + moneyInput(total) + "USD"
	}
	return k.PayURL
}

// KitTally is how many of each item in each mix of options and size a
// round's orders add up to: the bulk order for Jakroo. Cols are the sizes
// ordered; Rows, one per mix ordered (one with none for most items).
type KitTally struct {
	ItemID int
	Item   string
	// Options are the item's option names (Gender, Fit), for splitting a
	// row's Opts into columns; none for an item no longer in the store.
	Options []string
	Cols    []string
	Rows    []KitTallyRow
	Total   int
	Paid    int // pieces in paid orders
}

type KitTallyRow struct {
	Opts  string
	Cells []KitCount // one for each of Cols
}

type KitCount struct {
	Size      string
	Qty, Paid int
}

// Unpaid is how many are in orders not paid yet.
func (c KitCount) Unpaid() int { return c.Qty - c.Paid }

// Unpaid is how many of the item are in orders not paid yet.
func (t KitTally) Unpaid() int { return t.Total - t.Paid }

// OptionCells splits a row's options ("Men, Slim") into one per option name,
// or keeps them whole when the item's options have changed since.
func (t KitTally) OptionCells(opts string) []string {
	if opts == "" {
		return nil
	}
	parts := strings.Split(opts, ", ")
	if len(parts) != len(t.Options) {
		return []string{opts}
	}
	return parts
}

// ---- Store ----

// seedKit starts the store with the club's two pieces, unpriced (so not on
// the website) until the board fills in this year's prices. Callers hold s.mu.
func (s *Store) seedKit() {
	k := &s.d.Kit
	if k.Seeded {
		return
	}
	k.Seeded = true
	if k.Round == 0 {
		k.Round = 1
	}
	for _, it := range []KitItem{
		{Name: "Club jersey", Desc: "Short sleeves, the club’s blue design.", Photo: "/photos/kit-jersey.webp"},
		{Name: "Bib shorts", Desc: "Black, with the club’s colors on the legs.", Photo: "/photos/kit-bibs.webp"},
	} {
		k.NextItem++
		it.ID, it.Sizes = k.NextItem, slices.Clone(kitSizes)
		k.Items = append(k.Items, &it)
	}
}

// Kit returns a copy of the store.
func (s *Store) Kit() KitShop {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := s.d.Kit
	k.Items = make([]*KitItem, len(s.d.Kit.Items))
	for i, it := range s.d.Kit.Items {
		c := *it
		c.Sizes, c.Options = slices.Clone(it.Sizes), slices.Clone(it.Options)
		k.Items[i] = &c
	}
	k.Orders = make([]*KitOrder, len(s.d.Kit.Orders))
	for i, o := range s.d.Kit.Orders {
		c := *o
		c.Cards = slices.Clone(o.Cards)
		c.Lines = slices.Clone(o.Lines)
		s.kitOff(&c)
		k.Orders[i] = &c
	}
	return k
}

// KitUnpaid is how many of this round's orders aren't paid yet.
func (s *Store) KitUnpaid() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, o := range s.d.Kit.Orders {
		if o.Round == s.d.Kit.Round && !o.Paid() {
			n++
		}
	}
	return n
}

// KitWindow is the store's order window, without its items and orders.
func (s *Store) KitWindow() KitShop {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := s.d.Kit
	k.Items, k.Orders, k.Removed = nil, nil, nil
	return k
}

// SetKitShop saves the order window, pay link and survey thank-you.
func (s *Store) SetKitShop(name string, open bool, closes, payURL string, surveyOn bool, surveyID int, surveyOff int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := &s.d.Kit
	if open && !k.Open {
		k.Opened = time.Now().In(clubTZ).Format("2006-01-02")
	}
	if surveyOff <= 0 || s.survey(surveyID) == nil {
		surveyOn = false
	}
	k.Name, k.Open, k.Closes, k.PayURL = name, open, closes, payURL
	k.SurveyOn, k.SurveyID, k.SurveyOff = surveyOn, surveyID, max(0, surveyOff)
	return s.save()
}

// SetKitPickup saves where members pick up their kit ("" = kitPickup).
func (s *Store) SetKitPickup(place string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if place == kitPickup {
		place = ""
	}
	s.d.Kit.Pickup = place
	return s.save()
}

// kitOff works out an unpaid order's survey thank-you: the shop's amount if
// the member has answered its survey, signed in. A paid order keeps what it
// was paid with. Callers hold s.mu.
func (s *Store) kitOff(o *KitOrder) {
	if o.Paid() {
		return
	}
	o.Off = 0
	k := &s.d.Kit
	if o.Round != k.Round || !k.SurveyOn || k.SurveyOff <= 0 || k.surveyUsed(o.Member) {
		return
	}
	if sv := s.survey(k.SurveyID); sv != nil {
		if _, ok := sv.AnswerByMember(o.Member); ok {
			o.Off = k.SurveyOff
		}
	}
}

// KitSurvey is the survey offer still available to a member this round.
// Member 0 gets the general offer for visitors and the club email.
func (s *Store) KitSurvey(member int) (Survey, int64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := &s.d.Kit
	if !k.SurveyOn || k.SurveyOff <= 0 || (member != 0 && k.surveyUsed(member)) {
		return Survey{}, 0, false
	}
	sv := s.survey(k.SurveyID)
	if sv == nil {
		return Survey{}, 0, false
	}
	return cloneSurvey(sv), k.SurveyOff, true
}

// NewKitRound starts next year's order: closed, with no orders yet. The old
// round's orders stay.
func (s *Store) NewKitRound(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := &s.d.Kit
	k.Round++
	k.Open, k.Closes, k.Opened, k.Name = false, "", "", name
	return s.save()
}

// SaveKitItem adds an item (ID 0) or changes one.
func (s *Store) SaveKitItem(it KitItem) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := &s.d.Kit
	i := slices.IndexFunc(k.Items, func(old *KitItem) bool { return old.ID == it.ID })
	if it.ID != 0 && i < 0 {
		return 0, errNotFound
	}
	if it.Shares == it.ID || !slices.ContainsFunc(k.Items, func(o *KitItem) bool { return o.ID == it.Shares }) {
		it.Shares = 0
	}
	joined := it.Shares != 0 && (i < 0 || k.Items[i].Shares != it.Shares)
	repriced := it.Shares != 0 // a new piece joining a group can change its limit
	if i >= 0 {
		old := k.Items[i]
		repriced = old.MemberPrice != it.MemberPrice || old.Price != it.Price || old.Limit != it.Limit || old.Shares != it.Shares
	}
	if i < 0 {
		k.NextItem++
		it.ID = k.NextItem
		k.Items = append(k.Items, &it)
	} else {
		*k.Items[i] = it
	}
	// A shared limit is one number: a piece joining a group takes the
	// group's; otherwise the one just saved goes to the whole group.
	g := k.group(it.ID)
	if joined {
		for _, o := range k.Items {
			if o.ID == g {
				it.Limit = o.Limit
			}
		}
	}
	for _, o := range k.Items {
		if k.group(o.ID) == g {
			o.Limit = it.Limit
		}
	}
	if repriced {
		s.repriceKitOrders()
	}
	return it.ID, s.save()
}

// MoveKitItem moves an item one place up (-1) or down (+1).
func (s *Store) MoveKitItem(id, by int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := s.d.Kit.Items
	i := slices.IndexFunc(items, func(it *KitItem) bool { return it.ID == id })
	j := i + by
	if i < 0 || j < 0 || j >= len(items) {
		return nil
	}
	items[i], items[j] = items[j], items[i]
	return s.save()
}

// RemoveKitItem takes an item out of the store. Orders keep their lines.
func (s *Store) RemoveKitItem(id int) (KitItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := &s.d.Kit
	i := slices.IndexFunc(k.Items, func(it *KitItem) bool { return it.ID == id })
	if i < 0 {
		return KitItem{}, errNotFound
	}
	it := *k.Items[i]
	k.Items = slices.Delete(k.Items, i, i+1)
	k.Removed = &it
	return it, s.save()
}

// RestoreKitItem puts the last removed item back at the end.
func (s *Store) RestoreKitItem() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := &s.d.Kit
	if k.Removed == nil {
		return nil
	}
	it := *k.Removed
	k.Items, k.Removed = append(k.Items, &it), nil
	return s.save()
}

// KitOrderFor returns the cart for reminders, or the latest paid order
// when the member has already checked out.
func (s *Store) KitOrderFor(member int) (KitOrder, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	orders := s.d.Kit.memberOrders(member)
	if len(orders) == 0 {
		return KitOrder{}, false
	}
	c := *orders[0]
	c.Cards = slices.Clone(c.Cards)
	c.Lines = slices.Clone(c.Lines)
	s.kitOff(&c)
	return c, true
}

var (
	errKitClosed  = errors.New("the kit order is closed")
	errKitChanged = errors.New("the cart changed")
)

// PlaceKitOrder sets a member's order in the current round to want (item ID
// → size → how many), priced at today's member prices. Nothing wanted
// removes the order. A paid order can't change here.
func (s *Store) PlaceKitOrder(m Member, want map[int]map[string]int, note string, now time.Time) (KitOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.placeKitOrder(m, s.d.Kit.memberOrders(m.ID).cart(), want, note, now)
}

// ChangeKitOrder changes a member's order in the current round: change gets
// what they have now (item ID → kitKey → how many) and their note, to change
// in place. Prices are worked out again, as in PlaceKitOrder.
func (s *Store) ChangeKitOrder(m Member, orderID int, change func(want map[int]map[string]int, note *string), now time.Time) (KitOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	want, note := map[int]map[string]int{}, ""
	o := s.d.Kit.memberOrders(m.ID).cart()
	if orderID != 0 && (o == nil || o.ID != orderID) {
		return KitOrder{}, errKitChanged
	}
	if o != nil {
		want, note = kitWant(o.Lines), o.Note
	}
	change(want, &note)
	return s.placeKitOrder(m, o, want, note, now)
}

// kitLines prices what a member wants (item ID → kitKey → how many) as the
// store stands: each member-price limit counted once across the pieces that
// share it. Pieces the store no longer offers as they were ordered (hidden,
// removed, a size or option changed) stay as they were, fewer if asked.
func (k *KitShop) kitLines(member int, want map[int]map[string]int, cart *KitOrder) []KitLine {
	var was []KitLine
	if cart != nil {
		was = cart.Lines
	}
	// Pieces kept at the member price (no longer offered as ordered) still
	// use their share of it.
	reserved := k.reservedLimits(member, cart)
	for _, l := range was {
		if l.Full || l.Reg <= l.Each {
			continue
		}
		q := min(l.Qty, want[l.Item][kitKey(l.Opts, l.Size)])
		if q > 0 && !slices.ContainsFunc(k.Items, func(it *KitItem) bool {
			return it.ID == l.Item && it.Shown() && slices.Contains(it.Sizes, l.Size) && slices.Contains(it.Variants(), l.Opts)
		}) {
			reserved[k.group(l.Item)] += q
		}
	}
	var lines []KitLine
	priced := map[int]map[string]bool{}
	left := map[int]*int{} // member-price count left, by group
	for _, it := range k.Items {
		if it.Shown() {
			g := k.group(it.ID)
			if left[g] == nil {
				n := max(0, it.Limit-reserved[g])
				left[g] = &n
			}
			ls := it.pricedFrom(want[it.ID], left[g])
			for _, l := range ls {
				if priced[l.Item] == nil {
					priced[l.Item] = map[string]bool{}
				}
				priced[l.Item][kitKey(l.Opts, l.Size)] = true
			}
			lines = append(lines, ls...)
		}
	}
	rest := map[int]map[string]int{}
	for id, w := range want {
		rest[id] = maps.Clone(w)
	}
	for _, l := range was {
		key := kitKey(l.Opts, l.Size)
		if priced[l.Item][key] {
			continue
		}
		if q := min(l.Qty, rest[l.Item][key]); q > 0 {
			l.Qty = q
			rest[l.Item][key] -= q
			lines = append(lines, l)
		}
	}
	return lines
}

// kitWant is what an order's lines ask for: item ID → kitKey → how many.
func kitWant(lines []KitLine) map[int]map[string]int {
	want := map[int]map[string]int{}
	for _, l := range lines {
		if want[l.Item] == nil {
			want[l.Item] = map[string]int{}
		}
		want[l.Item][kitKey(l.Opts, l.Size)] += l.Qty
	}
	return want
}

// repriceKitOrders prices this round's unpaid orders again after a piece's
// prices or member-price limit changed, so a cart filled before (both
// jerseys at the member price, say) follows the new rule. Paid ones keep
// what they paid, and part-paid ones by card are left for the treasurer.
func (s *Store) repriceKitOrders() {
	k := &s.d.Kit
	for _, o := range k.Orders {
		if o.Round != k.Round || o.Paid() || len(o.Cards) > 0 {
			continue
		}
		if lines := k.kitLines(o.Member, kitWant(o.Lines), o); len(lines) > 0 {
			o.Lines = lines
		}
	}
}

func (s *Store) placeKitOrder(m Member, o *KitOrder, want map[int]map[string]int, note string, now time.Time) (KitOrder, error) {
	k := &s.d.Kit
	if !k.IsOpen(now) {
		return KitOrder{}, errKitClosed
	}
	lines := k.kitLines(m.ID, want, o)
	if len(lines) == 0 && (o == nil || len(o.Cards) == 0) { // one with card payments stays, for the treasurer
		if o != nil {
			i := slices.Index(k.Orders, o)
			k.Orders = slices.Delete(k.Orders, i, i+1)
			return KitOrder{}, s.save()
		}
		return KitOrder{}, nil
	}
	if o == nil {
		k.NextOrd++
		o = &KitOrder{ID: k.NextOrd, Round: k.Round, Member: m.ID, Created: now.UTC()}
		k.Orders = append(k.Orders, o)
	}
	o.Name, o.Email, o.Lines, o.Note, o.Updated = m.Name, m.Email, lines, note, now.UTC()
	if len(o.Cards) > 0 { // part paid by card: paid once what's left is covered
		s.kitOff(o)
		if o.Total() > 0 && o.CardPaid() >= o.Total() {
			o.PaidOn = now.In(clubTZ).Format("2006-01-02")
			if over := o.CardPaid() - o.Total(); over > 0 { // they took pieces out after paying for them
				last := &o.Cards[len(o.Cards)-1]
				last.Note = strings.TrimSpace(last.Note + " " + money(over) + " more than the order")
			}
		}
	}
	c := *o
	c.Cards = slices.Clone(o.Cards)
	s.kitOff(&c)
	return c, s.save()
}

// SetKitPaid marks an order paid today, or not paid.
func (s *Store) SetKitPaid(id int, paid bool, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.d.Kit.Orders {
		if o.ID == id {
			o.ManualPaid = paid
			o.PaidOn = ""
			o.Stage = ""
			s.kitOff(o) // unpaid: worked out again; paid: kept from now on
			if paid {
				o.PaidOn = now.In(clubTZ).Format("2006-01-02")
			}
			return s.save()
		}
	}
	return errNotFound
}

var errKitStage = errors.New("unknown kit order status")

// SetKitStage moves a paid order to stage (a kitStages key).
func (s *Store) SetKitStage(id int, stage string) error {
	if kitStageAt(stage) < 0 {
		return errKitStage
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.d.Kit.Orders {
		if o.ID == id {
			if o.PaidOn == "" {
				return errKitStage
			}
			o.Stage = stage
			return s.save()
		}
	}
	return errNotFound
}

// MoveKitStages moves every paid order in the current round that is behind
// stage up to it, never back; it says how many moved.
func (s *Store) MoveKitStages(stage string) (int, error) {
	at := kitStageAt(stage)
	if at <= 0 {
		return 0, errKitStage
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, o := range s.d.Kit.Orders {
		if o.Round == s.d.Kit.Round && o.PaidOn != "" && kitStageAt(o.Stage) < at {
			o.Stage = stage
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	return n, s.save()
}

// RoundOrders are a round's orders, oldest first.
func (k KitShop) RoundOrders(round int) []KitOrder {
	var out []KitOrder
	for _, o := range k.Orders {
		if o.Round == round {
			out = append(out, *o)
		}
	}
	return out
}

// Rounds are the rounds that have orders, plus the current one, newest first.
func (k KitShop) Rounds() []int {
	out := []int{k.Round}
	for _, o := range k.Orders {
		if !slices.Contains(out, o.Round) {
			out = append(out, o.Round)
		}
	}
	slices.Sort(out)
	slices.Reverse(out)
	return out
}

// Tally adds up orders by item and size, in the store's order of items and
// sizes, with anything no longer in the store at the end. Items go by
// their number, so a piece renamed while orders are open stays one item
// (under its name now).
func (k KitShop) Tally(orders []KitOrder) []KitTally {
	type key struct {
		item      int
		fit, size string
	}
	qty, paid := map[key]int{}, map[key]int{}
	var ids []int
	names, opts := map[int]string{}, map[int][]string{}
	fits, sizes := map[int][]string{}, map[int][]string{}
	for _, it := range k.Items { // store order first, then anything since removed
		ids = append(ids, it.ID)
		names[it.ID] = it.Name
		for _, o := range it.Options {
			opts[it.ID] = append(opts[it.ID], o.Name)
		}
		fits[it.ID] = append(fits[it.ID], it.Variants()...)
		sizes[it.ID] = append(sizes[it.ID], it.Sizes...)
	}
	for _, o := range orders {
		for _, l := range o.Lines {
			if !slices.Contains(ids, l.Item) {
				ids = append(ids, l.Item)
				names[l.Item] = l.Name
			}
			if !slices.Contains(fits[l.Item], l.Opts) {
				fits[l.Item] = append(fits[l.Item], l.Opts)
			}
			if !slices.Contains(sizes[l.Item], l.Size) {
				sizes[l.Item] = append(sizes[l.Item], l.Size)
			}
			qty[key{l.Item, l.Opts, l.Size}] += l.Qty
			if o.Paid() {
				paid[key{l.Item, l.Opts, l.Size}] += l.Qty
			}
		}
	}
	var out []KitTally
	for _, id := range ids {
		t := KitTally{ItemID: id, Item: names[id], Options: opts[id]}
		rowFits := fits[id]
		for _, sz := range sizes[id] {
			for _, f := range rowFits {
				if qty[key{id, f, sz}] > 0 {
					t.Cols = append(t.Cols, sz)
					break
				}
			}
		}
		for _, f := range rowFits {
			row := KitTallyRow{Opts: f}
			for _, sz := range t.Cols {
				c := KitCount{Size: sz, Qty: qty[key{id, f, sz}], Paid: paid[key{id, f, sz}]}
				row.Cells = append(row.Cells, c)
				t.Total += c.Qty
				t.Paid += c.Paid
			}
			if slices.ContainsFunc(row.Cells, func(c KitCount) bool { return c.Qty > 0 }) {
				t.Rows = append(t.Rows, row)
			}
		}
		if t.Total > 0 {
			out = append(out, t)
		}
	}
	return out
}
