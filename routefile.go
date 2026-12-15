package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// GPX files on My routes: a member uploads a route file (what Garmin
// Connect, Komoot or any app exports) instead of pasting a link. The site
// keeps a clean copy, the points, their heights and the name only (no
// times, heart rate or device), in data/routes/<id>.gpx, and the route with
// the others in Store.Routes, its ID "gpx-" and 16 hex of the copy's hash,
// so the same file twice is one route. It then works like any route: on
// rides, in the picker, as the ride page's GPX download (routeGPX) and with
// Send to Garmin. Nothing is read again: the file is the route.

const (
	gpxPrefix     = "gpx-"
	maxGPXUpload  = 10 << 20 // bytes
	maxGPXPoints  = 20000    // kept in the copy; more are thinned
	gpxClimbNoise = 3.0      // meters a rise must pass to count as climbing
)

func isGPX(id string) bool { return strings.HasPrefix(id, gpxPrefix) }

// gpxID reads a GPX route's ID from its download link, which is what its
// Route box holds: /calendar/route/gpx-…/gpx, on this site or with its
// address in front.
func gpxID(s string) (string, bool) {
	if i := strings.Index(s, "/calendar/route/"); i >= 0 && (i == 0 || strings.HasPrefix(s, "http")) {
		id, rest, _ := strings.Cut(s[i+len("/calendar/route/"):], "/")
		if isGPX(id) && len(id) == len(gpxPrefix)+16 && strings.Trim(id[len(gpxPrefix):], "0123456789abcdef") == "" && (rest == "gpx" || rest == "") {
			return id, true
		}
	}
	return "", false
}

func (a *App) routeFilesDir() string { return filepath.Join(a.cfg.DataDir, "routes") }

func (a *App) routeFile(id string) string { return filepath.Join(a.routeFilesDir(), id+".gpx") }

var errGPX = errors.New("not a GPX file")

// readGPXRoute makes a route and its clean copy from an uploaded file.
// fallback names it when the file has no name (the file's own name).
func readGPXRoute(b []byte, fallback string) (Route, []byte, error) {
	if !bytes.Contains(b[:min(len(b), 4096)], []byte("<gpx")) {
		return Route{}, nil, errGPX
	}
	pts, err := gpxPoints(b) // garmin.go
	if err != nil {
		return Route{}, nil, errGPX
	}
	if len(pts) > maxGPXPoints {
		thin := make([]garminPoint, 0, maxGPXPoints)
		for i := range maxGPXPoints {
			thin = append(thin, pts[i*(len(pts)-1)/(maxGPXPoints-1)])
		}
		pts = thin
	}
	name := gpxTitle(b)
	if name == "" {
		name = cleanName(strings.TrimSuffix(fallback, filepath.Ext(fallback)))
	}
	if name == "" {
		name = "GPX route"
	}
	r := Route{Name: name, Checked: time.Now().UTC()}
	line := make([][2]float64, 0, len(pts))
	var eles []float64
	for i, p := range pts {
		if i > 0 {
			r.Distance += meters(pts[i-1], p)
		}
		line = append(line, [2]float64{p.Lat, p.Lng})
		if p.Ele != nil {
			eles = append(eles, *p.Ele)
		}
	}
	r.Distance = math.Round(r.Distance)
	r.Elevation = math.Round(climbOf(eles))
	r.Line = encodePolyline(thinPoints(line, maxLinePoints))
	clean := cleanGPX(name, pts)
	sum := sha256.Sum256(clean)
	r.ID = gpxPrefix + hex.EncodeToString(sum[:8])
	return r, clean, nil
}

// climbOf is the meters climbed: rises are counted once they pass
// gpxClimbNoise above the last low, so a GPS's wobble doesn't add up.
func climbOf(eles []float64) float64 {
	if len(eles) < 2 {
		return 0
	}
	var gain float64
	low := eles[0]
	for _, e := range eles[1:] {
		switch {
		case e > low+gpxClimbNoise:
			gain += e - low
			low = e
		case e < low:
			low = e
		}
	}
	return gain
}

