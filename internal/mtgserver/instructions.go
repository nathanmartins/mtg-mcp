package mtgserver

import (
	"fmt"
	"strings"
)

// Instructions returns the text the server sends when a client connects. It covers what should happen
// when the user asks for a deck in their own words instead of picking the build_commander_deck prompt.
// Clients may ignore or cut it, so descriptions and results of the tools repeat the main points.
func Instructions() string {
	return "Tools for Magic: The Gathering cards, rules, prices, decks and combos.\n\n" +
		"Card names: if the user gives only part of a name, pass it to `get_card_details`. " +
		"A single match is used; say which card it is. If several cards fit, it lists them: " +
		"let the user choose, with pictures from `show_cards` if that helps. Never ask about a full card name.\n\n" +
		"Building a Commander deck: " + bracketQuestion() + " " +
		"Then collect ideas with `get_edhrec_recommendations` and `search_cards`, and check the list with " +
		"`validate_deck` and `estimate_bracket` until it passes. " + showDeckHint() + "\n"
}

// bracketQuestion tells the client to ask for the target bracket of a new Commander deck.
func bracketQuestion() string {
	options := make([]string, 0, maxBracket)
	for number := minBracket; number <= maxBracket; number++ {
		options = append(options, bracketSummary(number))
	}
	return fmt.Sprintf("Before you build a new Commander deck, ask the user for the target bracket unless they "+
		"already named one: %s. Explain the options briefly. The same question may mention budget and theme as "+
		"optional, if they are open. Do not ask for more details.", strings.Join(options, "; "))
}

// bracketSummary shortens the guidance to its first phrase: "Bracket 1 (Exhibition): theme before power".
func bracketSummary(number int) string {
	guidance := bracketGuidance()[number]
	if end := strings.IndexAny(guidance, ";."); end >= 0 {
		return guidance[:end]
	}
	return guidance
}

// showDeckHint tells the client how to present a deck it has built.
func showDeckHint() string {
	return "When a deck you built is finished, show it once with `show_cards`: the commander in `commander` " +
		"(two on two lines), the rest with quantities in `cards`, and `group_by_type` set to true. " +
		"Do not show every draft."
}
