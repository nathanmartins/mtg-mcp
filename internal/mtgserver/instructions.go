package mtgserver

import (
	"fmt"
	"strings"

	"github.com/nathanmartins/mtg-mcp/v4/brackets"
)

// Instructions returns the text the server sends when a client connects. It covers what should happen
// when the user asks for a deck in their own words instead of picking the build_commander_deck or
// build_constructed_deck prompt.
// Clients may ignore or cut it, so descriptions and results of the tools repeat the main points.
func Instructions() string {
	return "Tools for Magic: The Gathering cards, rules, prices, decks and combos.\n\n" +
		"Reading cards: " + readCardsHint() + "\n\n" +
		"Listing cards: " + listCardsHint() + "\n\n" +
		"Choosing between cards: " + showChoicesHint() + "\n\n" +
		"Card names: if the user gives only part of a name, pass it to `get_card_details`, which finds all cards " +
		"that fit. A single match is used; say which card it is. If several fit, let the user choose as above. " +
		"Never ask about a full card name.\n\n" +
		"Building a Commander deck: " + bracketQuestion() + " " +
		"Then collect ideas with `get_edhrec_recommendations` and `search_cards`, and check the list with " +
		"`validate_deck` and `estimate_bracket` until it passes. Then call `analyze_deck` with the target bracket " +
		"and apply the tips that fit the user's plan. " + showDeckHint() + "\n\n" +
		"Building a deck without a commander, such as Pauper: the user can start the `build_constructed_deck` " +
		"prompt; either way, check the list with `validate_deck` and its `format` until it passes.\n"
}

// readCardsHint tells the client to work from the text of the cards. Models recall many cards roughly right
// and then suggest combos and plays that the exact wording or the rules do not allow.
func readCardsHint() string {
	return "Before you suggest a card, combo or play, read the current text of every card in it; do not trust " +
		"your memory. One `search_cards` query with (!\"Card A\" or !\"Card B\") and limit 50 returns their " +
		"texts. Check each step against the exact words: costs, targets, zones, timing, limits such as \"once " +
		"each turn\", and whether a loop pays for itself. " + countManaHint() + " If in doubt, use `get_card_rulings` and `search_rules`. " +
		"Drop what does not work, and say so if you could not verify it."
}

// countManaHint tells the client how to count mana. Models tend to take a card that turns one mana into another
// color for a source of extra mana.
func countManaHint() string {
	return "Count mana net of what an ability costs: a filter that takes {1} for one mana of any color adds none, " +
		"it only changes the color, and with {T} in its cost it works once per untap."
}

// readCardsNote reminds of readCardsHint in results that name cards without their text, as not every client
// passes the instructions on.
func readCardsNote() string {
	return "\n*These are card names without their text. Before you suggest any of them, or how they work together, " +
		"read the cards: one `search_cards` query with (!\"Card A\" or !\"Card B\") and limit 50 returns their texts. Check " +
		"each interaction against the exact words, not from memory. " + countManaHint() + " Show the cards you list " +
		"with `show_cards`.*\n"
}

// comboStepsNote adds to readCardsNote where the steps of a listed combo are.
func comboStepsNote() string {
	return readCardsNote() + "\n*For the steps and prerequisites of a combo listed here, call `search_combos` with its " +
		"cards; do not make them up. A combo that no tool lists is unverified: say so if you suggest one.*\n"
}

// listCardsHint tells the client to show the cards of an answer. The drafts of a deck are left out, as in
// showDeckHint.
func listCardsHint() string {
	return "Whenever your answer lists several cards, such as search results, suggestions, cuts or combo pieces, " +
		"also show them with one `show_cards` call if you can. Drafts of a deck are the exception."
}

// showChoicesHint tells the client to show the cards before it asks which one is meant: the user may
// not know them, and a question dialog has no room for their text. Models know many cards by heart and
// would ask without calling any tool, so the hint must not depend on the result of another one.
func showChoicesHint() string {
	return "Before you ask the user which of several cards they mean, always call `show_cards` with these cards " +
		"and wait for its result, even if you already know the cards: the user may not, and needs to read them. " +
		"If a commander is wanted, show only the possible commanders. Ask after that, not in the same step."
}

// bracketQuestion tells the client to ask for the target bracket of a new Commander deck.
func bracketQuestion() string {
	options := make([]string, 0, brackets.Max)
	for number := brackets.Min; number <= brackets.Max; number++ {
		options = append(options, bracketSummary(number))
	}
	return fmt.Sprintf("Before you build a new Commander deck, ask the user for the target bracket unless they "+
		"already named one: %s. Explain the options briefly. The same question may mention budget and theme as "+
		"optional, if they are open. Do not ask for more details. If it is also open which card is the commander, "+
		"call `show_cards` with the candidates before you ask.", strings.Join(options, "; "))
}

// bracketNote adds the current brackets to a tool result. Not every client passes the instructions on,
// and a model may then ask for a bracket from memory, by names and limits that no longer apply.
func bracketNote() string {
	var out strings.Builder
	out.WriteString("\n## If You Are Building a Deck\n\n" +
		"The official brackets changed on December 14, 2026; older names and limits no longer apply:\n\n")
	for number := brackets.Min; number <= brackets.Max; number++ {
		out.WriteString("- " + brackets.Guidance()[number] + "\n")
	}
	out.WriteString(
		"\nIf the user has not named a bracket, ask before you choose cards. If they chose one by an older " +
			"description, tell them what it means now.\n",
	)
	return out.String()
}

// bracketSummary shortens the guidance to its first phrase: "Bracket 1 (Exhibition): theme before power".
func bracketSummary(number int) string {
	guidance := brackets.Guidance()[number]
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
