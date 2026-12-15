package main

import (
	"embed"
	"net/http"
	"strings"
)

//go:embed gamefiles/*
var gameFiles embed.FS

// The game is available by link only. Never expose directory listings.
func raceGame(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Robots-Tag", "noindex, nofollow, noarchive")
	w.Header().Set("Cache-Control", "no-cache")
	file := strings.TrimPrefix(r.URL.Path, "/tnr/")
	if file == "" {
		file = "index.html"
	}
	if strings.Contains(file, "/") || file == "." || file == ".." {
		http.NotFound(w, r)
		return
	}
	http.ServeFileFS(w, r, gameFiles, "gamefiles/"+file)
}
