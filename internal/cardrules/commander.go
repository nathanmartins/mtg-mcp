// Package cardrules holds the deck-construction rules that single cards are judged by: who can be a
// commander, which partner abilities combine, how many copies a deck may run and which colors fit.
package cardrules

import (
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/internal/formats"
)

// SplitTypeLine returns the lowercase words before and after the dash of the front face's type line.
func SplitTypeLine(card scryfall.Card) ([]string, []string) {
	types, subtypes, _ := strings.Cut(strings.ToLower(FrontFace(card).TypeLine), "—")
	return strings.Fields(types), strings.Fields(subtypes)
}

// PauperCommanderRequirement words PauperCommanderEligible for validate_deck's error messages.
const PauperCommanderRequirement = "in Pauper Commander it must be a creature that is not a land, a Vehicle, " +
	"or a Spacecraft with power/toughness, legendary or not, or say it can be your commander."

// PauperCommanderEligible reports whether card can lead a Pauper Commander deck, its rarity aside:
// a nonland creature, Vehicle, or Spacecraft with power/toughness, which need not be legendary, or a
// card that says it can be your commander.
func PauperCommanderEligible(card scryfall.Card) bool {
	front := FrontFace(card)
	if strings.Contains(strings.ToLower(front.OracleText), "can be your commander") {
		return true
	}
	types, _ := SplitTypeLine(card)
	typeLine := strings.ToLower(front.TypeLine)
	switch {
	case slices.Contains(types, "land"): // Dryad Arbor
		return false
	case slices.Contains(types, "creature"), strings.Contains(typeLine, "vehicle"):
		return true
	case strings.Contains(typeLine, "spacecraft"):
		return front.Power != nil
	default:
		return false
	}
}

// CommanderRule returns the test whether a card can be a commander in format, its rarity aside, and
// the words that explain it.
func CommanderRule(format formats.Format) (func(scryfall.Card) bool, string) {
	if format.Name == formats.PauperCommander {
		return PauperCommanderEligible, PauperCommanderRequirement
	}
	return CommanderEligible, CommanderRequirement
}

// LegalCommander reports whether card is legal in Commander and can be a commander there.
func LegalCommander(card scryfall.Card) bool {
	return card.Legalities.Commander == scryfall.LegalityLegal && CommanderEligible(card)
}

// IsExtra reports whether card is a token, an emblem, a Vanguard avatar or the title card of a
// theme booster rather than a card for a deck.
func IsExtra(card scryfall.Card) bool {
	for _, extra := range []string{"token", "emblem", "vanguard", "art_series"} {
		if strings.Contains(string(card.Layout), extra) {
			return true
		}
	}
	return FrontFace(card).TypeLine == "Card"
}

// Face is the part of a card that deck-construction rules are judged on.
type Face struct {
	TypeLine   string
	OracleText string
	Power      *string
}

// FrontFace returns the front face for double-faced cards, otherwise the card itself.
func FrontFace(card scryfall.Card) Face {
	if len(card.CardFaces) == 0 {
		return Face{TypeLine: card.TypeLine, OracleText: card.OracleText, Power: card.Power}
	}
	front := Face{TypeLine: card.CardFaces[0].TypeLine, Power: card.CardFaces[0].Power}
	if card.CardFaces[0].OracleText != nil {
		front.OracleText = *card.CardFaces[0].OracleText
	}
	return front
}

// CommanderRequirement words the CommanderEligible check for validate_deck's error messages.
const CommanderRequirement = "it must be a legendary creature, Vehicle, " +
	"or Spacecraft with power/toughness, or say it can be your commander (rule 903.3)."

// CommanderEligible reports whether card can be a commander under rule 903.3: a legendary
// creature, Vehicle, or Spacecraft with power/toughness, or a card whose text says it can be
// your commander. Being legendary alone is not enough (a Legendary Sorcery cannot lead a deck).
func CommanderEligible(card scryfall.Card) bool {
	front := FrontFace(card)
	if strings.Contains(strings.ToLower(front.OracleText), "can be your commander") {
		return true
	}
	typeLine := strings.ToLower(front.TypeLine)
	if !strings.Contains(typeLine, "legendary") {
		return false
	}
	switch {
	case strings.Contains(typeLine, "creature"), strings.Contains(typeLine, "vehicle"):
		return true
	case strings.Contains(typeLine, "spacecraft"):
		return front.Power != nil
	default:
		return false
	}
}
