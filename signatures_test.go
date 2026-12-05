package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A drawing kept in the data file (signed before signatures had files, or a
// restored backup) moves to its own file when the site starts; the data file
// then only says it was drawn, and the downloadable backup puts it back.
func TestSignaturesMoveOut(t *testing.T) {
	dir := t.TempDir()
	png, _ := signatureImage(testSignature(false))
	old, _ := json.Marshal(map[string]any{
		"waivers":      []map[string]any{{"id": 1, "member_id": 1, "year": 2026, "signature": "A Rider", "drawing": png}, {"id": 2, "member_id": 1, "year": 2025, "signature": "A Rider"}},
		"ride_waivers": []map[string]any{{"id": 1, "name": "Guest", "email": "g@example.com", "signature": "Guest", "drawing": png}},
	})
	if err := os.WriteFile(filepath.Join(dir, "paxvelo.json"), old, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(s.path)
	if strings.Contains(string(data), `"drawing"`) || strings.Count(string(data), `"drawn": true`) != 2 {
		t.Fatalf("the data file should say drawn, without the drawings")
	}
	for _, f := range []string{s.signatureFile(sigWaiver, 1), s.signatureFile(sigRide, 1)} {
		if b, err := os.ReadFile(f); err != nil || !bytes.Equal(b, png) {
			t.Errorf("%s: %v", f, err)
		}
	}
	if b, ok := s.WaiverDrawing(1); !ok || !bytes.Equal(b, png) {
		t.Error("the waiver's drawing")
	}
	if _, ok := s.WaiverDrawing(2); ok {
		t.Error("a typed signature has no drawing")
	}
	if b, ok := s.RideWaiverDrawing(1); !ok || !bytes.Equal(b, png) {
		t.Error("the ride waiver's drawing")
	}

	snap, _ := s.Snapshot()
	var back storeData
	if err := json.Unmarshal(snap, &back); err != nil || !bytes.Equal(back.Waivers[0].Drawing, png) || !bytes.Equal(back.RideWaivers[0].Drawing, png) {
		t.Fatal("the downloadable backup should have the drawings")
	}
	if len(s.d.Waivers[0].Drawing) != 0 {
		t.Error("the backup shouldn't put drawings back into the data file")
	}

	if err := s.DeleteWaiver(1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.signatureFile(sigWaiver, 1)); !os.IsNotExist(err) {
		t.Error("a deleted waiver's signature file should go too")
	}
}
