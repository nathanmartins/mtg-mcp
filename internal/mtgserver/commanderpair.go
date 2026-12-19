package mtgserver

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/internal/formats"
)

// commanderPairSize is the number of commanders in a deck that uses a partner ability.
const commanderPairSize = 2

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

// partnerAbility is one partner ability printed on a card. detail holds the [text] of a
// partnerVariant or the [name] of a partnerWithName, and is empty for the other kinds.
type partnerAbility struct {
	kind   partnerKind
	detail string
}

// partnerVariantPattern matches "Partner—[text]" with the reminder text already removed.
var partnerVariantPattern = regexp.MustCompile(`(?i)^partner\s*[—–-]\s*(.+)$`)

// partnerWithPattern matches "Partner with [name]" with the reminder text already removed.
var partnerWithPattern = regexp.MustCompile(`(?i)^partner with (.+)$`)

// partnerAbilities reads the partner abilities off a card's front face. Only a line that consists
// of the ability (plus reminder text) counts, because other cards mention partner abilities in
// their rules text. Scryfall's keywords are no help: they list "Partner" for "Partner with [name]"
// and for every "Partner—[text]" as well.
func partnerAbilities(card scryfall.Card) []partnerAbility {
	var abilities []partnerAbility
	for line := range strings.SplitSeq(frontFace(card).oracleText, "\n") {
		ability, _, _ := strings.Cut(line, "(")
		ability = strings.ReplaceAll(strings.TrimSpace(ability), "’", "'")
		switch strings.ToLower(ability) {
		case "partner":
			abilities = append(abilities, partnerAbility{kind: partnerPlain})
			continue
		case "friends forever": // the wording before it became "Partner—Friends forever"
			abilities = append(abilities, partnerAbility{kind: partnerVariant, detail: "Friends forever"})
			continue
		case "choose a background":
			abilities = append(abilities, partnerAbility{kind: chooseBackground})
			continue
		case "doctor's companion":
			abilities = append(abilities, partnerAbility{kind: doctorsCompanion})
			continue
		}
		if match := partnerWithPattern.FindStringSubmatch(ability); match != nil {
			abilities = append(abilities, partnerAbility{kind: partnerWithName, detail: match[1]})
		} else if match = partnerVariantPattern.FindStringSubmatch(ability); match != nil {
			abilities = append(abilities, partnerAbility{kind: partnerVariant, detail: match[1]})
		}
	}
	return abilities
}

