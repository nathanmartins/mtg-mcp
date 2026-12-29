package deckanalysis

import (
	"regexp"
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/brackets"
	"github.com/nathanmartins/mtg-mcp/v4/cardrules"
	"github.com/nathanmartins/mtg-mcp/v4/deckstats"
)

// deckRole is a job cards do in a Commander deck, found by a Scryfall community tag.
type deckRole struct {
	name string
	// tag and its narrower tags mark the role, except those also narrower than one of except.
	tag    string
	except []string
	// targets holds the rough minimum per bracket, at index bracket-1; 0 means no target.
	targets [brackets.Max]int
	// color, if set, is the color the role needs: counterspells are blue.
	color scryfall.Color
}

// Role names, as the output shows them.
const (
	roleRamp       = "Ramp"
	roleDraw       = "Card draw"
	roleRemoval    = "Spot removal"
	roleWipes      = "Board wipes"
	roleCounters   = "Counterspells"
	roleTutors     = "Tutors"
	roleProtection = "Protection"
)

// deckRoles returns the roles counted and their targets.
//
// The targets start from the usual Commander deck building advice, which this server's
// build_commander_deck prompt also gives: about 10 ramp, 10 card draw, 8-10 targeted removal and
// 2-4 board wipes. Stronger brackets get more ramp and draw and fewer board wipes; in bracket 5
// counterspells take over much of the interaction. Counterspells and tutors only get a target in
// brackets that expect them. They are guidance.
func deckRoles() []deckRole {
	return []deckRole{
		{name: roleRamp, tag: "ramp", targets: [brackets.Max]int{8, 10, 10, 12, 14}},
		{
			name: roleDraw, tag: "card-advantage",
			// Cantrips and looting replace themselves without gaining cards.
			except:  []string{"cantrip", "loot", "rummage"},
			targets: [brackets.Max]int{8, 10, 10, 12, 12},
		},
		{name: roleRemoval, tag: "spot-removal", targets: [brackets.Max]int{5, 7, 8, 8, 6}},
		{name: roleWipes, tag: "sweeper", targets: [brackets.Max]int{2, 3, 3, 2, 0}},
		{
			name: roleCounters, tag: "counterspell", color: scryfall.ColorBlue,
			targets: [brackets.Max]int{0, 0, 2, 4, 6},
		},
		// Land tutors are ramp.
		{name: roleTutors, tag: "tutor", except: []string{"tutor-land"}, targets: [brackets.Max]int{0, 0, 0, 2, 5}},
		{name: roleProtection, tag: "protection", targets: [brackets.Max]int{2, 3, 3, 3, 2}},
	}
}

// landRange returns the rough land count range for a bracket. Faster decks lean on cheap ramp
// and a lower curve; cEDH decks often run under 30 lands with much fast mana.
func landRange(bracket int) (int, int) {
	ranges := [brackets.Max][2]int{{36, 39}, {36, 39}, {35, 38}, {33, 37}, {28, 34}}
	lands := ranges[min(max(bracket, brackets.Min), brackets.Max)-1]
	return lands[0], lands[1]
}

// cheapRampValue is the highest mana value of ramp that counts as half a land, a common rule of
// thumb: a Sol Ring or an Arcane Signet stands in for part of a land, a six-mana ramp spell does not.
const (
	cheapRampValue = 2
	// cheapRampPerLand is how many pieces of cheap ramp count as one land.
	cheapRampPerLand = 2
)

// cheapRamp counts the ramp cards of mana value 2 or less.
func (a *Analysis) cheapRamp() int {
	count := 0
	for _, card := range a.cards {
		if card.card.CMC <= cheapRampValue && slices.Contains(card.roles, roleRamp) {
			count += card.copies
		}
	}
	return count
}

// target returns the role's target for the deck, or 0 if it has none.
func (r deckRole) target(bracket int, identity []scryfall.Color) int {
	if r.color != "" && !slices.Contains(identity, r.color) {
		return 0
	}
	return r.targets[min(max(bracket, brackets.Min), brackets.Max)-1]
}

// hasRole reports whether a card fills a role by its tags.
func (a *Analysis) hasRole(card scryfall.Card, role deckRole) bool {
	return a.tags != nil && a.tags.HasTag(card.OracleID, role.tag, role.except...)
}

// countRoles tags the nonland cards of the deck with their roles.
func (a *Analysis) countRoles() {
	if a.tags == nil {
		return
	}
	for i := range a.cards {
		if a.cards[i].land {
			continue
		}
		for _, role := range deckRoles() {
			if a.hasRole(a.cards[i].card, role) {
				a.cards[i].roles = append(a.cards[i].roles, role.name)
			}
		}
	}
}

// roleCount counts the copies of cards with a role.
func (a *Analysis) roleCount(name string) int {
	count := 0
	for _, card := range a.cards {
		if slices.Contains(card.roles, name) {
			count += card.copies
		}
	}
	return count
}

var (
	manaSymbol = regexp.MustCompile(`\{([^}]+)\}`)
	// entersTapped matches lands that enter tapped, in current and older wording.
	entersTapped = regexp.MustCompile(`(?i)enters( the battlefield)? tapped`)
	// tappedUnless matches the lands that may enter untapped: check lands, shock lands, fast lands.
	tappedUnless = regexp.MustCompile(`(?i)tapped unless|if you don't|you may pay`)
	// fetchesLand matches lands that search the library for a land, which Scryfall lists as
	// producing no mana.
	fetchesLand = regexp.MustCompile(`(?i)search your library for an? .*(land|plains|island|swamp|mountain|forest)`)
	// fetchesTapped matches lands that put the land they find onto the battlefield tapped, and
	// untapsFetched those that may untap it.
	fetchesTapped = regexp.MustCompile(`(?i)onto the battlefield tapped`)
	untapsFetched = regexp.MustCompile(`(?i)untap that land`)
)

