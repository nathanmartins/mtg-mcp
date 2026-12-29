package mtgserver

import (
	"slices"
	"strconv"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/internal/prices"
)

// lowestPrices holds the cheapest copy of a card on each marketplace.
type lowestPrices struct {
	USD *lowestPrice `json:"usd,omitempty"`
	EUR *lowestPrice `json:"eur,omitempty"`
}

// lowestPrice is the price of one finish of a printing, which URL identifies.
type lowestPrice struct {
	Price  string          `json:"price"`
	Finish scryfall.Finish `json:"finish,omitempty"`
	URL    string          `json:"scryfall_url"`

	amount float64
}

// add compares the prices of all finishes of a printing, because a foil can be the cheapest copy.
func (l *lowestPrices) add(card scryfall.Card) {
	if !tournamentLegal(card) {
		return
	}
	l.USD = cheaper(l.USD, card.Prices.USD, "", card.ScryfallURI)
	l.USD = cheaper(l.USD, card.Prices.USDFoil, scryfall.FinishFoil, card.ScryfallURI)
	l.USD = cheaper(l.USD, card.Prices.USDEtched, prices.FinishEtched, card.ScryfallURI)
	l.EUR = cheaper(l.EUR, card.Prices.EUR, "", card.ScryfallURI)
	l.EUR = cheaper(l.EUR, card.Prices.EURFoil, scryfall.FinishFoil, card.ScryfallURI)
}

func cheaper(lowest *lowestPrice, price string, finish scryfall.Finish, url string) *lowestPrice {
	amount, err := strconv.ParseFloat(price, 64)
	if err != nil || (lowest != nil && lowest.amount <= amount) {
		return lowest
	}
	return &lowestPrice{Price: price, Finish: finish, URL: url, amount: amount}
}

// tournamentLegal reports whether a printing may be played in tournaments. Oversized cards,
// gold-bordered World Championship decks, the Collectors' Editions and the 30th Anniversary
// Edition may not, and they are often far cheaper than a real copy.
func tournamentLegal(card scryfall.Card) bool {
	return !card.Oversized && card.BorderColor != "gold" && !slices.Contains([]string{"ced", "cei", "30a"}, card.Set)
}
