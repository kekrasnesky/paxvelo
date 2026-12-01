package main

import (
	"fmt"
	"html/template"
	"math"
	"strings"
)

// The route's shape on ride cards: the line Strava sends with every route
// (map.summary_polyline, kept as Route.Line), drawn as a small outline with
// no map under it, so riders know a regular loop by its shape.

// decodePolyline reads Strava's (Google's) encoded polyline into lat/lng
// points. A broken string gives the points read so far.
func decodePolyline(s string) [][2]float64 {
	var pts [][2]float64
	lat, lng := 0, 0
	for i := 0; i < len(s); {
		var d [2]int
		for k := range d {
			shift, result := 0, 0
			for {
				if i >= len(s) {
					return pts
				}
				b := int(s[i]) - 63
				i++
				result |= (b & 0x1f) << shift
				shift += 5
				if b < 0x20 {
					break
				}
			}
			if result&1 != 0 {
				d[k] = ^(result >> 1)
			} else {
				d[k] = result >> 1
			}
		}
		lat += d[0]
		lng += d[1]
		pts = append(pts, [2]float64{float64(lat) / 1e5, float64(lng) / 1e5})
	}
	return pts
}

// encodePolyline is decodePolyline backwards, for the demo club and tests.
func encodePolyline(pts [][2]float64) string {
	var b strings.Builder
	plat, plng := 0, 0
	put := func(v int) {
		u := v << 1
		if v < 0 {
			u = ^u
		}
		for u >= 0x20 {
			b.WriteByte(byte((0x20 | (u & 0x1f)) + 63))
			u >>= 5
		}
		b.WriteByte(byte(u + 63))
	}
	for _, p := range pts {
		lat, lng := int(math.Round(p[0]*1e5)), int(math.Round(p[1]*1e5))
		put(lat - plat)
		put(lng - plng)
		plat, plng = lat, lng
	}
	return b.String()
}

// shapeBox is the drawing's size; shapePad keeps the line and its start dot
// off the edges.
const (
	shapeBox = 64.0
	shapePad = 7.0
)

// shapePath fits a route's line into the box, north up and keeping its
// proportions, and returns the SVG path and where the start dot goes. Points
// too close to the last one kept are left out, so a long route stays short.
func shapePath(line string) (path string, sx, sy float64, ok bool) {
	pts := decodePolyline(line)
	if len(pts) < 2 {
		return "", 0, 0, false
	}
	minLat, maxLat, minLng, maxLng := pts[0][0], pts[0][0], pts[0][1], pts[0][1]
	for _, p := range pts {
		minLat, maxLat = math.Min(minLat, p[0]), math.Max(maxLat, p[0])
		minLng, maxLng = math.Min(minLng, p[1]), math.Max(maxLng, p[1])
	}
	k := math.Cos((minLat + maxLat) / 2 * math.Pi / 180) // a degree east is shorter than a degree north
	w, h := (maxLng-minLng)*k, maxLat-minLat
	if w <= 0 && h <= 0 {
		return "", 0, 0, false
	}
	scale := (shapeBox - 2*shapePad) / math.Max(w, h)
	ox := (shapeBox - w*scale) / 2
	oy := (shapeBox - h*scale) / 2
	xy := func(p [2]float64) (float64, float64) {
		return ox + (p[1]-minLng)*k*scale, oy + (maxLat-p[0])*scale
	}
	var b strings.Builder
	lx, ly := xy(pts[0])
	fmt.Fprintf(&b, "M%.1f %.1f", lx, ly)
	for i, p := range pts[1:] {
		x, y := xy(p)
		if i < len(pts)-2 && math.Hypot(x-lx, y-ly) < 0.8 {
			continue
		}
		fmt.Fprintf(&b, "L%.1f %.1f", x, y)
		lx, ly = x, y
	}
	sx, sy = xy(pts[0])
	return b.String(), sx, sy, true
}

// Shape is the route drawn small for ride cards, or "" when there's no line
// to draw (not read yet, private, or Strava sent none).
func (r *Route) Shape() template.HTML {
	if !r.Shown() || r.Line == "" {
		return ""
	}
	path, sx, sy, ok := shapePath(r.Line)
	if !ok {
		return ""
	}
	return template.HTML(fmt.Sprintf(`<svg class="rc-shape" viewBox="0 0 64 64" aria-hidden="true"><path d="%s"/><circle cx="%.1f" cy="%.1f" r="3.4"/></svg>`, path, sx, sy))
}
