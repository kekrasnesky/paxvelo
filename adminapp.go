package main

import (
	"encoding/json"
	"net/http"
)

// The installed app shares the portal dashboard, plus notification settings
// for this phone and a server-rendered fallback for the search box.
const adminAppPath = "/admin/app"

type adminAppView struct {
	Kinds   []struct{ Key, Label string }
	PushKey string
	Search  *appHits
}

func (a *App) adminAppPage(w http.ResponseWriter, r *http.Request) {
	v := a.homeView(r)
	v.Tab = "app"
	v.App = &adminAppView{Search: a.appSearch(r.URL.Query().Get("q"))}
	if u, ok := a.currentAdmin(r); ok && u.ID != 0 {
		v.App.Kinds, v.App.PushKey = a.alertKinds(r), a.store.PushPublicKey()
	}
	a.renderAdmin(w, r, http.StatusOK, "admin-app", v)
}

// adminManifest is /admin-app.webmanifest. It sits outside /admin because
// browsers fetch manifests without the login cookie.
func (a *App) adminManifest(w http.ResponseWriter, r *http.Request) {
	type icon struct {
		Src     string `json:"src"`
		Sizes   string `json:"sizes"`
		Type    string `json:"type"`
		Purpose string `json:"purpose,omitempty"`
	}
	type shortcut struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	m := struct {
		ID         string     `json:"id"`
		Name       string     `json:"name"`
		ShortName  string     `json:"short_name"`
		StartURL   string     `json:"start_url"`
		Scope      string     `json:"scope"`
		Display    string     `json:"display"`
		Background string     `json:"background_color"`
		Theme      string     `json:"theme_color"`
		Icons      []icon     `json:"icons"`
		Shortcuts  []shortcut `json:"shortcuts"`
	}{
		ID: adminAppPath, Name: siteName + " Admin", ShortName: "PV Admin",
		StartURL: adminAppPath + "?app=1", Scope: "/admin", Display: "standalone", Background: "#f3f3f1", Theme: "#161616",
		Icons: []icon{
			{"/static/img/admin-192.png", "192x192", "image/png", "any"},
			{"/static/img/admin-512.png", "512x512", "image/png", "any"},
			{"/static/img/admin-192.png", "192x192", "image/png", "maskable"},
			{"/static/img/admin-512.png", "512x512", "image/png", "maskable"},
		},
		Shortcuts: []shortcut{{"Calendar", "/admin/calendar?app=1"}, {"Members", "/admin/members?app=1"}, {"Requests", requestsPath + "?app=1"}},
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	json.NewEncoder(w).Encode(m)
}