// gpxTitle is the file's name for its route: the metadata's, else its
// first track's or route's.
func gpxTitle(b []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(b))
	var stack []string
	for {
		tok, err := dec.Token()
		if err != nil {
			return ""
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "name" && len(stack) > 0 {
				switch stack[len(stack)-1] {
				case "metadata", "trk", "rte":
					var s string
					if dec.DecodeElement(&s, &t) == nil {
						if s = cleanName(s); s != "" {
							return s
						}
					}
					continue
				}
			}
			if t.Name.Local == "trkseg" || t.Name.Local == "rtept" {
				return "" // the name comes before the points
			}
			stack = append(stack, t.Name.Local)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
}

// cleanGPX writes the copy the site keeps and serves.
func cleanGPX(name string, pts []garminPoint) []byte {
	var b bytes.Buffer
	var esc bytes.Buffer
	xml.EscapeText(&esc, []byte(name))
	fmt.Fprintf(&b, "%s<gpx version=\"1.1\" creator=\"PaxVelo\" xmlns=\"http://www.topografix.com/GPX/1/1\">\n<metadata><name>%s</name></metadata>\n<trk><name>%s</name><trkseg>\n", xml.Header, esc.String(), esc.String())
	for _, p := range pts {
		fmt.Fprintf(&b, `<trkpt lat="%s" lon="%s">`, strconv.FormatFloat(p.Lat, 'f', 6, 64), strconv.FormatFloat(p.Lng, 'f', 6, 64))
		if p.Ele != nil {
			fmt.Fprintf(&b, "<ele>%s</ele>", strconv.FormatFloat(*p.Ele, 'f', 1, 64))
		}
		b.WriteString("</trkpt>\n")
	}
	b.WriteString("</trkseg></trk>\n</gpx>\n")
	return b.Bytes()
}

// uploadMyRoute is My routes' Upload GPX file: the route goes on the
// member's shelf, or back to the ride form that sent them.
func (a *App) uploadMyRoute(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxGPXUpload+64<<10)
	m, ok := a.signedIn(r)
	switch {
	case !sameOrigin(r):
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	case !ok:
		http.Redirect(w, r, "/signin?next=/my-routes", http.StatusSeeOther)
		return
	}
	d := myRoutesData{Name: m.Name, Back: myRoutesBack(r)}
	a.rwgpsView(&d, m)
	fail := func(msg string) {
		d.Message = msg
		d.Routes = a.store.SavedRoutes(m.ID)
		a.renderMyRoutes(w, http.StatusBadRequest, d)
	}
	f, h, err := r.FormFile("gpx")
	if err != nil {
		if strings.Contains(err.Error(), "too large") {
			fail("That file is too big.")
			return
		}
		fail("Pick a GPX file.")
		return
	}
	defer f.Close()
	if !a.limit.Allow("myroutes:"+strconv.Itoa(m.ID), 60, time.Hour) {
		fail("Too many routes added. Try again in an hour.")
		return
	}
	b, err := io.ReadAll(io.LimitReader(f, maxGPXUpload+1))
	if err != nil || len(b) > maxGPXUpload {
		fail("That file is too big.")
		return
	}
	rt, clean, err := readGPXRoute(b, h.Filename)
	if err != nil {
		fail("That isn’t a GPX route file.")
		return
	}
	// Identical files from different uploaders must remain independently editable.
	sum := sha256.Sum256([]byte(strconv.Itoa(m.ID) + ":" + rt.ID))
	rt.ID = gpxPrefix + hex.EncodeToString(sum[:8])
	rt.Uploader = m.ID
	if err := a.saveGPXRoute(rt, clean); err != nil || a.store.SaveRoute(m.ID, rt.ID, false) != nil {
		fail("Couldn’t save it. Try again.")
		return
	}
	if a.routeListReply(w, r, m.ID, rt.ID) {
		return
	}
	if d.Back != "" {
		http.Redirect(w, r, formWithRoute(d.Back, rt.ID), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/my-routes?ok=added", http.StatusSeeOther)
}

// renameMyRoute is My routes' Rename on one of the member's uploaded
// routes: their name for it, wherever the route shows, and in the kept
// copy so its download says the same.
func (a *App) renameMyRoute(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	m, ok := a.signedIn(r)
	switch {
	case !sameOrigin(r):
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	case !ok:
		http.Redirect(w, r, "/signin?next=/my-routes", http.StatusSeeOther)
		return
	}
	back := myRoutesBack(r)
	id := r.PostFormValue("id")
	name := cleanName(r.PostFormValue("name"))
	if name == "" || !a.renameGPX(m.ID, id, name) {
		d := myRoutesData{Name: m.Name, Back: back, Error: "Couldn’t rename it."}
		a.rwgpsView(&d, m)
		d.Routes = a.store.SavedRoutes(m.ID)
		a.renderMyRoutes(w, http.StatusBadRequest, d)
		return
	}
	gpxDrop(id)
	if a.routeListReply(w, r, m.ID, id) {
		return
	}
	http.Redirect(w, r, myRoutesHere(back, "renamed"), http.StatusSeeOther)
}

// Enhanced forms only replace the list, keeping the file picker, route
// link draft and return link mounted. Plain forms still redirect.
func (a *App) routeListReply(w http.ResponseWriter, r *http.Request, member int, id string) bool {
	if r.Header.Get("X-Route-List") != "1" {
		return false
	}
	d := myRoutesData{ChangedID: id, Back: myRoutesBack(r), Routes: a.store.SavedRoutes(member)}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	var buf bytes.Buffer
	if err := a.site.dynamic["myroutes"].ExecuteTemplate(&buf, "route-list", d); err != nil {
		http.Error(w, "Couldn’t display routes.", http.StatusInternalServerError)
		return true
	}
	w.Write(buf.Bytes())
	return true
}

func (a *App) renameGPX(member int, id, name string) bool {
	s := a.store
	s.mu.Lock()
	defer s.mu.Unlock()
	rt := s.d.Routes[id]
	if !s.canRenameGPX(member, rt) {
		return false
	}
	own := false
	for _, sr := range s.d.SavedRoutes {
		if sr.Member == member && sr.Route == id && !sr.Hidden {
			own = true
			break
		}
	}
	if !own {
		return false
	}
	p := a.routeFile(id)
	b, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	pts, err := gpxPoints(b)
	if err != nil || os.WriteFile(p+".rename", cleanGPX(name, pts), 0o644) != nil {
		return false
	}
	defer os.Remove(p + ".rename")
	if os.Rename(p+".rename", p) != nil {
		return false
	}
	old := *rt
	rt.Name, rt.Uploader = name, member
	if s.save() != nil {
		*rt = old
		if os.WriteFile(p+".rename", b, 0o644) == nil {
			os.Rename(p+".rename", p)
		}
		return false
	}
	return true
}

// saveGPXRoute keeps the clean copy, then the route.
func (a *App) saveGPXRoute(rt Route, clean []byte) error {
	if old := a.store.route(rt.ID); old != nil {
		if _, err := os.Stat(a.routeFile(rt.ID)); err == nil {
			return nil // a repeat upload keeps the edited name
		}
	}
	if err := os.MkdirAll(a.routeFilesDir(), 0o755); err != nil {
		return err
	}
	p := a.routeFile(rt.ID)
	if err := os.WriteFile(p+".tmp", clean, 0o644); err != nil {
		return err
	}
	if err := os.Rename(p+".tmp", p); err != nil {
		return err
	}
	a.store.saveRoute(rt)
	return nil
}
