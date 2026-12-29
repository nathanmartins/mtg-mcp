package cardrules

import (
	"regexp"
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/internal/cardlookup"
)

// partnerKind names one of the partner abilities in rule 702.124a. Different kinds never combine
// (rule 702.124f).
type partnerKind int

const (
	partnerPlain     partnerKind = iota // "Partner"
	partnerVariant                      // "Partner—[text]", such as "Partner—Friends forever"
	partnerWithName                     // "Partner with [name]"
	chooseBackground                    // "Choose a Background"
	doctorsCompanion                    // "Doctor's companion"
)

// PartnerAbility is one partner ability printed on a card. detail holds the [text] of a
// partnerVariant or the [name] of a partnerWithName, and is empty for the other kinds.
type PartnerAbility struct {
	kind   partnerKind
	detail string
}

// partnerVariantPattern matches "Partner—[text]" with the reminder text already removed.
var partnerVariantPattern = regexp.MustCompile(`(?i)^partner\s*[—–-]\s*(.+)$`)

// partnerWithPattern matches "Partner with [name]" with the reminder text already removed.
var partnerWithPattern = regexp.MustCompile(`(?i)^partner with (.+)$`)

// PartnerAbilities reads the partner abilities off a card's front face. Only a line that consists
// of the ability (plus reminder text) counts, because other cards mention partner abilities in
// their rules text. Scryfall's keywords are no help: they list "Partner" for "Partner with [name]"
// and for every "Partner—[text]" as well.
func PartnerAbilities(card scryfall.Card) []PartnerAbility {
	var abilities []PartnerAbility
	for line := range strings.SplitSeq(FrontFace(card).OracleText, "\n") {
		ability, _, _ := strings.Cut(line, "(")
		ability = strings.ReplaceAll(strings.TrimSpace(ability), "’", "'")
		switch strings.ToLower(ability) {
		case "partner":
			abilities = append(abilities, PartnerAbility{kind: partnerPlain})
			continue
		case "friends forever": // the wording before it became "Partner—Friends forever"
			abilities = append(abilities, PartnerAbility{kind: partnerVariant, detail: "Friends forever"})
			continue
		case "choose a background":
			abilities = append(abilities, PartnerAbility{kind: chooseBackground})
			continue
		case "doctor's companion":
			abilities = append(abilities, PartnerAbility{kind: doctorsCompanion})
			continue
		}
		if match := partnerWithPattern.FindStringSubmatch(ability); match != nil {
			abilities = append(abilities, PartnerAbility{kind: partnerWithName, detail: match[1]})
		} else if match = partnerVariantPattern.FindStringSubmatch(ability); match != nil {
			abilities = append(abilities, PartnerAbility{kind: partnerVariant, detail: match[1]})
		}
	}
	return abilities
}

// Label renders the ability the way it is printed.
func (a PartnerAbility) Label() string {
	switch a.kind {
	case partnerVariant:
		return "Partner—" + a.detail
	case partnerWithName:
		return "Partner with " + a.detail
	case chooseBackground:
		return "Choose a Background"
	case doctorsCompanion:
		return "Doctor's companion"
	case partnerPlain:
	}
	return "Partner"
}

// Needs says what the other commander must be for the ability to apply.
func (a PartnerAbility) Needs() string {
	switch a.kind {
	case partnerVariant:
		return "another card with " + a.Label()
	case partnerWithName:
		return a.detail + ", which must name this card in return"
	case chooseBackground:
		return "a legendary Background enchantment"
	case doctorsCompanion:
		return "a legendary Time Lord Doctor creature with no other creature types"
	case partnerPlain:
	}
	return "another card with plain Partner"
}

// Allows reports whether the ability, printed on card, lets other be the second commander.
func (a PartnerAbility) Allows(card, other scryfall.Card) bool {
	switch a.kind {
	case partnerPlain, partnerVariant:
		return slices.ContainsFunc(PartnerAbilities(other), func(b PartnerAbility) bool {
			return b.kind == a.kind && strings.EqualFold(b.detail, a.detail)
		})
	case partnerWithName:
		return IsNamed(other, a.detail) &&
			slices.ContainsFunc(PartnerAbilities(other), func(b PartnerAbility) bool {
				return b.kind == partnerWithName && IsNamed(card, b.detail)
			})
	case chooseBackground:
		return IsBackground(other)
	case doctorsCompanion:
		return IsDoctor(other)
	}
	return false
}

// IsNamed reports whether name is the card's full name or its front face's name.
func IsNamed(card scryfall.Card, name string) bool {
	if cardlookup.Key(card.Name) == cardlookup.Key(name) {
		return true
	}
	return len(card.CardFaces) > 0 && cardlookup.Key(card.CardFaces[0].Name) == cardlookup.Key(name)
}

// IsBackground reports whether card is a legendary Background enchantment (rule 702.124k).
func IsBackground(card scryfall.Card) bool {
	types, subtypes := SplitTypeLine(card)
	return slices.Contains(types, "legendary") && slices.Contains(types, "enchantment") &&
		slices.Contains(subtypes, "background")
}

// IsDoctor reports whether card is a legendary Time Lord Doctor creature with no other creature
// types (rule 702.124m).
func IsDoctor(card scryfall.Card) bool {
	types, subtypes := SplitTypeLine(card)
	return slices.Contains(types, "legendary") && slices.Contains(types, "creature") &&
		slices.Equal(subtypes, []string{"time", "lord", "doctor"})
}

// PairingAbility returns the partner ability that lets the two cards be commanders together,
// whichever of them it is printed on, and whether there is one.
func PairingAbility(first, second scryfall.Card) (PartnerAbility, bool) {
	if cardlookup.Key(first.Name) == cardlookup.Key(second.Name) { // rule 903.5b: one copy of each card
		return PartnerAbility{}, false
	}
	for _, ability := range PartnerAbilities(first) {
		if ability.Allows(first, second) {
			return ability, true
		}
	}
	for _, ability := range PartnerAbilities(second) {
		if ability.Allows(second, first) {
			return ability, true
		}
	}
	return PartnerAbility{}, false
}

// CombinedColorIdentity returns the union of both color identities (rule 702.124c) in WUBRG order.
func CombinedColorIdentity(first, second scryfall.Card) []scryfall.Color {
	var union []scryfall.Color
	for _, color := range []scryfall.Color{
		scryfall.ColorWhite, scryfall.ColorBlue, scryfall.ColorBlack, scryfall.ColorRed, scryfall.ColorGreen,
	} {
		if slices.Contains(first.ColorIdentity, color) || slices.Contains(second.ColorIdentity, color) {
			union = append(union, color)
		}
	}
	return union
}
