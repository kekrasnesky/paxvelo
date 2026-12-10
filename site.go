package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The public pages come from content/*.md (see content.go). Their file names
// match the old Squarespace addresses so existing links keep working.

type navLink struct{ Path, Label string }

// menuLast is the order from which a content page goes after the site's own
// pages at the end of the Info menu, like Contact Us.
const menuLast = 10

const siteDescription = "Southern Maryland’s Premier Cycling Club"

// siteName is the club's name in page titles and link previews.
const siteName = "PaxVelo"

type Page struct {
	Path     string
	html, gz []byte
	etag     string
}

type Site struct {
	cfg         Config
	loaners     func() bool                      // whether any loaner bike is available (loaners.go); nil = yes
	pinLink     func(place string) string        // a start place's map pin link (startpin.go)
	content     fs.FS                            // the content folder
	pageTpl     map[string]*template.Template    // "home" and "page"
	pagePaths   []string                         // every content page's address at startup (pages added in the admin are found by serveAny)
	pageList    atomic.Pointer[[]*contentPage]   // the content pages as last rendered, for the admin's Pages tab
	pages       atomic.Pointer[map[string]*Page] // content pages, rebuilt when the Instagram posts change
	contentMu   sync.Mutex
	dynamic     map[string]*template.Template
	email       *template.Template
	admin       *template.Template
	static      fs.FS
	photos      fs.FS
	infoLinks   atomic.Pointer[[]navLink]   // the Info menu, rebuilt with the pages
	instaFeed   atomic.Pointer[[]InstaPost] // the club's latest Instagram posts, for newsletters
	md          *mdRenderer
	newsMu      sync.RWMutex
	newsRefresh sync.Mutex
	news        map[string]*Page // the newsletter, rendered when it changes
	newsVersion uint64           // the club data's version when news was rendered
	newsDay     time.Time        // and the day, since rides move into the past
	css         template.CSS
	js          template.JS
	photoJS     template.JS // photos.js, for the admin pages
	adminCSS    template.CSS
	version     string
	sw          string // the service worker, /sw.js (app.go)
	notFound404 []byte
	csp         string // the public pages' Content-Security-Policy (csp.go)
	waiver      waiverText
	copies      photoCopies // right-sized copies of page photos (photosizes.go)
}

// view is what every public template receives.
type view struct {
	Title, Desc, Path, SiteURL, V string
	Image                         string // the photo shown when the page is shared, when not the club's
	CSS                           template.CSS
	JS                            template.JS
	LD                            template.JS // structured data for search engines (seo.go)
	Club                          clubInfo
	Data                          any
	Hero                          HeroPhoto      // the home page's top photo (hero.go)
	HeroVideo                     *heroVideoView // the video that plays over it (herovideo.go)
	NextRide                      *RideOcc       // the home page's ride later today, in the corner of the top photo on computers
}

// clubInfo holds the settings pages show: dues and outside links.
type clubInfo struct {
	DuesIndividual, DuesFamily   int
	KitURL, StravaURL, DonateURL string
}

func init() {
	mime.AddExtensionType(".woff2", "font/woff2")
	mime.AddExtensionType(".webp", "image/webp")
	mime.AddExtensionType(".mp4", "video/mp4")
}

func newSite(cfg Config) (*Site, error) {
	s := &Site{cfg: cfg, dynamic: map[string]*template.Template{}}
	if cfg.Location != nil {
		clubTZ = cfg.Location // join days and dues expiry are the club's calendar days (dues.go)
	}
	s.instaFeed.Store(new([]InstaPost))
	static, err := fs.Sub(webFS, "web/static")
	if err != nil {
		return nil, err
	}
	s.static = static
	content, err := fs.Sub(contentFS, "content")
	if err != nil {
		return nil, err
	}
	if s.photos, err = fs.Sub(content, "photos"); err != nil {
		return nil, err
	}

	// Asset version: changes whenever any static file or photo changes, so browsers
	// can cache fonts and images forever and still pick up new versions instantly.
	h := sha256.New()
	for _, dir := range []fs.FS{static, s.photos} {
		err = fs.WalkDir(dir, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := fs.ReadFile(dir, p)
			h.Write([]byte(p))
			h.Write(b)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	s.version = hex.EncodeToString(h.Sum(nil))[:10]

	read := func(name string) (string, error) {
		b, err := fs.ReadFile(static, name)
		return strings.ReplaceAll(string(b), "__V__", s.version), err
	}
	tokens, err := read("tokens.css") // colours, corners, shadows: one copy for site.css and admin.css
	if err != nil {
		return nil, err
	}
	css, err := read("site.css")
	if err != nil {
		return nil, err
	}
	js, err := read("site.js")
	if err != nil {
		return nil, err
	}
	photoJS, err := read("photos.js") // shrinking photos before upload, for the public pages and the admin
	if err != nil {
		return nil, err
	}
	startsJS, err := read("ridestarts.js") // starting values on the Add a ride forms (ridestarts.go)
	if err != nil {
		return nil, err
	}
	photoJS += "\n" + startsJS
	js = photoJS + "\n" + js
	s.photoJS = template.JS(photoJS)
	adminCSS, err := read("admin.css")
	if err != nil {
		return nil, err
	}
	s.css, s.js, s.adminCSS = template.CSS(tokens+css), template.JS(js), template.CSS(tokens+adminCSS)
	if s.sw, err = read("sw.js"); err != nil {
		return nil, err
	}
	if s.waiver, err = loadWaiver(); err != nil {
		return nil, err
	}

	funcs := template.FuncMap{
		"infoLinks": func() []navLink { return *s.infoLinks.Load() },
		"isInfo":    s.isInfo,
		"date":      func(t time.Time) string { return t.In(cfg.Location).Format("Jan 2, 2006") },
		"datetime":  func(t time.Time) string { return t.In(cfg.Location).Format("Jan 2, 2006, 3:04 PM") },
		// stamp is an exact time, to the second, with the time zone: Mon, Nov 2, 2026, 7:04:12 PM EST
		"stamp": func(t time.Time) template.HTML {
			l := t.In(cfg.Location)
			return template.HTML(`<time datetime="` + l.Format(time.RFC3339) + `">` + l.Format("Mon, Jan 2, 2006, 3:04:05 PM MST") + `</time>`)
		},
		"clock":           func(t time.Time) string { return t.In(cfg.Location).Format("3:04 PM") },
		"goesAt":          func(t time.Time) string { return t.In(cfg.Location).Format("Mon, Jan 2, 3:04 PM MST") },
		"statusLabel":     statusLabel,
		"progress":        progress,
		"hasPrefix":       strings.HasPrefix,
		"story":           storyFields,
		"photoStory":      photoStory,
		"framer":          framer,
		"focusStyle":      focusStyle,
		"issueSubject":    issueSubject,
		"inc":             func(i int) int { return i + 1 },
		"qr":              func(path, label string) template.HTML { return qrSVG(cfg.SiteURL+path, label) }, // qr.go
		"sub":             func(a, b int) int { return a - b },
		"instagram":       func(posts []string) template.HTML { return instagramRow(posts, *s.instaFeed.Load(), 0) },
		"timeLabel":       timeLabel,
		"join":            strings.Join,
		"paceChoices":     func() []paceChoice { return paceChoices },
		"nextRideChoices": func() []paceChoice { return nextRideChoices },
		"paceOf":          paceOf,
		"levelBoxes":      levelBoxes,
		"bikeChoices":     bikeChoices,
		"bikeTypes":       func() []bikeType { return bikeTypes },
		"eventKinds":      func() []eventKind { return eventKinds },
		"firstLine":       firstLine,
		"rideLevels":      func() []rideLevel { return rideLevels },
		"weekdays":        func() []monthOption { return weekdays },
		"seriesBlank":     func() seriesForm { return seriesForm{} },
		"maxGallery":      func() int { return maxGallery },
		"editBlock":       blockFields,
		"blockKinds":      func() []blockKind { return blockKinds },
		"newBlock":        func(kind string) Block { return Block{ID: "__ID__", Kind: kind} },
		"stripPhoto":      stripPhoto,
		"rideWeeks":       func() int { return rideWeeks },
		"ridesHeading":    func() string { return ridesHeading },
		"shareHeading":    func() string { return shareHeading },
		"shareButton":     func() string { return shareButton },
		"lines":           func(l []string) string { return strings.Join(l, "\n") },
		"external":        func(u string) bool { return strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") },
		"icon":            icon,
		"rideCard":        rideCard,
		"crown":           crown,
		"money":           money,
		"moneyInput":      moneyInput,
		"mdy":             mdy,
		"blankRow":        func() budgetRow { return budgetRow{} },
		"blankKitItem":    func() KitItem { return KitItem{} },
		"surveyBlank":     func() Survey { return Survey{} },
		"surveyCount":     surveyCount,
		"nextKitName":     func() string { return strconv.Itoa(time.Now().In(clubTZ).Year()+1) + " club kit order" },
		"sentBatch":       func(b submittedBatch, albums []Album) sentBatchView { return sentBatchView{Batch: b, Albums: albums} },
		"riderLevels":     func() []choice { return riderLevels },
		"mailPieces":      func(kind string) []autoPiece { return mailPieces[kind] },
		"waiverText":      func() template.HTML { return s.waiver.HTML },
		"guardianText":    func() template.HTML { return s.waiver.Guardian },
		"loanerText":      func() template.HTML { return s.waiver.Loaner },
		"loanersReady":    func() bool { return s.loaners == nil || s.loaners() },
		"pinLink": func(place string) string { // a start place's map pin, as pasted (startpin.go)
			if s.pinLink == nil {
				return ""
			}
			return s.pinLink(place)
		},
	}
	base, err := template.New("").Funcs(funcs).ParseFS(webFS, "web/templates/layout.html", "web/templates/signature.html", "web/templates/rsvp-parts.html")
	if err != nil {
		return nil, err
	}
	parse := func(file string) (*template.Template, error) {
		t, err := base.Clone()
		if err != nil {
			return nil, err
		}
		return t.ParseFS(webFS, "web/templates/"+file)
	}

	// Pieces a page can drop in with a line like {membership-plans}.
	md := &mdRenderer{
		vars: map[string]string{
			"strava": cfg.StravaURL, "kit": cfg.KitURL, "donate": cfg.DonateURL,
			"dues-individual": strconv.Itoa(cfg.DuesIndividual), "dues-family": strconv.Itoa(cfg.DuesFamily),
		},
		widgets: map[string]template.HTML{},
		photos:  s.photos,
		version: s.version,
	}
	widgets, err := base.Clone() // base itself must never run, or it can't be cloned
	if err != nil {
		return nil, err
	}
	for _, w := range []string{"membership-plans", "social-links"} {
		var buf bytes.Buffer
		if err := widgets.ExecuteTemplate(&buf, w, s.view("", "", nil)); err != nil {
			return nil, err
		}
		md.widgets[w] = template.HTML(buf.String())
	}
	for _, c := range levelChoices[1:] { // {level-social} … {level-intermediate-elite}
		md.widgets["level-"+strings.ReplaceAll(c.Value, " ", "-")] = levelWidget(c.Value)
	}
	md.widgets["instagram"] = instagramWidget(nil, nil)
	md.widgets["board"] = boardWidget(nil)
	md.widgets["home-photos"] = homePhotosWidget(defaultHomePhotos())
	md.widgets["upcoming-rides"] = upcomingWidget(nil, "No rides are scheduled yet.")
	s.md, s.content = md, content
	pages, err := loadContent(content, nil, md)
	if err != nil {
		return nil, err
	}
	for _, p := range pages {
		s.pagePaths = append(s.pagePaths, p.Path)
	}
	s.pageTpl = map[string]*template.Template{}
	for _, name := range []string{"home", "page"} {
		if s.pageTpl[name], err = parse(name + ".html"); err != nil {
			return nil, err
		}
	}
	if err := s.renderContent(contentData{}); err != nil {
		return nil, err
	}
	for _, name := range []string{"join", "unsubscribe", "membership", "notfound", "newsletter", "calendar", "subscribe", "offline", "qr", "ride", "ride-new", "share-photos", "gallery", "album", "photo", "minutes", "kit", "ride-waiver", "rsvp", "alerts", "pay", "signin", "myroutes", "survey", "nextride", "comment-stop"} {
		if s.dynamic[name], err = parse(name + ".html"); err != nil {
			return nil, err
		}
	}
	var nf bytes.Buffer
	if err := s.dynamic["notfound"].ExecuteTemplate(&nf, "layout", s.view("", "Page not found — "+siteName, nil)); err != nil {
		return nil, err
	}
	s.notFound404 = nf.Bytes()
	s.csp = publicCSP(scriptHashes(s.notFound404))

	if s.email, err = template.New("").ParseFS(webFS, "web/templates/email.html"); err != nil {
		return nil, err
	}
	if s.admin, err = template.New("").Funcs(funcs).ParseFS(webFS, "web/templates/admin*.html"); err != nil {
		return nil, err
	}
	return s, nil
}

// renderer is the page renderer with the admin's current Instagram posts and
// board members.
func (s *Site) renderer(d contentData) *mdRenderer {
	md := *s.md
	md.widgets = map[string]template.HTML{}
	for k, v := range s.md.widgets {
		md.widgets[k] = v
	}
	md.widgets["instagram"] = instagramWidget(d.Instagram, d.InstaFeed)
	md.widgets["board"] = boardWidget(d.Board)
	md.widgets["home-photos"] = homePhotosWidget(d.HomePhotos)
	if d.Upcoming != nil || d.UpcomingNote != "" {
		md.widgets["upcoming-rides"] = upcomingWidget(d.Upcoming, d.UpcomingNote)
	}
	return &md
}

// checkPage reports whether a page's text can be shown, before it's saved.
func (s *Site) checkPage(file, text string) error {
	_, err := parsePage(file, text, s.renderer(contentData{}))
	return err
}

// renderContent renders every page in the content folder, with the admin's
// changes (Instagram posts, board members, edited pages). It runs at startup
// and whenever those change.
func (s *Site) renderContent(d contentData) error {
	s.contentMu.Lock()
	defer s.contentMu.Unlock()
	list, err := loadContent(s.content, d.Pages, s.renderer(d))
	if err != nil {
		return err
	}
	// The Info menu first, since every page shows it: the content pages, then
	// the site's own pages, then pages ordered menuLast or later (Contact Us).
	var links, last []navLink
	for _, p := range list {
		switch {
		case p.Menu == "":
		case p.Order >= menuLast:
			last = append(last, navLink{p.Path, p.Menu})
		default:
			links = append(links, navLink{p.Path, p.Menu})
		}
	}
	links = append(links, navLink{"/share-photos", "Submit Photos"}, navLink{"/kit", "Club Kit"}) // the gallery is Photos in the main menu
	links = append(links, last...)
	s.infoLinks.Store(&links)
	feed := d.InstaFeed
	s.instaFeed.Store(&feed)
	s.pageList.Store(&list)
	pages := map[string]*Page{}
	for _, p := range list {
		b, err := s.pageHTML(p, d)
		if err != nil {
			return err
		}
		b = s.addSrcsets(b) // photosizes.go
		pages[p.Path] = &Page{Path: p.Path, html: b, gz: gzipBytes(b), etag: etag(b)}
	}
	s.pages.Store(&pages)
	return nil
}

// pageHTML draws one content page in the site's layout.
func (s *Site) pageHTML(p *contentPage, d contentData) ([]byte, error) {
	t := s.pageTpl["page"]
	if p.Path == "/" {
		t = s.pageTpl["home"]
	}
	v := s.view(p.Path, p.Title, p)
	v.Desc = p.Desc
	if p.Path == "/" || p.People {
		v.LD = s.clubLD(d.Board)
	}
	if p.Path == "/" {
		v.Hero = d.Hero
		v.HeroVideo = d.HeroVideo.view()
		// Only a ride or event still to start today; on other days the
		// photo is left alone.
		for i := range d.Upcoming {
			if d.Upcoming[i].Date == d.Today && !d.Upcoming[i].Cancelled {
				v.NextRide = &d.Upcoming[i]
				break
			}
		}
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", v); err != nil {
		return nil, fmt.Errorf("content/%s: %w", p.File, err)
	}
	return buf.Bytes(), nil
}

// previewPage draws a page from text that hasn't been saved, exactly as the
// site would show it, for the editor's live preview.
func (s *Site) previewPage(file, text string, d contentData) ([]byte, error) {
	p, err := parsePage(file, text, s.renderer(d))
	if err != nil {
		return nil, err
	}
	return s.pageHTML(p, d)
}

// serveContent serves the current version of a content page.
func (s *Site) serveContent(path string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := (*s.pages.Load())[path]; p != nil {
			s.servePage(p).ServeHTTP(w, r)
			return
		}
		s.notFound(w, r)
	})
}

func (s *Site) view(path, title string, data any) view {
	var img string
	if o, ok := data.(interface{ OGImage() string }); ok {
		img = o.OGImage()
	}
	return view{
		Image: img,
		Title: title, Desc: or(pageDescs[path], siteDescription), Path: path, SiteURL: s.cfg.SiteURL, V: s.version,
		CSS: s.css, JS: s.js, Data: data,
		Club: clubInfo{
			DuesIndividual: s.cfg.DuesIndividual, DuesFamily: s.cfg.DuesFamily,
			KitURL: s.cfg.KitURL, StravaURL: s.cfg.StravaURL, DonateURL: s.cfg.DonateURL,
		},
	}
}

// servePage serves a pre-rendered page straight from memory, gzipped when the
// browser supports it. Browsers keep a copy but check it's current on every
// visit (a quick "not modified" when it is), so a page edited or published in
// the admin shows up right away.
func (s *Site) servePage(p *Page) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "public, no-cache")
		h.Set("ETag", p.etag)
		h.Set("Vary", "Accept-Encoding")
		if r.Header.Get("If-None-Match") == p.etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		body := p.html
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			h.Set("Content-Encoding", "gzip")
			body = p.gz
		}
		h.Set("Content-Length", strconv.Itoa(len(body)))
		if r.Method != http.MethodHead {
			w.Write(body)
		}
	})
}

// render executes a dynamic page (join, unsubscribe) for one request.
func (s *Site) render(w http.ResponseWriter, status int, name, path, title string, data any) {
	var buf bytes.Buffer
	if err := s.dynamic[name].ExecuteTemplate(&buf, "layout", s.view(path, title, data)); err != nil {
		log.Printf("page %s: %v", name, err)
		http.Error(w, "Something went wrong.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

// serveAny serves a page added in the admin since the site started (those
// don't have their own route), or the not-found page.
func (s *Site) serveAny(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		if p := (*s.pages.Load())[r.URL.Path]; p != nil {
			s.servePage(p).ServeHTTP(w, r)
			return
		}
	}
	s.notFound(w, r)
}

func (s *Site) notFound(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	w.Write(s.notFound404)
}

// staticFiles serves fonts, images, and photos under prefix. Browsers keep a
// file for a year when its address never shows other bytes: a versioned URL
// (?v=...), the home video's files, and everything in a write-once folder
// (writeOnce: uploads, minutes and Instagram copies get a new random or post
// name and are never written over). The rest, the site's own files without a
// version, change only with a new release: a week. A missing file isn't kept.
func (s *Site) staticFiles(prefix string, dir fs.FS, writeOnce bool) http.Handler {
	files := http.StripPrefix(prefix, http.FileServer(http.FS(dir)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, prefix)
		if fi, err := fs.Stat(dir, name); strings.HasSuffix(r.URL.Path, "/") || err != nil || fi.IsDir() {
			s.notFound(w, r)
			return
		}
		if writeOnce || r.URL.Query().Has("v") || strings.HasPrefix(r.URL.Path, "/media/video/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=604800")
		}
		files.ServeHTTP(w, r)
	})
}

// renderEmail lays out an email. base starts every on-site address: the site
// address for a real email, or "" for the admin's preview, so the preview's
// logo and photos load from whichever server shows it.
func (s *Site) renderEmail(subject, text string, links memberLinks, base string) (string, error) {
	body := emailHTML(text, base)
	if links.Track != nil {
		body = links.Track.apply(body)
	}
	var b bytes.Buffer
	err := s.email.ExecuteTemplate(&b, "email", map[string]any{
		"Subject": subject, "Body": body, "SiteURL": base, "Links": links,
	})
	return b.String(), err
}

func (s *Site) isInfo(path string) bool {
	for _, l := range *s.infoLinks.Load() {
		if l.Path == path {
			return true
		}
	}
	return false
}

func statusLabel(status string) string {
	switch status {
	case "scheduled":
		return "Scheduled"
	case "sending":
		return "Sending"
	case "sent":
		return "Sent"
	case "stopped":
		return "Stopped"
	case "paused":
		return "Paused"
	}
	return status
}

func progress(c Campaign) string {
	s := fmt.Sprintf("%d of %d sent", c.Sent, c.Total)
	if c.Failed > 0 {
		s += fmt.Sprintf(", %d failed", c.Failed)
	}
	return s
}

func gzipBytes(b []byte) []byte {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	zw.Write(b)
	zw.Close()
	return buf.Bytes()
}

func etag(b []byte) string {
	sum := sha256.Sum256(b)
	return `W/"` + hex.EncodeToString(sum[:8]) + `"`
}
