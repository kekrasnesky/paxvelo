package main

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Surveys and polls (Email → Surveys): an admin writes the questions, shares
// the survey's link (/survey/<id>) and watches the answers add up. Each
// survey is one of two kinds:
//
//   - Public: anyone with the link answers; a name is optional. A member
//     signed in on the device answers as themselves.
//   - Members only: signed-in members only, one answer each.
//
// Everyone can change their answers until the survey closes: a member's are
// theirs on any device; anyone else's belong to the browser (a hashed
// pv_survey code, like Join ride's pv_rider).

type SurveyBook struct {
	Next    int         `json:"next,omitempty"`
	Surveys []*Survey   `json:"surveys,omitempty"`
	Removed *Survey     `json:"removed,omitempty"` // the last survey removed, for Undo
	Dropped *SurveyDrop `json:"dropped,omitempty"` // the last answers removed, for Undo
}

// SurveyDrop are answers an admin took off a survey, kept for Undo.
type SurveyDrop struct {
	Survey  int            `json:"survey"`
	Answers []SurveyAnswer `json:"answers"`
}

type Survey struct {
	ID          int              `json:"id"`
	Title       string           `json:"title"`
	Details     string           `json:"details,omitempty"` // a line or two under the title
	MembersOnly bool             `json:"members_only,omitempty"`
	Closed      bool             `json:"closed,omitempty"`
	Closes      string           `json:"closes,omitempty"` // last day to answer, 2006-01-02
	Created     time.Time        `json:"created"`
	NextQ       int              `json:"next_q,omitempty"`
	NextAnswer  int              `json:"next_answer,omitempty"`
	Questions   []SurveyQuestion `json:"questions,omitempty"`
	Answers     []SurveyAnswer   `json:"answers,omitempty"`
}

// SurveyQuestion is one question. Options are for one-choice and
// checkbox questions.
type SurveyQuestion struct {
	ID       int      `json:"id"`
	Kind     string   `json:"kind"`
	Text     string   `json:"text"`
	Options  []string `json:"options,omitempty"`
	Photos   []string `json:"photos,omitempty"` // a Pictures question's pictures (/media/…), one for each option
	Required bool     `json:"required,omitempty"`
}

// SurveyAnswer is one person's answers. Member is 0 for someone not signed
// in; Device then lets the same browser change them.
type SurveyAnswer struct {
	ID      int              `json:"id"`
	Member  int              `json:"member,omitempty"`
	Name    string           `json:"name,omitempty"`
	Device  string           `json:"device,omitempty"`
	Picks   map[int][]string `json:"picks,omitempty"` // question ID → the choices, or the text typed
	Updated time.Time        `json:"updated"`
}

// The kinds of question.
const (
	qOne    = "one"      // one choice
	qMany   = "many"     // checkboxes
	qRating = "rating"   // 1 to 5
	qShort  = "short"    // a line of text
	qLong   = "long"     // a paragraph
	qPics   = "pictures" // one choice among pictures (a kit design vote)
)

// surveyKinds are the kinds in the order the editor offers them.
var surveyKinds = []choice{{Value: qOne, Label: "One choice"}, {Value: qMany, Label: "Checkboxes"}, {Value: qPics, Label: "Pictures"}, {Value: qRating, Label: "Rating 1–5"},
	{Value: qShort, Label: "Short answer"}, {Value: qLong, Label: "Paragraph"}}

// ratingSteps are a rating question's choices.
var ratingSteps = []string{"1", "2", "3", "4", "5"}

const (
	maxSurveyQuestions = 40
	maxSurveyOptions   = 20
	maxPublicAnswers   = 1000 // answers from people not signed in, per survey
)

// HasOptions says the question offers choices to pick from.
func (q SurveyQuestion) HasOptions() bool {
	return q.Kind == qOne || q.Kind == qMany || q.Kind == qPics
}

// surveyPic is one choice of a Pictures question.
type surveyPic struct{ Label, Photo string }

