package main

import (
	"errors"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The public club store, laid out like an online shop: /kit is the
// storefront (kit.md's words around a grid of pieces), /kit/p/<id> a piece's
// own page (photo, price, options, size, Add to cart), /kit/cart the cart
// and /kit/checkout the checkout, which pays by card through Stripe
// (kitcard.go) and then shows the order as placed. The cart is the member's
// unpaid KitOrder, separate from their paid orders this round. From a member's
// own link (/kit?t=) or signed in, Add to cart reserves pieces; the link is
// remembered in a cookie on /kit (and the pages under it), like
// /membership's, so the store opens their cart next time. Signed in, nothing
// is remembered and links carry no ?t=, and every sign-out expires the cookie,
// so a signed-out browser shows no cart.

const kitCookie = "pv_kit"

type kitView struct {
	View      string       // "store", "product", "cart" or "checkout"
	Item      *KitItem     // the piece on its own page
	Added     bool         // a piece just went in the cart: the cart drawer opens
	Page      *contentPage // content/kit.md
	Shop      KitShop
	Items     []KitItem // the ones on show
	Open      bool
	Token     string
	SignedIn  bool // the token is the signed-in member's: links need no ?t=
	Member    *Member
	Lapsed    bool        // their dues ran out: no member prices until they renew
	Test      bool        // the link in a test email
	Invalid   bool        // a link that isn't anyone's (any more)
	Order     *KitOrder   // the cart, or the specific order on the checkout page
	Orders    kitOrders   // this member's orders this round
	used      map[int]int // member-price pieces already bought, by group
	Saved     bool
	Message   string
	MyLink    string  // their membership page
	StoreURL  string  // the team store, open all year
	SizeURL   string  // Find my size: Jakroo's fit and sizing guide
	Card      bool    // orders are paid by card (kitcard.go)
	Ordering  int     // members who've ordered this round, shown from kitShowCount
	Survey    *Survey // answering it takes SurveyOff off the order
	SurveyOff int64
	Answered  bool // this member has answered it
}

// SurveyApplied: they've answered the survey, so the thank-you comes off.
func (v kitView) SurveyApplied() bool { return v.Survey != nil && v.Answered }

// InOrder is how many of a piece are in the member's order, 0 for none.
func (v kitView) InOrder(item int) int {
	n := 0
	if v.Order != nil {
		for _, l := range v.Order.Lines {
			if l.Item == item {
				n += l.Qty
			}
		}
	}
	return n
}

// CartCount is how many pieces are in the cart.
func (v kitView) CartCount() int {
	n := 0
	if v.Order != nil {
		for _, l := range v.Order.Lines {
			n += l.Qty
		}
	}
	return n
}

// Photo is a piece's photo, by its item number, for the cart's lines.
func (v kitView) Photo(item int) string {
	for _, it := range v.Shop.Items {
		if it.ID == item {
			return it.Photo
		}
	}
	return ""
}

// First says whether it is the first piece on show: the survey thank-you
// shows on its price, since it comes off once per member per round.
func (v kitView) First(it KitItem) bool { return len(v.Items) > 0 && v.Items[0].ID == it.ID }

// Others are the pieces on show besides the one on its own page.
func (v kitView) Others() []KitItem {
	var out []KitItem
	for _, it := range v.Items {
		if v.Item == nil || it.ID != v.Item.ID {
			out = append(out, it)
		}
	}
	return out
}

// U is a store address carrying the member's link, so the pages work for a
// member whose browser doesn't keep the cookie. Signed in, it needs none, and
// leaves none in the browser's history once they sign out.
func (v kitView) U(path string) string {
	if v.Token == "" || v.Invalid || v.SignedIn {
		return path
	}
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + "t=" + url.QueryEscape(v.Token)
}

// SignInURL signs a visitor in and brings them back to the page they're on.
func (v kitView) SignInURL() string {
	next := "/kit"
	switch {
	case v.Item != nil:
		next = "/kit/p/" + strconv.Itoa(v.Item.ID)
	case v.View == "cart" || v.View == "checkout":
		next = "/kit/cart"
	}
	return "/signin?next=" + url.QueryEscape(next)
}

// kitPiece is a piece with the page it's on, for the price template.
type kitPiece struct {
	V       kitView
	It      KitItem
	Regular bool
}

// Piece shows only the savings still available after earlier purchases.
func (v kitView) Piece(it KitItem) kitPiece {
	regular := false
	if it.Limit > 0 && it.Saving() > 0 {
		it.Limit = max(0, it.Limit-v.used[v.Shop.group(it.ID)])
		if it.Limit == 0 {
			it.MemberPrice, regular = it.Price, true
		}
	}
	return kitPiece{v, it, regular}
}

func (p kitPiece) SurveyPrice() int64 { return max(0, p.It.MemberPrice-p.V.SurveyOff) }

// kitLineView is a cart line with the page it's on.
type kitLineView struct {
	V kitView
	P KitPick
}

// Line pairs a cart line with the page, for {{template "kit-line-what"}}.
func (v kitView) Line(p KitPick) kitLineView { return kitLineView{v, p} }

// Less and More are the cart's − and + without scripts: how many each sets.
func (p KitPick) Less() int { return max(0, p.Qty-1) }
func (p KitPick) More() int { return min(maxKitQty, p.Qty+1) }

// OGImage is the piece's photo when a piece's page is shared.
func (v kitView) OGImage() string {
	if v.Item != nil && strings.HasPrefix(v.Item.Photo, "/") {
		return v.Item.Photo
	}
	return ""
}

// CanCheckout: there's something in the cart still to pay, while the order
// is open. Once it closes the board orders from Jakroo, so a payment then
// would be for kit that isn't coming.
func (v kitView) CanCheckout() bool {
	return v.Open && v.Member != nil && !v.Lapsed && v.Order != nil && len(v.Order.Lines) > 0 && !v.Order.Paid()
}

// Missed: they reserved kit but didn't pay before the order closed.
func (v kitView) Missed() bool {
	return !v.Open && v.Order != nil && len(v.Order.Lines) > 0 && !v.Order.Paid()
}

// AskSurvey: the survey thank-you is on offer and they haven't had it yet.
func (v kitView) AskSurvey() bool {
	return v.Survey != nil && v.Open && !v.Answered && v.Survey.IsOpen(time.Now())
}

// kitSizeURL is Jakroo's fit and sizing guide, for Find my size.
const kitSizeURL = "https://jakroo.com/fit-and-sizing"

// kitShowCount: fewer members ordering than this isn't worth saying.
const kitShowCount = 3

// OrderingLabel is "14 members ordering", or nothing while it's only a few.
func (v kitView) OrderingLabel() string {
	if !v.Open || v.Ordering < kitShowCount {
		return ""
	}
	return strconv.Itoa(v.Ordering) + " members ordering"
}

// CanOrder: the form shows.
func (v kitView) CanOrder() bool {
	return v.Open && v.Member != nil && !v.Lapsed
}

// PayLink is where they pay their order's total.
func (v kitView) PayLink() string {
	if v.Order == nil || v.Order.Paid() || v.Card || !v.Open {
		return ""
	}
	return v.Shop.PayLink(v.Order.Total())
}

func (a *App) kitToken(w http.ResponseWriter, r *http.Request) string {
	me, in := a.signedIn(r)
	if t := r.URL.Query().Get("t"); t != "" {
		// Their own link while signed in isn't kept: the sign-in is enough,
		// and signing out then leaves nothing behind on /kit.
		if t != testToken && !(in && t == me.Token) {
			if _, ok := a.store.MemberByToken(t); ok {
				a.rememberKit(w, t, 400*24*3600)
			}
		}
		return t
	}
	if in {
		return me.Token
	}
	if c, err := r.Cookie(kitCookie); err == nil {
		return c.Value
	}
	return ""
}

func (a *App) rememberKit(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: kitCookie, Value: token, Path: "/kit", MaxAge: maxAge,
		HttpOnly: true, Secure: strings.HasPrefix(a.cfg.SiteURL, "https://"), SameSite: http.SameSiteLaxMode,
	})
}

