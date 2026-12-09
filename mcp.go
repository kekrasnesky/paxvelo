package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// The MCP connector: POST /mcp lets the president's Claude read the club's
// numbers (members counted by standing, rides, surveys, site visits) as tools.
// It speaks MCP's Streamable HTTP transport without sessions: each request
// is one JSON-RPC message, answered with one JSON reply. Sign-in is OAuth
// (mcpauth.go).
//
// Every tool only reads. None gives out a member's name, email, phone or
// address: members are counts, and survey answers come without names.

// mcpVersions are the protocol versions this server speaks, newest first.
var mcpVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func rpcReply(w http.ResponseWriter, id json.RawMessage, result any, rerr *rpcError) {
	out := map[string]any{"jsonrpc": "2.0", "id": id}
	if len(id) == 0 {
		out["id"] = nil
	}
	if rerr != nil {
		out["error"] = rerr
	} else {
		out["result"] = result
	}
	apiJSON(w, http.StatusOK, out)
}

// mcpOriginOK refuses requests a web page made from another site (browsers
// send Origin; Claude's servers don't).
func (a *App) mcpOriginOK(r *http.Request) bool {
	o := r.Header.Get("Origin")
	return o == "" || o == a.cfg.SiteURL || o == "https://claude.ai" || o == "https://claude.com"
}

func (a *App) mcpGet(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Allow", "POST")
	http.Error(w, "Send MCP messages with POST.", http.StatusMethodNotAllowed)
}

func (a *App) mcpPost(w http.ResponseWriter, r *http.Request) {
	if !a.mcpOriginOK(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	if !a.limit.Allow("mcp:"+clientIP(r), 1200, time.Hour) {
		apiError(w, http.StatusTooManyRequests, "too many requests; wait a bit")
		return
	}
	if !a.mcpBearer(w, r) {
		return
	}
	var raw json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&raw); err != nil {
		rpcReply(w, nil, nil, &rpcError{-32700, "send one JSON-RPC message"})
		return
	}
	var msg rpcMessage
	if strings.HasPrefix(strings.TrimSpace(string(raw)), "[") || json.Unmarshal(raw, &msg) != nil || msg.JSONRPC != "2.0" {
		rpcReply(w, nil, nil, &rpcError{-32600, "send one JSON-RPC 2.0 message"})
		return
	}
	if len(msg.ID) == 0 || msg.Method == "" {
		// A notification (initialized, cancelled) or a reply: nothing to answer.
		w.WriteHeader(http.StatusAccepted)
		return
	}
	result, rerr := a.mcpHandle(msg)
	rpcReply(w, msg.ID, result, rerr)
}

func (a *App) mcpHandle(msg rpcMessage) (any, *rpcError) {
	switch msg.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		json.Unmarshal(msg.Params, &p)
		version := mcpVersions[0]
		if slices.Contains(mcpVersions, p.ProtocolVersion) {
			version = p.ProtocolVersion
		}
		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "paxvelo", "title": "PaxVelo", "version": "1"},
			"instructions":    "PaxVelo cycling club's website (" + a.cfg.SiteURL + "). Read-only: member counts, rides, surveys and site visits. Dates are " + a.cfg.Location.String() + " time.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": mcpToolList()}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(msg.Params, &p); err != nil {
			return nil, &rpcError{-32602, "params need a tool name"}
		}
		tool, ok := mcpTools[p.Name]
		if !ok {
			return nil, &rpcError{-32602, "no tool called " + p.Name}
		}
		if len(p.Arguments) == 0 || string(p.Arguments) == "null" {
			p.Arguments = json.RawMessage("{}")
		}
		out, err := tool.run(a, p.Arguments)
		if err != nil {
			return mcpText(err.Error(), true), nil
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		return mcpText(string(b), false), nil
	}
	return nil, &rpcError{-32601, "no method " + msg.Method}
}

func mcpText(s string, isErr bool) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": s}}, "isError": isErr}
}

// ---- Tools ----

type mcpTool struct {
	title, desc string
	schema      map[string]any
	run         func(a *App, args json.RawMessage) (any, error)
}

func mcpNoArgs() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}
}

