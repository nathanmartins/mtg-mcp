package deckstats_test

import (
	"math"
	"testing"

	"github.com/nathanmartins/mtg-mcp/internal/deckstats"
)

// tolerance allows for the rounding of logarithms; the expected values come from exact binomial
// coefficients.
const tolerance = 1e-9

func near(got, want float64) bool {
	return math.Abs(got-want) < tolerance
}

func TestHypergeometric(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name                            string
		population, successes, draws, k int
		atLeast                         bool
		want                            float64
	}{
		{"an ace in five cards of 52", 52, 4, 5, 1, true, 0.34115800166220334},
		{"exactly three lands in seven, 37 of 99", 99, 37, 7, 3, false, 0.2911564765070266},
		{"all of a full draw", 10, 10, 10, 10, false, 1},
		{"more hits than successes", 99, 2, 7, 3, false, 0},
		{"more misses than failures", 10, 8, 5, 2, false, 0},
		{"at least none", 99, 37, 7, 0, true, 1},
	}
	for _, tt := range tests {
		got := deckstats.Hypergeometric(tt.population, tt.successes, tt.draws, tt.k)
		if tt.atLeast {
			got = deckstats.AtLeast(tt.population, tt.successes, tt.draws, tt.k)
		}
		if !near(got, tt.want) {
			t.Errorf("%s: got %.12f, want %.12f", tt.name, got, tt.want)
		}
	}
}

func TestLibrary(t *testing.T) {
	t.Parallel()
	deck := deckstats.Library{Cards: 99, Lands: 37}
	tests := []struct {
		name string
		got  float64
		want float64
	}{
		{"two to four lands in the opening hand", deck.LandsBetween(0, 2, 4), 0.748434289876319},
		{"screw by turn 4: at most two lands in 11 cards", deck.Screw(4), 0.1427787904510403},
		{"flood by turn 4: at least seven lands in 11 cards", deck.Flood(4), 0.05919159426897687},
		{"expected lands by turn 4", deck.ExpectedLands(4), 11 * 37.0 / 99},
		{"two pips of a color with 20 sources by turn 3", deck.OnCurve(20, 2, 3), 0.6020791597692381},
		{"every land a source equals the land count alone", deck.OnCurve(37, 1, 3), deck.LandsOnCurve(3)},
		{"three lands in ten cards", deck.LandsOnCurve(3), 0.8003800728296948},
		{"one pip with ten sources on turn 1", deck.OnCurve(10, 1, 1), 0.5874713963114955},
		{"free spells", deck.OnCurve(0, 0, 0), 1},
		{"more sources than lands are capped", deck.OnCurve(50, 1, 3), deck.LandsOnCurve(3)},
	}
	for _, tt := range tests {
		if !near(tt.got, tt.want) {
			t.Errorf("%s: got %.12f, want %.12f", tt.name, tt.got, tt.want)
		}
	}
}

func TestLibraryCapsCardsSeen(t *testing.T) {
	t.Parallel()
	small := deckstats.Library{Cards: 10, Lands: 4}
	if got := small.LandsOnCurve(4); !near(got, 1) {
		t.Errorf("drawing the whole library: got %v, want 1", got)
	}
	if got := small.Seen(4); got != 10 {
		t.Errorf("Seen(4) = %d, want the library size 10", got)
	}
	if got, want := [2]int{deckstats.ScrewLands(1), deckstats.FloodLands(4)}, [2]int{0, 7}; got != want {
		t.Errorf("ScrewLands(1), FloodLands(4) = %v, want %v", got, want)
	}
	if got := (deckstats.Library{}).ExpectedLands(3); got != 0 {
		t.Errorf("empty library: got %v, want 0", got)
	}
}
