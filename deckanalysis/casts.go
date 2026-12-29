package deckanalysis

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/cardrules"
	"github.com/nathanmartins/mtg-mcp/v4/deckstats"
)

// The odds of casting the cards of a deck on curve, with all the colors of their costs at once.

// hardCastPenalty is how far the colors must lower the chance of casting a card on curve for it
// to count as hard to cast.
const hardCastPenalty = 0.15

// evenGainShare defines when colors hold a card back about equally: those whose gain, if their pips were
// generic, is at least this share of the highest gain. A single color is blamed only if no other comes
// that close.
const evenGainShare = 0.75

// maxCommanderValue is the highest mana value of a commander whose odds are shown. With 37 lands in 99
// cards, the lands alone cast a card on curve in about 49% of games at mana value 5, 34% at 6 and 22% at 7.
// From 7 on, a deck gets its commander out with ramp or later, so the odds say nothing about its mana base.
const maxCommanderValue = 6

// colorlessMana is colorless mana, {C}, which Scryfall lists among the colors that lands produce.
const colorlessMana scryfall.Color = "C"

// castColors lists the kinds of mana that a pip can ask for: the colors and colorless.
func castColors() []scryfall.Color {
	return append(cardrules.WUBRG(), colorlessMana)
}

// colorSet returns the set of one color for deckstats, or no color for anything but castColors.
func colorSet(color scryfall.Color) deckstats.ColorSet {
	for i, other := range castColors() {
		if color == other {
			return 1 << i
		}
	}
	return 0
}

// castPips returns the symbols in the cost of a card's front face that need certain lands, each as the
// colors that pay it: colored and colorless symbols, and hybrids of two of these. Symbols that can be
// paid without the color are left out: Phyrexian ones with life, {2/W} with any mana.
func castPips(card scryfall.Card) []deckstats.ColorSet {
	var pips []deckstats.ColorSet
	for _, match := range manaSymbol.FindAllStringSubmatch(cardrules.FrontCost(card), -1) {
		var pip deckstats.ColorSet
		for part := range strings.SplitSeq(match[1], "/") {
			set := colorSet(scryfall.Color(part))
			if set == 0 {
				pip = 0
				break
			}
			pip |= set
		}
		if pip != 0 {
			pips = append(pips, pip)
		}
	}
	return pips
}

// castOdds computes the odds of casting cards with the lands of a deck. It keeps the results, as many
// cards share a cost.
type castOdds struct {
	// library is the deck as the player of the cards sees it: without the card to cast, which is in
	// hand, or whole for a commander.
	library deckstats.Library
	// lands counts the lands by all the colors they make.
	lands map[deckstats.ColorSet]int
	// tapped counts those of them that always enter tapped.
	tapped map[deckstats.ColorSet]int
	known  map[castKey]float64
}

func newCastOdds(library deckstats.Library, lands, tapped map[deckstats.ColorSet]int) *castOdds {
	return &castOdds{library: library, lands: lands, tapped: tapped, known: make(map[castKey]float64)}
}

// castKey is a cost: its pips in a fixed order and its mana value.
type castKey struct {
	pips  string
	value int
}

// chance returns the chance to pay pips and a mana value on curve.
func (o *castOdds) chance(pips []deckstats.ColorSet, value int) float64 {
	pips = slices.Sorted(slices.Values(pips))
	key := castKey{string(pips), value}
	chance, known := o.known[key]
	if !known {
		chance = o.library.CastOnCurveTapped(o.lands, o.tapped, pips, value)
		o.known[key] = chance
	}
	return chance
}

// culprits returns the colors that hold a cost back the most: those whose pips lower the chance to cast
// it the most, compared with generic mana in their place. It is more than one color if they do so
// about equally; see evenGainShare.
func (o *castOdds) culprits(pips []deckstats.ColorSet, value int) []scryfall.Color {
	now := o.chance(pips, value)
	gains := make(map[scryfall.Color]float64)
	best := 0.0
	for _, color := range castColors() {
		pays := func(pip deckstats.ColorSet) bool { return pip&colorSet(color) != 0 }
		if !slices.ContainsFunc(pips, pays) {
			continue
		}
		// The mana value stays: a generic pip still needs a land.
		gains[color] = o.chance(slices.DeleteFunc(slices.Clone(pips), pays), value) - now
		best = max(best, gains[color])
	}
	return slices.DeleteFunc(castColors(), func(color scryfall.Color) bool {
		gain, needed := gains[color]
		return !needed || gain < best*evenGainShare
	})
}

// cardCast is how likely a card is to be cast on curve.
type cardCast struct {
	name string
	// chance is the chance to cast it on curve, landChance that of having enough lands at all.
	chance, landChance float64
	// colors hold the card back the most, if it is hard to cast; see castOdds.culprits.
	colors []scryfall.Color
	pips   []deckstats.ColorSet
}

// isHard reports whether the colors lower the chance enough for the card to count as hard to cast.
func (c cardCast) isHard() bool {
	return c.landChance-c.chance >= hardCastPenalty
}

// odds renders the chance to cast the card beside that of its mana value alone.
func (c cardCast) odds() string {
	return fmt.Sprintf("%s %.0f%% (lands alone: %.0f%%)", c.name, c.chance*percent, c.landChance*percent)
}

// cost renders the pips that need certain lands, such as {W}{W/U}.
func (c cardCast) cost() string {
	var cost strings.Builder
	for _, pip := range c.pips {
		var colors []string
		for _, color := range castColors() {
			if pip&colorSet(color) != 0 {
				colors = append(colors, string(color))
			}
		}
		cost.WriteString("{" + strings.Join(colors, "/") + "}")
	}
	return cost.String()
}

// rate returns the odds of casting a card on curve, with the colors that hold it back if it is hard
// to cast.
func (o *castOdds) rate(card scryfall.Card) cardCast {
	value, pips := int(card.CMC), castPips(card)
	rated := cardCast{
		name: card.Name, chance: o.chance(pips, value), landChance: o.chance(nil, value), pips: pips,
	}
	if rated.isHard() {
		rated.colors = o.culprits(pips, value)
	}
	return rated
}

// commanderCasts returns the odds of casting each commander on curve for the first time. They ignore the
// commander tax: later casts cost {2} more each (rule 903.8). A commander is not part of the library
// and need not be drawn, so its odds are better than those of a card of the deck with the same cost. Free commanders, which need no lands, and those
// above maxCommanderValue are left out.
func (a *Analysis) commanderCasts(odds *castOdds) []cardCast {
	var casts []cardCast
	for _, card := range a.commanders {
		if card.CMC > 0 && card.CMC <= maxCommanderValue {
			casts = append(casts, odds.rate(card))
		}
	}
	return casts
}

// hardCasts finds the cards that their colors make hard to cast on curve, the hardest first. Cards
// with a land face are left out: they need not be cast.
func (a *Analysis) hardCasts(odds *castOdds) []cardCast {
	var hard []cardCast
	for _, card := range a.cards {
		if card.land || cardrules.HasLandFace(card.card) {
			continue
		}
		if rated := odds.rate(card.card); rated.isHard() {
			hard = append(hard, rated)
		}
	}
	slices.SortFunc(hard, func(x, y cardCast) int {
		return cmp.Or(cmp.Compare(x.chance-x.landChance, y.chance-y.landChance), strings.Compare(x.name, y.name))
	})
	return hard
}
