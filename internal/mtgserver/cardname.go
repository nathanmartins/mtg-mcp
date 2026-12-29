package mtgserver

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/BlueMonday/go-scryfall"

	"github.com/nathanmartins/mtg-mcp/v4/internal/logging"
)

const (
	// scryfallAmbiguous is the error type Scryfall reports when a partial name fits several cards.
	scryfallAmbiguous = "ambiguous"
	// maxNameChoices keeps the list short enough to choose from.
	maxNameChoices = 10
)

// ambiguousNameError reports that a partial card name fits several cards. Its text lists them and
// tells the client to let the user choose.
type ambiguousNameError struct {
	name string
	// total counts all cards that fit; cards holds the first page, most played first.
	total int
	cards []scryfall.Card
}

func (e *ambiguousNameError) Error() string {
	var out strings.Builder
	_, _ = fmt.Fprintf(&out, "%q is not a full card name and fits %d cards", e.name, e.total)
	writeNameChoices(&out, e.cards, e.total)
	out.WriteString("\nUnless the conversation already shows which card is meant, let the user choose before you " +
		"continue; do not guess. " + showChoicesHint() + " Then use the full name.\n")
	return out.String()
}

// writeNameChoices lists the first cards and, when that leaves some out, the possible commanders
// among the rest, because a partial name is most often that of a commander.
func writeNameChoices(out *strings.Builder, cards []scryfall.Card, total int) {
	shown := cards[:min(len(cards), maxNameChoices)]
	if total > len(shown) {
		_, _ = fmt.Fprintf(out, ". The %d most played", len(shown))
	}
	out.WriteString(":\n\n")
	for _, card := range shown {
		_, _ = fmt.Fprintf(out, "- **%s** (%s)", card.Name, frontFace(card).typeLine)
		if legalCommander(card) {
			out.WriteString(", can be a commander")
		}
		out.WriteString("\n")
	}

	var commanders []string
	for _, card := range cards[len(shown):] {
		if legalCommander(card) && len(commanders) < maxNameChoices {
			commanders = append(commanders, card.Name)
		}
	}
	if len(commanders) > 0 {
		_, _ = fmt.Fprintf(out, "\nFurther possible commanders: %s\n", strings.Join(commanders, "; "))
	}
}

func legalCommander(card scryfall.Card) bool {
	return card.Legalities.Commander == scryfall.LegalityLegal && commanderEligible(card)
}

// findCard returns the card with the given name. Scryfall accepts a partial or slightly misspelled
// name if it fits one card only. If it fits several, a second request finds out which, and the error
// is an *ambiguousNameError; any other name costs a single request.
func (s *Server) findCard(ctx context.Context, name string) (scryfall.Card, error) {
	card, err := s.scryfallClient.GetCardByName(ctx, name, false, scryfall.GetCardByNameOptions{})
	if err == nil {
		return card, nil
	}
	err = fmt.Errorf("look up %q on Scryfall: %w", name, err)
	scryfallErr, ok := errors.AsType[*scryfall.Error](err)
	if !ok || scryfallErr.Type == nil || *scryfallErr.Type != scryfallAmbiguous {
		return scryfall.Card{}, err
	}

	result, searchErr := s.cardsNamedLike(ctx, name)
	switch {
	case searchErr != nil:
		logging.Get().Warn().Err(searchErr).Str(paramName, name).Msg("Search for a partial card name failed")
		return scryfall.Card{}, err
	case len(result.Cards) == 0:
		return scryfall.Card{}, err
	case len(result.Cards) == 1:
		return result.Cards[0], nil
	default:
		return scryfall.Card{}, &ambiguousNameError{name: name, total: result.TotalCards, cards: result.Cards}
	}
}

// cardsNamedLike searches for the cards whose names contain every word of name, most played first.
// Scryfall leaves out tokens and other extras.
func (s *Server) cardsNamedLike(ctx context.Context, name string) (scryfall.CardListResponse, error) {
	var terms []string
	// Quotes delimit the terms and a backslash would escape one, so neither may come from the name.
	for word := range strings.FieldsSeq(strings.NewReplacer(`"`, " ", `\`, " ").Replace(name)) {
		terms = append(terms, `name:"`+word+`"`)
	}
	if len(terms) == 0 {
		return scryfall.CardListResponse{}, nil
	}
	result, err := s.scryfallClient.SearchCards(ctx, strings.Join(terms, " "), scryfall.SearchCardsOptions{
		Unique: scryfall.UniqueModeCards,
		Order:  scryfall.OrderEDHREC,
	})
	if err != nil {
		return scryfall.CardListResponse{}, fmt.Errorf("search for cards named like %q: %w", name, err)
	}
	return result, nil
}

// nameErrorText words a findCard error for the caller: the choices for an ambiguous name, and
// otherwise the failure after the given prefix.
func nameErrorText(prefix string, err error) string {
	if ambiguous, ok := errors.AsType[*ambiguousNameError](err); ok {
		return ambiguous.Error()
	}
	return fmt.Sprintf("%s: %v", prefix, err)
}

// isExtra reports whether card is a token, an emblem, a Vanguard avatar or the title card of a
// theme booster rather than a card for a deck.
func isExtra(card scryfall.Card) bool {
	for _, extra := range []string{"token", "emblem", "vanguard", "art_series"} {
		if strings.Contains(string(card.Layout), extra) {
			return true
		}
	}
	return frontFace(card).typeLine == "Card"
}

// otherCardsNote lists cards with similar names when card is an extra: Scryfall finds the token
// "Jace" and the Vanguard avatar "Urza" under these names, although a planeswalker or a creature is
// meant more often. It returns "" for other cards, without a request.
func (s *Server) otherCardsNote(ctx context.Context, card scryfall.Card) string {
	if !isExtra(card) {
		return ""
	}
	result, err := s.cardsNamedLike(ctx, card.Name)
	if err != nil || len(result.Cards) == 0 {
		return ""
	}
	var out strings.Builder
	_, _ = fmt.Fprintf(&out, "\n**Note:** %s is a token or another extra, not a card for a deck. "+
		"If the user may mean a card, let them choose. Cards with this in their name: %d",
		card.Name, result.TotalCards)
	writeNameChoices(&out, result.Cards, result.TotalCards)
	out.WriteString("\n" + showChoicesHint() + "\n")
	return out.String()
}
