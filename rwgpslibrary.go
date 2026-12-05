package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"time"
)

// The Ride with GPS route library: the public routes on the account whose
// keys are on Security → Connections, read daily (rwgpsLoop) and after the
// keys are saved, join the club's routes in the Route box's list
// (Store.ClubRoutes), so a leader can pick one instead of pasting a link.
// Only public ones: the list shows on the public add-a-ride form.

type RWGPSLibrary struct {
	Routes []Route   `json:"routes,omitempty"`
	At     time.Time `json:"at,omitzero"`
}

func (s *Store) SetRWGPSLibrary(l RWGPSLibrary) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.RWGPSLibrary = l
	return s.save()
}

func (s *Store) rwgpsLibraryHas() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.d.RWGPSLibrary.Routes) > 0
}

func (s *Store) rwgpsLibraryDue() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Since(s.d.RWGPSLibrary.At) > 24*time.Hour
}

// readRWGPSLibrary reads the account's public routes, up to 1,000.
func (a *App) readRWGPSLibrary(ctx context.Context) error {
	key, token := a.rwgpsCreds()
	if key == "" || token == "" { // no keys: no list
		if a.store.rwgpsLibraryHas() {
			return a.store.SetRWGPSLibrary(RWGPSLibrary{})
		}
		return nil
	}
	lib := RWGPSLibrary{At: time.Now().UTC()}
	for page := 1; page <= 5; page++ {
		req, err := http.NewRequestWithContext(ctx, "GET", rwgpsBase+"/api/v1/routes.json?visibility=public&archived=false&page_size=200&page="+strconv.Itoa(page), nil)
		if err != nil {
			return err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("x-rwgps-api-key", key)
		req.Header.Set("x-rwgps-auth-token", token)
		res, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
		if err != nil {
			return err
		}
		var list struct {
			Routes []struct {
				ID            json.Number `json:"id"`
				Name          string      `json:"name"`
				Distance      float64     `json:"distance"`
				ElevationGain float64     `json:"elevation_gain"`
				Visibility    string      `json:"visibility"`
			} `json:"routes"`
			Meta struct {
				Pagination struct {
					Next string `json:"next_page_url"`
				} `json:"pagination"`
			} `json:"meta"`
		}
		if res.StatusCode != http.StatusOK {
			err = fmt.Errorf("ride with gps answered %s", res.Status)
		} else {
			err = json.NewDecoder(http.MaxBytesReader(nil, res.Body, 8<<20)).Decode(&list)
		}
		res.Body.Close()
		if err != nil {
			return err
		}
		for _, r := range list.Routes {
			if r.Visibility != "public" || r.ID.String() == "" || cleanName(r.Name) == "" {
				continue
			}
			lib.Routes = append(lib.Routes, Route{ID: rwgpsPrefix + r.ID.String(), Name: cleanName(r.Name), Distance: r.Distance, Elevation: r.ElevationGain, Checked: lib.At})
		}
		if list.Meta.Pagination.Next == "" {
			break
		}
	}
	return a.store.SetRWGPSLibrary(lib)
}

// readRWGPSLibraryNow reads the library, logging a problem.
func (a *App) readRWGPSLibraryNow() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := a.readRWGPSLibrary(ctx); err != nil {
		log.Printf("rwgps library: %v", err)
	}
}

// sortRoutes puts the Route box's list in name order.
func sortRoutes(rs []Route) {
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].Name < rs[j].Name })
}
