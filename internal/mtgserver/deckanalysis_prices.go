package mtgserver

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/BlueMonday/go-scryfall"
)

// money is an amount in cents of the currency of one marketplace. Whole cents keep sums exact.
// Amounts of different marketplaces are never added up or converted.
type money int64

const centsPerUnit = 100

// newMoney rounds an amount to cents.
func newMoney(amount float64) money {
	return money(math.Round(amount * centsPerUnit))
}

// parsePrice reads a price as Scryfall gives it. It returns false if there is none.
func parsePrice(text string) (money, bool) {
	amount, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return 0, false
	}
	price := newMoney(amount)
	return price, price > 0
}

// label returns the name of the marketplace as it writes it.
func (m PriceMarket) label() string {
	if m == PriceMarketCardmarket {
		return "Cardmarket"
	}
	return "TCGplayer"
}

// format renders an amount in the currency of the marketplace.
func (m PriceMarket) format(amount money) string {
	symbol := "$"
	if m == PriceMarketCardmarket {
		symbol = "€"
	}
	return fmt.Sprintf("%s%d.%02d", symbol, amount/centsPerUnit, amount%centsPerUnit)
}

// price returns the price of one copy of a card on the marketplace, and its finish if that is not
// nonfoil. Like the card view, it takes the plainest finish that has a price on either marketplace. It
// returns false if that finish has none on this one.
func (m PriceMarket) price(card scryfall.Card) (money, scryfall.Finish, bool) {
	prices := newCardPrices(card.Prices)
	text := prices.USD
	if m == PriceMarketCardmarket {
		text = prices.EUR
	}
	price, ok := parsePrice(text)
	return price, prices.Finish, ok
}

// priceMarketArg reads the marketplace of a call. Without one, the server setting decides, and if that
// is not set either, the result is empty: the server does not know the user's region.
func (s *Server) priceMarketArg(args map[string]any) (PriceMarket, error) {
	name, err := optionalStringArg(args, paramPriceMarket)
	if err != nil {
		return "", err
	}
	market, err := ParsePriceMarket(name)
	if err != nil {
		return "", fmt.Errorf("%w %s: %w", errInvalid, paramPriceMarket, err)
	}
	return cmp.Or(market, s.priceMarket), nil
}

// markets returns the marketplaces to show prices from: the chosen one, or else both.
func (a *deckAnalysis) markets() []PriceMarket {
	if a.market == "" {
		return []PriceMarket{PriceMarketCardmarket, PriceMarketTCGplayer}
	}
	return []PriceMarket{a.market}
}

// pricedCard is a card and the price of all its copies.
type pricedCard struct {
	name   string
	copies int
	price  money
	finish scryfall.Finish
}

// cardsPrice is what cards cost on one marketplace.
type cardsPrice struct {
	market PriceMarket
	total  money
	// priced lists the cards with a price, the most expensive first, and unpriced the others, which
	// total lacks.
	priced   []pricedCard
	unpriced []string
}

// priceCards adds up the prices of all copies of the cards on a marketplace.
func priceCards(market PriceMarket, cards []deckCard) cardsPrice {
	result := cardsPrice{market: market}
	for _, card := range cards {
		price, finish, ok := market.price(card.card)
		if !ok {
			result.unpriced = append(result.unpriced, card.card.Name)
			continue
		}
		price *= money(card.copies)
		result.total += price
		result.priced = append(result.priced, pricedCard{card.card.Name, card.copies, price, finish})
	}
	slices.SortFunc(result.priced, func(x, y pricedCard) int {
		return cmp.Or(cmp.Compare(y.price, x.price), strings.Compare(x.name, y.name))
	})
	return result
}

// withCommanders returns the cards of the main deck and the commanders.
func (a *deckAnalysis) withCommanders() []deckCard {
	cards := slices.Clone(a.cards)
	for _, card := range a.commanders {
		cards = append(cards, deckCard{card: card, copies: 1})
	}
	return cards
}

// writePrices writes one line per marketplace with the price of the cards.
func (a *deckAnalysis) writePrices(out *strings.Builder, title string, cards []deckCard) {
	for _, market := range a.markets() {
		_, _ = fmt.Fprintf(out, "- **%s, %s:** %s\n", title, market.label(), priceCards(market, cards).format())
	}
}

// format renders the total, the most expensive cards and the cards without a price.
func (p cardsPrice) format() string {
	if len(p.priced) == 0 {
		return "no prices for these cards"
	}
	expensive := make([]string, 0, maxPriceList)
	for _, card := range p.priced[:min(len(p.priced), maxPriceList)] {
		expensive = append(expensive, p.market.formatCard(card))
	}
	text := p.market.format(p.total) + "; most expensive: " + strings.Join(expensive, ", ")
	if len(p.unpriced) > 0 {
		text += fmt.Sprintf("; not counted, without a price: %s", countedNames(p.unpriced))
	}
	return text
}

// formatCard renders a card with the price of all its copies, such as "4 Counterspell $6.00".
func (m PriceMarket) formatCard(card pricedCard) string {
	text := card.name + " " + m.format(card.price)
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
func (a *deckAnalysis) priceNote() string {
	note := " Prices are Scryfall's estimates for one printing of each card, without shipping; a foil or etched " +
		"price is used only for a printing without a nonfoil one."
	if a.market == "" {
		note += " Set `price_market` to see one marketplace only."
	}
	return note
}
