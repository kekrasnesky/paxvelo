package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
)

// Drawn signatures are PNG files in data/signatures, one per signed waiver
// (waiver-<id>.png, ride-<id>.png), not in the data file: a drawing is most of
// a waiver's size, and the data file is rewritten on every change. A waiver
// says it has one with Drawn. A drawing still in the data file (one signed
// before this, a restored backup, or one whose file couldn't be written) is
// moved out when the site starts; until then it's served from there.

const (
	sigWaiver = "waiver"
	sigRide   = "ride"
)

func (s *Store) signaturesDir() string { return filepath.Join(filepath.Dir(s.path), "signatures") }

func (s *Store) signatureFile(kind string, id int) string {
	return filepath.Join(s.signaturesDir(), fmt.Sprintf("%s-%d.png", kind, id))
}

// fileDrawing writes a drawing that's in the data file to its own file, and
// drops it from the data file once it's safely there. If the file can't be
// written, the drawing stays where it is. Callers hold s.mu.
func (s *Store) fileDrawing(kind string, id int, drawing *[]byte, drawn *bool) (moved bool) {
	if len(*drawing) == 0 {
		return false
	}
	*drawn = true
	if err := writeFileSafely(s.signatureFile(kind, id), *drawing); err != nil {
		log.Printf("saving the signature on %s waiver %d: %v", kind, id, err)
		return false
	}
	*drawing = nil
	return true
}

// fileDrawings moves every drawing still in the data file to its own file.
// Callers hold s.mu.
func (s *Store) fileDrawings() (n int) {
	for _, w := range s.d.Waivers {
		if s.fileDrawing(sigWaiver, w.ID, &w.Drawing, &w.Drawn) {
			n++
		}
	}
	for _, w := range s.d.RideWaivers {
		if s.fileDrawing(sigRide, w.ID, &w.Drawing, &w.Drawn) {
			n++
		}
	}
	return n
}

// readDrawing returns a waiver's drawn signature: the one in the data file
// if it's still there, otherwise its file.
func (s *Store) readDrawing(kind string, id int, inline []byte, drawn bool) ([]byte, bool) {
	if len(inline) > 0 {
		return inline, true
	}
	if !drawn {
		return nil, false
	}
	b, err := os.ReadFile(s.signatureFile(kind, id))
	if err != nil {
		log.Printf("reading the signature on %s waiver %d: %v", kind, id, err)
		return nil, false
	}
	return b, true
}

// WaiverDrawing returns the signature drawn on a waiver.
func (s *Store) WaiverDrawing(id int) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.d.Waivers {
		if w.ID == id {
			return s.readDrawing(sigWaiver, id, w.Drawing, w.Drawn)
		}
	}
	return nil, false
}

// RideWaiverDrawing returns the signature drawn on a ride waiver.
func (s *Store) RideWaiverDrawing(id int) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.d.RideWaivers {
		if w.ID == id {
			return s.readDrawing(sigRide, id, w.Drawing, w.Drawn)
		}
	}
	return nil, false
}

// embedDrawings puts the drawings back into a copy of the club data, for the
// downloadable backup: one file that has everything. Restoring it moves them
// out again. Callers hold s.mu.
func (s *Store) embedDrawings(d *storeData) {
	d.Waivers = make([]*Waiver, len(s.d.Waivers))
	for i, w := range s.d.Waivers {
		c := *w
		c.Drawing, _ = s.readDrawing(sigWaiver, c.ID, c.Drawing, c.Drawn)
		d.Waivers[i] = &c
	}
	d.RideWaivers = make([]*RideWaiver, len(s.d.RideWaivers))
	for i, w := range s.d.RideWaivers {
		c := *w
		c.Drawing, _ = s.readDrawing(sigRide, c.ID, c.Drawing, c.Drawn)
		d.RideWaivers[i] = &c
	}
}

// removeDrawing deletes a deleted waiver's signature file.
func (s *Store) removeDrawing(kind string, id int) {
	if err := os.Remove(s.signatureFile(kind, id)); err != nil && !os.IsNotExist(err) {
		log.Printf("removing the signature on %s waiver %d: %v", kind, id, err)
	}
}

// writeFileSafely writes a file the way save writes the data file: to a
// temp file, flushed to disk, then renamed over the old one.
func writeFileSafely(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
