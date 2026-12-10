package main

import (
	"bytes"
	"image"
	"image/color"
	pngenc "image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A public survey from start to finish: an admin makes it and writes the
// questions, someone not signed in answers (no name needed) and changes
// their answers from the same browser, a signed-in member answers as
// themselves, and the admin page adds it up.
func TestSurveyPublic(t *testing.T) {
	a, h, admin := testApp(t)
	a.store.Import([]Member{{Name: "Pat Rider", Email: "pat@example.com", PaidYears: []int{a.cfg.ThisYear()}}})
	pat, _ := a.store.MemberByEmail("pat@example.com")

	ct, body := form(url.Values{"title": {"Saturday ride times"}, "who": {"anyone"}})
	w := do(t, h, admin, "POST", "/admin/surveys", ct, body)
	if loc := w.Header().Get("Location"); w.Code != http.StatusSeeOther || loc != "/admin/surveys/1#questions" {
		t.Fatalf("making the survey: %d %s", w.Code, loc)
	}
	// Not ready until a question has words.
	if page := do(t, h, nil, "GET", "/survey/1", "", nil).Body.String(); !strings.Contains(page, "isn’t ready yet") {
		t.Errorf("a survey without questions shouldn't take answers")
	}
	sv, _ := a.store.Survey(1)
	qid := sv.Questions[0].ID
	// The editor: fill the first question, then add a rating and a paragraph.
	edit := func(action string, extra url.Values) {
		t.Helper()
		sv, _ := a.store.Survey(1)
		v := url.Values{"n": {strconv.Itoa(len(sv.Questions))}, "do": {action}}
		for i, q := range sv.Questions {
			p := "q" + strconv.Itoa(i) + "_"
			v.Set(p+"id", strconv.Itoa(q.ID))
			v.Set(p+"kind", q.Kind)
			v.Set(p+"text", q.Text)
			v.Set(p+"opts", q.OptionsText())
			if q.Required {
				v.Set(p+"req", "1")
			}
		}
		for k, x := range extra {
			v[k] = x
		}
		ct, body := form(v)
		if w := do(t, h, admin, "POST", "/admin/surveys/1/questions", ct, body); w.Code != http.StatusSeeOther {
			t.Fatalf("questions: %d", w.Code)
		}
	}
	edit("save", url.Values{"q0_text": {"Best start time?"}, "q0_opts": {"8:00 am\r\n9:00 am\r\n\r\n9:00 am"}})
	edit("add", url.Values{"kind": {qRating}})
	edit("save", url.Values{"q1_text": {"How was your last ride?"}, "q1_req": nil})
	edit("add", url.Values{"kind": {qLong}})
	edit("save", url.Values{"q2_text": {"Anything else?"}, "q2_req": nil})
	sv, _ = a.store.Survey(1)
	if len(sv.Questions) != 3 || sv.Questions[0].ID != qid || len(sv.Questions[0].Options) != 2 || sv.Questions[1].Kind != qRating || sv.Questions[1].Required || !sv.IsOpen(time.Now()) {
		t.Fatalf("the questions: %+v", sv.Questions)
	}
	// Move the paragraph up, then back.
	edit("up-2", nil)
	if sv, _ := a.store.Survey(1); sv.Questions[1].Kind != qLong {
		t.Errorf("moving up: %+v", sv.Questions)
	}
	edit("down-1", nil)

	page := do(t, h, nil, "GET", "/survey/1", "", nil)
	if s := page.Body.String(); !strings.Contains(s, "Best start time?") || !strings.Contains(s, `name="name"`) || page.Header().Get("X-Robots-Tag") != "noindex" {
		t.Fatalf("the public page: %s", s)
	}

	answer := func(c *http.Cookie, v url.Values) *httptest.ResponseRecorder {
		t.Helper()
		v.Set("ft", oldToken(a))
		ct, body := form(v)
		return do(t, h, c, "POST", "/survey/1", ct, body)
	}
	f := func(q int) string { sv, _ := a.store.Survey(1); return sv.Questions[q].Field() }
	// The required question left out: nothing saved, the form comes back.
	if w := answer(nil, url.Values{f(1): {"4"}}); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Best start time?") {
		t.Errorf("a required question left out: %d", w.Code)
	}
	// No name: fine. A choice the question doesn't offer is dropped.
	w = answer(nil, url.Values{f(0): {"8:00 am"}, f(1): {"9"}, f(2): {"More gravel"}})
	if w.Code != http.StatusSeeOther {
		t.Fatalf("answering: %d %s", w.Code, w.Body)
	}
	device := cookieNamed(w, surveyCookie)
	if device == nil || device.Path != "/survey" {
		t.Fatalf("the browser should get a survey cookie: %v", w.Result().Cookies())
	}
	// The same browser sees and changes its answers.
	if s := do(t, h, device, "GET", "/survey/1?saved=1", "", nil).Body.String(); !strings.Contains(s, "Change my answers") || !strings.Contains(s, "More gravel") {
		t.Errorf("the same browser should see its answers")
	}
	answer(device, url.Values{f(0): {"9:00 am"}, "name": {"Jordan"}})
	// A member signed in answers as themselves.
	answer(signIn(t, a, h, pat, ""), url.Values{f(0): {"8:00 am"}, f(1): {"5"}, "name": {"Someone Else"}})

	sv, _ = a.store.Survey(1)
	if len(sv.Answers) != 2 {
		t.Fatalf("answers: %+v", sv.Answers)
	}
	anon, _ := sv.AnswerByDevice(a.deviceHash(device.Value))
	if anon.Name != "Jordan" || anon.Says(sv.Questions[0]) != "9:00 am" || len(anon.Picks[sv.Questions[1].ID]) != 0 {
		t.Errorf("the changed answers: %+v", anon)
	}
	if mine, ok := sv.AnswerByMember(pat.ID); !ok || mine.Name != "Pat Rider" {
		t.Errorf("Pat's answers: %+v", mine)
	}
	res := sv.Results()
	if res[0].N != 2 || res[0].Bars[0].N != 1 || res[0].Bars[0].Pct != 50 || res[1].Average != "5.0" {
		t.Errorf("results: %+v", res)
	}

	adminPage := do(t, h, admin, "GET", "/admin/surveys/1", "", nil).Body.String()
	for _, want := range []string{"2 answers", "1 from members", "Jordan", "Pat Rider", a.cfg.SiteURL + "/survey/1", "Spreadsheet"} {
		if !strings.Contains(adminPage, want) {
			t.Errorf("the admin page should show %q", want)
		}
	}
	csv := do(t, h, admin, "GET", "/admin/surveys/1/answers.csv", "", nil).Body.String()
	if !strings.Contains(csv, "Best start time?") || !strings.Contains(csv, "Jordan,No,") || !strings.Contains(csv, "Pat Rider,Yes,") {
		t.Errorf("the spreadsheet: %s", csv)
	}

	// Removing an answer, and Undo.
	ct, body = form(url.Values{"answer": {strconv.Itoa(anon.ID)}})
	do(t, h, admin, "POST", "/admin/surveys/1/answers/remove", ct, body)
	if sv, _ := a.store.Survey(1); len(sv.Answers) != 1 {
		t.Errorf("removing an answer: %d left", len(sv.Answers))
	}
	do(t, h, admin, "POST", "/admin/surveys/1/answers/restore", "", nil)
	if sv, _ := a.store.Survey(1); len(sv.Answers) != 2 {
		t.Errorf("Undo: %d answers", len(sv.Answers))
	}

	// Closed: no form, and a late answer isn't saved.
	ct, body = form(url.Values{"closed": {"1"}})
	do(t, h, admin, "POST", "/admin/surveys/1/close", ct, body)
	if s := do(t, h, nil, "GET", "/survey/1", "", nil).Body.String(); !strings.Contains(s, "This survey is closed") || strings.Contains(s, `name="ft"`) {
		t.Errorf("a closed survey's page")
	}
	if w := answer(nil, url.Values{f(0): {"8:00 am"}}); w.Code != http.StatusConflict {
		t.Errorf("answering a closed survey: %d", w.Code)
	}
}

