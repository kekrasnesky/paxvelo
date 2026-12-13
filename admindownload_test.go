package main

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// Every admin link to a file (spreadsheet, CSV, backup, photo download)
// says download, so the iPhone home screen app opens it in a sheet with
// Done instead of in place of the page, where there is no way back.
func TestAdminDownloadsOpenInASheet(t *testing.T) {
	files, _ := fs.Glob(webFS, "web/templates/admin*.html")
	// a href may hold template actions with quotes in them: {{if eq .Show "rides"}}
	href := `(?:[^"{]|\{\{[^}]*\}\})*`
	link := regexp.MustCompile(`<a [^>]*href="(/admin/` + href + `(?:\.csv|\.xlsx|\.md|backup|download=1)` + href + `)"[^>]*>`)
	n := 0
	for _, f := range files {
		b, _ := webFS.ReadFile(f)
		for _, m := range link.FindAllStringSubmatch(string(b), -1) {
			n++
			if !regexp.MustCompile(`\sdownload[\s>]`).MatchString(m[0]) {
				t.Errorf("%s: %s has no download attribute", f, m[1])
			}
		}
	}
	if n < 11 {
		t.Errorf("found %d download links; the pattern may be out of date", n)
	}
	frame, _ := webFS.ReadFile("web/templates/admin.html")
	if !strings.Contains(string(frame), `if(navigator.standalone===true)document.querySelectorAll('a[download]')`) {
		t.Error("admin.html should open downloads in a sheet in the home screen app")
	}
}
