// Package deckstats computes the odds of drawing a deck's lands, by the hypergeometric
// distribution: the chance of a number of hits when drawing without replacement.
package deckstats

import "math"

// OpeningHand is the number of cards in the opening hand. Mulligans are not modelled.
const OpeningHand = 7

const (
	// screwDrops is how many land drops behind counts as mana screw.
	screwDrops = 2
	// floodLands is how many lands beyond the land drops count as mana flood.
	floodLands = 3
)

// CardsSeen returns how many cards a player has seen by their turn: the opening hand and one draw
// per turn. In a multiplayer game no player skips the first draw (rule 103.8c).
func CardsSeen(turn int) int {
	return OpeningHand + turn
}

// Hypergeometric returns the chance of exactly hits successes among draws cards, drawn without
// replacement from population cards of which successes are successes.
func Hypergeometric(population, successes, draws, hits int) float64 {
	if hits < 0 || hits > successes || hits > draws || draws-hits > population-successes {
		return 0
	}
	return math.Exp(logChoose(successes, hits) + logChoose(population-successes, draws-hits) -
		logChoose(population, draws))
}

// AtLeast returns the chance of at least hits successes; see Hypergeometric.
func AtLeast(population, successes, draws, hits int) float64 {
	if hits <= 0 {
		return 1
	}
	total := 0.0
	for k := hits; k <= min(successes, draws); k++ {
		total += Hypergeometric(population, successes, draws, k)
	}
	return min(total, 1)
}

// AtMost returns the chance of at most hits successes; see Hypergeometric.
func AtMost(population, successes, draws, hits int) float64 {
	if hits < 0 {
		return 0
	}
	return max(1-AtLeast(population, successes, draws, hits+1), 0)
}

// logChoose returns the natural logarithm of n choose k, which stays finite for decks of any size.
func logChoose(n, k int) float64 {
	if k < 0 || k > n {
		return math.Inf(-1)
	}
	a, _ := math.Lgamma(float64(n + 1))
	b, _ := math.Lgamma(float64(k + 1))
	c, _ := math.Lgamma(float64(n - k + 1))
	return a - b - c
}

// Library is a deck to draw from: its size and how many of its cards are lands.
type Library struct {
	Cards int
	Lands int
	// OnThePlay skips the draw of the first turn, as for the starting player of a two-player game
	// (rule 103.8a). Without it every turn draws a card, as in multiplayer games.
	OnThePlay bool
}

// seen caps the cards seen by a turn at the size of the library.
func (l Library) seen(turn int) int {
	turn = max(turn, 0)
	cards := CardsSeen(turn)
	if l.OnThePlay && turn > 0 {
		cards--
	}
	return min(cards, l.Cards)
}

// ExpectedLands returns the mean number of lands seen by a turn.
func (l Library) ExpectedLands(turn int) float64 {
	if l.Cards == 0 {
		return 0
	}
	return float64(l.seen(turn)) * float64(l.Lands) / float64(l.Cards)
}

// LandsBetween returns the chance of seeing from low to high lands, both included, by a turn.
// Turn 0 is the opening hand.
func (l Library) LandsBetween(turn, low, high int) float64 {
	return max(AtMost(l.Cards, l.Lands, l.seen(turn), high)-AtMost(l.Cards, l.Lands, l.seen(turn), low-1), 0)
}

// ScrewLands is the most lands seen by a turn that count as mana screw: two land drops behind.
func ScrewLands(turn int) int {
	return max(turn-screwDrops, 0)
}

// FloodLands is the fewest lands seen by a turn that count as mana flood: three more than land drops.
func FloodLands(turn int) int {
	return turn + floodLands
}

// Screw returns the chance of mana screw by a turn; see ScrewLands.
func (l Library) Screw(turn int) float64 {
	return AtMost(l.Cards, l.Lands, l.seen(turn), turn-screwDrops)
}

// Flood returns the chance of mana flood by a turn; see FloodLands.
func (l Library) Flood(turn int) float64 {
	return AtLeast(l.Cards, l.Lands, l.seen(turn), FloodLands(turn))
}

// Seen returns how many cards a player has seen by a turn, at most the whole library.
func (l Library) Seen(turn int) int {
	return l.seen(turn)
}

// OnCurve returns the chance of having seen, by the turn of a card's mana value, as many lands as
// that mana value and at least pips lands of the color it needs, of which there are sources. The
// sources are part of the lands. Ramp is not counted, so the chance is a floor for decks with ramp.
func (l Library) OnCurve(sources, pips, manaValue int) float64 {
	landsNeeded := max(manaValue, pips)
	if landsNeeded <= 0 {
		return 1
	}
	sources = min(sources, l.Lands)
	others := l.Lands - sources
	rest := l.Cards - l.Lands
	draws := l.seen(manaValue)
	total := 0.0
	for colored := max(pips, 0); colored <= min(sources, draws); colored++ {
		for other := max(landsNeeded-colored, 0); other <= min(others, draws-colored); other++ {
			if draws-colored-other > rest {
				continue
			}
			total += math.Exp(logChoose(sources, colored) + logChoose(others, other) +
				logChoose(rest, draws-colored-other) - logChoose(l.Cards, draws))
		}
	}
	return min(total, 1)
}

// LandsOnCurve returns the chance of having seen as many lands as a mana value by that turn,
// whatever their colors.
func (l Library) LandsOnCurve(manaValue int) float64 {
	return AtLeast(l.Cards, l.Lands, l.seen(manaValue), manaValue)
}
