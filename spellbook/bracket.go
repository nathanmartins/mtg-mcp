package spellbook

import (
	"fmt"
	"slices"

	"github.com/nathanmartins/mtg-mcp/v4/cardlookup"
)

// The official Commander brackets and their limits, as announced on December 14, 2026:
// https://magic.wizards.com/en/news/announcements/commander-brackets-beta-update-december-14-2026
// The API decides which brackets a deck fits; the limits here only tell how many cards must go.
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
)

// PermanentFastMana returns the "Permanent Fast Mana" category of Game Changers, sorted, as the
// announcement of December 14, 2026 lists it:
// https://magic.wizards.com/en/news/announcements/commander-brackets-beta-update-december-14-2026
// The list is kept here for cards that are not in a deck yet. Sol Ring is not a Game Changer.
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

// maxGameChangers returns how many Game Changers a bracket below 5 allows.
func maxGameChangers(bracket int) int {
	switch bracket {
	case bracketClash:
		return maxGameChangersClash
	case bracketHighPower:
		return maxGameChangersHighPower
	default:
		return 0
	}
}

func officialBracketName(bracket int) string {
	names := []string{"Exhibition", "Battlecruiser", "Clash", "High-Power", "Unlimited"}
	return fmt.Sprintf("%d (%s)", bracket, names[bracket-1])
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

// Excess is one thing that keeps a deck out of a bracket: Remove of Cards would have to go. Cards is
// empty for a combo whose cards are not known, and Remove is 0 if the API does not say what to remove.
type Excess struct {
	Reason string
	Cards  []string
	Remove int
}

// Excess lists what keeps the deck out of the official bracket target. It is empty when the deck fits,
// also if it needs a judgement call.
func (e *Estimate) Excess(target int, details DeckDetails) []Excess {
	var excess []Excess
	for i := range e.Reasons {
		if reason := &e.Reasons[i]; reason.rulesOut(target) && !reason.onlyCombos() {
			if cards := e.cardExcess(reason, target, details); cards != nil {
				excess = append(excess, *cards)
			}
		}
	}
	for _, finding := range e.combosWith(func(reason *BracketReason) bool { return reason.rulesOut(target) }) {
		var cards []string
		if combo := details.combo(finding.id); combo != nil {
			for i := range combo.Uses {
				cards = append(cards, combo.Uses[i].Card.Name)
			}
		}
		excess = append(excess, Excess{finding.labels() + ": " + details.link(finding.id), cards, 1})
	}
	return excess
}

// cardExcess says how many of a reason's cards must go for the target, or nil if another reason covers it.
func (e *Estimate) cardExcess(reason *BracketReason, target int, details DeckDetails) *Excess {
	cards, label, allowed := reason.Cards, ruleLabel(reason.Rule), 0
	switch reason.Rule {
	case ruleGameChangers, ruleManyGameChangers, ruleTooManyGameChangers:
		allowed = maxGameChangers(target)
	case ruleFastMana, ruleTooMuchFastMana:
		if target >= bracketClash {
			allowed = max(0, MaxPermanentFastMana(target))
			break
		}
		// The brackets below allow no Game Changers at all, whether or not they are fast mana.
		if e.countsGameChangers() {
			return nil
		}
		label = labelGameChangers
		cards = slices.Clone(cards)
		for _, name := range details.GameChangers {
			if !slices.Contains(cards, name) {
				cards = append(cards, name)
			}
		}
	case ruleExtraTurnCards:
		allowed = maxExtraTurnCards
	default:
		return &Excess{label, cards, len(cards)}
	}
	return &Excess{
		fmt.Sprintf("%d %s, bracket %d allows %d", len(cards), label, target, allowed),
		cards, max(1, len(cards)-allowed),
	}
}

// countsGameChangers reports whether a reason names all Game Changers of the deck.
func (e *Estimate) countsGameChangers() bool {
	return slices.ContainsFunc(e.Reasons, func(reason BracketReason) bool {
		return ruleLabel(reason.Rule) == labelGameChangers
	})
}