// label renders the ability the way it is printed.
func (a partnerAbility) label() string {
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

// needs says what the other commander must be for the ability to apply.
func (a partnerAbility) needs() string {
	switch a.kind {
	case partnerVariant:
		return "another card with " + a.label()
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

// allows reports whether the ability, printed on card, lets other be the second commander.
func (a partnerAbility) allows(card, other scryfall.Card) bool {
	switch a.kind {
	case partnerPlain, partnerVariant:
		return slices.ContainsFunc(partnerAbilities(other), func(b partnerAbility) bool {
			return b.kind == a.kind && strings.EqualFold(b.detail, a.detail)
		})
	case partnerWithName:
		return isNamed(other, a.detail) &&
			slices.ContainsFunc(partnerAbilities(other), func(b partnerAbility) bool {
				return b.kind == partnerWithName && isNamed(card, b.detail)
			})
	case chooseBackground:
		return isBackground(other)
	case doctorsCompanion:
		return isDoctor(other)
	}
	return false
}

// isNamed reports whether name is the card's full name or its front face's name.
func isNamed(card scryfall.Card, name string) bool {
	if cardKey(card.Name) == cardKey(name) {
		return true
	}
	return len(card.CardFaces) > 0 && cardKey(card.CardFaces[0].Name) == cardKey(name)
}

// splitTypeLine returns the lowercase words before and after the dash of the front face's type line.
func splitTypeLine(card scryfall.Card) ([]string, []string) {
	types, subtypes, _ := strings.Cut(strings.ToLower(frontFace(card).typeLine), "—")
	return strings.Fields(types), strings.Fields(subtypes)
}

// isBackground reports whether card is a legendary Background enchantment (rule 702.124k).
func isBackground(card scryfall.Card) bool {
	types, subtypes := splitTypeLine(card)
	return slices.Contains(types, "legendary") && slices.Contains(types, "enchantment") &&
		slices.Contains(subtypes, "background")
}

// isDoctor reports whether card is a legendary Time Lord Doctor creature with no other creature
// types (rule 702.124m).
func isDoctor(card scryfall.Card) bool {
	types, subtypes := splitTypeLine(card)
	return slices.Contains(types, "legendary") && slices.Contains(types, "creature") &&
		slices.Equal(subtypes, []string{"time", "lord", "doctor"})
}

// pairingAbility returns the partner ability that lets the two cards be commanders together,
// whichever of them it is printed on, and whether there is one.
func pairingAbility(first, second scryfall.Card) (partnerAbility, bool) {
	if cardKey(first.Name) == cardKey(second.Name) { // rule 903.5b: one copy of each card
		return partnerAbility{}, false
	}
	for _, ability := range partnerAbilities(first) {
		if ability.allows(first, second) {
			return ability, true
		}
	}
	for _, ability := range partnerAbilities(second) {
		if ability.allows(second, first) {
			return ability, true
		}
	}
	return partnerAbility{}, false
}

// explainInvalidPair says why pairingAbility found no way to combine the two cards.
func explainInvalidPair(first, second scryfall.Card) string {
	if cardKey(first.Name) == cardKey(second.Name) {
		return fmt.Sprintf(
			"❌ **ERROR:** %s is named twice: the two commanders must be different cards (rule 903.5b).\n\n",
			first.Name,
		)
	}
	text := fmt.Sprintf("❌ **ERROR:** %s and %s cannot be commanders together (rule 702.124):\n  - %s\n  - %s\n",
		first.Name, second.Name, describePairing(first), describePairing(second))
	if len(partnerAbilities(first)) > 0 && len(partnerAbilities(second)) > 0 {
		text += "  - Different partner abilities do not combine with each other.\n"
	}
	return text + "\n"
}

// describePairing lists what card could be paired with.
func describePairing(card scryfall.Card) string {
	var options []string
	for _, ability := range partnerAbilities(card) {
		options = append(options, fmt.Sprintf("has %s (needs %s)", ability.label(), ability.needs()))
	}
	if isBackground(card) {
		options = append(options, "is a Background (needs a commander with Choose a Background)")
	}
	if isDoctor(card) {
		options = append(options, "is a Time Lord Doctor (needs a commander with Doctor's companion)")
	}
	if len(options) == 0 {
		return card.Name + " has no partner ability"
	}
	return card.Name + " " + strings.Join(options, " and ")
}

// combinedColorIdentity returns the union of both color identities (rule 702.124c) in WUBRG order.
func combinedColorIdentity(first, second scryfall.Card) []scryfall.Color {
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

// commanderPair reports on a deck's two commanders in format and returns their combined color identity.
func (r *deckReport) commanderPair(first, second scryfall.Card, format formats.Format) []scryfall.Color {
	identity := combinedColorIdentity(first, second)
	r.printf("**Commanders:** %s and %s\n", first.Name, second.Name)
	r.printf("**Color Identity:** %s\n", formatColorIdentity(identity))

	ability, paired := pairingAbility(first, second)
	if paired {
		r.printf("**Commander Pair:** ✅ %s\n", ability.label())
	}
	r.printf("\n")
	if !paired {
		r.problem(explainInvalidPair(first, second))
	}

	eligible, requirement := commanderRule(format)
	for _, card := range []scryfall.Card{first, second} {
		if legalitiesByFormat(card.Legalities)[format.Name] == scryfall.LegalityBanned {
			r.problem(
				fmt.Sprintf("❌ **ERROR:** Your commander %s is banned in %s format!\n\n", card.Name, format.Label),
			)
		}
		// A Background is no commander on its own; whether it may be one here is the pair check's call.
		if !eligible(card) && !isBackground(card) {
			r.problem(fmt.Sprintf("❌ **ERROR:** %s cannot be a commander: %s\n\n", card.Name, requirement))
		}
		if strings.Contains(strings.ToLower(frontFace(card).oracleText), "choose a color before the game begins") {
			r.printf("ℹ️ %s also adds one color of your choice to the color identity (rule 903.4b). "+
				"That color is not counted here, so cards of it are listed as outside the color identity.\n\n", card.Name)
		}
	}
	return identity
}
