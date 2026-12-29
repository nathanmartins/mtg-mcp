package deckstats_test

import (
	"math"
	"math/bits"
	"testing"

	"github.com/nathanmartins/mtg-mcp/v4/deckstats"
)

// The colors of the tests, one bit each.
const (
	white deckstats.ColorSet = 1 << iota
	blue
	black
	red
	green
	colorless
)

type landCounts = map[deckstats.ColorSet]int

// basicsDeck has many basic lands, dualsDeck many lands of two and three colors.
func basicsDeck() landCounts {
	return landCounts{
		white: 9, blue: 8, black: 8, white | blue: 3, blue | black: 3, white | black: 3, white | blue | black: 3,
	}
}

func dualsDeck() landCounts {
	return landCounts{
		white: 4, blue: 3, black: 3, white | blue: 6, blue | black: 6, white | black: 5, white | blue | black: 10,
	}
}

// fiveColorDeck has every kind of land there can be, the worst case for the number of states.
func fiveColorDeck() landCounts {
	lands := landCounts{}
	for makes := white; makes < colorless; makes++ {
		lands[makes] = 1
	}
	for color := white; color < colorless; color <<= 1 {
		lands[color]++
	}
	return lands
}

// TestCastOnCurve compares with reference values that were checked against random samples. They are
// rounded to a tenth of a percent.
func TestCastOnCurve(t *testing.T) {
	t.Parallel()
	twoColors := landCounts{white: 12, blue: 12, white | blue: 10, colorless: 3}
	fewBlack := landCounts{
		white: 14, blue: 8, black: 4, white | blue: 5, blue | black: 2, white | black: 2, white | blue | black: 2,
	}
	either := white | blue
	deck := deckstats.Library{Cards: 99, Lands: 37}
	for _, tt := range []struct {
		name  string
		lands landCounts
		pips  []deckstats.ColorSet
		value int
		want  float64
	}{
		{"basics, {W}{U}{B}", basicsDeck(), []deckstats.ColorSet{white, blue, black}, 3, 0.607},
		{"basics, {1}{W}{U}{B}", basicsDeck(), []deckstats.ColorSet{white, blue, black}, 4, 0.564},
		{"basics, {W}{W}{U}{B}", basicsDeck(), []deckstats.ColorSet{white, white, blue, black}, 4, 0.434},
		{
			"basics, {W}{W}{U}{U}{B}{B}", basicsDeck(),
			[]deckstats.ColorSet{white, white, blue, blue, black, black}, 6, 0.232,
		},
		{"duals, {W}{U}{B}", dualsDeck(), []deckstats.ColorSet{white, blue, black}, 3, 0.763},
		{"duals, {W}{W}{U}{B}", dualsDeck(), []deckstats.ColorSet{white, white, blue, black}, 4, 0.605},
		{"two colors, {W}{U}", twoColors, []deckstats.ColorSet{white, blue}, 2, 0.803},
		{"two colors, {W}{W}{U}{U}", twoColors, []deckstats.ColorSet{white, white, blue, blue}, 4, 0.486},
		{"two colors, {W/U}{W/U}", twoColors, []deckstats.ColorSet{either, either}, 2, 0.882},
		{"few black, {W}{U}{B}", fewBlack, []deckstats.ColorSet{white, blue, black}, 3, 0.506},
		{"few black, {1}{W}{U}", fewBlack, []deckstats.ColorSet{white, blue}, 3, 0.506 + 0.213},
		{"few black, {1}{W}{B}", fewBlack, []deckstats.ColorSet{white, black}, 3, 0.506 + 0.067},
		{"few black, {1}{U}{B}", fewBlack, []deckstats.ColorSet{blue, black}, 3, 0.506 + 0.020},
	} {
		// The last three add up two rounded figures.
		if got := deck.CastOnCurve(tt.lands, tt.pips, tt.value); math.Abs(got-tt.want) > 0.0011 {
			t.Errorf("%s: got %.4f, want %.3f", tt.name, got, tt.want)
		}
	}
}

