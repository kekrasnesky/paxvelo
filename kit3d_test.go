package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tinyGLB is the smallest file saveKitModel takes: a glTF 2.0 header and a
// JSON chunk.
func tinyGLB() []byte {
	js := []byte(`{"asset":{"version":"2.0"}} `) // padded to 4 bytes
	b := make([]byte, 20, 20+len(js))
	copy(b, "glTF")
	binary.LittleEndian.PutUint32(b[4:], 2)
	binary.LittleEndian.PutUint32(b[8:], uint32(20+len(js)))
	binary.LittleEndian.PutUint32(b[12:], uint32(len(js)))
	copy(b[16:], "JSON")
	return append(b, js...)
}

func TestKit3D(t *testing.T) {
	a, h, admin := testApp(t)
	jersey := *a.store.Kit().Items[0]
	jersey.MemberPrice, jersey.Price = 7000, 9500
	a.store.SaveKitItem(jersey)

	// A print file that's wider than tall, with a see-through half.
	src := image.NewNRGBA(image.Rect(0, 0, 300, 200))
	for y := range 200 {
		for x := range 300 {
			if x < 150 {
				src.Set(x, y, color.NRGBA{200, 20, 20, 255})
			}
		}
	}
	var pic bytes.Buffer
	png.Encode(&pic, src)

	send := func(files map[string][]byte, extra map[string]string) *http.Response {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		for k, v := range map[string]string{"id": "1", "name": "Club jersey", "member_price": "70", "price": "95"} {
			mw.WriteField(k, v)
		}
		for k, v := range extra {
			mw.WriteField(k, v)
		}
		for field, b := range files {
			fw, _ := mw.CreateFormFile(field, field+".bin")
			fw.Write(b)
		}
		mw.Close()
		return do(t, h, admin, "POST", "/admin/kit/items", mw.FormDataContentType(), &buf).Result()
	}

	// Not a model: refused, nothing saved.
	if w := send(map[string][]byte{"model": []byte("not a model at all, just words")}, nil); !strings.Contains(w.Header.Get("Location"), "err=kit-model") {
		t.Errorf("a file that isn't a .glb: %s", w.Header.Get("Location"))
	}
	if w := send(map[string][]byte{"print": []byte("words")}, nil); !strings.Contains(w.Header.Get("Location"), "err=kit-print") {
		t.Errorf("a print that isn't a picture: %s", w.Header.Get("Location"))
	}
	if it := a.store.Kit().Items[0]; it.Model != "" || it.Print != "" {
		t.Fatalf("refused files were kept: %+v", it)
	}

	// The model alone: no 3D button yet.
	send(map[string][]byte{"model": tinyGLB()}, nil)
	it := a.store.Kit().Items[0]
	if !strings.HasSuffix(it.Model, ".glb") || it.Has3D() {
		t.Fatalf("model saved: %+v", it)
	}
	if page := do(t, h, nil, "GET", "/kit/p/1", "", nil).Body.String(); strings.Contains(page, `data-kit3d="`) {
		t.Error("the 3D button shows without a print file")
	}

	// Then the print: a square JPG, stretched, white where it was see-through.
	send(map[string][]byte{"print": pic.Bytes()}, nil)
	it = a.store.Kit().Items[0]
	if !it.Has3D() || !strings.HasSuffix(it.Print, ".jpg") || it.Model == "" {
		t.Fatalf("print saved: %+v", it)
	}
	f, err := os.Open(filepath.Join(a.mediaDir(), filepath.Base(it.Print)))
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != kitPrintSide || b.Dy() != kitPrintSide {
		t.Errorf("print is %v, want %d square", b, kitPrintSide)
	}
	if r, g, _, _ := img.At(kitPrintSide/4, kitPrintSide/2).RGBA(); r>>8 < 180 || g>>8 > 60 {
		t.Errorf("left half should stay red: %d %d", r>>8, g>>8)
	}
	if r, g, b, _ := img.At(kitPrintSide*3/4, kitPrintSide/2).RGBA(); r>>8 < 245 || g>>8 < 245 || b>>8 < 245 {
		t.Errorf("see-through half should be white: %d %d %d", r>>8, g>>8, b>>8)
	}

	// The page's 3D button, and the model served as a glTF binary.
	page := do(t, h, nil, "GET", "/kit/p/1", "", nil).Body.String()
	if !strings.Contains(page, `data-kit3d="`+it.Model+`"`) || !strings.Contains(page, `data-print="`+it.Print+`"`) {
		t.Errorf("product page 3D button: %s", page)
	}
	if w := do(t, h, nil, "GET", it.Model, "", nil); w.Code != 200 || w.Header().Get("Content-Type") != "model/gltf-binary" {
		t.Errorf("model served as %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	if w := do(t, h, nil, "GET", "/static/kit3d.js", "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), "window.kit3d") {
		t.Errorf("kit3d.js: %d", w.Code)
	}

	// Saving again without files keeps them; Remove 3D takes both off.
	send(nil, nil)
	if !a.store.Kit().Items[0].Has3D() {
		t.Error("a plain save dropped the 3D files")
	}
	send(nil, map[string]string{"3d_remove": "1"})
	if it := a.store.Kit().Items[0]; it.Model != "" || it.Print != "" {
		t.Errorf("Remove 3D kept %+v", it)
	}
}
