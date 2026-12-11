package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
)

// The 3D view of a kit piece (web/static/kit3d.js) draws the maker's blank
// 3D model (a .glb, like Jakroo's Forza2.0_Mens.glb) wearing the club's flat
// print file (every panel laid out flat, as the maker renders it). The board
// uploads both on the item's form; the page offers 3D only with both.

const (
	maxKitModel     = 16 << 20 // a jersey is about 1.3 MB
	kitPrintSide    = 2048     // the print file becomes this square: sharp, and fits every phone's graphics
	kitPrintQuality = 90
)

var errKitModel = errors.New("not a glTF binary (.glb) model")

// saveKitModel stores the .glb uploaded in field and returns its address,
// or "" if no file was chosen. It checks the file is a glTF 2.0 binary whose
// length matches its header, nothing else.
func (a *App) saveKitModel(r *http.Request, field string) (string, error) {
	hdr := formFile(r, field)
	if hdr == nil {
		return "", nil
	}
	b, err := readUpload(hdr, maxKitModel)
	if err != nil || b == nil {
		return "", err
	}
	if len(b) < 20 || string(b[:4]) != "glTF" || binary.LittleEndian.Uint32(b[4:8]) != 2 ||
		int(binary.LittleEndian.Uint32(b[8:12])) != len(b) || string(b[16:20]) != "JSON" {
		return "", errKitModel
	}
	return a.saveMedia(b, ".glb")
}

// saveKitPrint stores the print file uploaded in field as a kitPrintSide
// square JPG and returns its address, or "" if no file was chosen. The model
// maps the whole picture onto itself, so a picture that isn't square is
// stretched, not cropped; see-through parts become white.
func (a *App) saveKitPrint(r *http.Request, field string) (string, error) {
	hdr := formFile(r, field)
	if hdr == nil {
		return "", nil
	}
	b, err := readUpload(hdr, maxPhoto)
	if err != nil || b == nil {
		return "", err
	}
	if t := http.DetectContentType(b); t != "image/png" && t != "image/jpeg" {
		return "", errors.New("not a PNG or JPG")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width*cfg.Height > photoMaxPixels {
		return "", errors.New("can't read the picture")
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, kitPrintSquare(src, kitPrintSide), &jpeg.Options{Quality: kitPrintQuality}); err != nil {
		return "", err
	}
	return a.saveMedia(out.Bytes(), ".jpg")
}

// kitPrintSquare returns src on white, shrunk or stretched to side × side.
// Shrinking averages the pixels each new one covers (downscale); a side
// that has to grow takes the nearest pixel.
func kitPrintSquare(src image.Image, side int) *image.RGBA {
	// Shrink the long side to side first, then even out the short one.
	img := downscale(src, side)
	for i := 0; i < len(img.Pix); i += 4 { // RGBA is premultiplied: white shows through by what's missing
		p := img.Pix[i : i+4]
		p[0], p[1], p[2], p[3] = p[0]+255-p[3], p[1]+255-p[3], p[2]+255-p[3], 255
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if w == side && h == side {
		return img
	}
	dst := image.NewRGBA(image.Rect(0, 0, side, side))
	for y := range side {
		sy := y * h / side
		for x := range side {
			sx := x * w / side
			copy(dst.Pix[y*dst.Stride+x*4:y*dst.Stride+x*4+4], img.Pix[sy*img.Stride+sx*4:])
		}
	}
	return dst
}

// formFile is the first file chosen in a multipart form field, or nil.
func formFile(r *http.Request, field string) *multipart.FileHeader {
	if r.MultipartForm == nil || len(r.MultipartForm.File[field]) == 0 || r.MultipartForm.File[field][0].Size == 0 {
		return nil
	}
	return r.MultipartForm.File[field][0]
}

// readUpload reads an uploaded file of at most limit bytes.
func readUpload(hdr *multipart.FileHeader, limit int64) ([]byte, error) {
	f, err := hdr.Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = errors.New("too big")
	}
	return b, err
}

// saveMedia writes b to the media folder under a new random name.
func (a *App) saveMedia(b []byte, ext string) (string, error) {
	if err := os.MkdirAll(a.mediaDir(), 0o755); err != nil {
		return "", err
	}
	name := randHex(8) + ext
	if err := os.WriteFile(filepath.Join(a.mediaDir(), name), b, 0o644); err != nil {
		return "", err
	}
	return "/media/" + name, nil
}
