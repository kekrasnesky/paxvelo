package main

import (
	"cmp"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// The club kit spreadsheet (Club kit → Spreadsheet): one Excel workbook per
// round with three sheets.
//
//   - Jakroo order: the pieces to order, by item, each option (Gender, Fit)
//     and size. Only paid orders count; pieces in orders not paid yet are a
//     column of their own, so the board can chase them before ordering.
//   - Pickup: what each member collects at the bike shop, paid orders only,
//     by last name, with their phone and a Picked up column (Yes once marked Picked up).
//   - Orders: one row per order with its money, so the columns add up (the
//     treasurer's view), paid or not.

func (a *App) kitSheet(w http.ResponseWriter, r *http.Request) {
	shop := a.store.Kit()
	round := shop.Round
	if n, err := strconv.Atoi(r.URL.Query().Get("round")); err == nil && n > 0 {
		round = n
	}
	orders := shop.RoundOrders(round)
	phone := map[int]string{}
	for _, o := range orders {
		if m, ok := a.store.MemberByID(o.Member); ok {
			phone[o.Member] = m.Phone
		}
	}
	b, err := xlsxBytes(kitSheets(shop, orders, phone))
	if err != nil {
		log.Printf("kit spreadsheet: %v", err)
		http.Error(w, "Couldn’t make the spreadsheet.", http.StatusInternalServerError)
		return
	}
	name := "kit-orders-" + strconv.Itoa(round)
	if round == shop.Round && shop.Name != "" {
		name = strings.Trim(strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
				return r
			}
			return '-'
		}, strings.ToLower(shop.Name)), "-")
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.xlsx"`, name))
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}

// kitOptionCols are the option names across the items ordered (Gender,
// Fit), in the order they first come, for one column each; "Options" when
// an item's options changed after it was ordered and its choices can't be
// split.
func kitOptionCols(tally []KitTally) []string {
	var cols []string
	whole := false
	for _, t := range tally {
		for _, n := range t.Options {
			if !slices.Contains(cols, n) {
				cols = append(cols, n)
			}
		}
		for _, row := range t.Rows {
			if c := t.OptionCells(row.Opts); len(c) == 1 && len(t.Options) != 1 {
				whole = true
			}
		}
	}
	if whole && len(cols) == 0 {
		cols = []string{"Options"}
	}
	return cols
}

// kitOptionRow puts a row's choices under their option columns.
func kitOptionRow(t KitTally, opts string, cols []string) []xlsxCell {
	out := make([]xlsxCell, len(cols))
	cells := t.OptionCells(opts)
	if len(cells) == len(t.Options) && len(cells) > 0 {
		for i, n := range t.Options {
			out[slices.Index(cols, n)] = xText(cells[i])
		}
	} else if len(cells) > 0 && len(cols) > 0 {
		out[0] = xText(opts)
	}
	return out
}

// kitLastName sorts members by last name, then first.
func kitLastName(name string) string {
	f := strings.Fields(strings.ToLower(name))
	if len(f) == 0 {
		return ""
	}
	return f[len(f)-1] + " " + strings.Join(f[:len(f)-1], " ")
}

