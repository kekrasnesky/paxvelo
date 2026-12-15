package main

import (
	"log"
	"net/http"
)

// The dark look: a signed-in member can turn the public site charcoal from
// their membership page. It's kept on their record and rides in the pv_in
// cookie (signedInMarkValue), which layout.html's first script reads before
// the page draws, so every device they're signed in on matches and signing
// out puts the light look back. The colours are tokens.css's html.dark block.

// SetDark saves a member's look.
func (s *Store) SetDark(id int, on bool) (Member, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.byID(id)
	if m == nil {
		return Member{}, false, nil
	}
	previous := m.Dark
	m.Dark = on
	if err := s.save(); err != nil {
		m.Dark = previous
		return *m, true, err
	}
	return *m, true, nil
}

// saveLook is the Dark mode switch on the membership page. It changes the
// signed-in member's look, so it needs the sign-in, not the page's link.
func (a *App) saveLook(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if !sameOrigin(r) {
		http.Error(w, "Blocked a request from another website.", http.StatusForbidden)
		return
	}
	me, ok := a.signedIn(r)
	if !ok {
		http.Redirect(w, r, "/signin?next=/membership", http.StatusSeeOther)
		return
	}
	m, ok, err := a.store.SetDark(me.ID, r.PostFormValue("dark") != "")
	if err != nil {
		log.Printf("look: %v", err)
	}
	if ok {
		a.setSignedInMark(w, m, int(signinMaxAge.Seconds()))
	}
	if autosaved(r) && ok && err == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/membership#look", http.StatusSeeOther)
}

// autosaved is a switch saving in the background (site.js): it wants a plain
// 204 when it worked. The browser restores the last saved state on failure.
func autosaved(r *http.Request) bool { return r.Header.Get("X-Autosave") != "" }