// kitView builds the page for a member's token ("" for a visitor).
func (a *App) kitView(token string) kitView {
	shop := a.store.Kit()
	v := kitView{View: "store", Shop: shop, Open: shop.IsOpen(time.Now()), StoreURL: a.cfg.KitURL, SizeURL: kitSizeURL, Token: token, Ordering: shop.Ordering(), Card: a.kitCardOn()}
	if p := a.site.contentPage("/kit"); p != nil {
		v.Page = p
	}
	for _, it := range shop.Items {
		if it.Shown() {
			v.Items = append(v.Items, *it)
		}
	}
	member := 0
	switch {
	case token == "":
	case token == testToken:
		v.Test = true
	default:
		m, ok := a.store.MemberByToken(token)
		if !ok {
			v.Invalid = true
			break
		}
		v.Member, v.Lapsed, v.MyLink = &m, !m.Paid(), a.cfg.membershipURL(m.Token)
		member = m.ID
		v.Orders = shop.memberOrders(member)
		v.Order = v.Orders.cart()
		v.used = shop.reservedLimits(member, v.Order)
	}
	if sv, off, ok := a.store.KitSurvey(member); ok {
		v.Survey, v.SurveyOff = &sv, off
		if v.Member != nil {
			_, v.Answered = sv.AnswerByMember(v.Member.ID)
		}
	}
	return v
}

