package deckanalysis

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/brackets"
	"github.com/nathanmartins/mtg-mcp/v4/cardlookup"
	"github.com/nathanmartins/mtg-mcp/v4/formats"
	"github.com/nathanmartins/mtg-mcp/v4/spellbook"
)

// What the analysis of a Pauper Commander deck does differently from that of a Commander deck. The format
// has no brackets, and EDHREC knows only decks of regular Commander, so there is one set of targets, and no
// popular cards or cuts are suggested.

// inPauperCommander reports whether the deck is a Pauper Commander deck.
func (a *Analysis) inPauperCommander() bool {
	return a.deck.Format.Name == formats.PauperCommander
}

// pauperRoleTarget returns the rough target of a role in Pauper Commander, or 0 for none: the usual
// Commander advice for ramp, card draw and spot removal. Board wipes are only counted: few are common, and
// many decks play none.
func pauperRoleTarget(name string) int {
	const ramp, draw, removal = 10, 10, 8
	return map[string]int{roleRamp: ramp, roleDraw: draw, roleRemoval: removal}[name]
}

// pauperLandRange returns the rough land count range for Pauper Commander: that of the slower Commander
// brackets, as decks of commons have no fast mana to replace lands with.
func pauperLandRange() (int, int) { return landRange(brackets.Min) }

// goal names what the targets are for: the bracket, or Pauper Commander.
func (a *Analysis) goal() string {
	if a.inPauperCommander() {
		return a.deck.Format.Label
	}
	return fmt.Sprintf("bracket %d", a.target)
}

// landRange returns the rough land count range for the deck.
func (a *Analysis) landRange() (int, int) {
	if a.inPauperCommander() {
		return pauperLandRange()
	}
	return landRange(a.target)
}

// roleTarget returns the target of a role for the deck, or 0 if it has none.
func (a *Analysis) roleTarget(role deckRole) int {
	if a.inPauperCommander() {
		return pauperRoleTarget(role.name)
	}
	return role.target(a.target, a.identity)
}

// moreCards says how to find more cards for a role. suggest_cards_by_tag knows only Commander legality.
func (a *Analysis) moreCards(role deckRole) string {
	if !a.inPauperCommander() {
		return fmt.Sprintf(" More: `suggest_cards_by_tag` with tag `%s`.", role.tag)
	}
	identity := "c"
	if len(a.identity) > 0 {
		identity = strings.ToLower(formatColorLetters(a.identity))
	}
	query := "otag:" + role.tag
	var querySb69 strings.Builder
	for _, tag := range role.except {
		querySb69.WriteString(" -otag:" + tag)
	}
	query += querySb69.String()
	return fmt.Sprintf(" Find some: `search_cards` with `%s legal:%s id<=%s -t:land`.", query,
		a.deck.Format.Name, identity)
}

// comboFits reports whether a combo suits the target bracket. Pauper Commander has no such limits.
func (a *Analysis) comboFits(combo *spellbook.DeckCombo) bool {
	return a.inPauperCommander() || a.target >= minComboTipBracket &&
		(a.target >= brackets.MinCombo || combo.Pieces() > 2)
}

// legalInPauperCommander reports whether a combo one card away can be completed in the deck. A combo with an
// uncommon creature is legal only if that is the commander.
func (a *Analysis) legalInPauperCommander(combo *spellbook.DeckCombo) bool {
	if combo.Legalities.PauperCommanderMain {
		return true
	}
	return combo.Legalities.PauperCommander && slices.ContainsFunc(combo.Uses, func(use spellbook.CardUse) bool {
		return slices.ContainsFunc(a.deck.Commanders, func(commander scryfall.Card) bool {
			return cardlookup.SameName(commander.Name, use.Card.Name)
		})
	})
}

// guidance says how far the targets and suggestions of the report can be trusted.
func (a *Analysis) guidance() string {
	const roles = "Roles come from Scryfall community tags, which may be incomplete, " +
		"and are counted for the main deck without the commanders. "
	if a.inPauperCommander() {
		return "Role targets and the land range are this server's rough guidance, taken from common Commander " +
			"deck building advice, not rules of Pauper Commander. " + roles
	}
	return "Role targets and land ranges are rough guidance from common Commander deck building " +
		"advice, adjusted by bracket, not rules. " + roles
}

// suggestionSource says where the suggested cards come from.
func (a *Analysis) suggestionSource() string {
	if a.inPauperCommander() {
		return "Brackets do not exist in Pauper Commander, and EDHREC only has decks of regular Commander, so " +
			"neither is used, and no cards are named to add or cut. Combos to add are legal in Pauper Commander by " +
			"Commander Spellbook's data. `validate_deck` with `format` paupercommander checks the deck's legality. "
	}
	return "Percentages after suggested cards are their share of the commander's decks on EDHREC. "
}
