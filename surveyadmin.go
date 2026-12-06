package main

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Email → Surveys (every admin): the surveys, and for each one its link,
// its questions and the answers added up (survey.go).

const surveyAdminPath = "/admin/surveys"

type surveyAdminView struct {
	Surveys []Survey // the list
	Survey  *Survey  // the one open
	Results []surveyResult
	Open    bool
	Link    string // the survey's full address, to share
	Members int    // answers from members
	Removed *Survey
	Dropped *SurveyDrop
	Kinds   []choice
	Now     time.Time
}

func (a *App) surveysAdmin(w http.ResponseWriter, r *http.Request) {
	v := surveyAdminView{Surveys: a.store.Surveys(), Now: time.Now()}
	if justRemoved(r) {
		v.Removed = a.store.RemovedSurvey()
	}
	flash, errMsg := flashFrom(r)
	a.renderAdmin(w, r, http.StatusOK, "surveys", adminView{Title: "Surveys", Tab: "surveys", Flash: flash, Error: errMsg, Surveys: &v})
}

func (a *App) surveyAdmin(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	sv, ok := a.store.Survey(id)
	if !ok {
		back(w, r, surveyAdminPath+"?err=survey-gone")
		return
	}
	v := surveyAdminView{Survey: &sv, Results: sv.Results(), Open: sv.IsOpen(time.Now()), Link: a.cfg.SiteURL + sv.Path(), Kinds: surveyKinds, Now: time.Now()}
	for _, ans := range sv.Answers {
		if ans.Member != 0 {
			v.Members++
		}
	}
	if justRemoved(r) {
		v.Dropped = a.store.DroppedSurveyAnswers(id)
	}
	flash, errMsg := flashFrom(r)
	a.renderAdmin(w, r, http.StatusOK, "survey", adminView{Title: sv.Title + " — Surveys", Tab: "surveys", Flash: flash, Error: errMsg, Surveys: &v})
}

// saveSurvey adds a survey (/admin/surveys) or changes its details
// (/admin/surveys/<id>).
func (a *App) saveSurvey(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	id, _ := strconv.Atoi(r.PathValue("id"))
	here := surveyAdminPath
	if id != 0 {
		here += "/" + strconv.Itoa(id)
	}
	sv := Survey{
		ID:          id,
		Title:       cleanLine(r.FormValue("title"), 120),
		Details:     cleanText(r.FormValue("details")),
		MembersOnly: r.FormValue("who") == "members",
		Closes:      strings.TrimSpace(r.FormValue("closes")),
	}
	if sv.Title == "" {
		back(w, r, here+"?err=survey-title")
		return
	}
	if _, err := time.Parse("2006-01-02", sv.Closes); sv.Closes != "" && err != nil {
		back(w, r, here+"?err=survey-date")
		return
	}
	if id == 0 { // a new survey starts with one question to fill in
		sv.Questions = []SurveyQuestion{{Kind: qOne, Required: true}}
	}
	saved, err := a.store.SaveSurvey(sv)
	if err != nil {
		back(w, r, surveyAdminPath+"?err=survey-gone")
		return
	}
	if id == 0 {
		back(w, r, surveyAdminPath+"/"+strconv.Itoa(saved)+"#questions")
		return
	}
	back(w, r, here+"?ok=survey-saved")
}

