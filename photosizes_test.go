package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testJPEG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The home photos list smaller copies of each upload, made the first time the
// page is built, with the original last so no screen gets less than before;
// a zoomed photo asks for that many more pixels, and a small photo or a WebP
// one keeps its one file.
func TestHomePhotoCopies(t *testing.T) {
	a, h, _ := testApp(t)
	testJPEG(t, filepath.Join(a.mediaDir(), "big.jpg"), 1400, 1050)
	testJPEG(t, filepath.Join(a.mediaDir(), "small.jpg"), 400, 300)
	if err := a.store.SetHomePhotos([]HomePhoto{{Photo: "/media/big.jpg"}, {Photo: "/media/big.jpg", Focus: "50% 50% 1.5"}, {Photo: "/media/small.jpg"}, {Photo: "/media/x.webp"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.rebuildContent(); err != nil {
		t.Fatal(err)
	}
	page := do(t, h, nil, "GET", "/", "", nil).Body.String()
	set := `srcset="/media/big-480.jpg 480w, /media/big-960.jpg 960w, /media/big.jpg 1400w"`
	if strings.Count(page, set) != 2 {
		t.Fatalf("home photos should list the copies twice:\n%s", page)
	}
	if !strings.Contains(page, `sizes="(min-width:1100px) 25vw, (min-width:700px) 34vw, 85vw"`) ||
		!strings.Contains(page, `sizes="(min-width:1100px) calc(25vw * 1.5), (min-width:700px) calc(34vw * 1.5), calc(85vw * 1.5)"`) {
		t.Errorf("sizes, zoomed and not:\n%s", page)
	}
	for _, src := range []string{"/media/small.jpg", "/media/x.webp"} {
		if strings.Contains(page, strings.TrimSuffix(src, filepath.Ext(src))+"-480") {
			t.Errorf("%s gets no copies", src)
		}
	}
	for cw, want := range map[int]int{480: 360, 960: 720} {
		f, err := os.Open(filepath.Join(a.mediaDir(), "big-"+map[int]string{480: "480", 960: "960"}[cw]+".jpg"))
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := jpeg.DecodeConfig(f)
		f.Close()
		if err != nil || cfg.Width != cw || cfg.Height != want {
			t.Errorf("copy %d: %v %dx%d", cw, err, cfg.Width, cfg.Height)
		}
	}
	if _, err := os.Stat(filepath.Join(a.mediaDir(), "big-1440.jpg")); err == nil {
		t.Error("no copy wider than the photo")
	}

	// Deleted copies come back at the next build.
	os.Remove(filepath.Join(a.mediaDir(), "big-960.jpg"))
	a.rebuildContent()
	if _, err := os.Stat(filepath.Join(a.mediaDir(), "big-960.jpg")); err != nil {
		t.Error("a missing copy is made again")
	}
}

// Instagram covers get copies too, and only uploads and covers do.
func TestInstagramCopies(t *testing.T) {
	a, _, _ := testApp(t)
	testJPEG(t, filepath.Join(a.instaDir(), "1801.jpg"), 1000, 1000)
	if got := a.site.srcsetFor("/instagram/1801.jpg"); got != "/instagram/1801-480.jpg 480w, /instagram/1801-960.jpg 960w, /instagram/1801.jpg 1000w" {
		t.Errorf("cover: %q", got)
	}
	for _, src := range []string{"/photos/club-kit.webp", "/media/../paxvelo.json", "/media/gone.jpg", "/static/img/apple-touch-icon.png"} {
		if got := a.site.srcsetFor(src); got != "" {
			t.Errorf("%s: %q", src, got)
		}
	}
	if got := photoRowSizes(2, false); got != "(min-width:700px) 50vw, 85vw" {
		t.Errorf("row of two: %q", got)
	}
}