var mcpTools = map[string]mcpTool{
	"club_overview": {
		title:  "Club overview",
		desc:   "Members this year by standing and plan, dues collected at today's prices, rides in the next 7 days, and open surveys. Counts only.",
		schema: mcpNoArgs(),
		run:    (*App).mcpOverview,
	},
	"upcoming_rides": {
		title: "Rides and events",
		desc:  "Rides and events on the club calendar between two dates (default: today and the next 30 days), with pace groups, leaders who signed up, and cancellations.",
		schema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
			"from": map[string]any{"type": "string", "description": "first day, YYYY-MM-DD"},
			"to":   map[string]any{"type": "string", "description": "last day, YYYY-MM-DD (at most 120 days after from)"},
		}},
		run: (*App).mcpRides,
	},
	"site_stats": {
		title: "Website visits",
		desc:  "Weekly website visitors and page views, newest week first, with the most viewed pages and the sites visitors came from. Counts only.",
		schema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
			"weeks": map[string]any{"type": "integer", "minimum": 1, "maximum": 26, "description": "how many weeks (default 4)"},
		}},
		run: (*App).mcpStats,
	},
	"list_surveys": {
		title:  "Surveys",
		desc:   "Every survey with whether it's open, its closing day and how many answers it has.",
		schema: mcpNoArgs(),
		run:    (*App).mcpSurveys,
	},
	"survey_results": {
		title: "Survey results",
		desc:  "One survey's results: each question's choices with counts and percentages, rating averages, and typed answers without names.",
		schema: map[string]any{"type": "object", "additionalProperties": false, "required": []string{"id"}, "properties": map[string]any{
			"id": map[string]any{"type": "integer", "description": "the survey's id, from list_surveys"},
		}},
		run: (*App).mcpSurveyResults,
	},
}

func mcpToolList() []map[string]any {
	names := make([]string, 0, len(mcpTools))
	for n := range mcpTools {
		names = append(names, n)
	}
	slices.Sort(names)
	out := make([]map[string]any, 0, len(names))
	for _, n := range names {
		t := mcpTools[n]
		out = append(out, map[string]any{
			"name": n, "title": t.title, "description": t.desc, "inputSchema": t.schema,
			"annotations": map[string]any{"title": t.title, "readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
		})
	}
	return out
}

// mcpArgs reads a tool's arguments, refusing ones it doesn't take.
func mcpArgs(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("bad arguments: %v", err)
	}
	return nil
}

func (a *App) mcpOverview(raw json.RawMessage) (any, error) {
	if err := mcpArgs(raw, &struct{}{}); err != nil {
		return nil, err
	}
	s := a.memberSnapshot()
	_, unsubscribed := a.store.Counts()
	next, off := a.weekRides()
	ahead := 0
	today := a.today()
	todayS, now := a.clock()
	for _, o := range a.store.Rides(today, today.AddDate(0, 0, 6)) {
		if !o.Cancelled && !rolledOut(o.Date, o.Time, todayS, now) {
			ahead++
		}
	}
	rides := []map[string]string{}
	for _, o := range next {
		rides = append(rides, map[string]string{"date": o.Date, "time": o.Time, "name": o.Name})
	}
	open := 0
	for _, sv := range a.store.Surveys() {
		if sv.IsOpen(time.Now()) {
			open++
		}
	}
	return map[string]any{
		"date": todayS,
		"members": map[string]any{
			"paid_this_year":                 s.Paid,
			"paid_individual":                s.PaidIndividual,
			"paid_family":                    s.PaidFamily,
			"unpaid":                         s.Unpaid,
			"email_list_only":                s.List,
			"new_signups_recent":             s.New,
			"waiting_to_be_marked_paid":      len(s.Signups) + s.MoreSignups,
			"unsubscribed_from_emails":       unsubscribed,
			"dues_this_year_at_todays_price": s.Dues,
			"dues_individual":                a.cfg.DuesIndividual,
			"dues_family":                    a.cfg.DuesFamily,
			"standings":                      "paid: dues paid for this year; unpaid: paid in an earlier year, or joined online and not marked paid yet; email_list_only: never paid",
		},
		"rides_next_7_days":           ahead,
		"next_rides":                  rides,
		"cancelled_rides_next_7_days": len(off),
		"open_surveys":                open,
	}, nil
}