// saveSurveyQuestions saves the question editor, then does what its button
// asked: add a question, move one up or down, or take one out.
func (a *App) saveSurveyQuestions(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4*maxPhoto)
	allowSlowUpload(w)
	id, _ := strconv.Atoi(r.PathValue("id"))
	here := surveyAdminPath + "/" + strconv.Itoa(id)
	if err := r.ParseMultipartForm(8 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		back(w, r, here+"?err=survey-photo#questions")
		return
	}
	before, ok := a.store.Survey(id)
	if !ok {
		back(w, r, surveyAdminPath+"?err=survey-gone")
		return
	}
	n, _ := strconv.Atoi(r.FormValue("n"))
	n = min(max(n, 0), maxSurveyQuestions)
	var qs []SurveyQuestion
	for i := range n {
		p := "q" + strconv.Itoa(i) + "_"
		q := SurveyQuestion{Kind: r.FormValue(p + "kind"), Text: cleanLine(r.FormValue(p+"text"), 300), Required: r.FormValue(p+"req") != ""}
		q.ID, _ = strconv.Atoi(r.FormValue(p + "id"))
		if !slices.ContainsFunc(surveyKinds, func(c choice) bool { return c.Value == q.Kind }) {
			q.Kind = qOne
		}
		// The pictures this question already has: the only ones the form
		// may keep.
		var had []string
		for _, old := range before.Questions {
			if old.ID == q.ID {
				had = old.Photos
			}
		}
		var labels, photos []string
		addChoice := func(label, photo string) {
			label = cleanLine(label, 150)
			if label == "" {
				label = "Picture " + strconv.Itoa(len(labels)+1)
			}
			for base, k := label, 2; slices.Contains(labels, label); k++ {
				label = base + " " + strconv.Itoa(k)
			}
			if len(labels) < maxSurveyOptions {
				labels, photos = append(labels, label), append(photos, photo)
			}
		}
		if np, err := strconv.Atoi(r.FormValue(p + "np")); err == nil { // drawn as pictures
			for j := range min(np, maxSurveyOptions) {
				pj := p + "pic" + strconv.Itoa(j)
				photo := r.FormValue(pj)
				if !slices.Contains(had, photo) {
					photo = ""
				}
				if l := r.FormValue(pj + "_label"); l != "" || photo != "" {
					addChoice(l, photo)
				}
			}
		} else {
			for _, o := range strings.Split(r.FormValue(p+"opts"), "\n") {
				if o = cleanLine(o, 150); o != "" && !slices.Contains(labels, o) {
					addChoice(o, "")
				}
			}
		}
		if q.Kind == qPics && r.MultipartForm != nil {
			for _, hdr := range r.MultipartForm.File[p+"add"] {
				if len(labels) >= maxSurveyOptions {
					break
				}
				src, err := a.savePhotoFile(hdr)
				if err != nil {
					log.Printf("survey %d picture: %v", id, err)
					back(w, r, here+"?err=survey-photo#qe"+strconv.Itoa(i))
					return
				}
				if src != "" {
					addChoice(strings.TrimSpace(strings.NewReplacer("_", " ", "-", " ").Replace(strings.TrimSuffix(hdr.Filename, filepath.Ext(hdr.Filename)))), src)
				}
			}
		}
		if q.HasOptions() {
			q.Options = labels
		}
		if q.Kind == qPics {
			q.Photos = photos
		}
		qs = append(qs, q)
	}
	if do, arg, _ := strings.Cut(r.FormValue("do"), "-"); do == "delpic" { // a picture's Remove
		qi, pi, _ := strings.Cut(arg, "-")
		i, _ := strconv.Atoi(qi)
		j, _ := strconv.Atoi(pi)
		if i >= 0 && i < len(qs) && j >= 0 && j < len(qs[i].Options) {
			qs[i].Options = slices.Delete(qs[i].Options, j, j+1)
			if j < len(qs[i].Photos) {
				qs[i].Photos = slices.Delete(qs[i].Photos, j, j+1)
			}
		}
		if _, err := a.store.SetSurveyQuestions(id, qs); err != nil {
			back(w, r, surveyAdminPath+"?err=survey-gone")
			return
		}
		back(w, r, here+"#qe"+strconv.Itoa(i))
		return
	}
	do, arg, _ := strings.Cut(r.FormValue("do"), "-")
	i, _ := strconv.Atoi(arg)
	focus := ""
	switch {
	case do == "add" && len(qs) < maxSurveyQuestions:
		kind := r.FormValue("kind")
		if !slices.ContainsFunc(surveyKinds, func(c choice) bool { return c.Value == kind }) {
			kind = qOne
		}
		qs = append(qs, SurveyQuestion{Kind: kind, Required: true})
		focus = "#qe" + strconv.Itoa(len(qs)-1)
	case do == "del" && i >= 0 && i < len(qs):
		qs = slices.Delete(qs, i, i+1)
		focus = "#questions"
	case do == "up" && i > 0 && i < len(qs):
		qs[i-1], qs[i] = qs[i], qs[i-1]
		focus = "#qe" + strconv.Itoa(i-1)
	case do == "down" && i >= 0 && i < len(qs)-1:
		qs[i+1], qs[i] = qs[i], qs[i+1]
		focus = "#qe" + strconv.Itoa(i+1)
	}
	if _, err := a.store.SetSurveyQuestions(id, qs); err != nil {
		back(w, r, surveyAdminPath+"?err=survey-gone")
		return
	}
	if focus != "" {
		back(w, r, here+focus)
		return
	}
	if sv, _ := a.store.Survey(id); !sv.Ready() {
		back(w, r, here+"?err=survey-blank#questions")
		return
	}
	back(w, r, here+"?ok=survey-saved#questions")
}