func kitSheets(shop KitShop, orders []KitOrder, phone map[int]string) []xlsxSheet {
	tally := shop.Tally(orders)
	cols := kitOptionCols(tally)

	// Jakroo order: a row per item, choice and size, then each item's total.
	jak := xlsxSheet{Name: "Jakroo order"}
	head := []string{"Item"}
	head = append(head, cols...)
	head = append(head, "Size", "To order (paid)", "Not paid yet")
	jak.Rows = append(jak.Rows, xHead(head...))
	jak.Widths = append([]float64{24}, make([]float64, len(cols))...)
	for i := range cols {
		jak.Widths[1+i] = 14
	}
	jak.Widths = append(jak.Widths, 8, 16, 14)
	var allPaid, allUnpaid int
	for _, t := range tally {
		for _, row := range t.Rows {
			for _, c := range row.Cells {
				if c.Qty == 0 {
					continue
				}
				line := []xlsxCell{xText(t.Item)}
				line = append(line, kitOptionRow(t, row.Opts, cols)...)
				line = append(line, xText(c.Size), xNum(c.Paid), xNum(c.Unpaid()))
				jak.Rows = append(jak.Rows, line)
			}
		}
		allPaid += t.Paid
		allUnpaid += t.Unpaid()
	}
	jak.Rows = append(jak.Rows, nil)
	for _, t := range tally {
		line := []xlsxCell{xBold(t.Item + " total")}
		line = append(line, make([]xlsxCell, len(cols)+1)...)
		jak.Rows = append(jak.Rows, append(line, xBoldNum(t.Paid), xBoldNum(t.Unpaid())))
	}
	line := []xlsxCell{xBold("All pieces")}
	line = append(line, make([]xlsxCell, len(cols)+1)...)
	jak.Rows = append(jak.Rows, append(line, xBoldNum(allPaid), xBoldNum(allUnpaid)))

	// Pickup: paid orders, by last name, one row per piece.
	pick := xlsxSheet{Name: "Pickup", Filter: true}
	head = []string{"Member", "Phone", "Email", "Item"}
	head = append(head, cols...)
	head = append(head, "Size", "Qty", "Order #", "Picked up", "Note")
	pick.Rows = append(pick.Rows, xHead(head...))
	pick.Widths = []float64{24, 14, 28, 22}
	for range cols {
		pick.Widths = append(pick.Widths, 12)
	}
	pick.Widths = append(pick.Widths, 8, 6, 9, 11, 30)
	paid := slices.DeleteFunc(slices.Clone(orders), func(o KitOrder) bool { return !o.Paid() })
	slices.SortStableFunc(paid, func(x, y KitOrder) int {
		return cmp.Or(cmp.Compare(kitLastName(x.Name), kitLastName(y.Name)), cmp.Compare(x.ID, y.ID))
	})
	items := map[int]KitTally{}
	for _, t := range tally {
		items[t.ItemID] = t
	}
	for _, o := range paid {
		for i, p := range o.Picks() {
			t := items[p.Item]
			line := []xlsxCell{xText(o.Name), xText(phone[o.Member]), xText(o.Email), xText(p.Name)}
			line = append(line, kitOptionRow(t, p.Opts, cols)...)
			picked := xlsxCell{}
			if o.Stage == "picked" {
				picked = xText("Yes")
			}
			line = append(line, xText(p.Size), xNum(p.Qty), xNum(o.ID), picked)
			if i == 0 {
				line = append(line, xText(o.Note))
			}
			pick.Rows = append(pick.Rows, line)
		}
	}

	// Orders: one row per order, with totals under them.
	ord := xlsxSheet{Name: "Orders", Filter: true}
	ord.Rows = append(ord.Rows, xHead("Order #", "Member", "Email", "Phone", "Pieces", "Order", "Pieces total", "Survey off", "Total", "Club pays", "Paid", "Paid on", "Paid by card", "Stripe fees", "Note", "Card note"))
	ord.Widths = []float64{9, 24, 28, 14, 8, 50, 13, 11, 12, 11, 7, 11, 13, 11, 30, 30}
	type sums struct{ pieces, off, total, club, card, fees int64 }
	var all, in sums
	for _, o := range orders {
		n := 0
		var what []string
		for _, p := range o.Picks() {
			n += p.Qty
			s := p.Name + " " + p.Choice()
			if p.Qty > 1 {
				s += " ×" + strconv.Itoa(p.Qty)
			}
			what = append(what, s)
		}
		card, fees := o.CardCents()
		var notes []string
		for _, c := range o.Cards {
			if c.Note != "" {
				notes = append(notes, c.Note)
			}
		}
		yes := "No"
		if o.Paid() {
			yes = "Yes"
		}
		row := []xlsxCell{xNum(o.ID), xText(o.Name), xText(o.Email), xText(phone[o.Member]), xNum(n), xText(strings.Join(what, "; ")),
			xMoney(o.Pieces()), xMoney(o.Discount()), xMoney(o.Total()), xMoney(o.Subsidy()), xText(yes), xText(mdy(o.PaidOn))}
		if len(o.Cards) > 0 {
			row = append(row, xMoney(card), xMoney(fees))
		} else {
			row = append(row, xlsxCell{}, xlsxCell{})
		}
		row = append(row, xText(o.Note), xText(strings.Join(notes, "; ")))
		ord.Rows = append(ord.Rows, row)
		for _, s := range []*sums{&all, &in} {
			if s == &in && !o.Paid() {
				continue
			}
			s.pieces += o.Pieces()
			s.off += o.Discount()
			s.total += o.Total()
			s.club += o.Subsidy()
			s.card += card
			s.fees += fees
		}
	}
	ord.Filter = false // the totals sit under the orders
	ord.Rows = append(ord.Rows, nil)
	for _, t := range []struct {
		name string
		s    sums
	}{{"All orders", all}, {"Paid orders", in}} {
		ord.Rows = append(ord.Rows, []xlsxCell{{}, xBold(t.name), {}, {}, {}, {}, xBoldMoney(t.s.pieces), xBoldMoney(t.s.off), xBoldMoney(t.s.total), xBoldMoney(t.s.club), {}, {}, xBoldMoney(t.s.card), xBoldMoney(t.s.fees)})
	}
	return []xlsxSheet{jak, pick, ord}
}