// kitViewFor is kitView for this request: signed in as the token's member,
// its links leave the token out.
func (a *App) kitViewFor(r *http.Request, token string) kitView {
	v := a.kitView(token)
	if m, ok := a.signedIn(r); ok && token != "" && m.Token == token {
		v.SignedIn, v.MyLink = true, "/membership"
	}
	return v
}

// kitStore is the store's own pages' start: kit.md removed means the team
// store, as before; otherwise the view for the member's link, sign-in or
// cookie (a remembered member since deleted is forgotten).
func (a *App) kitStore(w http.ResponseWriter, r *http.Request) (kitView, bool) {
	if a.site.contentPage("/kit") == nil { // the page was removed: the team store, as before
		http.Redirect(w, r, a.cfg.KitURL, http.StatusFound)
		return kitView{}, false
	}
	t := a.kitToken(w, r)
	v := a.kitViewFor(r, t)
	if v.Invalid && r.URL.Query().Get("t") == "" {
		a.rememberKit(w, "", -1)
		v = a.kitView("")
	}
	return v, true
}

// kitPage is the storefront: the pieces in a grid, each opening its page.
func (a *App) kitPage(w http.ResponseWriter, r *http.Request) {
	if id := r.URL.Query().Get("session"); id != "" { // a card payment started before the checkout page: it lands there now
		q := url.Values{"session": {id}}
		if t := r.URL.Query().Get("t"); t != "" {
			q.Set("t", t)
		}
		http.Redirect(w, r, "/kit/checkout?"+q.Encode(), http.StatusSeeOther)
		return
	}
	v, ok := a.kitStore(w, r)
	if !ok {
		return
	}
	v.Added = r.URL.Query().Get("added") != ""
	a.renderKit(w, http.StatusOK, v)
}

// kitProduct is a piece's own page: /kit/p/<id>.
func (a *App) kitProduct(w http.ResponseWriter, r *http.Request) {
	v, ok := a.kitStore(w, r)
	if !ok {
		return
	}
	id, _ := strconv.Atoi(r.PathValue("id"))
	i := slices.IndexFunc(v.Items, func(it KitItem) bool { return it.ID == id })
	if i < 0 {
		a.site.notFound(w, r)
		return
	}
	v.View, v.Item, v.Added = "product", &v.Items[i], r.URL.Query().Get("added") != ""
	a.renderKit(w, http.StatusOK, v)
}

// kitCart is the cart: /kit/cart.
func (a *App) kitCart(w http.ResponseWriter, r *http.Request) {
	v, ok := a.kitStore(w, r)
	if !ok {
		return
	}
	v.View, v.Saved = "cart", r.URL.Query().Get("saved") != ""
	a.renderKit(w, http.StatusOK, v)
}

// byID resolves receipt links and payment forms only against the member's
// own orders for this round.
func (orders kitOrders) byID(id string) *KitOrder {
	for _, o := range orders {
		if strconv.Itoa(o.ID) == id {
			return o
		}
	}
	return nil
}

