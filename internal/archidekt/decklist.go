package archidekt

import (
	"github.com/nathanmartins/mtg-mcp/v4/internal/decklist"
	"github.com/nathanmartins/mtg-mcp/v4/internal/formats"
)

// Decklist returns the cards that make up the deck. A card can have several categories, and only
// the first one, its primary category, says where it belongs: a card in ["Creature", "Stax"] is in
// the deck even when "Stax" is marked as not included, and one in ["Maybeboard", "Commander"] is
// not. Counting this way matches the deck sizes Archidekt itself shows.
func (d *Deck) Decklist() decklist.Deck {
	premier := archidektPremierCategories(d.Categories)
	excluded := archidektExcludedCategories(d.Categories)

	known, _ := formats.FromArchidekt(d.DeckFormat)
	list := decklist.Deck{Name: d.Name, Format: FormatName(d.DeckFormat), FormatName: known.Name}
	for _, entry := range d.Cards {
		card := decklist.Card{Name: entry.Card.OracleCard.Name, Quantity: entry.Quantity}
		primary := ""
		if len(entry.Categories) > 0 {
			primary = entry.Categories[0]
		}
		switch {
		// A companion usually sits in the Sideboard category, but can also be in Commander.
		case entry.Companion && (primary == archidektSideboardZone || !excluded[primary]):
			list.Companions = append(list.Companions, card)
			if primary == archidektSideboardZone {
				list.Sideboard = append(list.Sideboard, card)
			}
		// Many decks mark the Sideboard category as included, yet it is not part of the main deck.
		case primary == archidektSideboardZone:
			list.Sideboard = append(list.Sideboard, card)
		case excluded[primary]:
		case premier[primary]:
			list.Commanders = append(list.Commanders, card)
		default:
			list.Main = append(list.Main, card)
		}
	}
	return list
}
