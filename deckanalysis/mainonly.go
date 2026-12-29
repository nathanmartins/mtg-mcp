package deckanalysis

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/cardrules"
	"github.com/nathanmartins/mtg-mcp/v4/deckstats"
	"github.com/nathanmartins/mtg-mcp/v4/formats"
)

// analyze_deck for formats without a commander, such as Pauper or Modern. It reports the mana base, the
// curve, card role counts and the price, and gives tips on the mana base and the budget only: the Commander advice
// rests on brackets, Game Changers and EDHREC data, which these formats lack.

const (
	// curveChanceTarget is the mean chance, by the lands alone, of casting the nonland cards on curve
	// below which a deck gets the tip to play more lands. It is this server's own threshold, not a
	// published one. By deckstats on the play, common 60-card decks reach 0.75 to 0.84: aggro with 18-20
	// lands and nothing above three mana, midrange with 24 lands, control with 26. Tempo decks with 16
	// or 17 lands and a few four-drops come close to 0.65, so the threshold leaves them room.
	curveChanceTarget = 0.65
	// maxExtraLands bounds the lands a tip suggests adding in place of spells.
	maxExtraLands = 6
	// maxTappedMainDeckLands is how many lands that always enter tapped a 60-card deck plays before the
	// tip to swap some. It is rough guidance: each one can cost a turn's play.
	maxTappedMainDeckLands = 4
)

// withoutCommander reports whether the deck is of a format without a commander.
func (a *Analysis) withoutCommander() bool {
	return !a.deck.Format.OrCommander().HasCommander
}

// analyzeMainDeck collects what the analysis of a deck without a commander needs: its cards and
// sideboard in one Scryfall lookup, its colors and the role tags.
func (az *Analyzer) analyzeMainDeck(ctx context.Context, a *Analysis) error {
	found, unknown, err := az.Cards.Lookup(ctx, slices.Concat(a.deck.Main, a.deck.Sideboard))
	if err != nil {
		return err
	}
	a.cards = groupCards(a.deck.Main, found)
	a.sideboard = groupCards(a.deck.Sideboard, found)
	a.unknown = unknown
	a.identity = deckColors(a.cards)
	if a.tags, err = az.Tags.Get(ctx); err != nil {
		a.notef("Card roles were not counted: the Scryfall tag data could not be loaded (%v).", err)
	}
	a.countRoles()
	return nil
}

// deckColors returns the colors of the main deck's nonland cards, by their colors and the colored
// symbols in their costs, in WUBRG order. A deck without a commander has no color identity to go by.
func deckColors(cards []deckCard) []scryfall.Color {
	used := make(map[scryfall.Color]bool)
	for _, card := range cards {
		if card.land {
			continue
		}
		for color := range pips(card.card) {
			used[color] = true
		}
		for _, color := range card.card.Colors {
			used[color] = true
		}
	}
	return slices.DeleteFunc(cardrules.WUBRG(), func(color scryfall.Color) bool { return !used[color] })
}

// curveChance returns the mean chance of having as many lands as a nonland card's mana value by that turn,
// with the card in hand. It takes all lands as untapped: it judges how many lands a deck plays.
func (a *Analysis) curveChance(library deckstats.Library) float64 {
	return a.meanChance(library.Holding().LandsOnCurve)
}

// meanChance returns the mean of a chance that depends on the mana value over the nonland cards, weighted
// by copies. Cards with a land face are left out, as for the hard casts.
func (a *Analysis) meanChance(chance func(manaValue int) float64) float64 {
	total, copies := 0.0, 0
	for _, card := range a.cards {
		if card.land || cardrules.HasLandFace(card.card) {
			continue
		}
		total += chance(int(card.card.CMC)) * float64(card.copies)
		copies += card.copies
	}
	if copies == 0 {
		return 1
	}
	return total / float64(copies)
}

// extraLandsNeeded returns how many lands in place of spells lift the curve chance to the target, or 0
// if maxExtraLands do not.
func (a *Analysis) extraLandsNeeded(library deckstats.Library) int {
	for extra := 1; extra <= maxExtraLands && library.Lands+extra <= library.Cards; extra++ {
		more := library
		more.Lands += extra
		if a.curveChance(more) >= curveChanceTarget {
			return extra
		}
	}
	return 0
}

// mainDeckTips collects the tips on the budget and the mana base, the most important first.
func (a *Analysis) mainDeckTips(stats *manaStats) []tip {
	tips := a.budgetTips()
	library := stats.library
	if chance := a.curveChance(library); chance < curveChanceTarget {
		text := fmt.Sprintf("**Lands: %d**: by the lands alone, the nonland cards can be cast on curve in %.0f%% "+
			"of games on average, below %.0f%% (mana screw by turn %d: %.0f%%).", library.Lands, chance*percent,
			curveChanceTarget*percent, a.turn, library.Screw(a.turn)*percent)
		if extra := a.extraLandsNeeded(library); extra > 0 {
			more := library
			more.Lands += extra
			lands := "lands"
			if extra == 1 {
				lands = "land"
			}
			text += fmt.Sprintf(" About %d more %s in place of spells reach it (%.0f%%).", extra, lands,
				a.curveChance(more)*percent)
		} else {
			text += fmt.Sprintf(" Even %d more lands do not reach it: lower the curve as well.", maxExtraLands)
		}
		tips = append(tips, tip{impactFewLands, text +
			" Cheap ramp and card draw are not counted, so a deck with many can do with fewer lands."})
	}
	if swap := a.tappedToSwap(stats.tapped); stats.tappedCopies > maxTappedMainDeckLands && swap != "" {
		tips = append(tips, tip{impactTapped, fmt.Sprintf(
			"**%d lands always enter tapped**: %s. Each can cost a turn's play; a 60-card deck that is not slow "+
				"plays about %d at most. Swap some for lands that enter untapped.",
			stats.tappedCopies, swap, maxTappedMainDeckLands)})
	}
	tips = append(tips, a.colorTips(stats, a.newSuggester())...)
	slices.SortStableFunc(tips, func(x, y tip) int { return cmp.Compare(y.impact, x.impact) })
	return tips[:min(len(tips), maxTips)]
}