// kitCheckout is the checkout: who it's for, how it's paid and the order's
// sums; back from Stripe (?session=) it records the payment and shows the
// order as placed. Nothing to pay goes back to the cart.
func (a *App) kitCheckout(w http.ResponseWriter, r *http.Request) {
	if a.site.contentPage("/kit") == nil {
		http.Redirect(w, r, a.cfg.KitURL, http.StatusFound)
		return
	}
	t := a.kitToken(w, r)
	if id := r.URL.Query().Get("session"); id != "" && a.kitCardOn() { // back from paying by card
		if m, ok := a.store.MemberByToken(t); ok {
			if _, err := a.checkKitSession(id, m.ID); err != nil {
				log.Printf("stripe: kit return %s: %v", id, err)
				if errors.Is(err, errPaymentCurrency) {
					a.renderPay(w, http.StatusOK, payData{State: "review"})
					return
				}
			}
		}
	}
	v := a.kitViewFor(r, t)
	v.View = "checkout"
	// A receipt or a Stripe return still belongs to that order, even if
	// the member has since filled another cart.
	if id := r.URL.Query().Get("order"); id != "" {
		v.Order = v.Orders.byID(id)
	} else if session := r.URL.Query().Get("session"); session != "" {
		for _, o := range v.Orders {
			if slices.ContainsFunc(o.Cards, func(c KitCard) bool { return c.Session == session }) {
				v.Order = o
				break
			}
		}
	} else if v.Order == nil && len(v.Orders) > 0 {
		v.Order = v.Orders[0] // the most recent paid order
	}
	if v.Member == nil || v.Order == nil || len(v.Order.Lines) == 0 || (!v.Order.Paid() && (v.Lapsed || !v.Open)) {
		http.Redirect(w, r, v.U("/kit/cart"), http.StatusSeeOther)
		return
	}
	a.renderKit(w, http.StatusOK, v)
}

func (a *App) renderKit(w http.ResponseWriter, status int, v kitView) {
	title := "Club Kit — " + siteName
	if v.Page != nil {
		title = v.Page.Title
	}
	switch {
	case v.View == "product" && v.Item != nil:
		title = v.Item.Name + " — " + title
	case v.View == "cart":
		title = "Your cart — " + title
	case v.View == "checkout":
		title = "Checkout — " + title
	}
	if v.Token != "" { // a member's cart: never kept by the browser, so it can't show after they sign out
		w.Header().Set("Cache-Control", "no-store")
	}
	a.site.render(w, status, "kit", "/kit", title, v)
}

// kitChange is a member changing their cart from their link: adding a
// piece (/kit/add), changing how many (/kit/qty), taking one out
// (/kit/remove) or saving their note (/kit/order). change gets the order as
// it stands, to change in place. view is the page a mistake shows on, and
// next where a change goes.
func (a *App) kitChange(w http.ResponseWriter, r *http.Request, view string, next func(v kitView) string, change func(v kitView, want map[int]map[string]int, note *string) bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	r.ParseForm()
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	t := r.PostFormValue("t")
	v := a.kitViewFor(r, t)
	v.View = view
	if view == "product" {
		if it, ok := v.kitItem(r); ok {
			v.Item = &it
		} else {
			v.View = "store"
		}
	}
	if v.Test {
		a.renderKit(w, http.StatusOK, v)
		return
	}
	if v.Member == nil {
		v.Message = "That link doesn’t work any more. Open the newest kit email, or get a new link from My Membership."
		a.renderKit(w, http.StatusBadRequest, v)
		return
	}
	if v.Lapsed {
		a.renderKit(w, http.StatusBadRequest, v)
		return
	}
	ok := true
	orderID, _ := strconv.Atoi(r.PostFormValue("order"))
	_, err := a.store.ChangeKitOrder(*v.Member, orderID, func(want map[int]map[string]int, note *string) {
		ok = change(v, want, note)
	}, time.Now())
	switch {
	case !ok:
		v.Message = "Pick one of each, then add it again."
		a.renderKit(w, http.StatusBadRequest, v)
		return
	case errors.Is(err, errKitClosed):
		v.Message, v.Open = "The kit order just closed, so nothing changed. Email the club if you still need something.", false
		a.renderKit(w, http.StatusConflict, v)
		return
	case errors.Is(err, errKitChanged):
		v.Message = "Your cart has changed. Refresh the page and try again."
		a.renderKit(w, http.StatusConflict, v)
		return
	case err != nil:
		log.Printf("kit order: %v", err)
		v.Message = "Something went wrong on our end. Try again in a minute."
		a.renderKit(w, http.StatusInternalServerError, v)
		return
	}
	http.Redirect(w, r, next(v), http.StatusSeeOther)
}

