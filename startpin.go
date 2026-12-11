package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Start pins: where a start place is on the map. An admin pastes a Google
// Maps link (or "38.28, -76.55") in a ride form's Map pin box once, and it is
// kept for that start's name, so every ride from there gets Directions to the
// spot, its forecast there and, with no route to show, a map of the start
// across the top of its page. A Strava event's own pin counts when the place
// has none. The map is drawn here from OpenStreetMap's tiles once per spot
// and kept in DATA_DIR/maps, so visitors' browsers only ever ask this site.

// StartPin is one start place's spot.
type StartPin struct {
	Lat  float64 `json:"lat"`
	Lng  float64 `json:"lng"`
	Link string  `json:"link,omitempty"` // as pasted
}

// placeKey is a start's name as pins are kept: case and spacing don't count.
func placeKey(place string) string { return strings.ToLower(strings.Join(strings.Fields(place), " ")) }

// Spot is where the ride starts on the map: its start place's pin, else its
// Strava event's.
func (o RideOcc) Spot() (lat, lng float64, ok bool) {
	if o.Pin != nil {
		return o.Pin.Lat, o.Pin.Lng, true
	}
	if o.Strava != nil && o.Strava.Lat != 0 {
		return o.Strava.Lat, o.Strava.Lng, true
	}
	return 0, 0, false
}

// ---- Reading a pasted link ----

var (
	pinPlaceRE = regexp.MustCompile(`!3d(-?\d+\.\d+)!4d(-?\d+\.\d+)`)                                             // a place's own pin
	pinQueryRE = regexp.MustCompile(`[?&](?:q|query|destination|ll|center)=(-?\d+\.\d+)(?:,|%2C)\+?(-?\d+\.\d+)`) // ?q=38.2,-76.5
	pinViewRE  = regexp.MustCompile(`@(-?\d+\.\d+),(-?\d+\.\d+)`)                                                 // where the map was looking
	pinPlainRE = regexp.MustCompile(`^(-?\d{1,2}\.\d+)\s*,\s*(-?\d{1,3}\.\d+)$`)                                  // 38.2815, -76.5529
)

const pinProblem = "Couldn’t find the spot in that link. Paste a Google Maps link to the place."

// pinFrom finds the spot in a Google Maps address or typed coordinates.
func pinFrom(s string) (lat, lng float64, ok bool) {
	for _, re := range []*regexp.Regexp{pinPlainRE, pinPlaceRE, pinQueryRE, pinViewRE} {
		if m := re.FindStringSubmatch(s); m != nil {
			lat, _ = strconv.ParseFloat(m[1], 64)
			lng, _ = strconv.ParseFloat(m[2], 64)
			if lat >= -85 && lat <= 85 && lng >= -180 && lng <= 180 && (lat != 0 || lng != 0) {
				return lat, lng, true
			}
		}
	}
	return 0, 0, false
}

// googleMapsHost says a link is Google Maps': the only addresses the site
// follows for a pin. Short share links (maps.app.goo.gl) are followed to
// where they point.
func googleMapsHost(u *url.URL) (short, ok bool) {
	h := strings.ToLower(u.Hostname())
	switch {
	case u.Scheme != "https" && u.Scheme != "http":
		return false, false
	case h == "maps.app.goo.gl" || (h == "goo.gl" && strings.HasPrefix(u.Path, "/maps")):
		return true, true
	case h == "maps.google.com" || ((h == "google.com" || h == "www.google.com") && strings.HasPrefix(u.Path, "/maps")):
		return false, true
	}
	return false, false
}

