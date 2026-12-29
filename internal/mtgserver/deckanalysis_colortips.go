package mtgserver

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/internal/cardrules"
)

// colorTips flags the cards that their colors make hard to cast, and colors with too few sources for
// the pips. Cards that several colors hold back about equally come first: lands that make several
// colors help most cards. The commanders lead the lists of cards.
func (a *deckAnalysis) colorTips(stats *manaStats, add *suggester) []tip {
	var several []cardCast
	single := make(map[scryfall.Color][]cardCast)
	for _, card := range slices.Concat(hardCommanders(stats), stats.hardCasts) {
		if len(card.colors) == 1 {
			single[card.colors[0]] = append(single[card.colors[0]], card)
		} else {
			several = append(several, card)
		}
	}
	var tips []tip
	if len(several) > 0 {
		tips = append(tips, a.severalColorsTip(several, add))
	}
	totalPips, totalSources := 0, 0
	for _, color := range a.identity {
		totalPips += stats.pipCounts[color]
		totalSources += stats.sources[color]
	}
	for _, color := range append(slices.Clone(a.identity), colorlessMana) {
		pipShare := share(stats.pipCounts[color], totalPips)
		sourceShare := share(stats.sources[color], totalSources)
		var text string
		switch {
		case pipShare-sourceShare > colorShareGap:
			text = fmt.Sprintf("**Few {%s} sources:** %d of %d lands make {%s} (%.0f%% of the colored sources) for "+
				"%.0f%% of the colored pips.", color, stats.sources[color], stats.library.Lands, color,
				sourceShare*percent, pipShare*percent)
		case len(single[color]) > 0:
			text = fmt.Sprintf("**Hard to cast for {%s}:** %d of %d lands make {%s}, which holds these cards back "+
				"the most.", color, stats.sources[color], stats.library.Lands, color)
		default:
			continue
		}
		text += castChances(single[color])
		makes := func(card scryfall.Card) bool {
			return cardrules.IsLand(card) && slices.Contains(landColors(card, a.identity), color)
		}
		if picked := add.pick(maxSuggestionsPerTip, makes); len(picked) > 0 {
			text += " Add sources such as " + a.formatPopular(picked) + ", or change basics."
		} else {
			text += " Add lands that make it, or change basics."
		}
		tips = append(tips, tip{impactColor, text})
	}
	return tips
}

// hardCommanders returns the commanders that their colors make hard to cast, marked as such.
func hardCommanders(stats *manaStats) []cardCast {
	var hard []cardCast
	for _, commander := range stats.commanderCasts {
		if commander.isHard() {
			commander.name = "your commander " + commander.name
			hard = append(hard, commander)
		}
	}
	return hard
}

// severalColorsTip recommends lands of several colors for cards that no single color holds back.
func (a *deckAnalysis) severalColorsTip(cards []cardCast, add *suggester) tip {
	text := "**Hard to cast for several colors at once:** no single color holds these cards back." +
		castChances(cards) + " Add lands that make two or more of their colors in place of basics"
	// A land helps if it makes two of the colors that hold back the same card.
	helps := func(land scryfall.Card) bool {
		made := landColors(land, a.identity)
		return slices.ContainsFunc(cards, func(card cardCast) bool {
			missed := slices.DeleteFunc(slices.Clone(card.colors), func(color scryfall.Color) bool {
				return slices.Contains(made, color)
			})
			return len(card.colors)-len(missed) > 1
		})
	}
	picked := add.pick(
		maxSuggestionsPerTip,
		func(card scryfall.Card) bool { return cardrules.IsLand(card) && helps(card) },
	)
	if len(picked) > 0 {
		text += ", such as " + a.formatPopular(picked)
	}
	return tip{impactColor, text + "."}
}

// castChances lists the chances to cast the first of the cards, or nothing if there are none.
func castChances(cards []cardCast) string {
	if len(cards) == 0 {
		return ""
	}
	shown := cards[:min(len(cards), maxSuggestionsPerTip)]
	parts := make([]string, len(shown))
	for i, card := range shown {
		parts[i] = fmt.Sprintf("%s %.0f%% (needs %s)", card.name, card.chance*percent, card.cost())
	}
	text := " Chance to cast on curve: " + strings.Join(parts, ", ")
	if more := len(cards) - len(shown); more > 0 {
		text += fmt.Sprintf(" and %d more", more)
	}
	return text + "."
}
