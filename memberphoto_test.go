package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func photoForm(t *testing.T, fields map[string]string, photo []byte) (string, *bytes.Buffer) {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	if photo != nil {
		fw, _ := mw.CreateFormFile("photo", "me.png")
		fw.Write(photo)
	}
	mw.Close()
	return mw.FormDataContentType(), &b
}

// A photo comes out as the middle square, memberPhotoSide across, as a JPG.
func TestSquarePhoto(t *testing.T) {
	out, err := squarePhoto(testPNG(t, 900, 600))
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != memberPhotoSide || b.Dy() != memberPhotoSide {
		t.Errorf("size %v", b)
	}
	if small, _ := squarePhoto(testPNG(t, 100, 80)); small == nil {
		t.Error("a small photo should still work, never enlarged")
	}
	if _, err := squarePhoto([]byte("%PDF-1.4 not a photo")); err == nil {
		t.Error("a file that isn't a photo should be refused")
	}
}

// A member adds a photo from their page; it's served to signed-in members
// and to its owner's own device, never to anyone else; Remove takes it away
// and its file with it. On the ride page signed-in members see it in place
// of the initials; signed out, the page shows initials only.
func TestMemberPhoto(t *testing.T) {
	a, h, _ := testApp(t)
	year := a.cfg.ThisYear()
	pat, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, year)
	sam, _, _ := a.store.Join(memberDetails{Name: "Sam Wheeler", Email: "sam@example.com", Plan: "individual"}, year)

	ct, body := photoForm(t, map[string]string{"t": pat.Token}, testPNG(t, 640, 480))
	w := do(t, h, nil, "POST", "/membership/photo", ct, body)
	if to := w.Header().Get("Location"); w.Code != http.StatusSeeOther || !strings.Contains(to, "photo=saved#account") {
		t.Fatalf("saving a photo should go back to the page: %d %s", w.Code, to)
	}
	got, _ := a.store.MemberByToken(pat.Token)
	if !memberPhotoName.MatchString(got.Photo) {
		t.Fatalf("photo name %q", got.Photo)
	}
	file := filepath.Join(a.memberPhotosDir(), got.Photo)
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	src := memberPhotoURL(got)

	// Who can open the file.
	if w := do(t, h, nil, "GET", src, "", nil); w.Code != http.StatusNotFound {
		t.Errorf("signed out, the photo must not show: %d", w.Code)
	}
	samIn := signIn(t, a, h, sam, "")
	if w := do(t, h, samIn, "GET", src, "", nil); w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Cache-Control"), "private") {
		t.Errorf("a signed-in member should see it, kept private: %d %s", w.Code, w.Header().Get("Cache-Control"))
	}
	if w := do(t, h, &http.Cookie{Name: memberCookie, Value: pat.Token}, "GET", src, "", nil); w.Code != http.StatusOK {
		t.Errorf("Pat's own device should see it: %d", w.Code)
	}
	if w := do(t, h, &http.Cookie{Name: memberCookie, Value: sam.Token}, "GET", src, "", nil); w.Code != http.StatusNotFound {
		t.Errorf("another member's page link alone must not show it: %d", w.Code)
	}
	if page := do(t, h, nil, "GET", "/membership?t="+pat.Token+"&photo=saved", "", nil).Body.String(); !strings.Contains(page, `src="`+src+`"`) || !strings.Contains(page, "Your photo is saved.") {
		t.Error("their page should show the photo")
	}

	// The top bar's cookie carries it for a device Pat is signed in on.
	if v, _ := url.QueryUnescape(signedInMarkValue(got)); !strings.Contains(v, "|ph="+got.Photo) {
		t.Errorf("pv_in %q", v)
	}

	// The ride page: Pat said I'm in signed in.
	o, _ := a.store.AddRide(CalRide{Date: a.today().AddDate(0, 0, 2).Format("2006-01-02"), Time: "08:00", Name: "Coffee Spin"})
	a.store.UpdateRide(o.Key, func(c *CalRide) error {
		c.Riders = append(c.Riders, RideRider{ID: "1", Name: "Pat Rider", Member: pat.ID, Added: time.Now()}, RideRider{ID: "2", Name: "Lee Guest", Added: time.Now()})
		return nil
	})
	out := do(t, h, nil, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String()
	if strings.Contains(out, src) || !strings.Contains(out, "<span>PR</span>") {
		t.Error("signed out, the ride page shows initials only")
	}
	in := do(t, h, samIn, "GET", "/calendar/ride/"+o.Key, "", nil).Body.String()
	if !strings.Contains(in, `<img src="`+src+`"`) || !strings.Contains(in, `class="face" src="`+src+`"`) || !strings.Contains(in, "<span>LG</span>") {
		t.Error("signed in, the ride page shows Pat's photo, and initials for the rest")
	}
	if cal := do(t, h, samIn, "GET", "/calendar", "", nil).Body.String(); !strings.Contains(cal, `class="rc-faces"`) || !strings.Contains(cal, src) {
		t.Error("signed in, the ride card shows the faces")
	}
	if cal := do(t, h, nil, "GET", "/calendar", "", nil).Body.String(); strings.Contains(cal, `class="rc-faces"`) || strings.Contains(cal, src) {
		t.Error("signed out, the ride card keeps the icon")
	}

	// Not a photo.
	ct, body = photoForm(t, map[string]string{"t": pat.Token}, []byte("not a photo at all"))
	if to := do(t, h, nil, "POST", "/membership/photo", ct, body).Header().Get("Location"); !strings.Contains(to, "photo=kind") {
		t.Errorf("a file that isn't a photo: %s", to)
	}
	if page := do(t, h, nil, "GET", "/membership?t="+pat.Token+"&photo=kind", "", nil).Body.String(); !strings.Contains(page, memberPhotoProblems["kind"]) {
		t.Error("the page should say what's wrong")
	}
	if ct, body := photoForm(t, map[string]string{"t": "guess"}, testPNG(t, 50, 50)); !strings.Contains(do(t, h, nil, "POST", "/membership/photo", ct, body).Body.String(), "isn’t valid") {
		t.Error("a wrong link changes nothing")
	}

	// Remove.
	ct, body = photoForm(t, map[string]string{"t": pat.Token, "do": "remove"}, nil)
	do(t, h, nil, "POST", "/membership/photo", ct, body)
	if got, _ := a.store.MemberByToken(pat.Token); got.Photo != "" {
		t.Error("Remove should take the photo off")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("Remove should delete the file")
	}
	if w := do(t, h, samIn, "GET", src, "", nil); w.Code != http.StatusNotFound {
		t.Errorf("a removed photo is gone: %d", w.Code)
	}
}