var pinClient = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// resolvePin reads the spot from a pasted Google Maps link or coordinates,
// following a share link's redirects (Google Maps hosts only).
func resolvePin(ctx context.Context, typed string) (StartPin, error) {
	typed = strings.TrimSpace(typed)
	if lat, lng, ok := pinFrom(typed); ok && pinPlainRE.MatchString(typed) {
		return StartPin{Lat: lat, Lng: lng, Link: typed}, nil
	}
	if !strings.Contains(typed, "://") {
		typed = "https://" + typed
	}
	next := typed
	for hop := 0; hop < 4; hop++ {
		u, err := url.Parse(next)
		if err != nil {
			return StartPin{}, errors.New(pinProblem)
		}
		short, ok := googleMapsHost(u)
		if !ok {
			return StartPin{}, errors.New(pinProblem)
		}
		if !short {
			if lat, lng, ok := pinFrom(next); ok {
				return StartPin{Lat: lat, Lng: lng, Link: typed}, nil
			}
			return StartPin{}, errors.New(pinProblem)
		}
		req, _ := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
		res, err := pinClient.Do(req)
		if err != nil {
			return StartPin{}, errors.New("Couldn’t reach Google Maps. Try again.")
		}
		res.Body.Close()
		loc, err := res.Location()
		if err != nil {
			return StartPin{}, errors.New(pinProblem)
		}
		next = loc.String()
	}
	return StartPin{}, errors.New(pinProblem)
}

// savePin keeps the ride form's Map pin box for its start place: a new link
// is read, an emptied box takes the pin off, an unchanged one does nothing.
// It returns a problem to show, or "".
func (a *App) savePin(r *http.Request, place string) string {
	if _, sent := r.Form["map_pin"]; !sent || placeKey(place) == "" {
		return ""
	}
	typed := strings.TrimSpace(r.FormValue("map_pin"))
	old, had := a.store.StartPin(place)
	switch {
	case typed == "" && had:
		a.store.SetStartPin(place, nil)
		return ""
	case typed == "" || (had && typed == old.Link):
		return ""
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	p, err := resolvePin(ctx, typed)
	if err != nil {
		return err.Error()
	}
	if err := a.store.SetStartPin(place, &p); err != nil {
		return "Couldn’t save the map pin. Try again."
	}
	a.startMapLater(p.Lat, p.Lng)
	return ""
}

var placeLinkRE = regexp.MustCompile(`(?i)\bhttps?://\S+`)

// splitPlaceLink takes a link pasted into a ride's Start box (a leader's
// Google Maps share link after the name) off the name: the name, cleaned,
// and the first link. A box holding only a link is kept as it is.
func splitPlaceLink(typed string) (place, link string) {
	link = placeLinkRE.FindString(typed)
	if link == "" {
		return cleanName(typed), ""
	}
	place = strings.TrimRight(cleanName(placeLinkRE.ReplaceAllString(typed, " ")), " ,;:-–—·(")
	if place == "" {
		return cleanName(typed), ""
	}
	return place, link
}

// placeFromForm is a ride form's Start box with any pasted link taken off;
// the link goes in the Map pin box when that's empty, so savePin reads it.
func placeFromForm(r *http.Request) string {
	place, link := splitPlaceLink(r.FormValue("place"))
	if link != "" && strings.TrimSpace(r.FormValue("map_pin")) == "" {
		r.Form.Set("map_pin", link)
	}
	return place
}

// pinFromLink pins a start place from a link pasted with it, when the place
// has no pin yet (the public Add a ride form, which has no Map pin box). A
// link that isn't Google Maps' is just dropped.
func (a *App) pinFromLink(ctx context.Context, place, link string) {
	if link == "" || placeKey(place) == "" {
		return
	}
	if _, had := a.store.StartPin(place); had {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	p, err := resolvePin(ctx, link)
	if err != nil {
		return
	}
	if a.store.SetStartPin(place, &p) == nil {
		a.startMapLater(p.Lat, p.Lng)
	}
}

// pinTo is where a ride form goes after saving: to, or with the map pin's
// problem instead of its "saved" when the pin couldn't be read (the ride
// itself is saved either way).
func pinTo(to, problem string) string {
	if problem == "" {
		return to
	}
	return strings.SplitN(to, "?", 2)[0] + "?err=mappin"
}

// ---- Store ----

// StartPin is the pin for a start place, if it has one.
func (s *Store) StartPin(place string) (StartPin, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.d.StartPins[placeKey(place)]
	return p, ok
}

// SetStartPin keeps (or, with nil, drops) a start place's pin.
func (s *Store) SetStartPin(place string, p *StartPin) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := placeKey(place)
	if p == nil {
		delete(s.d.StartPins, k)
	} else {
		if s.d.StartPins == nil {
			s.d.StartPins = map[string]StartPin{}
		}
		s.d.StartPins[k] = *p
	}
	return s.save()
}

// StartPins is every start place's pin, by placeKey.
func (s *Store) StartPins() map[string]StartPin {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]StartPin, len(s.d.StartPins))
	for k, p := range s.d.StartPins {
		out[k] = p
	}
	return out
}