func (a *App) closeSurvey(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	r.ParseForm()
	closed := r.FormValue("closed") == "1"
	if err := a.store.SetSurveyClosed(id, closed); err != nil {
		back(w, r, surveyAdminPath+"?err=survey-gone")
		return
	}
	code := "survey-closed"
	if !closed {
		code = "survey-opened"
	}
	back(w, r, surveyAdminPath+"/"+strconv.Itoa(id)+"?ok="+code)
}

func (a *App) removeSurvey(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	if err := a.store.RemoveSurvey(id); err != nil {
		back(w, r, surveyAdminPath+"?err=survey-gone")
		return
	}
	back(w, r, surveyAdminPath+"?undo=1#removed")
}

func (a *App) restoreSurvey(w http.ResponseWriter, r *http.Request) {
	id, err := a.store.RestoreSurvey()
	if err != nil || id == 0 {
		back(w, r, surveyAdminPath)
		return
	}
	back(w, r, surveyAdminPath+"/"+strconv.Itoa(id)+"?ok=survey-restored")
}

// dropSurveyAnswers takes answers off (a duplicate, a joke). Undo puts
// them back.
func (a *App) dropSurveyAnswers(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	r.ParseForm()
	var ids []int
	for _, s := range r.Form["answer"] {
		if n, err := strconv.Atoi(s); err == nil {
			ids = append(ids, n)
		}
	}
	here := surveyAdminPath + "/" + strconv.Itoa(id)
	n, err := a.store.DropSurveyAnswers(id, ids)
	switch {
	case err != nil:
		back(w, r, surveyAdminPath+"?err=survey-gone")
	case n == 0:
		back(w, r, here+"#answers")
	default:
		back(w, r, here+"?undo=1#dropped")
	}
}

func (a *App) restoreSurveyAnswers(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	if err := a.store.RestoreSurveyAnswers(id); err != nil {
		back(w, r, surveyAdminPath+"?err=survey-gone")
		return
	}
	back(w, r, surveyAdminPath+"/"+strconv.Itoa(id)+"?ok=survey-restored#answers")
}

// surveyCSV is a survey's answers as a spreadsheet: one row a person, one
// column a question.
func (a *App) surveyCSV(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	sv, ok := a.store.Survey(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	head := []string{"Name", "Member", "Answered"}
	for _, q := range sv.Questions {
		head = append(head, csvSafe(q.Text))
	}
	cw.Write(head)
	for _, ans := range sv.Newest() {
		member := "No"
		if ans.Member != 0 {
			member = "Yes"
		}
		row := []string{csvSafe(ans.Name), member, ans.Updated.In(clubTZ).Format("2006-01-02 15:04")}
		for _, q := range sv.Questions {
			row = append(row, csvSafe(ans.Says(q)))
		}
		cw.Write(row)
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		log.Printf("survey csv: %v", err)
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="survey-%d.csv"`, id))
	w.Write(buf.Bytes())
}
