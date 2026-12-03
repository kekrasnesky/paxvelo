package main

import (
	"bytes"
	"fmt"
	"html"
	"image"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// Right-sized photos on the content pages (home photos, photo rows, the top
// photo (sizes="100vw" in home.html), Instagram covers). An uploaded photo is often 1400px wide where the
// page shows it at 300: the site keeps smaller copies beside it (the
// gallery's, named the same way: abc.jpg → abc-480.jpg, abc-960.jpg,
// abc-1440.jpg) and lists them in a srcset, so each browser picks the one
// that fits the photo's width on its screen times the screen's scaling. The
// original stays and is in the list, so nothing ever shows softer than
// before.
//
// A spot on a page says how wide its photo shows with sizes="…" (the widths
// below are never smaller than the layout's, so a browser never picks a copy
// too small); renderContent then adds the srcset, making missing copies
// first. Copies are a cache of the original: delete them and they come back.
// They're JPEG, which Go writes itself (copyQuality); WebP files (Go can't
// read them) and photos with see-through parts keep the one file.

// photoSizesLone is a photo on its own line in a page: up to the page's width.
const photoSizesLone = "(min-width:1100px) 1100px, 100vw"

// photoSizesInsta is an Instagram cover: a tile up to 340px, larger only in
// the home band's column on a very wide screen.
const photoSizesInsta = "(min-width:1100px) 25vw, 340px"

// photoRowSizes is a photo in a row of n (a page's photo row, or the home
// photos when strip): most of a phone's width while it swipes, then a share
// of the row. The home photos show three at a time past 3, four on
// computers.
func photoRowSizes(n int, strip bool) string {
	if strip && n > 3 {
		return "(min-width:1100px) 25vw, (min-width:700px) 34vw, 85vw"
	}
	if n < 1 {
		n = 1
	}
	return fmt.Sprintf("(min-width:700px) %dvw, 85vw", (100+n-1)/n)
}

// withSizes gives every photo in h (a page's photos, as inline draws them)
// the sizes it shows at.
func withSizes(h, sizes string) string {
	return strings.ReplaceAll(h, ` loading="lazy"`, ` sizes="`+sizes+`" loading="lazy"`)
}

// scaleSizes multiplies each width in a sizes list by a framing's zoom: a
// photo zoomed 1.5 times shows only part of itself, so it needs that many
// more pixels to stay as sharp.
func scaleSizes(sizes string, z float64) string {
	parts := strings.Split(sizes, ",")
	for i, p := range parts {
		p = strings.TrimSpace(p)
		j := strings.LastIndex(p, " ") + 1
		parts[i] = p[:j] + "calc(" + p[j:] + " * " + strconv.FormatFloat(z, 'f', -1, 64) + ")"
	}
	return strings.Join(parts, ", ")
}

// photoCopies remembers each original's width, read once (the folders are
// write-once, so a name always means the same photo); 0 = gets no copies.
type photoCopies struct {
	mu    sync.Mutex
	width map[string]int
}

// copiesFile is where a page photo's file is on disk: uploads and Instagram
// covers that Go can read. "" for anything else.
func (s *Site) copiesFile(src string) string {
	var dir, name string
	switch {
	case strings.HasPrefix(src, "/media/"):
		dir, name = "media", strings.TrimPrefix(src, "/media/")
	case strings.HasPrefix(src, "/instagram/"):
		dir, name = "instagram", strings.TrimPrefix(src, "/instagram/")
	default:
		return ""
	}
	if name == "" || strings.ContainsAny(name, `/\?#`) || strings.Contains(name, "..") {
		return ""
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png":
		return filepath.Join(s.cfg.DataDir, dir, name)
	}
	return ""
}

// srcsetFor is the srcset for a page photo, making its copies when they're
// missing; "" when it gets none (too small, can't be read, see-through).
func (s *Site) srcsetFor(src string) string {
	path := s.copiesFile(src)
	if path == "" {
		return ""
	}
	s.copies.mu.Lock()
	defer s.copies.mu.Unlock()
	if s.copies.width == nil {
		s.copies.width = map[string]int{}
	}
	w, known := s.copies.width[src]
	if !known {
		f, err := os.Open(path)
		if err != nil {
			return "" // not there (yet): ask again next time
		}
		cfg, _, err := image.DecodeConfig(f)
		f.Close()
		if err == nil {
			w = cfg.Width
		}
		s.copies.width[src] = w
	}
	if w <= galleryWidths[0] {
		return ""
	}
	var parts []string
	made := false
	for _, cw := range galleryWidths {
		if cw >= w {
			continue
		}
		c := copySrc(src, cw)
		if _, err := os.Stat(filepath.Join(filepath.Dir(path), filepath.Base(c))); err != nil {
			if made || !writeCopies(path, src) {
				s.copies.width[src] = 0
				return ""
			}
			made = true
		}
		parts = append(parts, fmt.Sprintf("%s %dw", c, cw))
	}
	return strings.Join(append(parts, fmt.Sprintf("%s %dw", src, w)), ", ")
}

// writeCopies makes the smaller copies of the photo at path, beside it.
func writeCopies(path, src string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	copies, _, _ := smallerCopies(b)
	if len(copies) == 0 {
		return false
	}
	for cw, c := range copies {
		if err := os.WriteFile(filepath.Join(filepath.Dir(path), filepath.Base(copySrc(src, cw))), c, 0o644); err != nil {
			log.Printf("photo copy of %s: %v", src, err)
			return false
		}
	}
	return true
}

var (
	imgTagRE   = regexp.MustCompile(`<img\s[^>]*>`)
	imgSrcRE   = regexp.MustCompile(`\ssrc="([^"]*)"`)
	imgScaleRE = regexp.MustCompile(`transform:\s*scale\(([0-9.]+)\)`)
	imgSizesRE = regexp.MustCompile(`\ssizes="([^"]*)"`)
)

// addSrcsets lists the smaller copies on a page's photos that say their
// sizes and have no srcset yet.
func (s *Site) addSrcsets(b []byte) []byte {
	if !bytes.Contains(b, []byte(` sizes="`)) {
		return b
	}
	return imgTagRE.ReplaceAllFunc(b, func(tag []byte) []byte {
		t := string(tag)
		sm, src := imgSizesRE.FindStringSubmatchIndex(t), imgSrcRE.FindStringSubmatchIndex(t)
		if sm == nil || src == nil || strings.Contains(t, " srcset=") {
			return tag
		}
		set := s.srcsetFor(html.UnescapeString(t[src[2]:src[3]]))
		if set == "" {
			return tag
		}
		sizes := t[sm[2]:sm[3]]
		if m := imgScaleRE.FindStringSubmatch(t); m != nil {
			if z, err := strconv.ParseFloat(m[1], 64); err == nil && z > 1 {
				sizes = scaleSizes(html.UnescapeString(sizes), z)
			}
		}
		t = t[:sm[0]] + ` sizes="` + html.EscapeString(sizes) + `"` + t[sm[1]:]
		src = imgSrcRE.FindStringSubmatchIndex(t)
		return []byte(t[:src[1]] + ` srcset="` + html.EscapeString(set) + `"` + t[src[1]:])
	})
}
