package main

import (
	"bytes"
	"mime/multipart"
	"net/url"
	"os"
	"strings"
	"testing"
)

// garminExport is like the GPX file Garmin Connect exports for a course,
// with extras the site must not keep (times, heart rate).
const garminExport = `<?xml version="1.0" encoding="UTF-8"?>
<gpx creator="Garmin Connect" version="1.1" xmlns="http://www.topografix.com/GPX/1/1" xmlns:ns3="http://www.garmin.com/xmlschemas/TrackPointExtension/v1">
  <metadata><name>Hollywood &amp; Back</name><time>2026-11-02T13:00:00Z</time></metadata>
  <wpt lat="38.30" lon="-76.50"><name>Coffee</name></wpt>
  <trk><name>Ignored, the metadata's comes first</name><trkseg>
    <trkpt lat="38.300000" lon="-76.500000"><ele>10.0</ele><time>2026-11-02T13:00:00Z</time><extensions><ns3:TrackPointExtension><ns3:hr>141</ns3:hr></ns3:TrackPointExtension></extensions></trkpt>
    <trkpt lat="38.310000" lon="-76.500000"><ele>11.0</ele></trkpt>
    <trkpt lat="38.320000" lon="-76.500000"><ele>30.0</ele></trkpt>
    <trkpt lat="38.330000" lon="-76.500000"><ele>20.0</ele></trkpt>
    <trkpt lat="38.340000" lon="-76.500000"><ele>32.0</ele></trkpt>
  </trkseg></trk>
</gpx>`

