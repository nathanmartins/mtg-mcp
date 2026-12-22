package mtgserver

import (
	"strings"

	"github.com/BlueMonday/go-scryfall"
)

// finishEtched is a Scryfall finish that the client library has no constant for.
const finishEtched scryfall.Finish = "etched"

// cardPrices holds the prices of one printing as Scryfall gives them: TCGplayer's in US dollars
// and Cardmarket's in euros. Only the user's side knows the region, so both go there.
type cardPrices struct {
	USD string `json:"usd,omitempty"`
	EUR string `json:"eur,omitempty"`
	// Finish is set if the prices are not those of the nonfoil card.
	Finish scryfall.Finish `json:"finish,omitempty"`
}

// newCardPrices returns the prices of the plainest finish that has any. Both prices are always of
// the same finish, so that they stay comparable and the result stays small.
func newCardPrices(prices scryfall.Prices) cardPrices {
	for _, finish := range []cardPrices{
		{USD: prices.USD, EUR: prices.EUR},
		{USD: prices.USDFoil, EUR: prices.EURFoil, Finish: scryfall.FinishFoil},
		// Scryfall has no price in euros for etched cards.
		{USD: prices.USDEtched, Finish: finishEtched},
	} {
		if finish.USD != "" || finish.EUR != "" {
			return finish
		}
	}
	return cardPrices{}
}

// text lists the prices in both currencies, or returns "" if there are none.
func (p cardPrices) text() string {
	var prices []string
	if p.USD != "" {
		prices = append(prices, "$"+p.USD)
	}
	if p.EUR != "" {
		prices = append(prices, "€"+p.EUR)
	}
	text := strings.Join(prices, " / ")
	if text != "" && p.Finish != "" {
		text += " (" + string(p.Finish) + ")"
	}
	return text
}
