package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// testApp runs the whole site against a temporary data folder, logged in as admin.
func testApp(t *testing.T) (*App, http.Handler, *http.Cookie) {
	t.Helper()
	cfg := testConfig()
	cfg.DataDir, cfg.AdminPassword = t.TempDir(), "test-password-123"
	store, err := openStore(cfg.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	store.d.Series, store.d.NextSeries = testSeries(), 3
	site, err := newSite(cfg)
	if err != nil {
		t.Fatal(err)
	}
	stats, err := openStats(cfg.DataDir, store.Secret(), cfg.Location)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{cfg: cfg, store: store, site: site, limit: newLimiter(), stats: stats}
	a.mailer = newMailer(cfg, store, site)
	t.Cleanup(a.mailer.bg.Wait) // background emails write the sent log in the temp folder: finish before it's removed
	a.mailer.stats = stats
	a.refreshNewsletter()
	rec := httptest.NewRecorder()
	a.setSession(rec, "Test Admin", 3600)
	return a, a.routes(), rec.Result().Cookies()[0]
}

func do(t *testing.T, h http.Handler, c *http.Cookie, method, path, contentType string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, body)
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	if c != nil {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func form(vals url.Values) (string, io.Reader) {
	return "application/x-www-form-urlencoded", strings.NewReader(vals.Encode())
}

func TestSeveralDraftsOneLiveIssuePerMonth(t *testing.T) {
	a, h, admin := testApp(t)
	ct, body := form(url.Values{"month": {"11"}, "year": {"2026"}})
	do(t, h, admin, "POST", "/admin/newsletter", ct, body)
	// A second admin starts another draft for the same month by copying the first.
	other := httptest.NewRecorder()
	a.setSession(other, "Second Admin", 3600)
	second := other.Result().Cookies()[0]
	if w := do(t, h, second, "POST", "/admin/newsletter/1/copy", "", nil); !strings.Contains(w.Header().Get("Location"), "/admin/newsletter/2") {
		t.Fatalf("copy: %s", w.Header().Get("Location"))
	}
	if is, _ := a.store.Issue(2); is.CreatedBy != "Second Admin" || is.Month != 11 || is.IsPublished() {
		t.Fatalf("copied draft: %+v", is)
	}

	publish := func(id int, c *http.Cookie) *httptest.ResponseRecorder {
		ct, body := form(url.Values{"month": {"11"}, "year": {"2026"}})
		return do(t, h, c, "POST", fmt.Sprintf("/admin/newsletter/%d?then=publish", id), ct, body)
	}
	if w := publish(1, admin); !strings.Contains(w.Header().Get("Location"), "ok=published") {
		t.Fatalf("publish first draft: %d %s", w.Code, w.Header().Get("Location"))
	}
	// The other draft can't be published while the first one is live, but its edits are kept.
	w := publish(2, second)
	if !strings.Contains(w.Body.String(), "already has a published issue") {
		t.Errorf("second publish wasn't refused: %d %s", w.Code, w.Header().Get("Location"))
	}
	if is, _ := a.store.Issue(2); is.IsPublished() || is.EditedBy != "Second Admin" {
		t.Errorf("second draft: published=%v edited by %q", is.IsPublished(), is.EditedBy)
	}
	if _, err := a.store.SaveIssue(func() Issue { is, _ := a.store.Issue(2); now := time.Now(); is.Published = &now; return is }()); !errors.Is(err, errMonthTaken) {
		t.Errorf("store allowed two live issues for one month: %v", err)
	}
	// After unpublishing the first, the second can go live.
	do(t, h, admin, "POST", "/admin/newsletter/1/unpublish", "", nil)
	if w := publish(2, second); !strings.Contains(w.Header().Get("Location"), "ok=published") {
		t.Errorf("publish after unpublishing the other: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := do(t, h, nil, "GET", "/newsletter/2026-11", "", nil); w.Code != 200 {
		t.Errorf("published issue: %d", w.Code)
	}
}

func TestLoginNeedsName(t *testing.T) {
	_, h, _ := testApp(t)
	ct, body := form(url.Values{"password": {"test-password-123"}})
	if w := do(t, h, nil, "POST", "/admin/login", ct, body); w.Code != http.StatusBadRequest {
		t.Errorf("login without a name: %d", w.Code)
	}
	ct, body = form(url.Values{"password": {"test-password-123"}, "name": {"Pat Rider"}})
	w := do(t, h, nil, "POST", "/admin/login", ct, body)
	if w.Code != http.StatusSeeOther || len(w.Result().Cookies()) == 0 {
		t.Fatalf("login: %d", w.Code)
	}
	if w := do(t, h, w.Result().Cookies()[0], "GET", "/admin/newsletter", "", nil); !strings.Contains(w.Body.String(), "Pat Rider") {
		t.Error("the admin bar doesn't show who is logged in")
	}
}

func TestMinutes(t *testing.T) {
	a, h, admin := testApp(t)
	if w := do(t, h, nil, "GET", "/minutes", "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), "No minutes posted yet") || !strings.Contains(w.Body.String(), `name="robots" content="noindex"`) {
		t.Fatalf("the minutes page, empty: %d", w.Code)
	}
	upload := func(name, content string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		mw.WriteField("date", "2026-10-07")
		mw.WriteField("title", "October club meeting")
		mw.WriteField("summary", "Approved the 2027 ride calendar.")
		fw, _ := mw.CreateFormFile("file", name)
		fw.Write([]byte(content))
		mw.Close()
		return do(t, h, admin, "POST", "/admin/minutes", mw.FormDataContentType(), &buf)
	}
	if w := upload("notes.exe", "MZ not a document"); !strings.Contains(w.Body.String(), "PDF or a Word") {
		t.Errorf("non-document accepted: %d", w.Code)
	}
	if w := upload("oct.pdf", "%PDF-1.7 fake"); !strings.Contains(w.Header().Get("Location"), "ok=minutes-added") {
		t.Fatalf("upload: %d %s", w.Code, w.Header().Get("Location"))
	}
	m := a.store.AllMinutes()[0]
	if m.UploadedBy != "Test Admin" || m.Kind() != "PDF" {
		t.Errorf("stored minutes: %+v", m)
	}
	if w := do(t, h, nil, "GET", m.File, "", nil); w.Code != 200 || !strings.HasPrefix(w.Body.String(), "%PDF") || w.Header().Get("X-Robots-Tag") != "noindex" {
		t.Errorf("minutes file by its link: %d %q", w.Code, w.Header().Get("X-Robots-Tag"))
	}
	// Anyone can see them on the Minutes page, each with its own link, and
	// the admin offers that link to copy.
	page := do(t, h, nil, "GET", "/minutes", "", nil).Body.String()
	for _, want := range []string{fmt.Sprintf(`id="m%d"`, m.ID), "October club meeting", "October 7, 2026", "Approved the 2027 ride calendar.", `href="` + m.File + `"`, "Read the minutes"} {
		if !strings.Contains(page, want) {
			t.Errorf("minutes page is missing %q", want)
		}
	}
	if adminPage := do(t, h, admin, "GET", "/admin/minutes", "", nil).Body.String(); !strings.Contains(adminPage, fmt.Sprintf(`/minutes#m%d"`, m.ID)) {
		t.Error("the admin Minutes tab should offer each meeting's link to copy")
	}
	if home := do(t, h, nil, "GET", "/", "", nil).Body.String(); strings.Contains(home, `href="/minutes"`) {
		t.Error("the website shouldn't link to the minutes: they're for people with the link")
	}
	do(t, h, admin, "POST", fmt.Sprintf("/admin/minutes/%d/delete", m.ID), "", nil)
	if w := do(t, h, nil, "GET", m.File, "", nil); w.Code != 404 {
		t.Errorf("deleted file still served: %d", w.Code)
	}
}

func TestNewsletterNeedsLogin(t *testing.T) {
	_, h, _ := testApp(t)
	if w := do(t, h, nil, "GET", "/admin/newsletter", "", nil); w.Code != http.StatusSeeOther {
		t.Errorf("admin page without login: %d", w.Code)
	}
	ct, body := form(url.Values{"month": {"10"}, "year": {"2026"}})
	if w := do(t, h, nil, "POST", "/admin/newsletter", ct, body); w.Code != http.StatusUnauthorized {
		t.Errorf("create without login: %d", w.Code)
	}
}

func TestInstagramLinks(t *testing.T) {
	posts, err := parseInstagramPosts("https://www.instagram.com/p/ABC123/?igsh=xyz\n\ninstagram.com/reel/XyZ-9_/\nhttps://instagram.com/paxvelo/p/ABC123/", 6)
	if err == nil {
		t.Fatalf("a link without https:// should be refused, got %v", posts)
	}
	posts, err = parseInstagramPosts("https://www.instagram.com/p/ABC123/?igsh=xyz\nhttps://instagram.com/paxvelo/p/ABC123/\nhttps://www.instagram.com/reel/XyZ-9_/", 6)
	if err != nil || len(posts) != 2 || posts[0] != "https://www.instagram.com/p/ABC123/" || posts[1] != "https://www.instagram.com/reel/XyZ-9_/" {
		t.Errorf("posts = %v, %v", posts, err)
	}
	if _, err := parseInstagramPosts("https://www.instagram.com/paxvelo/", 6); err == nil {
		t.Error("a profile link was accepted as a post")
	}
	if _, err := parseInstagramPosts("https://www.instagram.com/p/a/\nhttps://www.instagram.com/p/b/", 1); err == nil {
		t.Error("too many posts were accepted")
	}
}

func TestInstagramOnHomePage(t *testing.T) {
	a, h, admin := testApp(t)
	pieceOnHome(t, a, "{instagram}") // the home page itself has no Instagram posts; a page with {instagram} does
	ct, body := form(url.Values{"posts": {"https://www.instagram.com/p/ABC123/"}})
	if w := do(t, h, admin, "POST", "/admin/instagram", ct, body); !strings.Contains(w.Header().Get("Location"), "ok=instagram") {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	home := do(t, h, nil, "GET", "/", "", nil).Body.String()
	for _, want := range []string{`data-instgrm-permalink="https://www.instagram.com/p/ABC123/"`} {
		if !strings.Contains(home, want) {
			t.Errorf("home page is missing %s", want)
		}
	}
	// Instagram's script loads from site.js when the posts scroll into view, not with the page.
	if strings.Contains(home, `<script async src="https://www.instagram.com/embed.js">`) {
		t.Error("the page should not load Instagram's script up front")
	}
	if !strings.Contains(home, "instagram.com/embed.js") || !strings.Contains(home, "IntersectionObserver") {
		t.Error("site.js should load Instagram's script when the posts scroll into view")
	}
	ct, body = form(url.Values{"posts": {"not a link"}})
	if w := do(t, h, admin, "POST", "/admin/instagram", ct, body); !strings.Contains(w.Body.String(), "Not saved") {
		t.Errorf("bad link wasn't reported: %d", w.Code)
	}
}

func TestMonths(t *testing.T) {
	if m, y := nextMonth(12, 2026); m != 1 || y != 2027 {
		t.Errorf("after December 2026: %d %d", m, y)
	}
	newer := Issue{Month: 1, Year: 2027}
	if older := (Issue{Month: 12, Year: 2026}); newer.order() <= older.order() {
		t.Error("January 2027 should sort after December 2026")
	}
	if l := (Issue{Month: 10, Year: 2026}).Label(); l != "October 2026" {
		t.Errorf("label: %q", l)
	}
}

func TestStoryPhotoLayout(t *testing.T) {
	a, h, admin := testApp(t)
	ct, body := form(url.Values{"month": {"11"}, "year": {"2026"}})
	do(t, h, admin, "POST", "/admin/newsletter", ct, body)
	ct, body = form(url.Values{"blocks_form": {"1"}, "month": {"11"}, "year": {"2026"},
		"block": {"aaaa0001:big", "aaaa0002:story", "aaaa0003:story"},
		// A big story: as tall as the text, large, on the left.
		"b.aaaa0001.heading": {"Long ride"}, "b.aaaa0001.photo_current": {"/photos/ride.webp"}, "b.aaaa0001.photo_focus": {"20% 30%"},
		"b.aaaa0001.photo_shape": {"fill"}, "b.aaaa0001.photo_size": {"large"}, "b.aaaa0001.photo_side": {"left"},
		// A story can't stretch to its text, and large is its usual size.
		"b.aaaa0002.heading": {"Swap meet"}, "b.aaaa0002.photo_current": {"/photos/hero.webp"}, "b.aaaa0002.photo_focus": {"10% 10%"},
		"b.aaaa0002.photo_shape": {"fill"}, "b.aaaa0002.photo_size": {"large"}, "b.aaaa0002.photo_side": {"right"},
		// Without a photo there's nothing to lay out.
		"b.aaaa0003.heading": {"Corner"}, "b.aaaa0003.photo_shape": {"whole"}, "b.aaaa0003.photo_side": {"left"},
	})
	if w := do(t, h, admin, "POST", "/admin/newsletter/1?then=publish", ct, body); !strings.Contains(w.Header().Get("Location"), "ok=published") {
		t.Fatalf("publish: %d %s", w.Code, w.Header().Get("Location"))
	}
	is, _ := a.store.Issue(1)
	if s := is.Blocks[0].Story; s.PhotoShape != "fill" || s.PhotoSize != "large" || s.PhotoSide != "left" {
		t.Errorf("big story: %q %q %q", s.PhotoShape, s.PhotoSize, s.PhotoSide)
	}
	if s := is.Blocks[1].Story; s.PhotoShape != "" || s.PhotoSize != "" || s.PhotoSide != "right" {
		t.Errorf("story: %q %q %q", s.PhotoShape, s.PhotoSize, s.PhotoSide)
	}
	if s := is.Blocks[2].Story; s.PhotoShape != "" || s.PhotoSide != "" {
		t.Errorf("story without a photo: %q %q", s.PhotoShape, s.PhotoSide)
	}
	page := do(t, h, nil, "GET", "/newsletter", "", nil).Body.String()
	for _, want := range []string{`class="nl-feature ph-left ph-large"`, `class="nl-media shape-fill"`, `class="nl-card ph-right"`, `class="nl-card" id="s-aaaa0003"`} {
		if !strings.Contains(page, want) {
			t.Errorf("page is missing %s", want)
		}
	}
	// A whole photo isn't cropped, so its framing doesn't apply.
	ct, body = form(url.Values{"blocks_form": {"1"}, "month": {"11"}, "year": {"2026"}, "block": {"aaaa0002:story"},
		"b.aaaa0002.heading": {"Swap meet"}, "b.aaaa0002.photo_current": {"/photos/hero.webp"}, "b.aaaa0002.photo_focus": {"10% 10%"},
		"b.aaaa0002.photo_shape": {"whole"}, "b.aaaa0002.photo_size": {"small"}})
	do(t, h, admin, "POST", "/admin/newsletter/1", ct, body)
	page = do(t, h, nil, "GET", "/newsletter", "", nil).Body.String()
	if !strings.Contains(page, `class="nl-card ph-small"`) || !strings.Contains(page, `class="nl-media shape-whole"`) || strings.Contains(page, "object-position:10%") {
		t.Error("a small whole photo should show uncropped")
	}
	// The editor shows what was picked.
	edit := do(t, h, admin, "GET", "/admin/newsletter/1", "", nil).Body.String()
	if !strings.Contains(edit, `<option value="whole" selected>`) || !strings.Contains(edit, `<option value="small" selected>`) || !strings.Contains(edit, `data-shapes="whole"`) {
		t.Error("the editor should show the photo's shape and size")
	}
}

func TestLiveIssuePreviewSavesNothing(t *testing.T) {
	a, h, admin := testApp(t)
	ct, body := form(url.Values{"month": {"11"}, "year": {"2026"}})
	do(t, h, admin, "POST", "/admin/newsletter", ct, body)
	before, _ := a.store.Issue(1)
	ct, body = form(url.Values{"blocks_form": {"1"}, "month": {"11"}, "year": {"2026"}, "tagline": {"Typed, not saved"},
		"block": {"aaaa0001:big"}, "b.aaaa0001.heading": {"Unsaved heading"}, "b.aaaa0001.photo_current": {"/photos/ride.webp"}, "b.aaaa0001.photo_side": {"left"}})
	w := do(t, h, admin, "POST", "/admin/newsletter/1/live", ct, body)
	page := w.Body.String()
	if w.Code != 200 || !strings.Contains(page, "Unsaved heading") || !strings.Contains(page, "Typed, not saved") || !strings.Contains(page, `class="nl-feature ph-left"`) {
		t.Fatalf("preview: %d", w.Code)
	}
	if strings.Contains(page, "<script") || strings.Contains(page, "Back to editing") {
		t.Error("the preview should have no scripts and no Back to editing line")
	}
	if after, _ := a.store.Issue(1); after.Tagline != before.Tagline || !after.Updated.Equal(before.Updated) {
		t.Error("the preview saved the issue")
	}
	// A mistake shows as text to fix, not a broken page.
	ct, body = form(url.Values{"blocks_form": {"1"}, "month": {"11"}, "year": {"2026"}, "block": {"aaaa0001:story"},
		"b.aaaa0001.heading": {"Bad link"}, "b.aaaa0001.link_url": {"javascript:alert(1)"}})
	if w := do(t, h, admin, "POST", "/admin/newsletter/1/live", ct, body); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("bad link: %d", w.Code)
	}
	if w := do(t, h, nil, "POST", "/admin/newsletter/1/live", ct, body); w.Code == 200 {
		t.Error("the preview needs a login")
	}
}
