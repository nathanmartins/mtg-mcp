package mtgserver

import (
	"fmt"
	"slices"
	"strings"

	"github.com/nathanmartins/mtg-mcp/v4/internal/spellbook"
)

const paramProtectedCards = "protected_cards"

// protectedMark follows the name of a protected card where it has to be named among cards to cut.
const protectedMark = " (protected)"

// protectedArg reads the names of the cards to keep, each once.
func protectedArg(args map[string]any) ([]string, error) {
	raw, err := optionalStringArg(args, paramProtectedCards)
	if err != nil {
		return nil, err
	}
	names, err := parseDecklistString(raw)
	if err != nil {
		return nil, fmt.Errorf("%w %s: %w", errInvalid, paramProtectedCards, err)
	}
	return distinctNames(names), nil
}

// isProtected reports whether the caller wants to keep the card, by its full name or its front face.
func (a *deckAnalysis) isProtected(name string) bool {
	return slices.ContainsFunc(a.protected, func(other string) bool { return sameCard(other, name) })
}

// split separates the names of the cards that may go from the protected ones.
func (a *deckAnalysis) split(names []string) ([]string, []string) {
	var open, kept []string
	for _, name := range names {
		if a.isProtected(name) {
			kept = append(kept, name)
		} else {
			open = append(open, name)
		}
	}
	return open, kept
}

// tappedToSwap names the lands that enter tapped and may be swapped, and says how many protected ones
// it leaves out. It returns "" if all of them are protected.
func (a *deckAnalysis) tappedToSwap(tapped []string) string {
	open, kept := a.split(tapped)
	if len(open) == 0 {
		return ""
	}
	text := strings.Join(open, ", ")
	if len(kept) > 0 {
		text += fmt.Sprintf(" (and %d protected)", len(kept))
	}
	return text
}

// writeProtected lists the protected cards and those of them that the deck lacks.
func (a *deckAnalysis) writeProtected(out *strings.Builder) {
	var inDeck, missing []string
	for _, name := range a.protected {
		same := func(card deckCard) bool { return sameCard(card.card.Name, name) }
		inSideboard := func(other string) bool { return sameCard(other, name) }
		// The list may name a card that Scryfall does not know.
		if a.has(name) || slices.ContainsFunc(a.deck.sideboard, inSideboard) ||
			slices.ContainsFunc(a.wholeDeck(), same) {
			inDeck = append(inDeck, name)
		} else {
			missing = append(missing, name)
		}
	}
	if len(inDeck) > 0 {
		_, _ = fmt.Fprintf(out, "**Protected, not suggested to cut:** %s\n", strings.Join(inDeck, "; "))
	}
	if len(missing) > 0 {
		_, _ = fmt.Fprintf(out, "⚠️ **Protected, but not in the deck:** %s\n", strings.Join(missing, "; "))
	}
}

// excessAction says which cards to cut for the target bracket. It names protected cards only if the
// others are too few, and marks them.
func (a *deckAnalysis) excessAction(excess spellbook.Excess) string {
	open, kept := a.split(excess.Cards)
	cards, note := open, ""
	if len(kept) > 0 && excess.Remove > len(open) {
		cards = nil
		for _, name := range excess.Cards {
			if a.isProtected(name) {
				name += protectedMark
			}
			cards = append(cards, name)
		}
		note = fmt.Sprintf(". Protected cards that must go for it: %d", excess.Remove-len(open))
	}
	if excess.Remove < len(cards) {
		return fmt.Sprintf("Cut %d of: %s%s", excess.Remove, strings.Join(cards, ", "), note)
	}
	return "Cut: " + strings.Join(cards, ", ") + note
}
