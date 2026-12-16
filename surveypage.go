package main

import (
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The survey page (survey.go): /survey/<id>, from the link an admin shares.
// It's unlisted (noindex, no menu).

const surveyCookie = "pv_survey"

type surveyView struct {
	Survey    Survey
	Open      bool
	Member    *Member       // signed in on this device
	Answer    *SurveyAnswer // their answers so far
	Picks     map[int][]string
	Name      string // what's in the name box
	Saved     bool
	Message   string
	FormToken string
	Path      string         // this page, for Sign in's way back
	KitOff    int64          // members who answer get this off their kit order
	Ended     bool           // took answers and stopped: members see the results
	Results   []surveyResult // for a signed-in member, once it has ended
}

// CanAnswer says the form shows: open, and signed in if it's members only.
func (v surveyView) CanAnswer() bool { return v.Open && (v.Member != nil || !v.Survey.MembersOnly) }

// Picked says a choice is ticked on the form.
func (v surveyView) Picked(q SurveyQuestion, c string) bool { return slices.Contains(v.Picks[q.ID], c) }

// Typed is a text question's answer on the form.
func (v surveyView) Typed(q SurveyQuestion) string { return first(v.Picks[q.ID]) }

// FirstName is who to thank.
func (v surveyView) FirstName() string {
	if v.Member != nil {
		return v.Member.FirstName()
	}
	if f := strings.Fields(v.Name); len(f) > 0 {
		return f[0]
	}
	return ""
}

// surveyDevice is this browser's hashed survey code ("" without one).
func (a *App) surveyDevice(r *http.Request) string {
	c, err := r.Cookie(surveyCookie)
	if err != nil || len(c.Value) != 32 {
		return ""
	}
	return a.deviceHash(c.Value)
}

// ensureSurveyCookie gives the browser a code if it has none, and returns
// its hash.
func (a *App) ensureSurveyCookie(w http.ResponseWriter, r *http.Request) string {
	if d := a.surveyDevice(r); d != "" {
		return d
	}
	code := randHex(16)
	http.SetCookie(w, &http.Cookie{Name: surveyCookie, Value: code, Path: "/survey", MaxAge: 400 * 24 * 3600,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(a.cfg.SiteURL, "https://")})
	return a.deviceHash(code)
}

func (a *App) surveyView(r *http.Request, id int) (surveyView, bool) {
	sv, ok := a.store.Survey(id)
	if !ok {
		return surveyView{}, false
	}
	v := surveyView{Survey: sv, Open: sv.IsOpen(time.Now()), FormToken: a.formToken(), Path: sv.Path()}
	member := 0
	var ans SurveyAnswer
	found := false
	if m, ok := a.signedIn(r); ok {
		v.Member = &m
		member = m.ID
		ans, found = sv.AnswerByMember(m.ID)
	} else if !sv.MembersOnly {
		ans, found = sv.AnswerByDevice(a.surveyDevice(r))
	}
	if ks, off, ok := a.store.KitSurvey(member); ok && ks.ID == sv.ID && a.store.KitWindow().IsOpen(time.Now()) {
		v.KitOff = off
	}
	if found {
		v.Answer, v.Picks, v.Name = &ans, ans.Picks, ans.Name
	}
	if v.Ended = sv.Ended(time.Now()); v.Ended && v.Member != nil {
		v.Results = sv.MemberResults()
	}
	return v, true
}

func (a *App) renderSurvey(w http.ResponseWriter, status int, v surveyView) {
	w.Header().Set("X-Robots-Tag", "noindex")
	a.site.render(w, status, "survey", "", v.Survey.Title+" — "+siteName, v)
}

func (a *App) surveyPage(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	v, ok := a.surveyView(r, id)
	if !ok {
		a.site.notFound(w, r)
		return
	}
	v.Saved = r.URL.Query().Get("saved") != "" && v.Answer != nil
	a.renderSurvey(w, http.StatusOK, v)
}

// surveyAnswer saves someone's answers.
func (a *App) surveyAnswer(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	r.ParseForm()
	id, _ := strconv.Atoi(r.PathValue("id"))
	v, ok := a.surveyView(r, id)
	if !ok {
		a.site.notFound(w, r)
		return
	}
	picks, missing := v.Survey.cleanPicks(r.PostForm)
	v.Picks = picks
	if v.Member == nil {
		v.Name = cleanName(r.PostFormValue("name"))
	}
	fail := func(status int, msg string) {
		v.Message = msg
		a.renderSurvey(w, status, v)
	}
	switch {
	case r.PostFormValue("website") != "" || !a.validFormToken(r.PostFormValue("ft")):
		fail(http.StatusBadRequest, "That form was open too long. Try again.")
		return
	case !v.Open:
		fail(http.StatusConflict, "This survey is closed, so nothing was saved.")
		return
	case v.Survey.MembersOnly && v.Member == nil:
		fail(http.StatusForbidden, "Sign in to answer.")
		return
	case missing != nil:
		fail(http.StatusBadRequest, "Answer “"+missing.Text+"”.")
		return
	case len(picks) == 0:
		fail(http.StatusBadRequest, "Answer at least one question.")
		return
	case !a.limit.Allow("survey:"+clientIP(r), 20, time.Hour):
		fail(http.StatusTooManyRequests, "Too many answers from here. Try again in an hour.")
		return
	}
	var m Member
	device := ""
	if v.Member != nil {
		m = *v.Member
	} else {
		device = a.ensureSurveyCookie(w, r)
	}
	switch err := a.store.AnswerSurvey(id, m, device, SurveyAnswer{Name: v.Name, Picks: picks}, time.Now()); {
	case errors.Is(err, errSurveyClosed), errors.Is(err, errNotFound):
		fail(http.StatusConflict, "This survey just closed, so nothing was saved.")
		return
	case errors.Is(err, errSurveyFull):
		fail(http.StatusConflict, "This survey has all the answers it can take.")
		return
	case err != nil:
		log.Printf("survey %d: %v", id, err)
		fail(http.StatusInternalServerError, "Something went wrong on our end. Try again in a minute.")
		return
	}
	http.Redirect(w, r, v.Survey.Path()+"?saved=1#answer", http.StatusSeeOther)
}

// surveysView is /surveys: a member's open surveys and the ended ones,
// whose results they can see.
type surveysView struct {
	Open  []mySurvey
	Ended []endedSurvey
}

type endedSurvey struct {
	Title, Path string
	N           int
}

// surveysPage lists the surveys for a signed-in member: open ones to answer
// and ended ones with their results.
func (a *App) surveysPage(w http.ResponseWriter, r *http.Request) {
	m, ok := a.signedIn(r)
	if !ok {
		http.Redirect(w, r, "/signin?next=/surveys", http.StatusSeeOther)
		return
	}
	now := time.Now()
	var v surveysView
	for _, sv := range a.store.Surveys() {
		switch {
		case sv.IsOpen(now):
			_, answered := sv.AnswerByMember(m.ID)
			v.Open = append(v.Open, mySurvey{Title: sv.Title, Path: sv.Path(), Closes: sv.ClosesLabel(), Answered: answered})
		case sv.Ended(now):
			v.Ended = append(v.Ended, endedSurvey{Title: sv.Title, Path: sv.Path(), N: len(sv.Answers)})
		}
	}
	w.Header().Set("X-Robots-Tag", "noindex")
	a.site.render(w, http.StatusOK, "surveys", "/surveys", "Surveys — "+siteName, v)
}
