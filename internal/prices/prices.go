// Package prices reads Scryfall's card prices per marketplace: TCGplayer's in US dollars and
// Cardmarket's in euros.
package prices

import (
	"errors"
	"fmt"
	"strings"

	"github.com/BlueMonday/go-scryfall"
)

// Market is a marketplace that Scryfall has prices from. The zero value leaves the choice open.
type Market string

// The marketplaces Scryfall has prices of printed cards from.
const (
	Cardmarket Market = "cardmarket"
	TCGplayer  Market = "tcgplayer"
)

var errUnknownMarket = errors.New("unknown price market")

// ParseMarket reads the name of a marketplace in any case. An empty name is valid and leaves
// the choice open.
func ParseMarket(name string) (Market, error) {
	switch market := Market(strings.ToLower(strings.TrimSpace(name))); market {
	case "", Cardmarket, TCGplayer:
		return market, nil
	default:
		return "", fmt.Errorf("%w %q: expected %s or %s",
			errUnknownMarket, name, Cardmarket, TCGplayer)
	}
}

// Label returns the name of the marketplace as it writes it.
func (m Market) Label() string {
	if m == Cardmarket {
		return "Cardmarket"
	}
	return "TCGplayer"
}

// Format renders an amount in the currency of the marketplace.
func (m Market) Format(amount Money) string {
	symbol := "$"
	if m == Cardmarket {
		symbol = "€"
	}
	return fmt.Sprintf("%s%d.%02d", symbol, amount/centsPerUnit, amount%centsPerUnit)
}

// Price returns the price of one copy of a card on the marketplace, and its finish if that is not
// nonfoil. It takes the plainest finish that has a price on either marketplace. It
// returns false if that finish has none on this one.
func (m Market) Price(card scryfall.Card) (Money, scryfall.Finish, bool) {
	prices := NewPrinting(card.Prices)
	text := prices.USD
	if m == Cardmarket {
		text = prices.EUR
	}
	price, ok := Parse(text)
	return price, prices.Finish, ok
}

// FinishEtched is a Scryfall finish that the client library has no constant for.
const FinishEtched scryfall.Finish = "etched"

// Printing holds the prices of one printing as Scryfall gives them: TCGplayer's in US dollars
// and Cardmarket's in euros. Only the user's side knows the region, so both go there.
type Printing struct {
	USD string `json:"usd,omitempty"`
	EUR string `json:"eur,omitempty"`
	// Finish is set if the prices are not those of the nonfoil card.
	Finish scryfall.Finish `json:"finish,omitempty"`
}

// NewPrinting returns the prices of the plainest finish that has any. Both prices are always of
// the same finish, so that they stay comparable and the result stays small.
func NewPrinting(prices scryfall.Prices) Printing {
	for _, finish := range []Printing{
		{USD: prices.USD, EUR: prices.EUR},
		{USD: prices.USDFoil, EUR: prices.EURFoil, Finish: scryfall.FinishFoil},
		// Scryfall has no price in euros for etched cards.
		{USD: prices.USDEtched, Finish: FinishEtched},
	} {
		if finish.USD != "" || finish.EUR != "" {
			return finish
		}
	}
	return Printing{}
}

// Text returns the price on the given marketplace. If there is none, or no marketplace is given,
// it lists the prices there are, or returns "".
func (p Printing) Text(market Market) string {
	switch {
	case market == Cardmarket && p.EUR != "":
		p.USD = ""
	case market == TCGplayer && p.USD != "":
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
