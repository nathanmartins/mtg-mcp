package deckstats

import (
	"cmp"
	"maps"
	"slices"
)

// ColorSet is a set of up to maxColors kinds of mana, one bit each; the caller picks which bit stands
// for which. It describes the mana a land can make, or the mana that can pay a pip: {W} takes a set of
// one color and the hybrid {W/U} a set of two.
type ColorSet uint8

const (
	// maxColors is the number of kinds of mana: the five colors and colorless.
	maxColors = 6
	// maxColorSets is the number of sets of them that are not empty.
	maxColorSets = 1<<maxColors - 1
)

// drawState is what matters of the lands drawn so far: how many they are, and for each demand how many
// more lands it takes.
type drawState struct {
	lands   int
	missing [maxColorSets]uint8
}

// drawOdds holds drawing states and their chances, in the order they were first reached, so that the
// sums come out the same on every run.
type drawOdds struct {
	index  map[drawState]int
	states []drawState
	chance []float64
}

func newDrawOdds() *drawOdds {
	return &drawOdds{index: make(map[drawState]int)}
}

func (o *drawOdds) add(state drawState, chance float64) {
	if at, seen := o.index[state]; seen {
		o.chance[at] += chance
		return
	}
	o.index[state] = len(o.states)
	o.states = append(o.states, state)
	o.chance = append(o.chance, chance)
}

// landGroup is the lands that make the same of the colors a cost needs.
type landGroup struct {
	makes ColorSet
	lands int
}

// CastOnCurve returns the chance of having seen, by the turn of a card's mana value, lands that pay for
// it: as many lands as the mana value, or as pips if they are more, among them a different one for
// each pip. Each of pips is the set of colors that can pay it. sources counts the lands by all the colors
// they make; they are part of the library's lands, and the others make none. Every land pays one mana
// and is untapped in time. Ramp is not counted, so the chance is a floor for decks with ramp.
//
// The chance is exact. By Hall's theorem the pips can be paid by different lands if and only if, for
// every set of pips, enough lands make any of the colors that can pay them. The function goes through
// the lands grouped by the colors they make, and keeps the chance of each state of the lands drawn.
func (l Library) CastOnCurve(sources map[ColorSet]int, pips []ColorSet, manaValue int) float64 {
	landsNeeded := max(manaValue, len(pips))
	draws := l.seen(manaValue)
	if landsNeeded > min(draws, l.Lands) {
		return 0
	}
	sets, start := demands(pips)
	odds := newDrawOdds()
	odds.add(start, 1)
	cards, otherLands := l.Cards, l.Lands
	groups := groupLands(sources, pips, l.Lands)
	for i, group := range groups {
		odds = odds.draw(group, groups[i+1:], sets, cards, draws)
		cards -= group.lands
		otherLands -= group.lands
	}
	total := 0.0
	for i, state := range odds.states {
		if state.missing == (drawState{}).missing {
			total += odds.chance[i] * AtLeast(cards, otherLands, draws-state.lands, landsNeeded-state.lands)
		}
	}
	return min(total, 1)
}

// CastOnCurveTapped is CastOnCurve for a deck with lands that enter tapped, counted in tapped as in sources,
// of which they are a part. On the turn of the mana value every land drop has to pay, so the last land
// played must be untapped: the lands that pay need an untapped one among them. The lands before it may be
// tapped. As in CastOnCurve, the order of the draws does not matter, so a tapped land drawn last, with no
// untapped one left to play, is not seen: the chance is slightly too high in such decks.
//
// The chance is exact otherwise. A cost with generic mana takes any land, so any untapped one will do. If
// every land has to pay a pip, one that makes any of the needed colors will do: lands that can pay
// different pips form a matroid, in which each of them is part of some full payment.
func (l Library) CastOnCurveTapped(sources, tapped map[ColorSet]int, pips []ColorSet, manaValue int) float64 {
	chance := l.CastOnCurve(sources, pips, manaValue)
	if chance == 0 || max(manaValue, len(pips)) == 0 {
		return chance
	}
	untapped := l.Lands
	for _, lands := range tapped {
		untapped -= lands
	}
	if len(pips) >= manaValue {
		untapped = 0
		for _, group := range groupLands(sources, pips, l.Lands) {
			untapped += group.lands
		}
		for _, group := range groupLands(tapped, pips, l.Lands) {
			untapped -= group.lands
		}
	}
	if untapped <= 0 {
		return 0
	}
	// Take away the hands that pay, but hold none of the untapped lands that would do.
	draws := l.seen(manaValue)
	if draws > l.Cards-untapped {
		return chance
	}
	none := Hypergeometric(l.Cards, untapped, draws, 0)
	rest := l
	rest.Cards -= untapped
	rest.Lands -= untapped
	return max(chance-none*rest.CastOnCurve(tapped, pips, manaValue), 0)
}

