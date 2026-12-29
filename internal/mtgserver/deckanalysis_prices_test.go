package mtgserver

import (
	"strings"
	"testing"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/internal/prices"
)

// analyzeText runs analyze_deck on the fixture deck and returns the text and whether it is an error.
func analyzeText(t *testing.T, s *Server, args map[string]any) (string, bool) {
	t.Helper()
	res, err := s.handleAnalyzeDeck(t.Context(), toolRequest(args))
	if err != nil {
		t.Fatal(err)
	}
	return resultText(t, res), res.IsError
}

func TestPriceCards(t *testing.T) {
	t.Parallel()
	card := func(name string, copies int, prices scryfall.Prices) deckCard {
		return deckCard{card: scryfall.Card{Name: name, Prices: prices}, copies: copies}
	}
	cards := []deckCard{
		card("Both", 3, scryfall.Prices{USD: "0.11", EUR: "0.20", USDFoil: "9.50", EURFoil: "9.40"}),
		card("Foil Only", 1, scryfall.Prices{USDFoil: "5.00", EURFoil: "4.00"}),
		card("Etched Only", 1, scryfall.Prices{USDEtched: "7.00"}),
		// The euro price of the foil does not stand in for the missing one of the nonfoil card.
		card("No Euro", 1, scryfall.Prices{USD: "1.00", EURFoil: "50.00"}),
		card("Nothing", 1, scryfall.Prices{}),
	}
	for market, want := range map[prices.Market]string{
		prices.Cardmarket: "€4.60; most expensive: Foil Only €4.00 (foil), 3 Both €0.60; " +
			"not counted, without a price: 3 cards (Etched Only, No Euro, Nothing)",
		prices.TCGplayer: "$13.33; most expensive: Etched Only $7.00 (etched), Foil Only $5.00 (foil), " +
			"No Euro $1.00, 3 Both $0.33; not counted, without a price: 1 card (Nothing)",
	} {
		if got := priceCards(market, cards).format(); got != want {
			t.Errorf("%s: %s\nwant %s", market, got, want)
		}
	}
}

// TestAnalyzeDeckPriceMarket checks that the argument beats the server setting, and that a chosen
// marketplace leaves out the other one.
func TestAnalyzeDeckPriceMarket(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		setting       prices.Market
		argument      string
		want, notWant string
	}{
		"argument":              {"", "cardmarket", "**Price, Cardmarket:** €36.80", "$"},
		"server setting":        {prices.TCGplayer, "", "**Price, TCGplayer:** $48.75", "€"},
		"argument over setting": {prices.TCGplayer, "Cardmarket", "**Price, Cardmarket:** €36.80", "$"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := (&analysisFixture{}).server(t)
			WithPriceMarket(tt.setting)(s)
			text, failed := analyzeText(t, s, map[string]any{
				paramCommander: anTalrand, argDecklist: analysisDecklist(), paramPriceMarket: tt.argument,
			})
			if failed || !strings.Contains(text, tt.want) || strings.Contains(text, tt.notWant) {
				t.Errorf("want %q and no %q:\n%s", tt.want, tt.notWant, text)
			}
		})
	}
}
