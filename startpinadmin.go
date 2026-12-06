package main

import (
	"net/http"
	"sort"
)

// Rides → Start maps (/admin/starts): every start the calendar's in-person
// rides use over the next year, the ones with no map pin first, each with
// its Map pin box, so a start typed on Add to the Calendar doesn't have to be
// hunted for to get its map, Directions to the spot and its own forecast.
// Pins saved earlier for starts no ride uses now are listed under Pinned too.

const startsAhead = 365 // days

// startRow is one start place on the page.
type startRow struct {
	Place string // as the rides spell it (the first one found)
	Rides int    // in the next year
	Next  RideOcc
	Link  string // its map pin, as pasted; "" = none
	Pin   bool
}

func (a *App) startRows() (none, pinned []startRow) {
	today := a.today()
	pins := a.store.StartPins()
	rows := map[string]*startRow{}
	var order []string
	for _, o := range a.store.Rides(today, today.AddDate(0, 0, startsAhead)) {
		k := placeKey(o.Place)
		if k == "" || o.IsVirtual() {
			continue
		}
		r, ok := rows[k]
		if !ok {
			r = &startRow{Place: o.Place, Next: o}
			if p, has := pins[k]; has {
				r.Link, r.Pin = p.Link, true
			}
			rows[k] = r
			order = append(order, k)
		}
		r.Rides++
	}
	for k, p := range pins {
		if _, ok := rows[k]; !ok {
			rows[k] = &startRow{Place: k, Link: p.Link, Pin: true}
			order = append(order, k)
		}
	}
	for _, k := range order {
		if r := rows[k]; r.Pin {
			pinned = append(pinned, *r)
		} else {
			none = append(none, *r)
		}
	}
	// Both by soonest ride; pins no ride uses now go last.
	sort.SliceStable(pinned, func(i, j int) bool { return pinned[i].Rides > 0 && pinned[j].Rides == 0 })
	return none, pinned
}

func (a *App) startsAdmin(w http.ResponseWriter, r *http.Request) {
	v := adminView{Title: "Start maps", Tab: "starts"}
	v.StartsNone, v.StartsPinned = a.startRows()
	v.Flash, v.Error = flashFrom(r)
	a.renderAdmin(w, r, http.StatusOK, "starts", v)
}

// saveStartPin keeps one start's Map pin box (POST /admin/starts).
func (a *App) saveStartPin(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	place := r.FormValue("place")
	if placeKey(place) == "" {
		back(w, r, "/admin/starts")
		return
	}
	if problem := a.savePin(r, place); problem != "" {
		back(w, r, "/admin/starts?err=mappin")
		return
	}
	back(w, r, "/admin/starts?ok=mappin-saved")
}
