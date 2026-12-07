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

// The public /kit page: kit.md's words around the store (kit.go). From a
// member's own link (/kit?t=) the items get size boxes, and saving reserves
// them in this year's bulk order. The link is remembered in a cookie on
// /kit, like /membership's, so the page opens their order next time.

const kitCookie = "pv_kit"

type kitView struct {
	Page      *contentPage // content/kit.md
	Shop      KitShop
	Items     []KitItem // the ones on show
	Open      bool
	Token     string
	Member    *Member
	Lapsed    bool // their dues ran out: no member prices until they renew
	Test      bool // the link in a test email
	Invalid   bool // a link that isn't anyone's (any more)
	Order     *KitOrder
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

// SurveyPrice is a piece's member price less the survey thank-you, for the
// first piece of a member who has it.
func (v kitView) SurveyPrice(it KitItem) int64 { return max(0, it.MemberPrice-v.SurveyOff) }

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

// AskSurvey: the survey thank-you is on offer and they haven't had it yet.
func (v kitView) AskSurvey() bool {
	return v.Survey != nil && v.Open && !v.Answered && v.Survey.IsOpen(time.Now()) && (v.Order == nil || !v.Order.Paid())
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
	return v.Open && v.Member != nil && !v.Lapsed && (v.Order == nil || !v.Order.Paid())
}

// PayLink is where they pay their order's total.
func (v kitView) PayLink() string {
	if v.Order == nil || v.Order.Paid() || v.Card {
		return ""
	}
	return v.Shop.PayLink(v.Order.Total())
}

func (a *App) kitToken(w http.ResponseWriter, r *http.Request) string {
	if t := r.URL.Query().Get("t"); t != "" {
		if t != testToken {
			if _, ok := a.store.MemberByToken(t); ok {
				a.rememberKit(w, t, 400*24*3600)
			}
		}
		return t
	}
	if m, ok := a.signedIn(r); ok {
		return m.Token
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
	v := kitView{Shop: shop, Open: shop.IsOpen(time.Now()), StoreURL: a.cfg.KitURL, SizeURL: kitSizeURL, Token: token, Ordering: shop.Ordering(), Card: a.kitCardOn()}
	if p := a.site.contentPage("/kit"); p != nil {
		v.Page = p
	}
	for _, it := range shop.Items {
		if it.Shown() {
			v.Items = append(v.Items, *it)
		}
	}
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
		if o, ok := a.store.KitOrderFor(m.ID); ok {
			v.Order = &o
		}
	}
	if sv, off, ok := a.store.KitSurvey(); ok {
		v.Survey, v.SurveyOff = &sv, off
		if v.Member != nil {
			_, v.Answered = sv.AnswerByMember(v.Member.ID)
		}
	}
	return v
}

func (a *App) kitPage(w http.ResponseWriter, r *http.Request) {
	if a.site.contentPage("/kit") == nil { // the page was removed: the team store, as before
		http.Redirect(w, r, a.cfg.KitURL, http.StatusFound)
		return
	}
	t := a.kitToken(w, r)
	if id := r.URL.Query().Get("session"); id != "" && a.kitCardOn() { // back from paying by card
		if m, ok := a.store.MemberByToken(t); ok {
			if _, err := a.checkKitSession(id, m.ID); err != nil {
				log.Printf("stripe: kit return %s: %v", id, err)
			}
		}
	}
	v := a.kitView(t)
	if v.Invalid && r.URL.Query().Get("t") == "" { // a remembered member since deleted
		a.rememberKit(w, "", -1)
		v = a.kitView("")
	}
	v.Saved = r.URL.Query().Get("saved") != ""
	a.renderKit(w, http.StatusOK, v)
}

func (a *App) renderKit(w http.ResponseWriter, status int, v kitView) {
	title := "Club Kit — " + siteName
	if v.Page != nil {
		title = v.Page.Title
	}
	a.site.render(w, status, "kit", "/kit", title, v)
}

// kitChange is a member changing their order from their link: adding a
// piece (/kit/add), taking one out (/kit/remove) or saving their note
// (/kit/order). change gets the order as it stands, to change in place.
func (a *App) kitChange(w http.ResponseWriter, r *http.Request, change func(v kitView, want map[int]map[string]int, note *string) bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	r.ParseForm()
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	t := r.PostFormValue("t")
	v := a.kitView(t)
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
	_, err := a.store.ChangeKitOrder(*v.Member, func(want map[int]map[string]int, note *string) {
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
	case errors.Is(err, errKitPaid):
		v.Message = "Your order is paid, so it can’t change here. Email the club and we’ll sort it out."
		a.renderKit(w, http.StatusConflict, v)
		return
	case err != nil:
		log.Printf("kit order: %v", err)
		v.Message = "Something went wrong on our end. Try again in a minute."
		a.renderKit(w, http.StatusInternalServerError, v)
		return
	}
	http.Redirect(w, r, "/kit?t="+url.QueryEscape(t)+"&saved=1#order", http.StatusSeeOther)
}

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

// kitAdd adds a piece: its options (o0, o1…), size and how many.
func (a *App) kitAdd(w http.ResponseWriter, r *http.Request) {
	a.kitChange(w, r, func(v kitView, want map[int]map[string]int, _ *string) bool {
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

// kitRemove takes a piece out: every one of it in that size and options.
func (a *App) kitRemove(w http.ResponseWriter, r *http.Request) {
	a.kitChange(w, r, func(v kitView, want map[int]map[string]int, _ *string) bool {
		id, _ := strconv.Atoi(r.PostFormValue("item"))
		delete(want[id], kitKey(r.PostFormValue("opts"), r.PostFormValue("size")))
		return true
	})
}

// kitOrder saves the note on a member's order.
func (a *App) kitOrder(w http.ResponseWriter, r *http.Request) {
	a.kitChange(w, r, func(_ kitView, _ map[int]map[string]int, note *string) bool {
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