// Pics are a Pictures question's choices, each with its picture ("" if it
// has none, after a change of kind).
func (q SurveyQuestion) Pics() []surveyPic {
	out := make([]surveyPic, len(q.Options))
	for i, o := range q.Options {
		out[i].Label = o
		if i < len(q.Photos) {
			out[i].Photo = q.Photos[i]
		}
	}
	return out
}

// PhotoFor is the picture of one of its choices.
func (q SurveyQuestion) PhotoFor(label string) string {
	if q.Kind != qPics {
		return ""
	}
	for _, p := range q.Pics() {
		if p.Label == label {
			return p.Photo
		}
	}
	return ""
}

// Choices are what the question offers: its options, or 1–5 for a rating.
func (q SurveyQuestion) Choices() []string {
	if q.Kind == qRating {
		return ratingSteps
	}
	return q.Options
}

// KindLabel is the kind as the editor names it.
func (q SurveyQuestion) KindLabel() string {
	for _, k := range surveyKinds {
		if k.Value == q.Kind {
			return k.Label
		}
	}
	return q.Kind
}

// OptionsText is the options one per line, for the editor's box.
func (q SurveyQuestion) OptionsText() string { return strings.Join(q.Options, "\n") }

// Field is the question's input name on the form.
func (q SurveyQuestion) Field() string { return "q" + strconv.Itoa(q.ID) }

// IsOpen says whether it's taking answers today.
func (s Survey) IsOpen(now time.Time) bool {
	if s.Closed || !s.Ready() {
		return false
	}
	return s.Closes == "" || now.In(clubTZ).Format("2006-01-02") <= s.Closes
}

// Ready says every question has its words (and a choice question two
// choices or more), so the page can take answers.
func (s Survey) Ready() bool {
	for _, q := range s.Questions {
		if q.Text == "" || (q.HasOptions() && len(q.Options) < 2) {
			return false
		}
	}
	return len(s.Questions) > 0
}

// HasPictures says a question shows pictures, so the page needs its viewer.
func (s Survey) HasPictures() bool {
	return slices.ContainsFunc(s.Questions, func(q SurveyQuestion) bool {
		return q.Kind == qPics && slices.ContainsFunc(q.Photos, func(p string) bool { return p != "" })
	})
}

// ClosesLabel is the last day to answer, like "Friday, January 15".
func (s Survey) ClosesLabel() string {
	t, err := time.Parse("2006-01-02", s.Closes)
	if err != nil {
		return ""
	}
	return t.Format("Monday, January 2")
}

// Ended says it took answers and has stopped: members can see its results
// (Karl, 2026-12-10).
func (s Survey) Ended(now time.Time) bool { return s.Ready() && !s.IsOpen(now) && len(s.Answers) > 0 }

// MemberResults are the results members see once it has ended: each
// choice question added up. Typed answers stay with the admins.
func (s Survey) MemberResults() []surveyResult {
	var out []surveyResult
	for _, r := range s.Results() {
		if r.Q.Kind != qShort && r.Q.Kind != qLong {
			out = append(out, r)
		}
	}
	return out
}

// Path is the survey's public address.
func (s Survey) Path() string { return "/survey/" + strconv.Itoa(s.ID) }

// AnswerByMember is a member's answers, if they've given them.
func (s Survey) AnswerByMember(member int) (SurveyAnswer, bool) {
	for _, a := range s.Answers {
		if member != 0 && a.Member == member {
			return a, true
		}
	}
	return SurveyAnswer{}, false
}

// AnswerByDevice is the answers this browser gave without signing in.
func (s Survey) AnswerByDevice(device string) (SurveyAnswer, bool) {
	for _, a := range s.Answers {
		if device != "" && a.Member == 0 && a.Device == device {
			return a, true
		}
	}
	return SurveyAnswer{}, false
}

// Newest are the answers, latest first.
func (s Survey) Newest() []SurveyAnswer {
	out := slices.Clone(s.Answers)
	slices.SortStableFunc(out, func(a, b SurveyAnswer) int { return b.Updated.Compare(a.Updated) })
	return out
}