// withPin adds its start place's pin to a ride. Callers must hold s.mu.
func (s *Store) withPin(o *RideOcc) {
	if p, ok := s.d.StartPins[placeKey(o.Place)]; ok && placeKey(o.Place) != "" {
		o.Pin = &p
	}
}

// ---- The map picture ----

var tileBase = "https://tile.openstreetmap.org" // tests point it elsewhere

const (
	mapZoom = 15
	mapW    = 1200 // 8:3, like the banner on a computer; phones crop the sides
	mapH    = 450
	tileSz  = 256
)

var mapMu sync.Mutex // one map drawn at a time: OpenStreetMap asks for light use

// mapsDrawing counts maps being drawn in the background, so a test can wait
// for them before it puts tileBase back.
var mapsDrawing sync.WaitGroup

// startMapLater draws a spot's map in the background.
func (a *App) startMapLater(lat, lng float64) {
	mapsDrawing.Add(1)
	go func() {
		defer mapsDrawing.Done()
		a.startMap(lat, lng)
	}()
}

// mapFile is where a spot's map is kept.
func (a *App) mapFile(lat, lng float64) string {
	return filepath.Join(a.cfg.DataDir, "maps", fmt.Sprintf("start-%.5f_%.5f-z%d.jpg", lat, lng, mapZoom))
}

// startMapReady says a spot's map has been drawn, and starts drawing it if not.
func (a *App) startMapReady(lat, lng float64) bool {
	if _, err := os.Stat(a.mapFile(lat, lng)); err == nil {
		return true
	}
	a.startMapLater(lat, lng)
	return false
}

// startMap draws a spot's map (OpenStreetMap tiles around it, a pin in the
// middle) and keeps it, unless it's there already.
func (a *App) startMap(lat, lng float64) {
	mapMu.Lock()
	defer mapMu.Unlock()
	file := a.mapFile(lat, lng)
	if _, err := os.Stat(file); err == nil {
		return
	}
	img, err := a.drawStartMap(lat, lng)
	if err != nil {
		log.Printf("start map %.5f,%.5f: %v", lat, lng, err)
		return
	}
	os.MkdirAll(filepath.Dir(file), 0o755)
	tmp := file + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		log.Printf("start map: %v", err)
		return
	}
	err = jpeg.Encode(f, img, &jpeg.Options{Quality: 85})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, file)
	}
	if err != nil {
		os.Remove(tmp)
		log.Printf("start map: %v", err)
	}
}

