package deckanalysis

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/cardrules"
	"github.com/nathanmartins/mtg-mcp/v4/prices"
)

// markets returns the marketplaces to show prices from: the chosen one, or else both.
func (a *Analysis) markets() []prices.Market {
	if a.market == "" {
		return []prices.Market{prices.Cardmarket, prices.TCGplayer}
	}
	return []prices.Market{a.market}
}

// pricedCard is a card and the price of all its copies.
type pricedCard struct {
	name   string
	copies int
	price  prices.Money
	finish scryfall.Finish
}

// cardsPrice is what cards cost on one marketplace.
type cardsPrice struct {
	market prices.Market
	total  prices.Money
	// priced lists the cards with a price, the most expensive first, and unpriced the others, which
	// total lacks.
	priced   []pricedCard
	unpriced []string
}

// isFreeLand reports whether a card is one of the five standard basic lands, which players commonly give
// away. Snow-covered basics and Wastes have other type lines and keep their price.
func isFreeLand(card scryfall.Card) bool {
	return strings.HasPrefix(cardrules.FrontFace(card).TypeLine, "Basic Land — ")
}

// priceCards adds up the prices of all copies of the cards on a marketplace. Standard basic lands count
// as free, whether they have a price or not.
func priceCards(market prices.Market, cards []deckCard) cardsPrice {
	result := cardsPrice{market: market}
	for _, card := range cards {
		if isFreeLand(card.card) {
			continue
		}
		price, finish, ok := market.Price(card.card)
		if !ok {
			result.unpriced = append(result.unpriced, card.card.Name)
			continue
		}
		price *= prices.Money(card.copies)
		result.total += price
		result.priced = append(result.priced, pricedCard{card.card.Name, card.copies, price, finish})
	}
	slices.SortFunc(result.priced, func(x, y pricedCard) int {
		return cmp.Or(cmp.Compare(y.price, x.price), strings.Compare(x.name, y.name))
	})
	return result
}

// withCommanders returns the cards of the main deck and the commanders.
func (a *Analysis) withCommanders() []deckCard {
	cards := slices.Clone(a.cards)
	for _, card := range a.commanders {
		cards = append(cards, deckCard{card: card, copies: 1})
	}
	return cards
}

// writePrices writes one line per marketplace with the price of the cards.
func (a *Analysis) writePrices(out *strings.Builder, title string, cards []deckCard) {
	for _, market := range a.markets() {
		_, _ = fmt.Fprintf(out, "- **%s, %s:** %s\n", title, market.Label(), priceCards(market, cards).format())
	}
}

// format renders the total, the most expensive cards and the cards without a price.
func (p cardsPrice) format() string {
	if len(p.priced) == 0 {
		return "no prices for these cards"
	}
	expensive := make([]string, 0, maxPriceList)
	for _, card := range p.priced[:min(len(p.priced), maxPriceList)] {
		expensive = append(expensive, formatCard(p.market, card))
	}
	text := p.market.Format(p.total) + "; most expensive: " + strings.Join(expensive, ", ")
	if len(p.unpriced) > 0 {
		text += fmt.Sprintf("; not counted, without a price: %s", countedNames(p.unpriced))
	}
	return text
}

// formatCard renders a card with the price of all its copies, such as "4 Counterspell $6.00".
func formatCard(m prices.Market, card pricedCard) string {
	text := card.name + " " + m.Format(card.price)
	if card.copies > 1 {
		text = fmt.Sprintf("%d %s", card.copies, text)
	}
	if card.finish != "" {
		text += " (" + string(card.finish) + ")"
	}
	return text
}

// countedNames renders "2 cards (Ponder, Sol Ring)", naming the first few cards only.
func countedNames(names []string) string {
	plural := "s"
	if len(names) == 1 {
		plural = ""
	}
	listed := strings.Join(names[:min(len(names), maxPriceList)], ", ")
	if len(names) > maxPriceList {
		listed += ", …"
	}
	return fmt.Sprintf("%d card%s (%s)", len(names), plural, listed)
}

// priceNote says what the prices are worth.
func (a *Analysis) priceNote() string {
	note := " Prices are Scryfall's estimates for one printing of each card, without shipping; a foil or etched " +
		"price is used only for a printing without a nonfoil one. Standard basic lands count as free."
	if a.market == "" {
		note += " Set `price_market` to see one marketplace only."
	}
	return note
}
