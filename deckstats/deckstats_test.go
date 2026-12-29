package deckstats_test

import (
	"math"
	"slices"
	"testing"

	"github.com/nathanmartins/mtg-mcp/v4/deckstats"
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

// oneColor returns the chance to cast a card with pips of a single color that sources lands make.
func oneColor(library deckstats.Library, sources, pips, manaValue int) float64 {
	return library.CastOnCurve(landCounts{white: sources}, slices.Repeat([]deckstats.ColorSet{white}, pips), manaValue)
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
		{"two pips of a color with 20 sources by turn 3", oneColor(deck, 20, 2, 3), 0.6020791597692381},
		{"every land a source equals the land count alone", oneColor(deck, 37, 1, 3), deck.LandsOnCurve(3)},
		{"three lands in ten cards", deck.LandsOnCurve(3), 0.8003800728296948},
		{"one pip with ten sources on turn 1", oneColor(deck, 10, 1, 1), 0.5874713963114955},
		{"free spells", oneColor(deck, 0, 0, 0), 1},
		{"more sources than lands are capped", oneColor(deck, 50, 1, 3), deck.LandsOnCurve(3)},
	}
	for _, tt := range tests {
		if !near(tt.got, tt.want) {
			t.Errorf("%s: got %.12f, want %.12f", tt.name, tt.got, tt.want)
		}
	}
}

// TestLibraryOnThePlay checks a 60-card deck of 24 lands whose player goes first and so sees one card
// fewer by each turn.
func TestLibraryOnThePlay(t *testing.T) {
	t.Parallel()
	play := deckstats.Library{Cards: 60, Lands: 24, OnThePlay: true}
	draw := deckstats.Library{Cards: 60, Lands: 24}
	tests := []struct {
		name string
		got  float64
		want float64
	}{
		{"two to four lands in the opening hand", play.LandsBetween(0, 2, 4), 0.7745670429727153},
		{"screw by turn 4 on the play: at most two lands in 10 cards", play.Screw(4), 0.14411591696024395},
		{"screw by turn 4 on the draw: at most two lands in 11 cards", draw.Screw(4), 0.09537444753306601},
		{"flood by turn 4 on the play: at least seven lands in 10 cards", play.Flood(4), 0.03957290499420778},
		{"expected lands by turn 4 on the play", play.ExpectedLands(4), 4},
		{"three lands in nine cards", play.LandsOnCurve(3), 0.7886544700367519},
		{"two pips of a color with 14 sources by turn 3", oneColor(play, 14, 2, 3), 0.6269795437393147},
	}
	for _, tt := range tests {
		if !near(tt.got, tt.want) {
			t.Errorf("%s: got %.12f, want %.12f", tt.name, tt.got, tt.want)
		}
	}
	for turn, want := range []int{7, 7, 8, 9, 10} {
		if got := play.Seen(turn); got != want {
			t.Errorf("Seen(%d) on the play = %d, want %d", turn, got, want)
		}
	}
}

// TestLibraryHolding checks the odds of a player who holds the card to cast: the other nine of ten cards
// seen by turn 3 come from the 98 other cards. The expected values come from binomial coefficients.
func TestLibraryHolding(t *testing.T) {
	t.Parallel()
	deck := deckstats.Library{Cards: 99, Lands: 37}
	play := deckstats.Library{Cards: 60, Lands: 24, OnThePlay: true}
	for _, tt := range []struct {
		name      string
		got, want float64
	}{
		{"three lands by turn 3", deck.Holding().LandsOnCurve(3), 0.7351044448553129},
		{"three lands by turn 3 on the play", play.Holding().LandsOnCurve(3), 0.7145773964501086},
		{"two pips of a color with 20 sources by turn 3", oneColor(deck.Holding(), 20, 2, 3), 0.5334496591887665},
		{"screw by turn 4", deck.Holding().Screw(4), 0.19228558694846465},
	} {
		if !near(tt.got, tt.want) {
			t.Errorf("%s: got %.12f, want %.12f", tt.name, tt.got, tt.want)
		}
	}
	if got := deck.Holding().Seen(3); got != 10 {
		t.Errorf("Seen(3) = %d, want 10 with the card held", got)
	}
	lands := deckstats.Library{Cards: 5, Lands: 5}
	if got := lands.Holding(); got != lands {
		t.Errorf("a library of lands has no card to hold, got %+v", got)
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