// Shown is an answer's name as the admin sees it.
func (a SurveyAnswer) Shown() string { return or(a.Name, "No name") }

// Says is the answer to one question as text ("Saturday, Sunday").
func (a SurveyAnswer) Says(q SurveyQuestion) string { return strings.Join(a.Picks[q.ID], ", ") }

// surveyBar is one choice's count on the results.
type surveyBar struct {
	Label  string
	Photo  string // a Pictures question's picture
	N, Pct int
}

// surveyText is one typed answer, with who wrote it.
type surveyText struct {
	Name, Text string
	Member     bool
}

// surveyResult is one question's answers added up.
type surveyResult struct {
	Q       SurveyQuestion
	N       int // people who answered it
	Bars    []surveyBar
	Average string // a rating's average, like "4.2"
	Texts   []surveyText
}

// Results add up each question's answers, for the admin page.
func (s Survey) Results() []surveyResult {
	out := make([]surveyResult, 0, len(s.Questions))
	answers := s.Newest()
	for _, q := range s.Questions {
		res := surveyResult{Q: q}
		counts := map[string]int{}
		sum := 0
		for _, a := range answers {
			picks := a.Picks[q.ID]
			if len(picks) == 0 {
				continue
			}
			res.N++
			if q.Kind == qShort || q.Kind == qLong {
				res.Texts = append(res.Texts, surveyText{Name: a.Shown(), Text: picks[0], Member: a.Member != 0})
				continue
			}
			for _, p := range picks {
				counts[p]++
				if q.Kind == qRating {
					n, _ := strconv.Atoi(p)
					sum += n
				}
			}
		}
		for _, c := range q.Choices() {
			b := surveyBar{Label: c, Photo: q.PhotoFor(c), N: counts[c]}
			if res.N > 0 {
				b.Pct = (100*b.N + res.N/2) / res.N
			}
			res.Bars = append(res.Bars, b)
		}
		if q.Kind == qRating && res.N > 0 {
			res.Average = strconv.FormatFloat(float64(sum)/float64(res.N), 'f', 1, 64)
		}
		out = append(out, res)
	}
	return out
}

// cleanPicks keeps the answers that fit each question (a choice it offers,
// text within its length) and says which required question was left empty.
func (s Survey) cleanPicks(form map[string][]string) (map[int][]string, *SurveyQuestion) {
	picks := map[int][]string{}
	var missing *SurveyQuestion
	for i, q := range s.Questions {
		var got []string
		switch q.Kind {
		case qOne, qRating, qPics:
			if v := strings.TrimSpace(first(form[q.Field()])); slices.Contains(q.Choices(), v) {
				got = []string{v}
			}
		case qMany:
			for _, v := range form[q.Field()] {
				if slices.Contains(q.Options, v) && !slices.Contains(got, v) {
					got = append(got, v)
				}
			}
		case qShort:
			if v := cleanLine(first(form[q.Field()]), 300); v != "" {
				got = []string{v}
			}
		case qLong:
			if v := cleanText(first(form[q.Field()])); v != "" {
				got = []string{v}
			}
		}
		if len(got) > 0 {
			picks[q.ID] = got
		} else if q.Required && missing == nil {
			missing = &s.Questions[i]
		}
	}
	return picks, missing
}

func first(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

// ---- Store ----

func cloneSurvey(s *Survey) Survey {
	c := *s
	c.Questions = slices.Clone(s.Questions)
	for i := range c.Questions {
		c.Questions[i].Options = slices.Clone(c.Questions[i].Options)
		c.Questions[i].Photos = slices.Clone(c.Questions[i].Photos)
	}
	c.Answers = slices.Clone(s.Answers)
	return c
}

// Surveys are every survey, newest first.
func (s *Store) Surveys() []Survey {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Survey, 0, len(s.d.Surveys.Surveys))
	for i := len(s.d.Surveys.Surveys) - 1; i >= 0; i-- {
		out = append(out, cloneSurvey(s.d.Surveys.Surveys[i]))
	}
	return out
}

