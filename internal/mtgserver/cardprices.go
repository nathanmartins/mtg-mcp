package mtgserver

import (
	"errors"
	"fmt"
	"strings"

	"github.com/BlueMonday/go-scryfall"
)

// PriceMarket is a marketplace whose prices the card view can show. The zero value leaves the
// choice to the view, which goes by the region of the user.
type PriceMarket string

// The marketplaces Scryfall has prices of printed cards from.
const (
	PriceMarketCardmarket PriceMarket = "cardmarket"
	PriceMarketTCGplayer  PriceMarket = "tcgplayer"
)

var errUnknownPriceMarket = errors.New("unknown price market")

// ParsePriceMarket reads the name of a marketplace in any case. An empty name is valid and leaves
// the choice open.
func ParsePriceMarket(name string) (PriceMarket, error) {
	switch market := PriceMarket(strings.ToLower(strings.TrimSpace(name))); market {
	case "", PriceMarketCardmarket, PriceMarketTCGplayer:
		return market, nil
	default:
		return "", fmt.Errorf("%w %q: expected %s or %s",
			errUnknownPriceMarket, name, PriceMarketCardmarket, PriceMarketTCGplayer)
	}
}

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

// text returns the price on the given marketplace. If there is none, or no marketplace is given,
// it lists the prices there are, or returns "".
func (p cardPrices) text(market PriceMarket) string {
	switch {
	case market == PriceMarketCardmarket && p.EUR != "":
		p.USD = ""
	case market == PriceMarketTCGplayer && p.USD != "":
		p.EUR = ""
	}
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