func (a *App) mcpRides(raw json.RawMessage) (any, error) {
	var in struct{ From, To string }
	if err := mcpArgs(raw, &in); err != nil {
		return nil, err
	}
	from, to := a.today(), a.today().AddDate(0, 0, 30)
	if in.From != "" {
		t, err := time.Parse(time.DateOnly, in.From)
		if err != nil {
			return nil, fmt.Errorf(`"from" must look like 2026-12-01`)
		}
		from = t
	}
	if in.To != "" {
		t, err := time.Parse(time.DateOnly, in.To)
		if err != nil {
			return nil, fmt.Errorf(`"to" must look like 2026-12-31`)
		}
		to = t
	} else if in.From != "" {
		to = from.AddDate(0, 0, 30)
	}
	if to.Before(from) || to.Sub(from) > 120*24*time.Hour {
		return nil, fmt.Errorf("pick a from and to at most 120 days apart")
	}
	out := []apiRide{}
	for _, o := range a.store.Rides(from, to) {
		out = append(out, a.apiRideOf(o))
	}
	return map[string]any{"from": from.Format(time.DateOnly), "to": to.Format(time.DateOnly), "rides": out}, nil
}

type mcpCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// mcpTop is the n biggest, biggest first.
func mcpTop(m map[string]int, n int) []mcpCount {
	out := make([]mcpCount, 0, len(m))
	for k, v := range m {
		out = append(out, mcpCount{k, v})
	}
	slices.SortFunc(out, func(x, y mcpCount) int {
		if x.Count != y.Count {
			return y.Count - x.Count
		}
		return strings.Compare(x.Name, y.Name)
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

func (a *App) mcpStats(raw json.RawMessage) (any, error) {
	var in struct {
		Weeks int `json:"weeks"`
	}
	if err := mcpArgs(raw, &in); err != nil {
		return nil, err
	}
	if in.Weeks == 0 {
		in.Weeks = 4
	}
	if in.Weeks < 1 || in.Weeks > 26 {
		return nil, fmt.Errorf(`"weeks" must be 1 to 26`)
	}
	all := a.stats.Weeks()
	keys := make([]string, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	slices.Reverse(keys)
	if len(keys) > in.Weeks {
		keys = keys[:in.Weeks]
	}
	weeks := []map[string]any{}
	for _, k := range keys {
		wk := all[k]
		views := map[string]int{}
		for p, s := range wk.Pages {
			views[p] = s.Views
		}
		weeks = append(weeks, map[string]any{
			"week_starting": k, "visitors": wk.Visitors, "views": wk.Views, "visitors_on_phones": wk.Phones,
			"top_pages": mcpTop(views, 10), "came_from": mcpTop(wk.From, 5),
		})
	}
	return map[string]any{"weeks": weeks}, nil
}

func (a *App) mcpSurveys(raw json.RawMessage) (any, error) {
	if err := mcpArgs(raw, &struct{}{}); err != nil {
		return nil, err
	}
	now := time.Now()
	out := []map[string]any{}
	for _, sv := range a.store.Surveys() {
		out = append(out, map[string]any{
			"id": sv.ID, "title": sv.Title, "open": sv.IsOpen(now), "closes": sv.Closes, "members_only": sv.MembersOnly,
			"answers": len(sv.Answers), "questions": len(sv.Questions), "url": a.cfg.SiteURL + sv.Path(),
		})
	}
	return map[string]any{"surveys": out}, nil
}

func (a *App) mcpSurveyResults(raw json.RawMessage) (any, error) {
	var in struct {
		ID int `json:"id"`
	}
	if err := mcpArgs(raw, &in); err != nil {
		return nil, err
	}
	sv, ok := a.store.Survey(in.ID)
	if !ok {
		return nil, fmt.Errorf("no survey %d; list_surveys has the ids", in.ID)
	}
	const maxTexts = 100
	questions := []map[string]any{}
	for _, res := range sv.Results() {
		q := map[string]any{"question": res.Q.Text, "kind": res.Q.KindLabel(), "answered": res.N}
		if len(res.Bars) > 0 {
			choices := []map[string]any{}
			for _, b := range res.Bars {
				choices = append(choices, map[string]any{"choice": b.Label, "count": b.N, "percent": b.Pct})
			}
			q["choices"] = choices
		}
		if res.Average != "" {
			q["average"] = res.Average
		}
		if len(res.Texts) > 0 {
			texts := []string{}
			for i, t := range res.Texts {
				if i == maxTexts {
					break
				}
				texts = append(texts, t.Text)
			}
			q["typed_answers"] = texts
		}
		questions = append(questions, q)
	}
	return map[string]any{
		"id": sv.ID, "title": sv.Title, "open": sv.IsOpen(time.Now()), "closes": sv.Closes,
		"answers": len(sv.Answers), "questions": questions,
	}, nil
}
