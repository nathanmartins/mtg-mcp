package cardrules

import (
	"regexp"
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"
)

// UnlimitedCopies marks a card whose own text lets a deck run any number of copies.
const UnlimitedCopies = -1

// copiesRulePattern matches the deck-construction text on cards that override the singleton
// rule: "A deck can have any number of cards named X" (Relentless Rats) or "A deck can have up
// to seven cards named X" (Seven Dwarves).
var copiesRulePattern = regexp.MustCompile(`(?i)a deck can have (any number of|up to (\w+)) cards named`)

// BasicLandNames lets the singleton check exempt basics by name when card data could not be
// fetched; with card data, the "Basic" supertype decides instead.
func BasicLandNames() []string {
	return []string{
		"plains", "island", "swamp", "mountain", "forest", "wastes",
		"snow-covered plains", "snow-covered island", "snow-covered swamp",
		"snow-covered mountain", "snow-covered forest", "snow-covered wastes",
	}
}

// numberWords lists spelled-out counts by value, for "up to N cards named" texts.
func numberWords() []string {
	return []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"}
}

// IsBasicLand reports whether card has the Basic supertype, which covers Wastes and the
// Snow-Covered basics as well as the five classic basic lands.
func IsBasicLand(card scryfall.Card) bool {
	return strings.Contains(strings.ToLower(FrontFace(card).TypeLine), "basic")
}

// AllowedCopies returns how many copies of card a deck may run: normal (one in Commander, four in
// formats without a commander), any number for basic lands and cards that say so, or the "up to N"
// a card's own text sets.
func AllowedCopies(card scryfall.Card, normal int) int {
	if IsBasicLand(card) {
		return UnlimitedCopies
	}
	match := copiesRulePattern.FindStringSubmatch(FrontFace(card).OracleText)
	switch {
	case match == nil:
		return normal
	case strings.EqualFold(match[1], "any number of"):
		return UnlimitedCopies
	default:
		if n := slices.Index(numberWords(), strings.ToLower(match[2])); n > 0 {
			return n
		}
		return normal
	}
}
