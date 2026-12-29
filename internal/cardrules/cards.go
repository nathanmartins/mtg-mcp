package cardrules

import (
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"
)

// IsGameChanger reports whether card is on the Commander Game Changers list.
func IsGameChanger(card scryfall.Card) bool {
	return card.GameChanger != nil && *card.GameChanger
}

// IsLand reports whether the front face of card is a land.
func IsLand(card scryfall.Card) bool {
	return strings.Contains(FrontFace(card).TypeLine, "Land")
}

// FrontCost returns the mana cost of a card's front face.
func FrontCost(card scryfall.Card) string {
	if len(card.CardFaces) > 0 {
		return card.CardFaces[0].ManaCost
	}
	return card.ManaCost
}

// HasLandFace reports whether a card can be played as a land, as the back of a modal
// double-faced card such as Agadeem's Awakening // Agadeem, the Undercrypt can. Cards that transform
// into a land, such as Search for Azcanta, must be cast first.
func HasLandFace(card scryfall.Card) bool {
	isLandFace := func(face scryfall.CardFace) bool { return strings.Contains(face.TypeLine, "Land") }
	return card.Layout == scryfall.LayoutModalDFC && slices.ContainsFunc(card.CardFaces, isLandFace)
}
