package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Ride with GPS routes, beside Strava's: the Route box takes a
// ridewithgps.com/routes/<n> link, kept as RouteID "rwgps-<n>" (or
// "rwgps-<n>-<privacy code>" for an unlisted route's link), or a recorded
// ride's ridewithgps.com/trips/<n> link ("rwgpstrip-<n>", read the same way
// from /trips/<n>.json), in the same
// Store.Routes as Strava's. Ride with GPS shares a public route's name,
// distance, climbing and track without an account or key
// (/routes/<n>.json), so they're read when a ride sets one (readRouteSoon)
// and weekly after that (rwgpsLoop), whether or not Strava is connected.
// The track becomes the same encoded line Strava sends, for the cards'
// shapes, and Map is Ride with GPS's own map picture (rwgpsMapURL), for the
// ride page's banner and the leader's club email, like Strava's. Private routes
// show nothing, like Strava's. Ride with GPS turns the club's server away from
// those public pages (418), so with RWGPS_API_KEY and RWGPS_AUTH_TOKEN set
// they're read through its API (/api/v1/<routes|trips>/<n>.json) instead.

const (
	rwgpsPrefix     = "rwgps-"
	rwgpsTripPrefix = "rwgpstrip-"
)

var (
	rwgpsLinkRE    = regexp.MustCompile(`^(?:https?://)?(?:www\.)?ridewithgps\.com/(routes|trips)/(\d{1,12})(?:[/?#].*)?$`)
	rwgpsPrivacyRE = regexp.MustCompile(`[?&]privacy_code=([A-Za-z0-9]{1,64})(?:[&#]|$)`)
)

// parseRWGPS reads a Ride with GPS route link into its RouteID.
func parseRWGPS(s string) (id string, ok bool) {
	m := rwgpsLinkRE.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	id = rwgpsPrefix + m[2]
	if m[1] == "trips" {
		id = rwgpsTripPrefix + m[2]
	}
	if p := rwgpsPrivacyRE.FindStringSubmatch(s); p != nil {
		id += "-" + p[1]
	}
	return id, true
}

// rwgpsParts splits a RouteID into its kind ("routes" or "trips"), number
// and privacy code.
func rwgpsParts(id string) (kind, n, code string) {
	kind, rest := "routes", strings.TrimPrefix(id, rwgpsPrefix)
	if t, ok := strings.CutPrefix(id, rwgpsTripPrefix); ok {
		kind, rest = "trips", t
	}
	n, code, _ = strings.Cut(rest, "-")
	return kind, n, code
}

// rwgpsBase is where routes are read from (a test server in tests).
var rwgpsBase = "https://ridewithgps.com"

func isRWGPS(id string) bool {
	return strings.HasPrefix(id, rwgpsPrefix) || strings.HasPrefix(id, rwgpsTripPrefix)
}

// rwgpsRoute is what Ride with GPS sends for a route.
type rwgpsRoute struct {
	Name          string  `json:"name"`
	Distance      float64 `json:"distance"`       // meters
	ElevationGain float64 `json:"elevation_gain"` // meters
	TrackPoints   []struct {
		X float64 `json:"x"` // longitude
		Y float64 `json:"y"` // latitude
	} `json:"track_points"`
}

// maxLinePoints keeps a long route's line about the size of Strava's
// summary line: plenty for a card's shape or the ride page's banner.
const maxLinePoints = 400