// payable reports whether different lands can pay the pips, by trying every land for the first pip.
func payable(lands, pips []deckstats.ColorSet) bool {
	if len(pips) == 0 {
		return true
	}
	for i, land := range lands {
		if land&pips[0] == 0 {
			continue
		}
		rest := append(append([]deckstats.ColorSet{}, lands[:i]...), lands[i+1:]...)
		if payable(rest, pips[1:]) {
			return true
		}
	}
	return false
}

// castByCounting goes through all hands of a small library and counts those that can cast the card.
func castByCounting(library deckstats.Library, sources landCounts, pips []deckstats.ColorSet, value int) float64 {
	var lands []deckstats.ColorSet
	for makes, count := range sources {
		for range count {
			lands = append(lands, makes)
		}
	}
	for len(lands) < library.Lands {
		lands = append(lands, 0)
	}
	hands, castable := 0, 0
	for hand := range uint(1) << library.Cards {
		if bits.OnesCount(hand) != library.Seen(value) {
			continue
		}
		hands++
		var drawn []deckstats.ColorSet
		for i, land := range lands {
			if hand&(1<<i) != 0 {
				drawn = append(drawn, land)
			}
		}
		if len(drawn) >= max(value, len(pips)) && payable(drawn, pips) {
			castable++
		}
	}
	return float64(castable) / float64(hands)
}

func TestCastOnCurveAgainstAllHands(t *testing.T) {
	t.Parallel()
	mixed := landCounts{white: 1, blue: 2, white | blue: 1, blue | black: 1, white | blue | black: 1, colorless: 1}
	fiveColors := landCounts{
		white: 1, white | blue: 1, black | red: 1, green: 1, red | green: 1, white | blue | black | red | green: 1,
		blue: 1,
	}
	play := deckstats.Library{Cards: 15, Lands: 8, OnThePlay: true}
	draw := deckstats.Library{Cards: 14, Lands: 7}
	for name, tt := range map[string]struct {
		library deckstats.Library
		lands   landCounts
		pips    []deckstats.ColorSet
		value   int
	}{
		"no pips":                 {play, mixed, nil, 3},
		"one color twice":         {play, mixed, []deckstats.ColorSet{white, white}, 3},
		"three colors":            {play, mixed, []deckstats.ColorSet{white, blue, black}, 3},
		"three colors, multi":     {draw, mixed, []deckstats.ColorSet{white, blue, black}, 4},
		"hybrid":                  {play, mixed, []deckstats.ColorSet{white | black, white | black}, 2},
		"hybrid beside its color": {play, mixed, []deckstats.ColorSet{white | blue, white, black}, 3},
		"overlapping hybrids":     {play, mixed, []deckstats.ColorSet{white | blue, blue | black, white | black}, 3},
		"colorless":               {play, mixed, []deckstats.ColorSet{colorless, blue}, 4},
		"colorless hybrids": {
			play, mixed, []deckstats.ColorSet{colorless | white, colorless | blue, colorless | black}, 3,
		},
		"five colors":            {draw, fiveColors, []deckstats.ColorSet{white, blue, black, red, green}, 5},
		"more pips than value":   {play, mixed, []deckstats.ColorSet{white, blue, blue}, 1},
		"a color no land makes":  {play, mixed, []deckstats.ColorSet{red}, 2},
		"more lands than drawn":  {play, mixed, []deckstats.ColorSet{blue}, 9},
		"the whole library seen": {draw, mixed, []deckstats.ColorSet{white, blue, black}, 7},
	} {
		want := castByCounting(tt.library, tt.lands, tt.pips, tt.value)
		if got := tt.library.CastOnCurve(tt.lands, tt.pips, tt.value); !near(got, want) {
			t.Errorf("%s: got %.12f, want %.12f", name, got, want)
		}
	}
}