// toCart is where a change in the cart goes: back to the cart.
func toCart(v kitView) string { return v.U("/kit/cart?saved=1") }

// kitItem is the item a form names, if members can order it.
func (v kitView) kitItem(r *http.Request) (KitItem, bool) {
	id, _ := strconv.Atoi(r.PostFormValue("item"))
	for _, it := range v.Items {
		if it.ID == id {
			return it, true
		}
	}
	return KitItem{}, false
}

// kitAdd adds a piece to the cart: its options (o0, o1…), size and how many,
// then shows its page again with the cart drawer open.
func (a *App) kitAdd(w http.ResponseWriter, r *http.Request) {
	next := func(v kitView) string {
		if v.Item == nil {
			return v.U("/kit?added=1")
		}
		return v.U("/kit/p/" + strconv.Itoa(v.Item.ID) + "?added=1")
	}
	a.kitChange(w, r, "product", next, func(v kitView, want map[int]map[string]int, _ *string) bool {
		it, ok := v.kitItem(r)
		if !ok {
			return false
		}
		var picked []string
		for n, o := range it.Options {
			c := r.PostFormValue("o" + strconv.Itoa(n))
			if !slices.Contains(o.Choices, c) {
				return false
			}
			picked = append(picked, c)
		}
		size := r.PostFormValue("size")
		if !slices.Contains(it.Sizes, size) {
			return false
		}
		qty, _ := strconv.Atoi(strings.TrimSpace(r.PostFormValue("qty")))
		qty = max(1, min(qty, maxKitQty))
		if want[it.ID] == nil {
			want[it.ID] = map[string]int{}
		}
		k := kitKey(strings.Join(picked, ", "), size)
		want[it.ID][k] = min(want[it.ID][k]+qty, maxKitQty)
		return true
	})
}

// kitQty sets how many of a piece in one size and options the cart has
// (0 takes it out).
func (a *App) kitQty(w http.ResponseWriter, r *http.Request) {
	a.kitChange(w, r, "cart", toCart, func(v kitView, want map[int]map[string]int, _ *string) bool {
		id, _ := strconv.Atoi(r.PostFormValue("item"))
		k := kitKey(r.PostFormValue("opts"), r.PostFormValue("size"))
		if _, ok := want[id][k]; !ok {
			return true // not in the cart (taken out on another device): nothing to change
		}
		n := r.PostFormValue("qty") // the − or + pressed
		if n == "" {
			n = r.PostFormValue("n") // the box, with Update
		}
		qty, _ := strconv.Atoi(strings.TrimSpace(n))
		if qty <= 0 {
			delete(want[id], k)
		} else {
			want[id][k] = min(qty, maxKitQty)
		}
		return true
	})
}

// kitRemove takes a piece out: every one of it in that size and options.
// From the cart drawer it goes back to the page it was on (back).
func (a *App) kitRemove(w http.ResponseWriter, r *http.Request) {
	next := func(v kitView) string {
		if b := r.PostFormValue("back"); strings.HasPrefix(b, "/kit") && !strings.HasPrefix(b, "//") && !strings.ContainsAny(b, "?#\\") {
			return v.U(b + "?added=1")
		}
		return toCart(v)
	}
	a.kitChange(w, r, "cart", next, func(v kitView, want map[int]map[string]int, _ *string) bool {
		id, _ := strconv.Atoi(r.PostFormValue("item"))
		delete(want[id], kitKey(r.PostFormValue("opts"), r.PostFormValue("size")))
		return true
	})
}

// kitOrder saves the note on a member's order.
func (a *App) kitOrder(w http.ResponseWriter, r *http.Request) {
	a.kitChange(w, r, "cart", toCart, func(_ kitView, _ map[int]map[string]int, note *string) bool {
		*note = clip(strings.TrimSpace(r.PostFormValue("note")), 300)
		return true
	})
}

// contentPage is a content page as parsed (its words, not the whole page).
func (s *Site) contentPage(path string) *contentPage {
	for _, p := range *s.pageList.Load() {
		if p.Path == path {
			return p
		}
	}
	return nil
}