// Survey returns one survey.
func (s *Store) Survey(id int) (Survey, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sv := s.survey(id); sv != nil {
		return cloneSurvey(sv), true
	}
	return Survey{}, false
}

// survey finds one, with s.mu held.
func (s *Store) survey(id int) *Survey {
	for _, sv := range s.d.Surveys.Surveys {
		if sv.ID == id {
			return sv
		}
	}
	return nil
}

// SaveSurvey adds a survey (ID 0) or changes its title, details, who can
// answer and last day. Questions and answers stay.
func (s *Store) SaveSurvey(sv Survey) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := &s.d.Surveys
	if sv.ID == 0 {
		b.Next++
		sv.ID, sv.Created, sv.Answers = b.Next, time.Now().UTC(), nil
		for i := range sv.Questions {
			sv.NextQ++
			sv.Questions[i].ID = sv.NextQ
		}
		b.Surveys = append(b.Surveys, &sv)
		return sv.ID, s.save()
	}
	old := s.survey(sv.ID)
	if old == nil {
		return 0, errNotFound
	}
	old.Title, old.Details, old.MembersOnly, old.Closes = sv.Title, sv.Details, sv.MembersOnly, sv.Closes
	return sv.ID, s.save()
}

// SetSurveyQuestions replaces the questions. A question keeps its ID (and
// so its answers) when it comes back with it; new ones get the next.
func (s *Store) SetSurveyQuestions(id int, qs []SurveyQuestion) ([]SurveyQuestion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sv := s.survey(id)
	if sv == nil {
		return nil, errNotFound
	}
	known := map[int]bool{}
	for _, q := range sv.Questions {
		known[q.ID] = true
	}
	for i := range qs {
		if !known[qs[i].ID] || qs[i].ID > sv.NextQ {
			sv.NextQ++
			qs[i].ID = sv.NextQ
		}
		known[qs[i].ID] = false // a second copy of the same ID gets a new one
	}
	// A picture that keeps its place under a new name keeps its votes.
	for _, q := range qs {
		if q.Kind != qPics {
			continue
		}
		for _, old := range sv.Questions {
			if old.ID != q.ID || old.Kind != qPics {
				continue
			}
			renamed := map[string]string{}
			for _, op := range old.Pics() {
				for _, np := range q.Pics() {
					if op.Photo != "" && op.Photo == np.Photo && op.Label != np.Label {
						renamed[op.Label] = np.Label
					}
				}
			}
			if len(renamed) == 0 {
				continue
			}
			for ai := range sv.Answers {
				picks := sv.Answers[ai].Picks[q.ID]
				for k, p := range picks {
					if to, ok := renamed[p]; ok {
						picks[k] = to
					}
				}
			}
		}
	}
	sv.Questions = qs
	return slices.Clone(qs), s.save()
}

// SetSurveyClosed stops (or starts again) taking answers.
func (s *Store) SetSurveyClosed(id int, closed bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sv := s.survey(id)
	if sv == nil {
		return errNotFound
	}
	sv.Closed = closed
	return s.save()
}

// RemoveSurvey takes a survey and its answers out, keeping it for Undo.
func (s *Store) RemoveSurvey(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := &s.d.Surveys
	i := slices.IndexFunc(b.Surveys, func(sv *Survey) bool { return sv.ID == id })
	if i < 0 {
		return errNotFound
	}
	b.Removed = b.Surveys[i]
	b.Surveys = slices.Delete(b.Surveys, i, i+1)
	return s.save()
}

// RemovedSurvey is the last survey removed, for Undo.
func (s *Store) RemovedSurvey() *Survey {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.d.Surveys.Removed == nil {
		return nil
	}
	c := cloneSurvey(s.d.Surveys.Removed)
	return &c
}