func (a *App) drawStartMap(lat, lng float64) (*image.RGBA, error) {
	n := math.Exp2(mapZoom)
	r := lat * math.Pi / 180
	cx := (lng + 180) / 360 * n * tileSz
	cy := (1 - math.Log(math.Tan(r)+1/math.Cos(r))/math.Pi) / 2 * n * tileSz
	left, top := int(math.Round(cx))-mapW/2, int(math.Round(cy))-mapH/2
	img := image.NewRGBA(image.Rect(0, 0, mapW, mapH))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for ty := floorDiv(top, tileSz); ty <= floorDiv(top+mapH-1, tileSz); ty++ {
		for tx := floorDiv(left, tileSz); tx <= floorDiv(left+mapW-1, tileSz); tx++ {
			t, err := a.mapTile(ctx, tx, ty)
			if err != nil {
				return nil, err
			}
			at := image.Pt(tx*tileSz-left, ty*tileSz-top)
			draw.Draw(img, image.Rectangle{at, at.Add(image.Pt(tileSz, tileSz))}, t, t.Bounds().Min, draw.Src)
		}
	}
	drawPin(img, mapW/2, mapH/2)
	return img, nil
}

func floorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && a < 0 {
		q--
	}
	return q
}

// mapTile fetches one OpenStreetMap tile, named as their tile policy asks.
func (a *App) mapTile(ctx context.Context, x, y int) (image.Image, error) {
	n := 1 << mapZoom
	if y < 0 || y >= n {
		return image.NewUniform(color.RGBA{0xe8, 0xe4, 0xdc, 0xff}), nil
	}
	x = ((x % n) + n) % n
	req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/%d/%d/%d.png", tileBase, mapZoom, x, y), nil)
	req.Header.Set("User-Agent", "PaxVelo club website ("+a.cfg.SiteURL+")")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tile %d/%d: %s", x, y, res.Status)
	}
	return png.Decode(io.LimitReader(res.Body, 2<<20))
}

// drawPin marks the start: a club-red dot in a white ring, with a soft shadow.
func drawPin(img *image.RGBA, cx, cy int) {
	red, white, shade := color.RGBA{0x9a, 0x2b, 0x29, 0xff}, color.RGBA{0xff, 0xff, 0xff, 0xff}, color.RGBA{0, 0, 0, 0x55}
	dot(img, float64(cx), float64(cy)+2, 17, shade)
	dot(img, float64(cx), float64(cy), 15, white)
	dot(img, float64(cx), float64(cy), 10.5, red)
}

// dot paints a filled circle, its edge smoothed.
func dot(img *image.RGBA, cx, cy, rad float64, c color.RGBA) {
	for y := int(cy - rad - 1); y <= int(cy+rad+1); y++ {
		for x := int(cx - rad - 1); x <= int(cx+rad+1); x++ {
			if !(image.Point{x, y}.In(img.Rect)) {
				continue
			}
			cover := rad + .5 - math.Hypot(float64(x)+.5-cx, float64(y)+.5-cy)
			if cover <= 0 {
				continue
			}
			k := math.Min(cover, 1) * float64(c.A) / 255
			o := img.RGBAAt(x, y)
			mix := func(a, b uint8) uint8 { return uint8(float64(a)*(1-k) + float64(b)*k + .5) }
			img.SetRGBA(x, y, color.RGBA{mix(o.R, c.R), mix(o.G, c.G), mix(o.B, c.B), 0xff})
		}
	}
}

// StartMap is the ride page's map of the start, for a ride with no route
// picture: its address once drawn, else "".
func (a *App) startMapFor(o RideOcc) string {
	if o.IsVirtual() || o.RouteMap() != "" || (o.Route != nil && o.Route.Banner() != "") {
		return ""
	}
	lat, lng, ok := o.Spot()
	if !ok || !a.startMapReady(lat, lng) {
		return ""
	}
	return "/calendar/ride/" + url.PathEscape(o.Key) + "/map"
}

// startMapPage serves a ride's start map (GET /calendar/ride/{key}/map).
func (a *App) startMapPage(w http.ResponseWriter, r *http.Request) {
	o, ok := a.store.Ride(r.PathValue("key"))
	lat, lng, spot := o.Spot()
	if !ok || !spot || (o.Held && !a.loggedIn(r)) {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(a.mapFile(lat, lng))
	if err != nil {
		a.startMapLater(lat, lng)
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	io.Copy(w, f)
}