func TestReadGPXRoute(t *testing.T) {
	r, clean, err := readGPXRoute([]byte(garminExport), "course.gpx")
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "Hollywood & Back" || !isGPX(r.ID) || len(r.ID) != 20 || r.Line == "" || !r.Shown() {
		t.Errorf("route: %+v", r)
	}
	if r.Distance < 4400 || r.Distance > 4500 { // 0.04° of latitude
		t.Errorf("distance %v", r.Distance)
	}
	if r.Elevation != 32 { // TestClimbOf
		t.Errorf("climb %v", r.Elevation)
	}
	for _, gone := range []string{"<time>", "hr>", "Garmin Connect", "Coffee"} {
		if strings.Contains(string(clean), gone) {
			t.Errorf("the copy kept %q", gone)
		}
	}
	if !strings.Contains(string(clean), `<trkpt lat="38.340000" lon="-76.500000"><ele>32.0</ele></trkpt>`) || !strings.Contains(string(clean), "Hollywood &amp; Back") {
		t.Errorf("copy:\n%s", clean)
	}
	if pts, err := gpxPoints(clean); err != nil || len(pts) != 5 {
		t.Errorf("the copy reads back: %v %d", err, len(pts))
	}
	again, _, _ := readGPXRoute([]byte(garminExport), "other.gpx")
	if again.ID != r.ID {
		t.Error("the same file should be the same route")
	}

	noName, _, err := readGPXRoute([]byte(`<gpx><rte><rtept lat="1" lon="2"/><rtept lat="1.1" lon="2"/></rte></gpx>`), "Sunday Hills.gpx")
	if err != nil || noName.Name != "Sunday Hills" || noName.Elevation != 0 {
		t.Errorf("a file without a name or heights: %+v %v", noName, err)
	}
	for _, bad := range []string{"", "hello", `<gpx></gpx>`, `<gpx><trk><trkseg><trkpt lat="1" lon="2"/></trkseg></trk></gpx>`, "\x89PNG"} {
		if _, _, err := readGPXRoute([]byte(bad), "x.gpx"); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func TestClimbOf(t *testing.T) {
	if got := climbOf([]float64{10, 11, 30, 20, 32}); got != 32 {
		t.Errorf("climb %v", got) // 10→30 (20), then 20→32 (12); 10→11 is under the noise
	}
	if got := climbOf([]float64{5, 6, 5, 6, 5, 6}); got != 0 {
		t.Errorf("wobble counted: %v", got)
	}
}

func TestGPXID(t *testing.T) {
	for in, want := range map[string]string{
		"/calendar/route/gpx-0123456789abcdef/gpx":                        "gpx-0123456789abcdef",
		"https://www.paxvelo.org/calendar/route/gpx-0123456789abcdef/gpx": "gpx-0123456789abcdef",
		"/calendar/route/gpx-0123/gpx":                                    "",
		"/calendar/route/gpx-0123456789ABCDEF/gpx":                        "",
		"/calendar/route/123/gpx":                                         "",
		"x/calendar/route/gpx-0123456789abcdef/gpx":                       "",
	} {
		if got, _ := gpxID(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
		if got, ok := parseRoute(in); want != "" && (got != want || !ok) {
			t.Errorf("Route box %s: %q", in, got)
		}
	}
}

func gpxUpload(t *testing.T, name, body, back string) (string, *bytes.Buffer) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if back != "" {
		mw.WriteField("back", back)
	}
	fw, _ := mw.CreateFormFile("gpx", name)
	fw.Write([]byte(body))
	mw.Close()
	return mw.FormDataContentType(), &buf
}

func TestUploadMyRoute(t *testing.T) {
	a, h, _ := rideApp(t)
	m, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, 2026)
	ct, body := gpxUpload(t, "course.gpx", garminExport, "")
	if loc := do(t, h, nil, "POST", "/my-routes/gpx", ct, body).Header().Get("Location"); !strings.HasPrefix(loc, "/signin") {
		t.Errorf("not signed in: %q", loc)
	}
	c := signIn(t, a, h, m, "")

	page := do(t, h, c, "GET", "/my-routes", "", nil).Body.String()
	if !strings.Contains(page, `action="/my-routes/gpx"`) || !strings.Contains(page, "Upload GPX file") {
		t.Error("My routes should have Upload GPX file")
	}
	ct, body = gpxUpload(t, "course.gpx", garminExport, "")
	if w := do(t, h, c, "POST", "/my-routes/gpx", ct, body); w.Header().Get("Location") != "/my-routes?ok=added" {
		t.Fatalf("upload: %d %s", w.Code, w.Body.String())
	}
	got := a.store.SavedRoutes(m.ID)
	if len(got) != 1 || got[0].Name != "Hollywood & Back" || got[0].Site != "GPX" || got[0].Stats == "" || got[0].Path == "" {
		t.Fatalf("saved: %+v", got)
	}
	id := got[0].ID
	if got[0].URL != "/calendar/route/"+id+"/gpx" {
		t.Errorf("link %q", got[0].URL)
	}
	if b, err := os.ReadFile(a.routeFile(id)); err != nil || strings.Contains(string(b), "<time>") {
		t.Errorf("kept copy: %v", err)
	}
	if page := do(t, h, c, "GET", "/my-routes", "", nil).Body.String(); !strings.Contains(page, "Hollywood &amp; Back") || !strings.Contains(page, `title="Download GPX"`) {
		t.Error("My routes should list it")
	}

	// It downloads as the clean copy, and nothing tries to read it again.
	w := do(t, h, nil, "GET", "/calendar/route/"+id+"/gpx", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "<trkpt") || !strings.Contains(w.Header().Get("Content-Disposition"), "Hollywood-Back.gpx") {
		t.Errorf("download: %d %v", w.Code, w.Header())
	}
	if !a.store.routeKnown(id) || len(a.store.staleRoutes([]string{id}, 10)) != 0 {
		t.Error("a GPX route is never read again")
	}

	// From a ride form: back to it with the route in its Route box, which
	// takes it.
	ct, body = gpxUpload(t, "course.gpx", garminExport, "/calendar/new")
	if loc := do(t, h, c, "POST", "/my-routes/gpx", ct, body).Header().Get("Location"); loc != "/calendar/new?route=%2Fcalendar%2Froute%2F"+id+"%2Fgpx" {
		t.Errorf("back to the form: %q", loc)
	}
	if got, ok := parseRoute(routeURL(id)); got != id || !ok {
		t.Errorf("Route box: %q", got)
	}

	// On a ride: its map, stats and GPX button, nothing "on GPX".
	day := a.today().AddDate(0, 0, 2).Format("2006-01-02")
	o, _ := a.store.AddRide(CalRide{Date: day, Time: "08:00", Name: "Coffee Spin", Leaders: []Leader{{Name: "Pat Rider", Member: m.ID}}})
	ct, rb := form(url.Values{"route": {"https://www.paxvelo.club" + routeURL(id)}})
	if loc := do(t, h, c, "POST", "/calendar/ride/"+o.Key+"/route", ct, rb).Header().Get("Location"); !strings.Contains(loc, "ok=route") {
		t.Fatalf("route on ride: %q", loc)
	}
	ride := do(t, h, nil, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String()
	if !strings.Contains(ride, `href="/calendar/route/`+id+`/gpx" download`) || !strings.Contains(ride, "Hollywood &amp; Back") || strings.Contains(ride, "on GPX") {
		t.Error("the ride page should show the uploaded route")
	}

	// Something else.
	ct, body = gpxUpload(t, "photo.jpg", "\xff\xd8\xff not a route", "")
	if w := do(t, h, c, "POST", "/my-routes/gpx", ct, body); w.Code != 400 || !strings.Contains(w.Body.String(), "That isn’t a GPX route file.") {
		t.Errorf("not a GPX: %d", w.Code)
	}
	if len(a.store.SavedRoutes(m.ID)) != 1 {
		t.Error("nothing else should be saved")
	}
}