// RestoreSurvey puts the last removed survey back, answers and all.
func (s *Store) RestoreSurvey() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := &s.d.Surveys
	if b.Removed == nil {
		return 0, nil
	}
	sv := b.Removed
	b.Removed = nil
	i := slices.IndexFunc(b.Surveys, func(x *Survey) bool { return x.ID > sv.ID })
	if i < 0 {
		i = len(b.Surveys)
	}
	b.Surveys = slices.Insert(b.Surveys, i, sv)
	return sv.ID, s.save()
}

var (
	errSurveyClosed = errors.New("this survey is closed")
	errSurveyFull   = errors.New("this survey has all the answers it takes")
	errSurveyMember = errors.New("this survey is for members")
)

// AnswerSurvey saves someone's answers, replacing the ones they gave before:
// a member's (m.ID != 0) wherever they gave them, anyone else's from the
// same browser.
func (s *Store) AnswerSurvey(id int, m Member, device string, ans SurveyAnswer, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sv := s.survey(id)
	switch {
	case sv == nil:
		return errNotFound
	case !sv.IsOpen(now):
		return errSurveyClosed
	case sv.MembersOnly && m.ID == 0:
		return errSurveyMember
	}
	ans.Member, ans.Updated = m.ID, now.UTC()
	if m.ID != 0 {
		ans.Name, ans.Device = m.Name, ""
	} else {
		ans.Device = device
	}
	i := slices.IndexFunc(sv.Answers, func(x SurveyAnswer) bool {
		if m.ID != 0 {
			return x.Member == m.ID
		}
		return x.Member == 0 && device != "" && x.Device == device
	})
	if i >= 0 {
		ans.ID = sv.Answers[i].ID
		sv.Answers[i] = ans
		return s.save()
	}
	if m.ID == 0 {
		n := 0
		for _, x := range sv.Answers {
			if x.Member == 0 {
				n++
			}
		}
		if n >= maxPublicAnswers {
			return errSurveyFull
		}
	}
	sv.NextAnswer++
	ans.ID = sv.NextAnswer
	sv.Answers = append(sv.Answers, ans)
	return s.save()
}

// DropSurveyAnswers takes answers off a survey (an admin tidying up a
// duplicate), keeping them for Undo. It says how many went.
func (s *Store) DropSurveyAnswers(id int, ids []int) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sv := s.survey(id)
	if sv == nil {
		return 0, errNotFound
	}
	var gone []SurveyAnswer
	sv.Answers = slices.DeleteFunc(sv.Answers, func(a SurveyAnswer) bool {
		if slices.Contains(ids, a.ID) {
			gone = append(gone, a)
			return true
		}
		return false
	})
	if len(gone) == 0 {
		return 0, nil
	}
	s.d.Surveys.Dropped = &SurveyDrop{Survey: id, Answers: gone}
	return len(gone), s.save()
}

// DroppedSurveyAnswers are the last answers removed, if from this survey.
func (s *Store) DroppedSurveyAnswers(id int) *SurveyDrop {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.d.Surveys.Dropped
	if d == nil || d.Survey != id {
		return nil
	}
	return &SurveyDrop{Survey: d.Survey, Answers: slices.Clone(d.Answers)}
}

// RestoreSurveyAnswers puts the last removed answers back (unless that
// member or browser has answered again since).
func (s *Store) RestoreSurveyAnswers(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.d.Surveys.Dropped
	if d == nil || d.Survey != id {
		return nil
	}
	sv := s.survey(id)
	if sv == nil {
		return errNotFound
	}
	for _, a := range d.Answers {
		if !slices.ContainsFunc(sv.Answers, func(x SurveyAnswer) bool {
			return (a.Member != 0 && x.Member == a.Member) || (a.Member == 0 && a.Device != "" && x.Member == 0 && x.Device == a.Device)
		}) {
			sv.Answers = append(sv.Answers, a)
		}
	}
	s.d.Surveys.Dropped = nil
	return s.save()
}

// surveyCount is "12 answers".
func surveyCount(n int) string { return fmt.Sprintf("%d %s", n, plural(n, "answer", "answers")) }