// tappedNote says what the lands that always enter tapped cost, or nothing if it is less than a point.
func (s *manaStats) tappedNote() string {
	if s.tappedCost*percent < 1 {
		return ""
	}
	return fmt.Sprintf(", %.0f points less because of the lands that always enter tapped", s.tappedCost*percent)
}

// copies counts the copies of cards.
func copies(cards []deckCard) int {
	count := 0
	for _, card := range cards {
		count += card.copies
	}
	return count
}

// formatMainDeck renders the analysis of a deck without a commander: stats first, then the tips.
func (a *Analysis) formatMainDeck() string {
	stats := a.manaStats()
	format := a.deck.Format
	var out strings.Builder
	_, _ = fmt.Fprintf(&out, "# Deck analysis: %s deck\n\n", format.Label)
	switch a.deck.FormatSource {
	case FormatUnstated:
		_, _ = fmt.Fprintf(&out, "**Format:** %s\n", format.Label)
	case FormatOfLinkedDeck:
		_, _ = fmt.Fprintf(&out, "**Format:** %s, the linked deck's format\n", format.Label)
	case FormatGiven:
		_, _ = fmt.Fprintf(&out, "**Format:** %s, as given\n", format.Label)
	}
	_, _ = fmt.Fprintf(&out, "**Main deck:** %d cards, %d lands · **Sideboard:** %d cards\n",
		stats.library.Cards, stats.library.Lands, copies(a.sideboard))
	if len(a.unknown) > 0 {
		_, _ = fmt.Fprintf(&out, "⚠️ **Not found on Scryfall, left out:** %s\n", strings.Join(a.unknown, ", "))
	}

	a.writeProtected(&out)

	out.WriteString("\n## Stats\n\n")
	a.writeCurve(&out, &stats)
	tapped := ""
	if len(stats.tapped) > 0 {
		tapped = " (" + strings.Join(stats.tapped, ", ") + ")"
	}
	_, _ = fmt.Fprintf(&out, "- **Lands:** %d; always enter tapped: %d%s, may enter tapped: %d; nonland cards "+
		"castable on curve by the lands alone: %.0f%% on average%s\n", stats.library.Lands, stats.tappedCopies, tapped,
		stats.maybeTappedCopies, a.curveChance(stats.library)*percent, stats.tappedNote())
	a.writeOdds(&out, &stats)
	if a.tags != nil {
		parts := make([]string, 0, len(deckRoles()))
		for _, role := range deckRoles() {
			parts = append(parts, fmt.Sprintf("%s %d", role.name, a.roleCount(role.name)))
		}
		_, _ = fmt.Fprintf(&out, "- **Card roles (counts, no targets):** %s\n", strings.Join(parts, " · "))
	}
	a.writePrices(&out, "Price of the main deck", a.cards)
	if len(a.sideboard) > 0 {
		a.writePrices(&out, "Price of the sideboard", a.sideboard)
	}
	a.writeBudget(&out)

	topic := "the mana base"
	if a.budget > 0 {
		topic = "the budget and the mana base"
	}
	_, _ = fmt.Fprintf(&out, "\n## Tips on %s (most impact first)\n\n", topic)
	tips := a.mainDeckTips(&stats)
	if len(tips) == 0 {
		out.WriteString("Nothing stands out in the mana base by the checks here.\n")
	}
	for i, tip := range tips {
		_, _ = fmt.Fprintf(&out, "%d. %s\n", i+1, tip.text)
	}

	_, _ = fmt.Fprintf(&out, "\n*Odds count the lands of the %d-card main deck only, without the sideboard, ramp, "+
		"card draw or mulligans. "+tappedOddsNote+" The odds assume you are on the play: no draw on turn 1. On the "+
		"draw you see one card more by each turn, and the odds are a little better. The odds to cast a card are those with the card in hand. The thresholds of the tips are this server's rough "+
		"guidance, not a published standard. Card roles come from Scryfall community tags, which may be "+
		"incomplete; they are counts only, as there are no common targets for 60-card decks. EDHREC suggestions, "+
		"brackets and Game Changers are for Commander and left out.", stats.library.Cards)
	if formats.OnSpellbook(format) {
		_, _ = fmt.Fprintf(&out, " For combos, call `search_combos` with `format` %s and the deck's key cards.",
			format.Name)
	}
	out.WriteString(a.priceNote() + "*\n")
	for _, note := range a.notes {
		_, _ = fmt.Fprintf(&out, "\nℹ️ %s\n", note)
	}
	return out.String()
}
