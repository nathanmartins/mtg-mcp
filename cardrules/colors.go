package cardrules

import (
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"
)

// WUBRG lists the colors in their usual order.
func WUBRG() []scryfall.Color {
	return []scryfall.Color{
		scryfall.ColorWhite, scryfall.ColorBlue, scryfall.ColorBlack, scryfall.ColorRed, scryfall.ColorGreen,
	}
}

// ColorIdentityWithin reports whether every color in card's identity is in allowed.
func ColorIdentityWithin(card scryfall.Card, allowed []scryfall.Color) bool {
	for _, color := range card.ColorIdentity {
		if !slices.Contains(allowed, color) {
			return false
		}
	}
	return true
}

// FormatColorIdentity renders an identity as "W, U, B" or "Colorless".
func FormatColorIdentity(identity []scryfall.Color) string {
	if len(identity) == 0 {
		return "Colorless"
	}
	letters := make([]string, len(identity))
	for i, color := range identity {
		letters[i] = string(color)
	}
	return strings.Join(letters, ", ")
}