// paysOnCurve reports whether the lands drawn pay the pips on curve with one that is untapped, by trying
// each untapped land for the generic mana and for each pip.
func paysOnCurve(lands []deckstats.ColorSet, untapped []bool, pips []deckstats.ColorSet, value int) bool {
	needed := max(value, len(pips))
	if len(lands) < needed || needed == 0 {
		return needed == 0
	}
	without := func(sets []deckstats.ColorSet, i int) []deckstats.ColorSet {
		return append(append([]deckstats.ColorSet{}, sets[:i]...), sets[i+1:]...)
	}
	for i, land := range lands {
		if !untapped[i] {
			continue
		}
		if len(pips) < needed && payable(without(lands, i), pips) {
			return true
		}
		for j, pip := range pips {
			if land&pip != 0 && payable(without(lands, i), without(pips, j)) {
				return true
			}
		}
	}
	return false
}

// castTappedByCounting is castByCounting with the first of the lands, as many as tapped, entering tapped.
func castTappedByCounting(
	library deckstats.Library, lands []deckstats.ColorSet, tapped int, pips []deckstats.ColorSet, value int,
) float64 {
	hands, castable := 0, 0
	for hand := range uint(1) << library.Cards {
		if bits.OnesCount(hand) != library.Seen(value) {
			continue
		}
		hands++
		var drawn []deckstats.ColorSet
		var untapped []bool
		for i, land := range lands {
			if hand&(1<<i) != 0 {
				drawn, untapped = append(drawn, land), append(untapped, i >= tapped)
			}
		}
		if paysOnCurve(drawn, untapped, pips, value) {
			castable++
		}
	}
	return float64(castable) / float64(hands)
}

func TestCastOnCurveTappedAgainstAllHands(t *testing.T) {
	t.Parallel()
	lands := []deckstats.ColorSet{white | blue, blue | black, colorless, white, blue, blue, white | blue | black, 0}
	count := func(some []deckstats.ColorSet) landCounts {
		counts := landCounts{}
		for _, land := range some {
			counts[land]++
		}
		return counts
	}
	costs := [][]deckstats.ColorSet{
		nil, {blue}, {colorless}, {blue, blue}, {white, blue}, {white | blue, blue | black}, {white, blue, black},
	}
	for _, library := range []deckstats.Library{
		{Cards: 13, Lands: len(lands), OnThePlay: true},
		{Cards: 12, Lands: len(lands)},
	} {
		for _, tapped := range []int{0, 1, 3, 5, len(lands)} {
			for _, pips := range costs {
				for value := range 5 {
					want := castTappedByCounting(library, lands, tapped, pips, value)
					got := library.CastOnCurveTapped(count(lands), count(lands[:tapped]), pips, value)
					if !near(got, want) {
						t.Errorf("%d cards, %d tapped, pips %v, mana value %d: got %.12f, want %.12f",
							library.Cards, tapped, pips, value, got, want)
					}
				}
			}
		}
	}
}

// TestCastOnCurveLargeLibrary checks that the odds stay finite where the number of hands does not fit
// a float.
func TestCastOnCurveLargeLibrary(t *testing.T) {
	t.Parallel()
	deck := deckstats.Library{Cards: 4000, Lands: 1600}
	lands := landCounts{white: 500, blue: 500, white | blue: 600}
	got := deck.CastOnCurve(lands, []deckstats.ColorSet{white, blue}, 1000)
	if want := deck.LandsOnCurve(1000); math.IsNaN(got) || got > want || !near(got, want) {
		t.Errorf("got %v, want the lands alone, %v: a thousand lands have both colors", got, want)
	}
}

// BenchmarkCastOnCurve measures the worst cases: every kind of land, for one and for two pips of each of
// five colors.
func BenchmarkCastOnCurve(b *testing.B) {
	deck := deckstats.Library{Cards: 99, Lands: 36}
	lands := fiveColorDeck()
	one := []deckstats.ColorSet{white, blue, black, red, green}
	b.Run("WUBRG", func(b *testing.B) {
		for b.Loop() {
			deck.CastOnCurve(lands, one, len(one))
		}
	})
	two := append(append([]deckstats.ColorSet{}, one...), one...)
	b.Run("WWUUBBRRGG", func(b *testing.B) {
		for b.Loop() {
			deck.CastOnCurve(lands, two, len(two))
		}
	})
}
