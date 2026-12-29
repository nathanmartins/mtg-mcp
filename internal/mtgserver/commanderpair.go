package mtgserver

import (
	"fmt"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/internal/cardlookup"
	"github.com/nathanmartins/mtg-mcp/v4/internal/cardrules"
	"github.com/nathanmartins/mtg-mcp/v4/internal/formats"
)

// commanderPairSize is the number of commanders in a deck that uses a partner ability.
const commanderPairSize = 2

// explainInvalidPair says why cardrules.PairingAbility found no way to combine the two cards.
func explainInvalidPair(first, second scryfall.Card) string {
	if cardlookup.Key(first.Name) == cardlookup.Key(second.Name) {
		return fmt.Sprintf(
			"❌ **ERROR:** %s is named twice: the two commanders must be different cards (rule 903.5b).\n\n",
			first.Name,
		)
	}
	text := fmt.Sprintf("❌ **ERROR:** %s and %s cannot be commanders together (rule 702.124):\n  - %s\n  - %s\n",
		first.Name, second.Name, describePairing(first), describePairing(second))
	if len(cardrules.PartnerAbilities(first)) > 0 && len(cardrules.PartnerAbilities(second)) > 0 {
		text += "  - Different partner abilities do not combine with each other.\n"
	}
	return text + "\n"
}

// describePairing lists what card could be paired with.
func describePairing(card scryfall.Card) string {
	var options []string
	for _, ability := range cardrules.PartnerAbilities(card) {
		options = append(options, fmt.Sprintf("has %s (needs %s)", ability.Label(), ability.Needs()))
	}
	if cardrules.IsBackground(card) {
		options = append(options, "is a Background (needs a commander with Choose a Background)")
	}
	if cardrules.IsDoctor(card) {
		options = append(options, "is a Time Lord Doctor (needs a commander with Doctor's companion)")
	}
	if len(options) == 0 {
		return card.Name + " has no partner ability"
	}
	return card.Name + " " + strings.Join(options, " and ")
}

// commanderPair reports on a deck's two commanders in format and returns their combined color identity.
func (r *deckReport) commanderPair(first, second scryfall.Card, format formats.Format) []scryfall.Color {
	identity := cardrules.CombinedColorIdentity(first, second)
	r.printf("**Commanders:** %s and %s\n", first.Name, second.Name)
	r.printf("**Color Identity:** %s\n", cardrules.FormatColorIdentity(identity))

	ability, paired := cardrules.PairingAbility(first, second)
	if paired {
		r.printf("**Commander Pair:** ✅ %s\n", ability.Label())
	}
	r.printf("\n")
	if !paired {
		r.problem(explainInvalidPair(first, second))
	}

	eligible, requirement := cardrules.CommanderRule(format)
	for _, card := range []scryfall.Card{first, second} {
		r.commanderLegality(card, format)
		// A Background is no commander on its own; whether it may be one here is the pair check's call.
		if !eligible(card) && !cardrules.IsBackground(card) {
			r.problem(fmt.Sprintf("❌ **ERROR:** %s cannot be a commander: %s\n\n", card.Name, requirement))
		}
		if strings.Contains(
			strings.ToLower(cardrules.FrontFace(card).OracleText),
			"choose a color before the game begins",
		) {
			r.printf("ℹ️ %s also adds one color of your choice to the color identity (rule 903.4b). "+
				"That color is not counted here, so cards of it are listed as outside the color identity.\n\n", card.Name)
		}
	}
	return identity
}