// A members-only survey: not signed in, it asks to sign in and saves
// nothing; signed in, one answer each, changed in place.
func TestSurveyMembersOnly(t *testing.T) {
	a, h, _ := testApp(t)
	a.store.Import([]Member{{Name: "Pat Rider", Email: "pat@example.com", PaidYears: []int{a.cfg.ThisYear()}}})
	pat, _ := a.store.MemberByEmail("pat@example.com")
	id, err := a.store.SaveSurvey(Survey{Title: "Kit vote", MembersOnly: true, Questions: []SurveyQuestion{{Kind: qOne, Text: "Jersey", Options: []string{"Red", "Navy"}, Required: true}}})
	if err != nil {
		t.Fatal(err)
	}
	sv, _ := a.store.Survey(id)
	field := sv.Questions[0].Field()
	post := func(c *http.Cookie, pick string) *httptest.ResponseRecorder {
		ct, body := form(url.Values{"ft": {oldToken(a)}, field: {pick}, "name": {"Anyone"}})
		return do(t, h, c, "POST", "/survey/1", ct, body)
	}

	if s := do(t, h, nil, "GET", "/survey/1", "", nil).Body.String(); !strings.Contains(s, "/signin?next=/survey/1") || strings.Contains(s, `name="`+field+`"`) {
		t.Errorf("not signed in: a sign-in button, no questions")
	}
	if w := post(nil, "Red"); w.Code != http.StatusForbidden {
		t.Errorf("answering without signing in: %d", w.Code)
	}
	c := signIn(t, a, h, pat, "")
	if s := do(t, h, c, "GET", "/survey/1", "", nil).Body.String(); !strings.Contains(s, "Answering as <strong>Pat Rider</strong>") || strings.Contains(s, `name="name"`) {
		t.Errorf("signed in: the form, as Pat")
	}
	post(c, "Red")
	post(c, "Navy")
	sv, _ = a.store.Survey(id)
	if len(sv.Answers) != 1 || sv.Answers[0].Member != pat.ID || sv.Answers[0].Says(sv.Questions[0]) != "Navy" || sv.Answers[0].Name != "Pat Rider" {
		t.Errorf("Pat's one answer: %+v", sv.Answers)
	}
}

