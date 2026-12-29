package mtgserver

import (
	"fmt"
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"

	"github.com/nathanmartins/mtg-mcp/v4/internal/cardlookup"
	"github.com/nathanmartins/mtg-mcp/v4/internal/cardrules"
	"github.com/nathanmartins/mtg-mcp/v4/internal/prices"
)

// maxBudget is the highest budget accepted, in units of the currency. Anything above is a mistake.
const maxBudget = 1_000_000

// budgetArg reads the budget for the whole deck, or 0 if there is none. Its currency is that of the
// marketplace, so it needs one: an assumed currency could be the wrong one.
func budgetArg(args map[string]any, market prices.Market) (prices.Money, error) {
	raw, given := args[paramBudget]
	if !given || raw == nil {
		return 0, nil
	}
	amount, isNumber := raw.(float64)
	if !isNumber {
		return 0, fmt.Errorf("%w %s: expected a number, got %T", errInvalid, paramBudget, raw)
	}
	if amount > maxBudget || prices.NewMoney(amount) <= 0 {
		return 0, fmt.Errorf("%w %s %v (accepted: a positive amount up to %d)",
			errInvalid, paramBudget, amount, maxBudget)
	}
	if market == "" {
		return 0, fmt.Errorf("%w %s: its currency is open; pass %s as well, %s for euros or %s for US dollars",
			errInvalid, paramBudget, paramPriceMarket, prices.Cardmarket, prices.TCGplayer)
	}
	return prices.NewMoney(amount), nil
}

// wholeDeck returns all cards of the deck with the commanders and the sideboard, each card once.
func (a *deckAnalysis) wholeDeck() []deckCard {
	cards := a.withCommanders()
	for _, side := range a.sideboard {
		same := func(card deckCard) bool { return card.card.ID == side.card.ID }
		if index := slices.IndexFunc(cards, same); index >= 0 {
			cards[index].copies += side.copies
			continue
		}
		cards = append(cards, side)
	}
	return cards
}

// budgetCheck compares the price of the whole deck with the budget.
type budgetCheck struct {
	price cardsPrice
	// over is how far the deck is over the budget, or 0.
	over prices.Money
	// replace lists the most expensive cards of a deck over the budget. Without the first enough of
	// them the deck is within it; enough is 0 if all of them do not suffice.
	replace []pricedCard
	enough  int
	// left is the money for new cards, all of them together. If the deck is over the budget, the
	// first enough cards of replace count as gone.
	left prices.Money
}

func (a *deckAnalysis) checkBudget() budgetCheck {
	check := budgetCheck{price: priceCards(a.market, a.wholeDeck())}
	if check.price.total <= a.budget {
		check.left = a.budget - check.price.total
		return check
	}
	check.over = check.price.total - a.budget
	replaceable := priceCards(a.market, slices.DeleteFunc(a.wholeDeck(), func(card deckCard) bool {
		return !a.replaceable(card.card)
	})).priced
	check.replace = replaceable[:min(len(replaceable), maxPriceList)]
	freed := prices.Money(0)
	for i, card := range check.replace {
		if freed += card.price; freed >= check.over {
			check.enough = i + 1
			check.left = freed - check.over
			break
		}
	}
	return check
}

// replaceable reports whether a card may be named as one to replace for the budget. The commanders
// define the deck, nothing is cheaper than a basic land, and protected cards stay.
func (a *deckAnalysis) replaceable(card scryfall.Card) bool {
	isCommander := func(commander scryfall.Card) bool { return commander.ID == card.ID }
	return !slices.ContainsFunc(a.commanders, isCommander) &&
		!strings.HasPrefix(cardrules.FrontFace(card).TypeLine, "Basic ") && !a.isProtected(card.Name)
}

// writeBudget compares the price with the budget, if there is one.
func (a *deckAnalysis) writeBudget(out *strings.Builder) {
	if a.budget == 0 {
		return
	}
	check := a.checkBudget()
	scope := "commanders included"
	if a.withoutCommander() {
		scope = "sideboard included"
	}
	result := a.market.Format(check.left) + " left"
	if check.over > 0 {
		result = "⚠️ over by " + a.market.Format(check.over)
	}
	_, _ = fmt.Fprintf(out, "- **Budget, %s:** the deck costs %s of %s, %s: %s", a.market.Label(),
		a.market.Format(check.price.total), a.market.Format(a.budget), scope, result)
	if missing := slices.Concat(check.price.unpriced, a.unknown); len(missing) > 0 {
		_, _ = fmt.Fprintf(out, "; the price of %s is unknown and comes on top", countedNames(missing))
	}
	out.WriteString("\n")
}

// budgetTips names the most expensive cards of a deck over the budget.
func (a *deckAnalysis) budgetTips() []tip {
	if a.budget == 0 {
		return nil
	}
	check := a.checkBudget()
	if check.over == 0 {
		return nil
	}
	text := fmt.Sprintf("**Over budget by %s.**", a.market.Format(check.over))
	if len(check.replace) == 0 {
		return []tip{{impactBudget, text + " No card with a known price can be named to replace."}}
	}
	names := make([]string, len(check.replace))
	for i, card := range check.replace {
		names[i] = formatCard(a.market, card)
	}
	text += " Consider cheaper cards for the most expensive ones: " + strings.Join(names, ", ") + "."
	switch check.enough {
	case 0:
		text += " Even without all of these the deck is over budget, so no cards to add are suggested."
	case 1:
		text += fmt.Sprintf(" Without the first one, %s are left for all new cards together.",
			a.market.Format(check.left))
	default:
		text += fmt.Sprintf(" Without the first %d, %s are left for all new cards together.", check.enough,
			a.market.Format(check.left))
	}
	return []tip{{impactBudget, text}}
}

// budgetNote explains how the budget limits the suggestions, if there is one.
func (a *deckAnalysis) budgetNote() string {
	if a.budget == 0 || a.withoutCommander() {
		return ""
	}
	return " All suggested cards together fit the money left for new cards; those that do not, or whose price is " +
		"unknown here, are left out. `find_deck_combos` lists all combos one card away."
}

// popularCardNamed returns the looked-up card with the name among the popular cards, or nil.
func (a *deckAnalysis) popularCardNamed(name string) *scryfall.Card {
	for _, popular := range a.popular {
		if popular.card != nil && sameCard(popular.name, name) {
			return popular.card
		}
	}
	return nil
}

// pay takes the price of a new card from the money left and reports whether it was enough. A card
// already paid for is free, as several tips can name it. Without a budget there is nothing to pay.
func (s *suggester) pay(card *scryfall.Card) bool {
	if s.analysis.budget == 0 {
		return true
	}
	if card == nil {
		return false
	}
	key := cardlookup.Key(card.Name)
	if s.paid[key] {
		return true
	}
	price, _, known := s.analysis.market.Price(*card)
	if !known || price > s.left {
		return false
	}
	s.left -= price
	s.paid[key] = true
	return true
}

// newCardPrice renders the price of a suggested card after a separator, if there is a budget.
func (a *deckAnalysis) newCardPrice(separator string, card *scryfall.Card) string {
	if a.budget == 0 || card == nil {
		return ""
	}
	price, finish, known := a.market.Price(*card)
	if !known {
		return ""
	}
	text := separator + a.market.Format(price)
	if finish != "" {
		text += " " + string(finish)
	}
	return text
}
