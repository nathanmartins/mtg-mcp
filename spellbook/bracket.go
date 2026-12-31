package spellbook

import (
	"fmt"
	"slices"

	"github.com/nathanmartins/mtg-mcp/v4/cardlookup"
)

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
	// allow. Of these, bracket 3 allows no permanent fast mana and bracket 4 at most
	// maxFastManaHighPower.
	maxGameChangersClash     = 3
	maxGameChangersHighPower = 6
	maxFastManaHighPower     = 3
	// maxExtraTurnCards is the announcement's rule of thumb for brackets 1 to 3, where a deck
	// must not intend to take more than one extra turn.
	maxExtraTurnCards = 1
	// twoCards is the size of the combos that brackets 1 to 3 rule out.
	twoCards = 2
)

// PermanentFastMana returns the "Permanent Fast Mana" category of Game Changers, sorted, as the
// announcement of December 14, 2026 lists it:
// https://magic.wizards.com/en/news/announcements/commander-brackets-beta-update-december-14-2026
// The API does not flag these cards, so the list is kept here. Sol Ring is not a Game Changer.
func PermanentFastMana() []string {
	return []string{
		"Ancient Tomb", "Chrome Mox", "Gaea's Cradle", "Gemstone Caverns", "Grim Monolith", "Lion's Eye Diamond",
		"Mana Vault", "Mishra's Workshop", "Mox Amber", "Mox Diamond", "Mox Opal", "Serra's Sanctum",
	}
}

// IsPermanentFastMana reports whether a card is in the announcement's "Permanent Fast Mana"
// category of Game Changers. Case and accents are ignored.
func IsPermanentFastMana(name string) bool {
	folded := cardlookup.Fold(name)
	return slices.ContainsFunc(PermanentFastMana(), func(card string) bool { return cardlookup.Fold(card) == folded })
}

// MaxPermanentFastMana returns how many permanent fast mana Game Changers an official bracket
// allows, -1 for any number.
func MaxPermanentFastMana(bracket int) int {
	switch {
	case bracket < bracketHighPower:
		return 0
	case bracket == bracketHighPower:
		return maxFastManaHighPower
	default:
		return -1
	}
}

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

// fastManaBracket returns the lowest official bracket that allows count permanent fast mana
// Game Changers.
func fastManaBracket(count int) int {
	switch {
	case count == 0:
		return bracketExhibition
	case count <= maxFastManaHighPower:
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
	return c.Combo.Pieces() == twoCards && c.BorderlineRelevant
}

// Pieces counts the cards a combo needs, commanders and open card slots included.
func (v *Variant) Pieces() int {
	pieces := 0
	for i := range v.Uses {
		pieces += v.Uses[i].Quantity
	}
	for _, template := range v.Requires {
		pieces += template.Quantity
	}
	return pieces
}

// LowestBracket returns the lowest official bracket whose limits the deck meets, by the cards
// and combos the API classified. Banned cards are left out; see Excess.
func (e *Estimate) LowestBracket() int {
	lowest := max(
		gameChangerBracket(e.count(isGameChanger)),
		fastManaBracket(e.count(isFastMana)),
		massLandDenialBracket(e.count(isLandDenial)),
		extraTurnBracket(e.count(isExtraTurn)),
	)
	for i := range e.Combos {
		bracket, _ := e.Combos[i].officialBracket()
		lowest = max(lowest, bracket)
	}
	return lowest
}

// Excess is one thing that keeps a deck out of a bracket: Remove of Cards would have to go.
type Excess struct {
	Reason string
	Cards  []string
	Remove int
}

// Excess lists what keeps the deck out of the official bracket target, by the limits checked
// here, banned cards first. It is empty when the deck already fits.
func (e *Estimate) Excess(target int) []Excess {
	var excess []Excess
	if banned := e.names(isBanned); len(banned) > 0 {
		excess = append(excess, Excess{"not legal in Commander", banned, len(banned)})
	}
	allowed := map[int]int{
		bracketExhibition: 0, bracketExhibition + 1: 0, bracketClash: maxGameChangersClash,
		bracketHighPower: maxGameChangersHighPower,
	}
	if limit, limited := allowed[target]; limited && e.count(isGameChanger) > limit {
		excess = append(excess, Excess{
			fmt.Sprintf("%d Game Changers, bracket %d allows %d", e.count(isGameChanger), target, limit),
			e.names(isGameChanger), e.count(isGameChanger) - limit,
		})
	}
	// Brackets 1 and 2 allow no Game Changers at all, which the limit above already covers.
	fastMana, fastManaLimit := e.count(isFastMana), MaxPermanentFastMana(target)
	if target >= bracketClash && fastManaLimit >= 0 && fastMana > fastManaLimit {
		reason := fmt.Sprintf("%d permanent fast mana Game Changers, bracket %d allows %d",
			fastMana, target, fastManaLimit)
		if fastManaLimit == 0 {
			reason = fmt.Sprintf("permanent fast mana, bracket %d allows none of these Game Changers", target)
		}
		excess = append(excess, Excess{reason, e.names(isFastMana), fastMana - fastManaLimit})
	}
	if count := e.count(isLandDenial); count > 0 && target < bracketUnlimited {
		excess = append(excess, Excess{"mass land denial, only bracket 5 allows it", e.names(isLandDenial), count})
	}
	if count := e.count(isExtraTurn); count > maxExtraTurnCards && target < bracketHighPower {
		excess = append(excess, Excess{
			fmt.Sprintf("%d extra-turn cards, brackets 1-3 expect at most %d", count, maxExtraTurnCards),
			e.names(isExtraTurn), count - maxExtraTurnCards,
		})
	}
	for i := range e.Combos {
		combo := &e.Combos[i].Combo
		if bracket, reason := e.Combos[i].officialBracket(); bracket > target {
			var cards []string
			for j := range combo.Uses {
				cards = append(cards, combo.Uses[j].Card.Name)
			}
			excess = append(excess, Excess{
				fmt.Sprintf("%s (lowest bracket %d): %s", reason, bracket, combo.LinkedName()), cards, 1,
			})
		}
	}
	return excess
}

func isBanned(card ClassifiedCard) bool      { return card.Banned }
func isGameChanger(card ClassifiedCard) bool { return card.GameChanger }
func isLandDenial(card ClassifiedCard) bool  { return card.MassLandDenial }
func isExtraTurn(card ClassifiedCard) bool   { return card.ExtraTurn }

// isFastMana reports whether a card is a permanent fast mana Game Changer.
func isFastMana(card ClassifiedCard) bool {
	return card.GameChanger && IsPermanentFastMana(card.Card.Name)
}

// names lists the cards with a trait, sorted.
func (e *Estimate) names(has func(ClassifiedCard) bool) []string {
	var names []string
	for _, card := range e.Cards {
		if has(card) {
			names = append(names, card.Card.Name)
		}
	}
	slices.Sort(names)
	return names
}
