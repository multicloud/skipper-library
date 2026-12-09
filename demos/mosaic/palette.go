package main

import "fmt"

// colour is a tile background and the text colour drawn on it.
type colour struct {
	BG string `json:"bg"`
	FG string `json:"fg"`
}

type palette struct {
	name    string
	colours []colour
}

// fallback colour for a pod index beyond the palette length.
var fallback = colour{BG: "#6a1b9a", FG: "#ffffff"}

// noAnswer is the colour of a tile whose renderer call failed. No pod colour uses it.
var noAnswer = colour{BG: "#212121", FG: "#ffffff"}

var palettes = map[string]palette{
	"ocean": {name: "ocean", colours: []colour{
		{BG: "#0d47a1", FG: "#ffffff"}, // deep blue
		{BG: "#4dd0e1", FG: "#000000"}, // light teal
		{BG: "#00695c", FG: "#ffffff"}, // dark teal-green
		{BG: "#9fa8da", FG: "#000000"}, // light indigo
	}},
	"sunset": {name: "sunset", colours: []colour{
		{BG: "#b71c1c", FG: "#ffffff"}, // deep red
		{BG: "#ffb74d", FG: "#000000"}, // light orange
		{BG: "#795548", FG: "#ffffff"}, // brown
		{BG: "#fff176", FG: "#000000"}, // light yellow
	}},
}

// paletteByName returns the named palette. An empty name selects ocean.
// An unknown name is an error: the web service must not start.
func paletteByName(name string) (palette, error) {
	if name == "" {
		name = "ocean"
	}
	p, ok := palettes[name]
	if !ok {
		return palette{}, fmt.Errorf("unknown PALETTE %q: use ocean or sunset", name)
	}
	return p, nil
}

func (p palette) colourFor(i int) colour {
	if i < 0 || i >= len(p.colours) {
		return fallback
	}
	return p.colours[i]
}