// demands returns the color sets that need lands, and the state before the first draw: for each set,
// how many pips only its colors can pay. Only the colors of some pips together form a set to check:
// any other set needs no more lands than such a set within it.
func demands(pips []ColorSet) ([]ColorSet, drawState) {
	var sets []ColorSet
	for _, pip := range pips {
		for _, set := range append(slices.Clone(sets), 0) {
			if union := set | pip; !slices.Contains(sets, union) {
				sets = append(sets, union)
			}
		}
	}
	var start drawState
	for i, set := range sets {
		for _, pip := range pips {
			if pip&^set == 0 {
				start.missing[i]++
			}
		}
	}
	return sets, start
}

// groupLands groups the lands by the needed colors they make, leaving out those that make none. Lands
// beyond limit are ignored.
func groupLands(sources map[ColorSet]int, pips []ColorSet, limit int) []landGroup {
	needed := ColorSet(0)
	for _, pip := range pips {
		needed |= pip
	}
	counts := make(map[ColorSet]int)
	for makes, lands := range sources {
		if makes&needed != 0 {
			counts[makes&needed] += lands
		}
	}
	// All lands of one color come first, then those of the next: that settles sets of few colors early
	// and keeps the states few.
	order := slices.SortedFunc(maps.Keys(counts), func(x, y ColorSet) int { return cmp.Compare(y, x) })
	groups := make([]landGroup, 0, len(order))
	for _, makes := range order {
		lands := min(counts[makes], limit)
		limit -= lands
		groups = append(groups, landGroup{makes, lands})
	}
	return groups
}

// draw returns the states after drawing from a group of lands, given that draws cards are drawn in all
// and that cards of the library are not yet decided on. It drops the states that later cannot pay.
func (o *drawOdds) draw(group landGroup, later []landGroup, sets []ColorSet, cards, draws int) *drawOdds {
	next := newDrawOdds()
	// chances caches the odds of the group by the lands drawn before it: many states share them.
	chances := make(map[int][]float64)
	for i, state := range o.states {
		left := draws - state.lands
		odds, known := chances[left]
		if !known {
			odds = make([]float64, min(group.lands, left)+1)
			for hits := range odds {
				odds[hits] = Hypergeometric(cards, group.lands, left, hits)
			}
			chances[left] = odds
		}
		for _, chance := range odds {
			if chance > 0 && state.payable(later, sets, draws) {
				next.add(state, o.chance[i]*chance)
			}
			state.take(group.makes, sets)
		}
	}
	return next
}

// take adds one land to the state.
func (s *drawState) take(makes ColorSet, sets []ColorSet) {
	s.lands++
	for i, set := range sets {
		if s.missing[i] > 0 && set&makes != 0 {
			s.missing[i]--
		}
	}
}

// payable reports whether the later groups and draws can still give each set the lands it misses.
func (s *drawState) payable(later []landGroup, sets []ColorSet, draws int) bool {
	for i, set := range sets {
		if s.missing[i] == 0 {
			continue
		}
		lands := 0
		for _, group := range later {
			if group.makes&set != 0 {
				lands += group.lands
			}
		}
		if int(s.missing[i]) > min(lands, draws-s.lands) {
			return false
		}
	}
	return true
}
