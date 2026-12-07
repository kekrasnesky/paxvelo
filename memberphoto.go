package main

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	_ "image/gif" // GIF photos can be read too
	"image/jpeg"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// Member photos: a member picks a photo on My Membership, and it shows in
// place of their initials in the top bar (theirs only), and to other
// signed-in members on the ride calendar (ride cards and Who's going).
// Never to anyone signed out: the ride pages are public, and a face beside
// when and where someone rides isn't for strangers. So the page picks photo
// or initials on the server from the viewer's sign-in, and the photo files
// themselves are served only to a signed-in member, or to the photo's owner
// from their own page's link.
//
// The phone crops the photo round in the browser (site.js) and sends a
// square JPG; without JavaScript the server takes the middle square. Either
// way it's read, turned upright and saved again at memberPhotoSide pixels
// as a new JPG with a new random name, so the camera's hidden details (where
// it was taken) are gone and a changed photo never shows an old copy.

const (
	memberPhotoSide = 320
	memberPhotoMax  = 15 << 20 // a photo straight from a phone camera
	memberPhotoPix  = 60_000_000
)

var memberPhotoName = regexp.MustCompile(`^[0-9a-f]{16}\.jpg$`)

func (a *App) memberPhotosDir() string { return filepath.Join(a.cfg.DataDir, "member-photos") }

// memberPhotoURL is where a member's photo is served from, or "" without one.
func memberPhotoURL(m Member) string {
	if m.Photo == "" {
		return ""
	}
	return "/membership/photo/" + m.Photo
}

