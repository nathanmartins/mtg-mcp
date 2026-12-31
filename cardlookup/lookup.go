package cardlookup

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"
)

// CollectionBatchSize is the most identifiers Scryfall's /cards/collection accepts per request.
const CollectionBatchSize = 75

// Lookup resolves card names with batched /cards/collection requests (75 names each, so a
// 99-card deck costs two, plus one if a double-faced card needs a second try). Cards are keyed by
// lowercase full name and by each face name, because decklists name double-faced cards by their
// front face. Scryfall does not guarantee response order, so results are never matched up by
// position, and a name counts as unknown whenever no returned card answers to it, whether or not
// Scryfall listed it as not found.
func (c *Client) Lookup(ctx context.Context, names []string) (map[string]scryfall.Card, []string, error) {
	seen := make(map[string]bool, len(names))
	var unique []string
	for _, name := range names {
		key := Key(name)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, strings.TrimSpace(name))
	}

	fronts := make([]string, len(unique))
	for i, name := range unique {
		fronts[i] = FrontName(name)
	}
	cards, err := c.collection(ctx, fronts)
	if err != nil {
		return nil, nil, err
	}
	found := make(map[string]scryfall.Card, len(unique))
	for _, card := range cards {
		found[Key(card.Name)] = card
		for _, face := range card.CardFaces {
			found[Key(face.Name)] = card
		}
	}

	// Another card can have the front face's name: "Armed" is a card besides "Armed // Dangerous".
	// The back face still finds the right one.
	backs := make(map[string]string)
	for _, name := range unique {
		_, back, doubleFaced := strings.Cut(name, "//")
		if _, ok := found[Key(name)]; !ok && doubleFaced && strings.TrimSpace(back) != "" {
			backs[Key(name)] = strings.TrimSpace(back)
		}
	}
	cards, err = c.collection(ctx, slices.Sorted(maps.Values(backs)))
	if err != nil {
		return nil, nil, err
	}
	for _, card := range cards {
		if _, wanted := backs[Key(card.Name)]; wanted {
			found[Key(card.Name)] = card
		}
	}

	// Scryfall also answers to names without accents, but found is keyed by the names on the cards.
	folded := make(map[string]scryfall.Card, len(found))
	for key, card := range found {
		folded[Fold(key)] = card
	}
	for _, name := range unique {
		if _, ok := found[Key(name)]; ok {
			continue
		}
		if card, ok := folded[Fold(name)]; ok {
			found[Key(name)] = card
		}
	}

	var notFound []string
	for _, name := range unique {
		if _, ok := found[Key(name)]; !ok {
			notFound = append(notFound, name)
		}
	}
	slices.Sort(notFound)
	return found, notFound, nil
}

// collection fetches cards in batches from /cards/collection, which finds a card by the name of
// a face but not by "Front // Back". Names it does not know are missing from the result. Without
// names, it makes no request.
func (c *Client) collection(ctx context.Context, names []string) ([]scryfall.Card, error) {
	var cards []scryfall.Card
	for batch := range slices.Chunk(names, CollectionBatchSize) {
		identifiers := make([]scryfall.CardIdentifier, len(batch))
		for i, name := range batch {
			identifiers[i] = scryfall.CardIdentifier{Name: name}
		}
		resp, err := c.GetCardsByIdentifiers(ctx, identifiers)
		if err != nil {
			return nil, fmt.Errorf("look up %d cards on Scryfall: %w", len(identifiers), err)
		}
		cards = append(cards, resp.Data...)
	}
	return cards, nil
}

// Key normalizes a card name for case-insensitive matching.
func Key(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// Fold normalizes a card name more loosely than Key: it also drops accents, spells out ligatures and
// straightens apostrophes, because decklists are often typed that way.
func Fold(name string) string {
	return strings.NewReplacer(
		"à", "a", "á", "a", "â", "a", "ã", "a", "ä", "a", "å", "a", "æ", "ae",
		"ç", "c", "è", "e", "é", "e", "ê", "e", "ë", "e", "ì", "i", "í", "i", "î", "i", "ï", "i",
		"ñ", "n", "ò", "o", "ó", "o", "ô", "o", "õ", "o", "ö", "o", "ø", "o", "œ", "oe",
		"ù", "u", "ú", "u", "û", "u", "ü", "u", "ý", "y", "ÿ", "y", "’", "'",
	).Replace(Key(name))
}

// FrontName returns the front face's name of a card named "Front // Back", or else the name itself.
func FrontName(name string) string {
	front, _, _ := strings.Cut(name, "//")
	return strings.TrimSpace(front)
}

// SameName reports whether two names mean the same card, when either may be shortened to the front
// face of a double-faced card or typed without accents.
func SameName(a, b string) bool {
	return Fold(FrontName(a)) == Fold(FrontName(b))
}
