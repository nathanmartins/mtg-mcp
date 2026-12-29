package mtgserver

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/internal/formats"
)

// pauperCommanderRequirement words pauperCommanderEligible for validate_deck's error messages.
const pauperCommanderRequirement = "in Pauper Commander it must be a creature that is not a land, a Vehicle, " +
	"or a Spacecraft with power/toughness, legendary or not, or say it can be your commander."

// uncommonRequirement says which printings count for a Pauper Commander commander.
const uncommonRequirement = "printed at uncommon in paper or on Magic Online (MTG Arena does not count)"

// pauperCommanderEligible reports whether card can lead a Pauper Commander deck, its rarity aside:
// a nonland creature, Vehicle, or Spacecraft with power/toughness, which need not be legendary, or a
// card that says it can be your commander.
func pauperCommanderEligible(card scryfall.Card) bool {
	front := frontFace(card)
	if strings.Contains(strings.ToLower(front.oracleText), "can be your commander") {
		return true
	}
	types, _ := splitTypeLine(card)
	typeLine := strings.ToLower(front.typeLine)
	switch {
	case slices.Contains(types, "land"): // Dryad Arbor
		return false
	case slices.Contains(types, "creature"), strings.Contains(typeLine, "vehicle"):
		return true
	case strings.Contains(typeLine, "spacecraft"):
		return front.power != nil
	default:
		return false
	}
}

// commanderRule returns the test whether a card can be a commander in format, its rarity aside, and
// the words that explain it.
func commanderRule(format formats.Format) (func(scryfall.Card) bool, string) {
	if format.Name == formats.PauperCommander {
		return pauperCommanderEligible, pauperCommanderRequirement
	}
	return commanderEligible, commanderRequirement
}

// pauperCommanderVerdict says whether card can be the commander of a Pauper Commander deck, which
// Scryfall's legality does not tell.
func (s *Server) pauperCommanderVerdict(ctx context.Context, card scryfall.Card) string {
	const heading = "**As the commander:** "
	if !pauperCommanderEligible(card) {
		return heading + "❌ It cannot be the commander: " + pauperCommanderRequirement + "\n\n"
	}
	uncommon, err := s.uncommonCards(ctx, card)
	switch {
	case err != nil:
		return heading + fmt.Sprintf("⚠️ Could not check whether it was printed at uncommon: %v\n\n", err)
	case uncommon[card.OracleID]:
		return heading + "✅ It can be the commander: it was " + uncommonRequirement + ".\n\n"
	default:
		return heading + "❌ It cannot be the commander: it must be " + uncommonRequirement + ".\n\n"
	}
}

// uncommonCards returns the Oracle IDs of the cards that have a printing at uncommon in paper or
// on Magic Online, with one search for all of them.
func (s *Server) uncommonCards(ctx context.Context, cards ...scryfall.Card) (map[string]bool, error) {
	terms := make([]string, 0, len(cards))
	for _, card := range cards {
		terms = append(terms, "oracleid:"+card.OracleID)
	}
	query := fmt.Sprintf("(%s) rarity:uncommon (game:paper or game:mtgo)", strings.Join(terms, " or "))
	uncommon := make(map[string]bool)
	result, err := s.scryfallClient.SearchCards(ctx, query, scryfall.SearchCardsOptions{
		Unique: scryfall.UniqueModeCards,
	})
	if isNoMatch(err) {
		return uncommon, nil
	}
	if err != nil {
		return nil, fmt.Errorf("search the uncommon printings: %w", err)
	}
	for _, card := range result.Cards {
		uncommon[card.OracleID] = true
	}
	return uncommon, nil
}

// uncommonCommanders reports whether each commander was printed at uncommon, as Pauper Commander
// requires. A Background must be uncommon as well.
func (s *Server) uncommonCommanders(ctx context.Context, r *deckReport, commanders ...scryfall.Card) {
	uncommon, err := s.uncommonCards(ctx, commanders...)
	if err != nil {
		r.problem(fmt.Sprintf("⚠️ **Could not check the commander's rarity:** %v\n\n", err))
		return
	}
	for _, card := range commanders {
		if uncommon[card.OracleID] {
			r.printf("**Rarity:** ✅ %s was %s\n\n", card.Name, uncommonRequirement)
			continue
		}
		r.problem(fmt.Sprintf("❌ **ERROR:** %s cannot be a commander: it must be %s.\n\n",
			card.Name, uncommonRequirement))
	}
}
