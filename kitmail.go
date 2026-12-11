package main

import (
	"log"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The club kit receipt: once an order is paid (by card, or an admin's Mark
// paid), the member gets one email with their pieces, what they paid, where
// to pick it up and a See my order button. KitOrder.Receipt keeps it to one
// per order, however many ways the payment is heard about.

// TakeKitReceipt marks a paid order's receipt as sent, once. It reports the
// order and whether the receipt is due now.
func (s *Store) TakeKitReceipt(id int, now time.Time) (KitOrder, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.d.Kit.Orders {
		if o.ID != id {
			continue
		}
		if !o.Paid() || o.Receipt != "" {
			return *o, false, nil
		}
		o.Receipt = now.In(clubTZ).Format("2006-01-02")
		if err := s.save(); err != nil {
			o.Receipt = ""
			return *o, false, err
		}
		return *o, true, nil
	}
	return KitOrder{}, false, errNotFound
}

// sendKitReceipt emails an order's receipt if it's paid and hasn't had one.
func (a *App) sendKitReceipt(id int) {
	o, due, err := a.store.TakeKitReceipt(id, time.Now())
	if err != nil {
		log.Printf("kit: receipt for order %d: %v", id, err)
	}
	if !due {
		return
	}
	m, ok := a.store.MemberByID(o.Member)
	if !ok || m.Email == "" {
		return
	}
	subject, body := kitReceipt(a.store.Kit(), o, m, a.cfg.SiteURL)
	a.mailer.Go(func() { a.mailer.SendMine(mailKitReceipt, m, subject, body) }) // a failure is logged by send
}

// kitReceipt is the receipt's subject and body.
func kitReceipt(shop KitShop, o KitOrder, m Member, site string) (string, string) {
	var b strings.Builder
	b.WriteString("Hi " + mailLiteral(m.FirstName()) + ",\n\n")
	b.WriteString("Thanks for your club kit order! It’s paid and in the club’s order.\n\n")
	for _, p := range o.Picks() {
		line := "- **" + mailLiteral(p.Name) + "** " + mailLiteral(p.Choice())
		if p.Qty > 1 {
			line += " ×" + strconv.Itoa(p.Qty)
		}
		line += ": " + money(p.Total)
		if p.AtFull > 0 {
			line += " (regular price)"
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\n")
	if d := o.Discount(); d > 0 {
		b.WriteString("Survey thank-you: −" + money(d) + "\n")
	}
	b.WriteString("**Total: " + money(o.Total()) + "**")
	var card int64
	for _, c := range o.Cards {
		card += c.Cents
	}
	if card > 0 {
		b.WriteString("\nPaid by card: " + money(card) + ", card fee included")
	}
	b.WriteString("\n\n")
	b.WriteString("Pick it up at **" + mailLiteral(shop.PickupPlace()) + "** when the club’s order arrives. We’ll email you when it’s ready.\n\n")
	b.WriteString("[[See my order](" + site + "/kit/checkout?t=" + url.QueryEscape(m.Token) + ")]\n")
	return "Your club kit order #" + strconv.Itoa(o.ID), b.String()
}
