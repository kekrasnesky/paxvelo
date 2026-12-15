package main

import (
	"fmt"
	"html/template"
)

// icons are the button icons, from Lucide (lucide.dev, ISC license): line
// drawings on a 24px grid, colored by the text around them.
var icons = map[string]string{
	"grid":        `<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>`,
	"save":        `<path d="M15.2 3a2 2 0 0 1 1.4.6l3.8 3.8a2 2 0 0 1 .6 1.4V19a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z"/><path d="M17 21v-7a1 1 0 0 0-1-1H8a1 1 0 0 0-1 1v7"/><path d="M7 3v4a1 1 0 0 0 1 1h7"/>`,
	"settings":    `<path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/><circle cx="12" cy="12" r="3"/>`,
	"trash":       `<path d="M3 6h18"/><path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6"/><path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"/>`,
	"calendar":    `<path d="M8 2v4"/><path d="M16 2v4"/><rect width="18" height="18" x="3" y="4" rx="2"/><path d="M3 10h18"/><path d="M12 14v4"/><path d="M10 16h4"/>`,
	"share":       `<path d="M4 12v8a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-8"/><path d="m16 6-4-4-4 4"/><path d="M12 2v13"/>`,
	"crop":        `<path d="M6 2v14a2 2 0 0 0 2 2h14"/><path d="M18 22V8a2 2 0 0 0-2-2H2"/>`,
	"plus":        `<path d="M5 12h14"/><path d="M12 5v14"/>`,
	"check":       `<path d="M20 6 9 17l-5-5"/>`,
	"heart":       `<path d="M12 21 3.8 12.8A5.7 5.7 0 0 1 12 4.9a5.7 5.7 0 0 1 8.2 7.9Z"/>`,
	"cloud":       `<path d="M12 2v2"/><path d="m4.93 4.93 1.41 1.41"/><path d="M20 12h2"/><path d="m19.07 4.93-1.41 1.41"/><path d="M15.947 12.65a4 4 0 0 0-5.925-4.128"/><path d="M13 22H7a5 5 0 1 1 4.9-6H13a3 3 0 0 1 0 6Z"/>`,
	"qr":          `<rect width="5" height="5" x="3" y="3" rx="1"/><rect width="5" height="5" x="16" y="3" rx="1"/><rect width="5" height="5" x="3" y="16" rx="1"/><path d="M21 16h-3a2 2 0 0 0-2 2v3"/><path d="M21 21v.01"/><path d="M12 7v3a2 2 0 0 1-2 2H7"/><path d="M3 12h.01"/><path d="M12 3h.01"/><path d="M12 16v.01"/><path d="M16 12h1"/><path d="M21 12v.01"/><path d="M12 21v-1"/>`,
	"bell":        `<path d="M10.268 21a2 2 0 0 0 3.464 0"/><path d="M3.262 15.326A1 1 0 0 0 4 17h16a1 1 0 0 0 .74-1.673C19.41 13.956 18 12.499 18 8A6 6 0 0 0 6 8c0 4.499-1.411 5.956-2.738 7.326"/>`,
	"send":        `<path d="M14.5 21.7a.5.5 0 0 0 .9 0L22 2.5a.5.5 0 0 0-.6-.6L2.3 8.6a.5.5 0 0 0 0 .9l7.9 3.2a2 2 0 0 1 1.1 1.1z"/><path d="m21.9 2.1-10.9 10.9"/>`,
	"mail":        `<rect x="2" y="4" width="20" height="16" rx="2"/><path d="m22 7-8.97 5.7a1.94 1.94 0 0 1-2.06 0L2 7"/>`,
	"eye":         `<path d="M2.06 12.35a1 1 0 0 1 0-.7 10.75 10.75 0 0 1 19.88 0 1 1 0 0 1 0 .7 10.75 10.75 0 0 1-19.88 0"/><circle cx="12" cy="12" r="3"/>`,
	"eye-off":     `<path d="M10.73 5.08A10.43 10.43 0 0 1 12 5c7 0 10 7 10 7a13.16 13.16 0 0 1-1.67 2.68"/><path d="M6.61 6.61A13.53 13.53 0 0 0 2 12s3 7 10 7a9.74 9.74 0 0 0 5.39-1.61"/><path d="M14.12 14.12a3 3 0 1 1-4.24-4.24"/><path d="m2 2 20 20"/>`,
	"globe":       `<circle cx="12" cy="12" r="10"/><path d="M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20"/><path d="M2 12h20"/>`,
	"upload":      `<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m17 8-5-5-5 5"/><path d="M12 3v12"/>`,
	"undo":        `<path d="M3 7v6h6"/><path d="M21 17a9 9 0 0 0-9-9 9 9 0 0 0-6 2.3L3 13"/>`,
	"logout":      `<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><path d="m16 17 5-5-5-5"/><path d="M21 12H9"/>`,
	"login":       `<path d="M15 3h4a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2h-4"/><path d="m10 17 5-5-5-5"/><path d="M15 12H3"/>`,
	"search":      `<circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/>`,
	"copy":        `<rect x="8" y="8" width="14" height="14" rx="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>`,
	"ban":         `<circle cx="12" cy="12" r="10"/><path d="m4.9 4.9 14.2 14.2"/>`,
	"pause":       `<rect x="14" y="4" width="4" height="16" rx="1"/><rect x="6" y="4" width="4" height="16" rx="1"/>`,
	"play":        `<path d="M6 3l14 9-14 9z"/>`,
	"star":        `<path d="M11.5 2.3a.5.5 0 0 1 1 0l2.3 4.7a2 2 0 0 0 1.5 1.1l5.2.8a.5.5 0 0 1 .3.9l-3.8 3.7a2 2 0 0 0-.6 1.8l.9 5.2a.5.5 0 0 1-.8.5l-4.6-2.5a2 2 0 0 0-1.9 0l-4.6 2.5a.5.5 0 0 1-.8-.5l.9-5.2a2 2 0 0 0-.6-1.8L1.5 9.8a.5.5 0 0 1 .3-.9l5.2-.8a2 2 0 0 0 1.5-1.1z"/>`,
	"receipt":     `<path d="M4 2v20l2-1 2 1 2-1 2 1 2-1 2 1 2-1 2 1V2l-2 1-2-1-2 1-2-1-2 1-2-1-2 1Z"/><path d="M16 8h-6a2 2 0 1 0 0 4h4a2 2 0 1 1 0 4H8"/><path d="M12 17.5v-11"/>`,
	"printer":     `<path d="M6 18H4a2 2 0 0 1-2-2v-5a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2v5a2 2 0 0 1-2 2h-2"/><path d="M6 9V3a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v6"/><rect x="6" y="14" width="12" height="8" rx="1"/>`,
	"download":    `<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m7 10 5 5 5-5"/><path d="M12 15V3"/>`,
	"up":          `<path d="m18 15-6-6-6 6"/>`,
	"down":        `<path d="m6 9 6 6 6-6"/>`,
	"camera":      `<path d="M14.5 4h-5L7 7H4a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V9a2 2 0 0 0-2-2h-3l-2.5-3z"/><circle cx="12" cy="13" r="3"/>`,
	"x":           `<path d="M18 6 6 18"/><path d="m6 6 12 12"/>`,
	"pencil":      `<path d="M21.17 6.81a1 1 0 0 0-3.99-3.99L3.84 16.17a2 2 0 0 0-.5.83l-1.32 4.35a.5.5 0 0 0 .62.62l4.35-1.32a2 2 0 0 0 .83-.5z"/><path d="m15 5 4 4"/>`,
	"users":       `<path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M22 21v-2a4 4 0 0 0-3-3.87"/><path d="M16 3.13a4 4 0 0 1 0 7.75"/>`,
	"bike":        `<circle cx="18.5" cy="17.5" r="3.5"/><circle cx="5.5" cy="17.5" r="3.5"/><circle cx="15" cy="5" r="1"/><path d="M12 17.5V14l-3-3 4-3 2 3h2"/>`,
	"shield":      `<path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/><path d="m9 12 2 2 4-4"/>`,
	"clipboard":   `<rect width="8" height="4" x="8" y="2" rx="1"/><path d="M16 4h2a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h2"/><path d="m9 14 2 2 4-4"/>`,
	"newspaper":   `<path d="M4 22h16a2 2 0 0 0 2-2V4a2 2 0 0 0-2-2H8a2 2 0 0 0-2 2v16a2 2 0 0 1-2 2Zm0 0a2 2 0 0 1-2-2v-9c0-1.1.9-2 2-2h2"/><path d="M18 14h-8"/><path d="M15 18h-5"/><path d="M10 6h8v4h-8V6Z"/>`,
	"megaphone":   `<path d="m3 11 18-5v12L3 14v-3z"/><path d="M11.6 16.8a3 3 0 1 1-5.8-1.6"/>`,
	"wallet":      `<path d="M19 7V4a1 1 0 0 0-1-1H5a2 2 0 0 0 0 4h15a1 1 0 0 1 1 1v4h-3a2 2 0 0 0 0 4h3a1 1 0 0 0 1-1v-2a1 1 0 0 0-1-1"/><path d="M3 5v14a2 2 0 0 0 2 2h15a1 1 0 0 0 1-1v-4"/>`,
	"image":       `<rect width="18" height="18" x="3" y="3" rx="2"/><circle cx="9" cy="9" r="2"/><path d="m21 15-3.1-3.1a2 2 0 0 0-2.8 0L6 21"/>`,
	"images":      `<path d="M18 22H4a2 2 0 0 1-2-2V6"/><path d="m22 13-1.3-1.3a2.4 2.4 0 0 0-3.4 0L11 18"/><circle cx="12" cy="8" r="2"/><rect width="16" height="16" x="6" y="2" rx="2"/>`,
	"file":        `<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="M16 13H8"/><path d="M16 17H8"/><path d="M10 9H8"/>`,
	"chart":       `<path d="M3 3v16a2 2 0 0 0 2 2h16"/><path d="M18 17V9"/><path d="M13 17V5"/><path d="M8 17v-3"/>`,
	"pin":         `<path d="M20 10c0 5-5.5 10.2-7.4 11.8a1 1 0 0 1-1.2 0C9.5 20.2 4 15 4 10a8 8 0 0 1 16 0"/><circle cx="12" cy="10" r="3"/>`,
	"home":        `<path d="M15 21v-8a1 1 0 0 0-1-1h-4a1 1 0 0 0-1 1v8"/><path d="M3 10a2 2 0 0 1 .7-1.5l7-6a2 2 0 0 1 2.6 0l7 6A2 2 0 0 1 21 10v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`,
	"external":    `<path d="M15 3h6v6"/><path d="M10 14 21 3"/><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/>`,
	"chevron":     `<path d="m9 18 6-6-6-6"/>`,
	"alert":       `<path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"/><path d="M12 9v4"/><path d="M12 17h.01"/>`,
	"zap":         `<path d="M4 14a1 1 0 0 1-.78-1.63l9.9-10.2a.5.5 0 0 1 .86.46l-1.92 6.02A1 1 0 0 0 13 10h7a1 1 0 0 1 .78 1.63l-9.9 10.2a.5.5 0 0 1-.86-.46l1.92-6.02A1 1 0 0 0 11 14z"/>`,
	"thermometer": `<path d="M14 4v10.54a4 4 0 1 1-4 0V4a2 2 0 0 1 4 0Z"/>`,
	// Our own bikes for ride types (bikes.go): big wheels, a flat-ended
	// geometric frame with square corners, the wheels cut where a tube
	// crosses them. Road has drop bars; gravel the same over stones; MTB a
	// flat bar, low top tube and seat stays, knobby tyres, over rough ground.
	"bike-road":   `<g stroke-width="1.3" stroke-linecap="butt" stroke-linejoin="miter"><mask id="bk-road"><rect x="-1" y="-1" width="26" height="26" fill="#fff"/><path d="M5 14.5 8.1 7.3H15.7L12.2 14.5ZM6.4 4.3 12.2 14.5M14.65 5.15 19 14.5M4.4 4.3H9M14.2 5.15H16.9A1.1 1.1 0 0 1 16.9 7.35H16.3" fill="none" stroke="#000" stroke-width="3.3"/></mask><g mask="url(#bk-road)"><circle cx="5" cy="14.5" r="4.25"/><circle cx="19" cy="14.5" r="4.25"/></g><path d="M5 14.5 8.1 7.3H15.7L12.2 14.5ZM6.4 4.3 12.2 14.5M14.65 5.15 19 14.5M4.4 4.3H9M14.2 5.15H16.9A1.1 1.1 0 0 1 16.9 7.35H16.3"/></g>`,
	"bike-gravel": `<g stroke-width="1.3" stroke-linecap="butt" stroke-linejoin="miter"><mask id="bk-gravel"><rect x="-1" y="-1" width="26" height="26" fill="#fff"/><path d="M5 14.5 8.1 7.3H15.7L12.2 14.5ZM6.4 4.3 12.2 14.5M14.65 5.15 19 14.5M4.4 4.3H9M14.2 5.15H16.9A1.1 1.1 0 0 1 16.9 7.35H16.3" fill="none" stroke="#000" stroke-width="3.3"/></mask><g mask="url(#bk-gravel)"><circle cx="5" cy="14.5" r="4.25"/><circle cx="19" cy="14.5" r="4.25"/></g><path d="M5 14.5 8.1 7.3H15.7L12.2 14.5ZM6.4 4.3 12.2 14.5M14.65 5.15 19 14.5M4.4 4.3H9M14.2 5.15H16.9A1.1 1.1 0 0 1 16.9 7.35H16.3"/><path d="M1.5 21.6h1.5M6 21.6h1.5M10.5 21.6h1.5M15 21.6h1.5M19.5 21.6h1.5"/></g>`,
	"bike-mtb":    `<g stroke-width="1.3" stroke-linecap="butt" stroke-linejoin="miter"><mask id="bk-mtb"><rect x="-1" y="-1" width="26" height="26" fill="#fff"/><path d="M8.6 9 5 14.5H12.2L15.65 6.9 9.13 9.8M6.2 5.3 12.2 14.5M14.9 5.2 19 14.5M4.2 5.3H8.8M13.6 5.2H17.6" fill="none" stroke="#000" stroke-width="3.3"/></mask><g mask="url(#bk-mtb)"><circle cx="5" cy="14.5" r="3.8"/><circle cx="19" cy="14.5" r="3.8"/><g stroke-width=".75" stroke-dasharray=".6 .5"><circle cx="5" cy="14.5" r="4.45"/><circle cx="19" cy="14.5" r="4.45"/></g></g><path d="M8.6 9 5 14.5H12.2L15.65 6.9 9.13 9.8M6.2 5.3 12.2 14.5M14.9 5.2 19 14.5M4.2 5.3H8.8M13.6 5.2H17.6"/><path d="M.5 22.8 4 20.8 7.5 22.4 11.5 20.4 15.5 22.2 19 20.8 23.5 22.8"/></g>`,
	"bag":         `<path d="M16 10a4 4 0 0 1-8 0"/><path d="M3.1 6.03h17.8"/><path d="M3.4 5.5 6 2h12l2.6 3.5a2 2 0 0 1 .4 1.2V20a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6.7a2 2 0 0 1 .4-1.2z"/>`,
	"lock":        `<rect width="18" height="11" x="3" y="11" rx="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/>`,
	"shirt":       `<path d="M20.38 3.46 16 2a4 4 0 0 1-8 0L3.62 3.46a2 2 0 0 0-1.34 2.23l.58 3.47a1 1 0 0 0 .99.84H6v10c0 1.1.9 2 2 2h8a2 2 0 0 0 2-2V10h2.15a1 1 0 0 0 .99-.84l.58-3.47a2 2 0 0 0-1.34-2.23z"/>`,
	"message":     `<path d="M7.9 20A9 9 0 1 0 4 16.1L2 22Z"/>`,
	"drop":        `<path d="M12 22a7 7 0 0 0 7-7c0-2-1-3.9-3-5.5s-3.5-4-4-6.5c-.5 2.5-2 4.9-4 6.5C6 11.1 5 13 5 15a7 7 0 0 0 7 7z"/>`,
	"wind":        `<path d="M12.8 19.6A2 2 0 1 0 14 16H2"/><path d="M17.5 8a2.5 2.5 0 1 1 2 4H2"/><path d="M9.8 4.4A2 2 0 1 1 11 8H2"/>`,
}

// icon is the {{icon "save"}} template function. An unknown name stops the
// page from rendering, so a typo shows up in the tests.
func icon(name string) (template.HTML, error) {
	p, ok := icons[name]
	if !ok {
		return "", fmt.Errorf("no icon called %q", name)
	}
	return template.HTML(`<svg class="ic" viewBox="0 0 24 24" aria-hidden="true">` + p + `</svg>`), nil
}

// crown is the {{crown}} template function: the small gold crown that marks
// an admin, in the logo's yellow-to-orange.
func crown() template.HTML {
	return template.HTML(`<svg class="crown" viewBox="0 0 24 24" aria-hidden="true">` +
		`<defs><linearGradient id="pv-gold" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#ffe45c"/><stop offset="1" stop-color="#ff9500"/></linearGradient></defs>` +
		`<path d="M3.5 7.5 8 11l4-6.5 4 6.5 4.5-3.5L19 18H5z" fill="url(#pv-gold)" stroke="#c46a00" stroke-width="1.3" stroke-linejoin="round"/>` +
		`<path d="M5 20.5h14" stroke="#c46a00" stroke-width="1.6" stroke-linecap="round"/></svg>`)
}
