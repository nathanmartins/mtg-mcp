package spellbook

import "fmt"

// BracketTag is Commander Spellbook's own one-letter power classification of a combo or deck.
type BracketTag string

// The tags the API returns, strongest first; TagBanned lies outside that order.
const (
	TagRuthless   BracketTag = "R"
	TagSpicy      BracketTag = "S"
	TagPowerful   BracketTag = "P"
	TagOddball    BracketTag = "O"
	TagCore       BracketTag = "C"
	TagExhibition BracketTag = "E"
	TagBanned     BracketTag = "B"
)

// Label names a tag. It deliberately gives no official bracket number: Spellbook's classification
// predates the brackets of December 14, 2026 and knows none of their limits.
func (t BracketTag) Label() string {
	switch t {
	case TagRuthless:
		return "Ruthless"
	case TagSpicy:
		return "Spicy"
	case TagPowerful:
		return "Powerful"
	case TagOddball:
		return "Oddball"
	case TagCore:
		return "Core"
	case TagExhibition:
		return "Exhibition"
	case TagBanned:
		return "Banned"
	default:
		return "unknown tag " + string(t)
	}
}

// The official Commander brackets and their limits, as announced on December 14, 2026:
// https://magic.wizards.com/en/news/announcements/commander-brackets-beta-update-december-14-2026
// The system is in beta, so check for newer announcements when touching this.
const (
	officialRulesDate = "December 14, 2026"

	bracketExhibition = 1
	bracketClash      = 3
	bracketHighPower  = 4
	bracketUnlimited  = 5

	// maxGameChangersClash and maxGameChangersHighPower are the Game Changers brackets 3 and 4
	// allow. Their separate limits on permanent fast mana (none, and three) cannot be checked,
	// because the API does not say which Game Changers are fast mana.
	maxGameChangersClash     = 3
	maxGameChangersHighPower = 6
	// maxExtraTurnCards is the announcement's rule of thumb for brackets 1 to 3, where a deck
	// must not intend to take more than one extra turn.
	maxExtraTurnCards = 1
	// twoCards is the size of the combos that brackets 1 to 3 rule out.
	twoCards = 2
)

func officialBracketName(bracket int) string {
	names := []string{"Exhibition", "Battlecruiser", "Clash", "High-Power", "Unlimited"}
	return fmt.Sprintf("%d (%s)", bracket, names[bracket-1])
}

// gameChangerBracket returns the lowest official bracket that allows count Game Changers.
func gameChangerBracket(count int) int {
	switch {
	case count == 0:
		return bracketExhibition
	case count <= maxGameChangersClash:
		return bracketClash
	case count <= maxGameChangersHighPower:
		return bracketHighPower
	default:
		return bracketUnlimited
	}
}

// extraTurnBracket returns the lowest official bracket for count extra-turn cards.
func extraTurnBracket(count int) int {
	if count <= maxExtraTurnCards {
		return bracketExhibition
	}
	return bracketHighPower
}

// massLandDenialBracket returns the lowest official bracket for count mass land denial cards.
func massLandDenialBracket(count int) int {
	if count == 0 {
		return bracketExhibition
	}
	return bracketUnlimited
}

// officialBracket returns the lowest official bracket that allows the combo, and why.
func (c *ClassifiedCombo) officialBracket() (int, string) {
	switch {
	case c.MassLandDenial:
		return bracketUnlimited, "mass land denial"
	case c.isTwoCardCombo():
		return bracketHighPower, "two-card combo"
	case c.ExtraTurn:
		return bracketHighPower, "more than one extra turn"
	default:
		return bracketExhibition, ""
	}
}

// isTwoCardCombo reports whether the combo has exactly two pieces, commanders included, and a
// result of consequence. The API's DefinitelyTwoCard is no substitute: it leaves commanders out
// of the count, so a commander plus two cards passes as two.
func (c *ClassifiedCombo) isTwoCardCombo() bool {
	pieces := 0
	for i := range c.Combo.Uses {
		pieces += c.Combo.Uses[i].Quantity
	}
	for _, template := range c.Combo.Requires {
		pieces += template.Quantity
	}
	return pieces == twoCards && c.BorderlineRelevant
}
