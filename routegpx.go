package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"
)

// GPX downloads: the ride page's GPX button (RideOcc.RouteGPX) gets the
// route's file for a bike computer from /calendar/route/{id}/gpx, which asks
// Ride with GPS's API (/api/v1/<routes|trips>/<n>.gpx, with the keys on
// Security → Connections) or Strava's (/routes/<id>/export_gpx, with the
// connected account) for it, so a rider needs no account on either. Only
// routes the site already shows are served; files are kept a day in memory.
// Without the keys or the connection it sends the rider to the route's page.

// RouteGPX is the ride's GPX download link, or "" when its route doesn't
// show.
func (o RideOcc) RouteGPX() string {
	id := o.routeIDOf()
	if id == "" || o.Route == nil || o.Route.ID != id || !o.Route.Shown() {
		return ""
	}
	return "/calendar/route/" + id + "/gpx"
}

type gpxFile struct {
	body []byte
	at   time.Time
}

var gpxCache = struct {
	sync.Mutex
	m map[string]gpxFile
}{m: map[string]gpxFile{}}

// gpxDrop forgets a route's kept download, so a rename serves the new copy.
func gpxDrop(id string) {
	gpxCache.Lock()
	delete(gpxCache.m, id)
	gpxCache.Unlock()
}

func (a *App) routeGPX(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rt := a.store.route(id)
	if rt == nil || !rt.Shown() {
		http.NotFound(w, r)
		return
	}
	gpxCache.Lock()
	f, ok := gpxCache.m[id]
	gpxCache.Unlock()
	if !ok || time.Since(f.at) > 24*time.Hour {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		body, err := a.fetchGPX(ctx, id)
		cancel()
		if err != nil && isGPX(id) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			if err != errNotConnected {
				log.Printf("gpx %s: %v", id, err)
			}
			http.Redirect(w, r, routeURL(id), http.StatusFound)
			return
		}
		f = gpxFile{body, time.Now()}
		gpxCache.Lock()
		if len(gpxCache.m) >= 100 {
			clear(gpxCache.m)
		}
		gpxCache.m[id] = f
		gpxCache.Unlock()
	}
	w.Header().Set("Content-Type", "application/gpx+xml")
	w.Header().Set("Content-Disposition", `attachment; filename="`+gpxName(rt.Name)+`"`)
	if isGPX(id) {
		w.Header().Set("Cache-Control", "no-cache")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
	w.Write(f.body)
}

// fetchGPX asks the route's site for its GPX file.
func (a *App) fetchGPX(ctx context.Context, id string) ([]byte, error) {
	var body []byte
	if isGPX(id) { // uploaded on My routes (routefile.go)
		return os.ReadFile(a.routeFile(id))
	}
	if isRWGPS(id) {
		key, token := a.rwgpsCreds()
		if key == "" || token == "" {
			return nil, errNotConnected
		}
		kind, n, code := rwgpsParts(id)
		u := rwgpsBase + "/api/v1/" + kind + "/" + n + ".gpx"
		if code != "" {
			u += "?privacy_code=" + code
		}
		req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("x-rwgps-api-key", key)
		req.Header.Set("x-rwgps-auth-token", token)
		res, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("ride with gps answered %s", res.Status)
		}
		if body, err = io.ReadAll(io.LimitReader(res.Body, 16<<20)); err != nil {
			return nil, err
		}
	} else {
		get, err := a.stravaGetter(ctx)
		if err != nil {
			return nil, errNotConnected
		}
		if err := get("/routes/"+id+"/export_gpx", &body); err != nil {
			return nil, err
		}
	}
	if !bytes.Contains(body[:min(len(body), 1024)], []byte("<gpx")) {
		return nil, fmt.Errorf("not a GPX file")
	}
	return body, nil
}

// gpxName is a file name from a route's name: "Cafe-Loop.gpx".
func gpxName(name string) string {
	var b strings.Builder
	dash := false
	for _, c := range name {
		switch {
		case c < 128 && (unicode.IsLetter(c) || unicode.IsDigit(c)):
			b.WriteRune(c)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	n := strings.TrimRight(b.String(), "-")
	if n == "" {
		n = "route"
	}
	if len(n) > 60 {
		n = n[:60]
	}
	return n + ".gpx"
}
