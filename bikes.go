package main

import (
	"html/template"
	"regexp"
)

// What bike a ride is for: road, gravel or mountain bike. Whoever adds a ride
// picks it on Add a ride, an admin on the ride or weekly ride form; left on Automatic it's guessed from the
// name and description ("Gravel Explorer", "MTB at Myrtle Point"), else
// road. Rides show it as a chip on their page, in their card's square and
// before their time in calendar lists, with the club's own drawing of that
// bike. Events and virtual rides get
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
	return bikeOf(o.Bike, o.Name, o.Details)
}

// BikeType is what a weekly ride is for, like RideOcc.BikeType.
func (s RideSeries) BikeType() *bikeType {
	if s.Kind != "" || s.IsVirtual() {
		return nil
	}
	return bikeOf(s.Bike, s.Name, s.Details)
}

// bikeOf is the picked bike, else the one its words name, else road.
func bikeOf(key string, words ...string) *bikeType {
	for _, n := range bikeNames {
		if key != "" {
			break
		}
		for _, s := range words {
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
	if b.Icon == "" {
		return ""
	}
	h, _ := icon(b.Icon)
	return h
}

// bikeChoices are the admin form's Bike options: Automatic, then each bike.
func bikeChoices() []bikeType { return append([]bikeType{{"", "Automatic", ""}}, bikeTypes...) }
