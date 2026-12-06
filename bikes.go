package main

import (
	"html/template"
	"regexp"
)

// What bike a ride is for: road, gravel or mountain bike. Whoever adds a ride
// picks it on Add a ride, an admin on the ride or weekly ride form; left on Automatic it's guessed from the
// name and description ("Gravel Explorer", "MTB at Myrtle Point"), else
// road. Rides show it as a chip on their page and a tag on their card, with
// the club's own line drawing of that bike. Events and virtual rides get
// none.

type bikeType struct{ Key, Name, Icon string }

var bikeTypes = []bikeType{
	{"road", "Road", "bike-road"},
	{"gravel", "Gravel", "bike-gravel"},
	{"mtb", "Mountain bike", "bike-mtb"},
}

// bikeNames guess the bike from a ride's words. MoNR and ThONR are the
// Monday and Thursday off-road nights.
var bikeNames = []struct {
	re  *regexp.Regexp
	key string
}{
	{regexp.MustCompile(`(?i)\bmtb\b|\bmountain ?bik|\bsingle ?track|\boff[- ]?road\b|\bmonr\b|\bthonr\b`), "mtb"},
	{regexp.MustCompile(`(?i)\bgravel\b|\bdirt road`), "gravel"},
}

// cleanBike is a bike picked on a form, or "" for Automatic.
func cleanBike(s string) string {
	for _, b := range bikeTypes {
		if b.Key == s {
			return s
		}
	}
	return ""
}

// BikeType is what the ride is for, or nil for an event or a virtual ride.
func (o RideOcc) BikeType() *bikeType {
	if !o.IsRide() || o.IsVirtual() {
		return nil
	}
	key := o.Bike
	for _, n := range bikeNames {
		if key != "" {
			break
		}
		for _, s := range []string{o.Name, o.Details} {
			if n.re.MatchString(s) {
				key = n.key
				break
			}
		}
	}
	for i, b := range bikeTypes {
		if b.Key == key {
			return &bikeTypes[i]
		}
	}
	return &bikeTypes[0]
}

// Svg is the bike's drawing (icons.go).
func (b bikeType) Svg() template.HTML {
	h, _ := icon(b.Icon)
	return h
}

// bikeChoices are the admin form's Bike options.
func bikeChoices() []paceChoice {
	out := []paceChoice{{"", "Automatic"}}
	for _, b := range bikeTypes {
		out = append(out, paceChoice{b.Key, b.Name})
	}
	return out
}