// A Pictures question (a kit design vote): the admin uploads pictures as
// its choices, named from their files; people pick one; renaming a picture
// keeps its votes, and Remove takes one out.
func TestSurveyPictures(t *testing.T) {
	a, h, admin := testApp(t)
	id, _ := a.store.SaveSurvey(Survey{Title: "Kit vote", Questions: []SurveyQuestion{{Kind: qPics, Text: "Pick a jersey", Required: true}}})
	sv, _ := a.store.Survey(id)
	qid := sv.Questions[0].ID

	png := func() []byte {
		var b bytes.Buffer
		img := image.NewRGBA(image.Rect(0, 0, 40, 40))
		img.Set(1, 1, color.RGBA{200, 0, 0, 255})
		if err := pngenc.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	// post sends the editor: the question as it is now, and files to add.
	post := func(do_ string, labels map[int]string, files ...string) {
		t.Helper()
		sv, _ := a.store.Survey(id)
		q := sv.Questions[0]
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		field := func(k, v string) { mw.WriteField(k, v) }
		field("n", "1")
		field("do", do_)
		field("q0_id", strconv.Itoa(q.ID))
		field("q0_kind", qPics)
		field("q0_text", q.Text)
		field("q0_req", "1")
		field("q0_np", strconv.Itoa(len(q.Options)))
		for j, p := range q.Pics() {
			field("q0_pic"+strconv.Itoa(j), p.Photo)
			l := p.Label
			if x, ok := labels[j]; ok {
				l = x
			}
			field("q0_pic"+strconv.Itoa(j)+"_label", l)
		}
		for _, f := range files {
			fw, _ := mw.CreateFormFile("q0_add", f)
			fw.Write(png())
		}
		mw.Close()
		if w := do(t, h, admin, "POST", "/admin/surveys/1/questions", mw.FormDataContentType(), &body); w.Code != http.StatusSeeOther || strings.Contains(w.Header().Get("Location"), "err=survey-photo") {
			t.Fatalf("the editor: %d %s", w.Code, w.Header().Get("Location"))
		}
	}
	post("save", nil, "Design_A.png", "navy-and-red.png")
	sv, _ = a.store.Survey(id)
	q := sv.Questions[0]
	if len(q.Options) != 2 || q.Options[0] != "Design A" || q.Options[1] != "navy and red" || len(q.Photos) != 2 || !strings.HasPrefix(q.Photos[0], "/media/") || !sv.Ready() {
		t.Fatalf("the pictures: %+v", q)
	}
	if _, err := os.Stat(filepath.Join(a.mediaDir(), strings.TrimPrefix(q.Photos[0], "/media/"))); err != nil {
		t.Errorf("the picture should be saved: %v", err)
	}
	page := do(t, h, nil, "GET", "/survey/1", "", nil).Body.String()
	if !strings.Contains(page, `<img src="`+q.Photos[1]+`"`) || !strings.Contains(page, `value="navy and red"`) ||
		!strings.Contains(page, `class="gal-view survey-view"`) || !strings.Contains(page, `data-label="navy and red"`) {
		t.Errorf("the survey page should show the pictures: %s", page)
	}

	// A vote for navy, then the admin renames it: the vote follows.
	ct, body := form(url.Values{"ft": {oldToken(a)}, q.Field(): {"navy and red"}})
	if w := do(t, h, nil, "POST", "/survey/1", ct, body); w.Code != http.StatusSeeOther {
		t.Fatalf("voting: %d", w.Code)
	}
	post("save", map[int]string{1: "Navy and red"})
	sv, _ = a.store.Survey(id)
	res := sv.Results()[0]
	if sv.Answers[0].Picks[qid][0] != "Navy and red" || res.Bars[1].N != 1 || res.Bars[1].Photo != q.Photos[1] {
		t.Errorf("after the rename: %+v %+v", sv.Answers, res)
	}
	if p := do(t, h, admin, "GET", "/admin/surveys/1", "", nil).Body.String(); !strings.Contains(p, `<img src="`+q.Photos[1]+`"`) || !strings.Contains(p, `enctype="multipart/form-data"`) {
		t.Errorf("the admin page should show the pictures")
	}

	// Remove the first picture.
	post("delpic-0-0", nil)
	sv, _ = a.store.Survey(id)
	if q := sv.Questions[0]; len(q.Options) != 1 || q.Options[0] != "Navy and red" || sv.Ready() {
		t.Errorf("after Remove: %+v", q)
	}
}

// My Membership lists the open surveys, with whether the member answered.
func TestSurveysOnMyMembership(t *testing.T) {
	a, h, _ := testApp(t)
	a.store.Import([]Member{{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual", PaidYears: []int{a.cfg.ThisYear()}}})
	pat, _ := a.store.MemberByEmail("pat@example.com")
	q := []SurveyQuestion{{Kind: qOne, Text: "Jersey", Options: []string{"Red", "Navy"}}}
	kit, _ := a.store.SaveSurvey(Survey{Title: "Kit vote", MembersOnly: true, Questions: q})
	a.store.SaveSurvey(Survey{Title: "Ride times", Questions: q})
	a.store.SaveSurvey(Survey{Title: "Old poll", Questions: q})
	a.store.SetSurveyClosed(3, true)
	a.store.AnswerSurvey(kit, pat, "", SurveyAnswer{Picks: map[int][]string{1: {"Navy"}}}, time.Now())

	page := do(t, h, nil, "GET", "/membership?t="+pat.Token, "", nil).Body.String()
	if !strings.Contains(page, `href="/survey/2">Answer</a>`) || !strings.Contains(page, `<a href="/surveys"><svg`) || !strings.Contains(page, "1 open") || strings.Contains(page, "Kit vote</b>") || strings.Contains(page, "Old poll") {
		t.Errorf("My Membership's surveys: %s", page)
	}
}

// An ended survey shows its results to signed-in members (choice questions
// only; typed answers stay with the admins), and /surveys lists it.
func TestEndedSurveyResults(t *testing.T) {
	a, h, _ := testApp(t)
	a.store.Import([]Member{{Name: "Pat Rider", Email: "pat@example.com", Plan: "individual", PaidYears: []int{a.cfg.ThisYear()}}})
	pat, _ := a.store.MemberByEmail("pat@example.com")
	q := []SurveyQuestion{{Kind: qOne, Text: "Jersey", Options: []string{"Red", "Navy"}}, {Kind: qLong, Text: "Anything else?"}}
	id, _ := a.store.SaveSurvey(Survey{Title: "Kit vote", Questions: q})
	a.store.AnswerSurvey(id, pat, "", SurveyAnswer{Picks: map[int][]string{1: {"Navy"}, 2: {"a secret note"}}}, time.Now())
	a.store.AnswerSurvey(id, Member{}, "dev1", SurveyAnswer{Picks: map[int][]string{1: {"Red"}}}, time.Now())
	empty, _ := a.store.SaveSurvey(Survey{Title: "Nobody answered", Questions: q})
	a.store.SetSurveyClosed(empty, true)

	// Still open: no results for anyone.
	c := signIn(t, a, h, pat, "/")
	if p := do(t, h, c, "GET", "/survey/1", "", nil).Body.String(); strings.Contains(p, `class="survey-results"`) {
		t.Error("an open survey shows no results")
	}
	a.store.SetSurveyClosed(id, true)
	p := do(t, h, c, "GET", "/survey/1", "", nil).Body.String()
	if !strings.Contains(p, `class="survey-results"`) || !strings.Contains(p, "2 answers") || !strings.Contains(p, `class="mine"`) || !strings.Contains(p, "width:50%") {
		t.Errorf("a member should see the results, their pick marked: %s", p)
	}
	if strings.Contains(p, "a secret note") || strings.Contains(p, "Anything else?") {
		t.Error("typed answers stay with the admins")
	}
	if p := do(t, h, nil, "GET", "/survey/1", "", nil).Body.String(); strings.Contains(p, `class="survey-results"`) || !strings.Contains(p, "Sign in to see the results") {
		t.Error("not signed in: a sign-in button, no results")
	}
	list := do(t, h, c, "GET", "/surveys", "", nil).Body.String()
	if !strings.Contains(list, `href="/survey/1">Results</a>`) || strings.Contains(list, "Nobody answered") {
		t.Errorf("/surveys lists the ended survey (not one nobody answered): %s", list)
	}
	if w := do(t, h, nil, "GET", "/surveys", "", nil); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/signin?next=/surveys" {
		t.Errorf("/surveys asks to sign in: %d %s", w.Code, w.Header().Get("Location"))
	}
	if page := do(t, h, nil, "GET", "/membership?t="+pat.Token, "", nil).Body.String(); !strings.Contains(page, `<a href="/surveys"><svg`) || !strings.Contains(page, "<small>Results</small>") {
		t.Errorf("My Membership keeps a Surveys tile for the results: %s", page)
	}
}