// squarePhoto reads a JPG, PNG or GIF and returns the middle square of it,
// upright and memberPhotoSide pixels across, as a JPG.
func squarePhoto(b []byte) ([]byte, error) {
	bad := errors.New("use a photo (JPG or PNG)")
	switch http.DetectContentType(b) {
	case "image/jpeg", "image/png", "image/gif":
	default:
		return nil, bad
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > memberPhotoPix {
		return nil, bad
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, bad
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	// Shrink so the short side is memberPhotoSide (never enlarged), then turn
	// it upright, then take the middle square.
	long := max(w, h)
	if short := min(w, h); short > memberPhotoSide {
		long = long * memberPhotoSide / short
	}
	img := orient(downscale(src, long), jpegOrientation(b))
	bw, bh := img.Bounds().Dx(), img.Bounds().Dy()
	side := min(bw, bh)
	out := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src) // see-through parts go white
	draw.Draw(out, out.Bounds(), img, image.Pt(img.Bounds().Min.X+(bw-side)/2, img.Bounds().Min.Y+(bh-side)/2), draw.Over)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: copyQuality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// SetMemberPhoto puts a member's photo file name on their record ("" takes
// it off).
func (s *Store) SetMemberPhoto(id int, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.byID(id)
	if m == nil {
		return errors.New("no such member")
	}
	old := m.Photo
	m.Photo = name
	if err := s.save(); err != nil {
		m.Photo = old // not on disk: the page keeps showing what is
		return err
	}
	return nil
}

// memberPhotoOwner is the member a photo file belongs to.
func (s *Store) memberPhotoOwner(name string) (Member, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.d.Members {
		if m.Photo == name {
			return *m, true
		}
	}
	return Member{}, false
}

// dropUnusedMemberPhotos deletes photo files no member has any more: an old
// one after a change or Remove, and those of deleted members.
func (a *App) dropUnusedMemberPhotos() {
	entries, err := os.ReadDir(a.memberPhotosDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		if !memberPhotoName.MatchString(e.Name()) {
			continue
		}
		if _, used := a.store.memberPhotoOwner(e.Name()); !used {
			os.Remove(filepath.Join(a.memberPhotosDir(), e.Name()))
		}
	}
}

// saveMemberPhoto is My Membership's photo form: a new photo, or Remove
// (do=remove). Like the details form it takes the page's link (t), so it
// works from a club email; the signed-in member's own page has it too.
func (a *App) saveMemberPhoto(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, memberPhotoMax+(64<<10))
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	if err := r.ParseMultipartForm(1 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		a.memberPhotoBack(w, r, r.FormValue("t"), "big")
		return
	}
	t := r.FormValue("t")
	m, ok := a.store.MemberByToken(t)
	if !ok {
		a.renderMembership(w, http.StatusOK, membershipData{State: "invalid"})
		return
	}
	if !a.limit.Allow("photo:"+clientIP(r), 30, time.Hour) {
		a.memberPhotoBack(w, r, t, "busy")
		return
	}
	if r.FormValue("do") == "remove" {
		if err := a.store.SetMemberPhoto(m.ID, ""); err != nil {
			log.Printf("member photo: %v", err)
			a.memberPhotoBack(w, r, t, "save")
			return
		}
		a.afterMemberPhoto(w, r, m.ID)
		a.memberPhotoBack(w, r, t, "removed")
		return
	}
	f, _, err := r.FormFile("photo")
	if err != nil {
		a.memberPhotoBack(w, r, t, "none")
		return
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		a.memberPhotoBack(w, r, t, "big")
		return
	}
	jpg, err := squarePhoto(b)
	if err != nil {
		a.memberPhotoBack(w, r, t, "kind")
		return
	}
	name := randHex(8) + ".jpg"
	if err := os.MkdirAll(a.memberPhotosDir(), 0o700); err == nil {
		err = os.WriteFile(filepath.Join(a.memberPhotosDir(), name), jpg, 0o600)
	}
	if err == nil {
		err = a.store.SetMemberPhoto(m.ID, name)
	}
	if err != nil {
		log.Printf("member photo: %v", err)
		os.Remove(filepath.Join(a.memberPhotosDir(), name))
		a.memberPhotoBack(w, r, t, "save")
		return
	}
	a.afterMemberPhoto(w, r, m.ID)
	a.memberPhotoBack(w, r, t, "saved")
}

// afterMemberPhoto tidies the old file away and, on a device the member is
// signed in on, puts the new photo in the top bar's cookie.
func (a *App) afterMemberPhoto(w http.ResponseWriter, r *http.Request, id int) {
	a.dropUnusedMemberPhotos()
	if me, ok := a.signedIn(r); ok && me.ID == id {
		a.setSignedInMark(w, me, int(signinMaxAge.Seconds()))
	}
}

var memberPhotoProblems = map[string]string{
	"none": "Pick a photo.",
	"kind": "That file isn’t a photo we can use. Try a JPG or PNG.",
	"big":  "That photo is too large. Try a smaller one.",
	"busy": "Too many photos from your connection. Try again in an hour.",
	"save": "Something went wrong on our end. Try again in a minute.",
}

func (a *App) memberPhotoBack(w http.ResponseWriter, r *http.Request, t, what string) {
	http.Redirect(w, r, "/membership?t="+url.QueryEscape(t)+"&photo="+what+"#account", http.StatusSeeOther)
}

// memberPhoto serves a member's photo: to any signed-in member, and to its
// owner from their own page's link (the pv_member cookie, path /membership).
// Never cached by anyone in between: the name is new for each photo, so the
// browser keeps its own copy.
func (a *App) memberPhoto(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	owner, ok := a.store.memberPhotoOwner(name)
	if !memberPhotoName.MatchString(name) || !ok {
		http.NotFound(w, r)
		return
	}
	if _, in := a.signedIn(r); !in {
		c, err := r.Cookie(memberCookie)
		if err != nil || c.Value == "" || c.Value != owner.Token {
			http.NotFound(w, r)
			return
		}
	}
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, filepath.Join(a.memberPhotosDir(), name))
}

// ridersWithPhotos copies a ride's riders, adding the photo of each who
// said I'm in signed in, for a signed-in viewer only.
func (a *App) ridersWithPhotos(r *http.Request, riders []RideRider) []RideRider {
	if len(riders) == 0 {
		return riders
	}
	if _, in := a.signedIn(r); !in {
		return riders
	}
	out := append([]RideRider(nil), riders...)
	photos := a.store.memberPhotos()
	for i := range out {
		if out[i].Member != 0 {
			out[i].Photo = photos[out[i].Member]
		}
	}
	return out
}

// memberPhotos maps member IDs to their photo's address, for members with one.
func (s *Store) memberPhotos() map[int]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[int]string{}
	for _, m := range s.d.Members {
		if u := memberPhotoURL(*m); u != "" {
			out[m.ID] = u
		}
	}
	return out
}