// readRWGPS reads one route from Ride with GPS and keeps it.
func (a *App) readRWGPS(ctx context.Context, id string) Route {
	r := Route{ID: id, Checked: time.Now().UTC()}
	kind, n, code := rwgpsParts(id)
	key, token := a.rwgpsCreds()
	api := key != "" && token != ""
	u := rwgpsBase + "/" + kind + "/" + n + ".json"
	if api {
		u = rwgpsBase + "/api/v1/" + kind + "/" + n + ".json"
	}
	if code != "" {
		u += "?privacy_code=" + code
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		r.Missing = true
		a.store.saveRoute(r)
		return r
	}
	req.Header.Set("User-Agent", "PaxVelo club site ("+a.cfg.SiteURL+")")
	req.Header.Set("Accept", "application/json")
	if api {
		req.Header.Set("x-rwgps-api-key", key)
		req.Header.Set("x-rwgps-auth-token", token)
	}
	var rr rwgpsRoute
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil { // try again next time; keep what we knew
		return r
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound:
		r.Missing = true
	case api && res.StatusCode == http.StatusForbidden: // the API's "not visible to user"
		r.Private = true
	case !api && res.StatusCode != http.StatusOK && rwgpsSaysPrivate(res):
		r.Private = true
	case res.StatusCode != http.StatusOK:
		// Not an answer about the route (a block, a limit, a fault): its map
		// picture still shows, loaded by the visitor's browser
		// (RideOcc.RouteMap), and it's asked again later.
		if old := a.store.route(id); old != nil && old.Name != "" && !old.Private && !old.Missing {
			return *old
		}
		r.Map = rwgpsMapURL(id)
		a.store.saveRoute(r)
		return r
	default:
		var wrap struct{ Route, Trip *rwgpsRoute } // the API's {"route": …} or {"trip": …}
		body := any(&rr)
		if api {
			body = &wrap
		}
		if err := json.NewDecoder(http.MaxBytesReader(nil, res.Body, 20<<20)).Decode(body); err != nil {
			r.Missing = true
			break
		}
		if api {
			if wrap.Trip != nil {
				wrap.Route = wrap.Trip
			}
			if wrap.Route == nil {
				r.Missing = true
				break
			}
			rr = *wrap.Route
		}
		r.Name, r.Distance, r.Elevation = cleanName(rr.Name), rr.Distance, rr.ElevationGain
		pts := make([][2]float64, 0, len(rr.TrackPoints))
		for _, p := range rr.TrackPoints {
			pts = append(pts, [2]float64{p.Y, p.X})
		}
		r.Line = encodePolyline(thinPoints(pts, maxLinePoints))
		r.Map = rwgpsMapURL(r.ID)
	}
	a.store.saveRoute(r)
	return r
}

// rwgpsSaysPrivate is Ride with GPS's own answer for a private route or
// trip: a 401 or 403 with its JSON "This resource is private" error, not
// some other refusal.
func rwgpsSaysPrivate(res *http.Response) bool {
	if res.StatusCode != http.StatusForbidden && res.StatusCode != http.StatusUnauthorized {
		return false
	}
	var e struct {
		Error  string `json:"error"`
		Errors []struct {
			Code string `json:"error_code"`
		} `json:"errors"`
	}
	if json.NewDecoder(http.MaxBytesReader(nil, res.Body, 64<<10)).Decode(&e) != nil {
		return false
	}
	if strings.Contains(strings.ToLower(e.Error), "private") {
		return true
	}
	for _, x := range e.Errors {
		if strings.Contains(x.Code, "public") || strings.Contains(x.Code, "private") {
			return true
		}
	}
	return false
}

// thinPoints keeps at most n of a line's points, evenly, with both ends.
func thinPoints(pts [][2]float64, n int) [][2]float64 {
	if len(pts) <= n || n < 2 {
		return pts
	}
	out := make([][2]float64, 0, n)
	for i := 0; i < n-1; i++ {
		out = append(out, pts[i*(len(pts)-1)/(n-1)])
	}
	return append(out, pts[len(pts)-1])
}

// rwgpsLoop reads the calendar's Ride with GPS routes not read in a week,
// once an hour (a few at a time), so a changed route catches up, and the
// account's route library daily.
func (a *App) rwgpsLoop(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if a.store.rwgpsLibraryDue() {
			a.readRWGPSLibraryNow() // rwgpslibrary.go
		}
		a.syncRWGPSMembers(ctx) // members' connected accounts (rwgpsconnect.go)
		var ids []string
		for _, id := range a.store.staleRoutes(a.store.rideRouteIDs(), 50) {
			if isRWGPS(id) && len(ids) < 10 {
				ids = append(ids, id)
			}
		}
		for _, id := range ids {
			c, cancel := context.WithTimeout(ctx, 30*time.Second)
			a.readRWGPS(c, id)
			cancel()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// routeSite names where a route lives, for its links.
func routeSite(id string) string {
	if isRWGPS(id) {
		return "Ride with GPS"
	}
	if isGPX(id) {
		return "GPX"
	}
	return "Strava"
}

// rwgpsMapURL is Ride with GPS's map picture of a route or trip: 700×400
// with the line in the middle, the shape of the ride page's banner.
func rwgpsMapURL(id string) string {
	kind, n, code := rwgpsParts(id)
	u := fmt.Sprintf("https://ridewithgps.com/%s/%s/hover_preview@2x.png", kind, n)
	if code != "" {
		u += "?privacy_code=" + code
	}
	return u
}

func rwgpsURL(id string) string {
	kind, n, code := rwgpsParts(id)
	if code != "" {
		return fmt.Sprintf("https://ridewithgps.com/%s/%s?privacy_code=%s", kind, n, code)
	}
	return fmt.Sprintf("https://ridewithgps.com/%s/%s", kind, n)
}