// pips counts the symbols of a single color in the cost of a card's front face, which show how much the
// deck wants each color. Hybrid, Phyrexian and colorless symbols are left out: they do not ask for one
// color. The odds of casting a card take more of them into account; see castPips.
func pips(card scryfall.Card) map[scryfall.Color]int {
	counts := make(map[scryfall.Color]int)
	for _, match := range manaSymbol.FindAllStringSubmatch(cardrules.FrontCost(card), -1) {
		if color := scryfall.Color(match[1]); slices.Contains(cardrules.WUBRG(), color) {
			counts[color]++
		}
	}
	return counts
}

// landColors returns the colors a land can make for the deck. A land that fetches another
// counts for the basic land types it names, or for every color of the deck if it fetches any basic.
func landColors(card scryfall.Card, identity []scryfall.Color) []scryfall.Color {
	if len(card.ProducedMana) > 0 {
		return card.ProducedMana
	}
	text := cardrules.FrontFace(card).OracleText
	if !fetchesLand.MatchString(text) {
		return nil
	}
	var colors []scryfall.Color
	for color, basic := range map[scryfall.Color]string{
		scryfall.ColorWhite: "Plains", scryfall.ColorBlue: "Island", scryfall.ColorBlack: "Swamp",
		scryfall.ColorRed: "Mountain", scryfall.ColorGreen: "Forest",
	} {
		if strings.Contains(text, basic) {
			colors = append(colors, color)
		}
	}
	if len(colors) == 0 && strings.Contains(strings.ToLower(text), "basic land") {
		return identity
	}
	return colors
}

// tapState is how a land enters the battlefield.
type tapState int

const (
	entersUntapped tapState = iota
	entersTappedSometimes
	entersTappedAlways
)

// landTapState returns how a land enters. A land that makes no mana itself but fetches another, such as
// Evolving Wilds, counts as the land it fetches.
func landTapState(card scryfall.Card) tapState {
	text := cardrules.FrontFace(card).OracleText
	if len(card.ProducedMana) == 0 && fetchesLand.MatchString(text) && fetchesTapped.MatchString(text) {
		if untapsFetched.MatchString(text) {
			return entersTappedSometimes
		}
		return entersTappedAlways
	}
	switch {
	case !entersTapped.MatchString(text):
		return entersUntapped
	case tappedUnless.MatchString(text):
		return entersTappedSometimes
	default:
		return entersTappedAlways
	}
}

// manaStats are the figures of a deck's mana.
type manaStats struct {
	library deckstats.Library
	// curve counts the nonland cards by mana value, 7 standing for 7 and more.
	curve        [curveSlots]int
	averageValue float64
	tapped       []string
	maybeTapped  []string
	// tappedCopies and maybeTappedCopies count the copies of those lands.
	tappedCopies, maybeTappedCopies int
	// tappedCost is how much the lands that always enter tapped lower the mean chance of having the lands
	// for a nonland card on curve.
	tappedCost float64
	// sources counts the lands that make each color or {C}; pipCounts the colored symbols in costs.
	sources   map[scryfall.Color]int
	pipCounts map[scryfall.Color]int
	hardCasts []cardCast
	// commanderCasts are the odds of the commanders; see deckAnalysis.commanderCasts.
	commanderCasts []cardCast
}

// curveSlots are the mana values 0 to 6 and one slot for 7 and more.
const curveSlots = 8

func (a *Analysis) manaStats() manaStats {
	stats := manaStats{sources: make(map[scryfall.Color]int), pipCounts: make(map[scryfall.Color]int)}
	// A deck without a commander is played by two players, and the odds are for the one who goes first.
	stats.library.OnThePlay = a.withoutCommander()
	nonland, totalValue := 0, 0.0
	lands, tapped := make(map[deckstats.ColorSet]int), make(map[deckstats.ColorSet]int)
	for _, card := range a.cards {
		stats.library.Cards += card.copies
		if !card.land {
			nonland += card.copies
			totalValue += card.card.CMC * float64(card.copies)
			stats.curve[min(int(card.card.CMC), curveSlots-1)] += card.copies
			for color, count := range pips(card.card) {
				stats.pipCounts[color] += count * card.copies
			}
			continue
		}
		stats.library.Lands += card.copies
		var makes deckstats.ColorSet
		for _, color := range landColors(card.card, a.identity) {
			if color == colorlessMana || slices.Contains(a.identity, color) {
				stats.sources[color] += card.copies
				makes |= colorSet(color)
			}
		}
		lands[makes] += card.copies
		switch landTapState(card.card) {
		case entersTappedAlways:
			stats.tapped = append(stats.tapped, card.card.Name)
			stats.tappedCopies += card.copies
			tapped[makes] += card.copies
		case entersTappedSometimes:
			stats.maybeTapped = append(stats.maybeTapped, card.card.Name)
			stats.maybeTappedCopies += card.copies
		case entersUntapped:
		}
	}
	if nonland > 0 {
		stats.averageValue = totalValue / float64(nonland)
	}
	inHand := newCastOdds(stats.library.Holding(), lands, tapped)
	stats.hardCasts = a.hardCasts(inHand)
	stats.tappedCost = a.curveChance(stats.library) - a.meanChance(func(value int) float64 {
		return inHand.chance(nil, value)
	})
	stats.commanderCasts = a.commanderCasts(newCastOdds(stats.library, lands, tapped))
	return stats
}
