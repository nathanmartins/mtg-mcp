package moxfield

import (
	"github.com/nathanmartins/mtg-mcp/v4/internal/decklist"
	"github.com/nathanmartins/mtg-mcp/v4/internal/formats"
)

const (
	formatCommander = "commander"
	// formatPrecons is what Moxfield calls the Commander decks Wizards sells ready to play.
	formatPrecons = "commanderPrecons"
)

// Decklist returns the cards that make up the deck. Moxfield keeps every zone in a board of its
// own, so the maybeboard, tokens, attractions and stickers are left out by not reading them. A
// companion is usually in the sideboard board as well.
func (d *Deck) Decklist() decklist.Deck {
	format := d.Format
	if format == formatPrecons {
		format = formatCommander
	}
	known, _ := formats.FromMoxfield(format)
	return decklist.Deck{
		Name:            d.Name,
		Format:          format,
		FormatName:      known.Name,
		Commanders:      boardCards(d.Commanders),
		Main:            boardCards(d.Mainboard),
		Companions:      boardCards(d.Companions),
		SignatureSpells: boardCards(d.SignatureSpells),
		Sideboard:       boardCards(d.Sideboard),
	}
}

func boardCards(board map[string]CardEntry) []decklist.Card {
	cards := make([]decklist.Card, 0, len(board))
	for _, entry := range sortedEntries(board) {
		cards = append(cards, decklist.Card{Name: entry.Card.Name, Quantity: entry.Quantity})
	}
	return cards
}