// A photo that can't be saved says so, and the page keeps the photo that
// is on file, both for a new one and for Remove.
func TestMemberPhotoSaveFails(t *testing.T) {
	a, h, _ := testApp(t)
	pat, _, _ := a.store.Join(memberDetails{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual"}, a.cfg.ThisYear())
	ct, body := photoForm(t, map[string]string{"t": pat.Token}, testPNG(t, 640, 480))
	do(t, h, nil, "POST", "/membership/photo", ct, body)
	before, _ := a.store.MemberByID(pat.ID)
	if before.Photo == "" {
		t.Fatal("the first photo should save")
	}

	block := a.store.path + ".tmp" // a folder where save writes its temp file
	if err := os.Mkdir(block, 0o755); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(block)
	ct, body = photoForm(t, map[string]string{"t": pat.Token}, testPNG(t, 320, 320))
	if to := do(t, h, nil, "POST", "/membership/photo", ct, body).Header().Get("Location"); !strings.Contains(to, "photo=save#") {
		t.Errorf("a new photo that didn't save: %s", to)
	}
	ct, body = photoForm(t, map[string]string{"t": pat.Token, "do": "remove"}, nil)
	if to := do(t, h, nil, "POST", "/membership/photo", ct, body).Header().Get("Location"); !strings.Contains(to, "photo=save#") {
		t.Errorf("a Remove that didn't save: %s", to)
	}
	if got, _ := a.store.MemberByID(pat.ID); got.Photo != before.Photo {
		t.Errorf("the photo on file should stay: %q → %q", before.Photo, got.Photo)
	}
	if files, _ := os.ReadDir(a.memberPhotosDir()); len(files) != 1 {
		t.Errorf("only the photo on file should be on disk: %d files", len(files))
	}
}
