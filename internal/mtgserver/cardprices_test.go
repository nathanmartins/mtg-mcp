package mtgserver

import (
	"encoding/json/v2"
	"net/http"
	"testing"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/internal/prices"
)

// TestShowCardsPriceMarket checks that the marketplace asked for in a call beats the server
// setting, and that the view gets the result.
func TestShowCardsPriceMarket(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		setting  prices.Market
		argument string
		market   prices.Market
		want     []string
	}{
		"no choice": {want: []string{"$3.50 / €3.25", "$7.50"}},
		"setting": {
			setting: prices.Cardmarket, market: prices.Cardmarket,
			want: []string{" | €3.25", " | $7.50"},
		},
		"argument beats setting": {
			setting: prices.Cardmarket, argument: "TCGplayer", market: prices.TCGplayer,
			want: []string{" | $3.50 (no picture", " | $7.50"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
				jsonResponse(w, `{"object":"list","data":[
					{"name":"Sol Ring","prices":{"usd":"3.50","eur":"3.25"}},
					{"name":"Dollars Only","prices":{"usd":"7.50"}}]}`)
			})
			WithPriceMarket(tc.setting)(s)
			res, err := s.handleShowCards(t.Context(), toolRequest(map[string]any{
				paramCards: "Sol Ring\nDollars Only", paramPriceMarket: tc.argument,
			}))
			if err != nil || res.IsError {
				t.Fatalf("handleShowCards() = %+v, %v", res, err)
			}
			assertContainsAll(t, resultText(t, res), tc.want...)
			data, ok := res.StructuredContent.(cardViewData)
			if !ok || data.PriceMarket != tc.market {
				t.Errorf("structured content = %+v, want market %q", res.StructuredContent, tc.market)
			}
		})
	}
}

func TestLowestPrices(t *testing.T) {
	t.Parallel()
	var lowest lowestPrices
	cheapest := scryfall.Prices{USD: "0.10", EUR: "0.10"}
	for _, card := range []scryfall.Card{
		{ScryfallURI: "unpriced"},
		{ScryfallURI: "ten", Prices: scryfall.Prices{USD: "10.00", EUR: "9.00"}},
		{ScryfallURI: "foil", Prices: scryfall.Prices{USD: "12.00", EUR: "8.50", EURFoil: "0.60"}},
		{ScryfallURI: "etched", Prices: scryfall.Prices{USDFoil: "9.75", USDEtched: "9.50"}},
		{ScryfallURI: "gold", BorderColor: "gold", Prices: cheapest},
		{ScryfallURI: "oversized", Oversized: true, Prices: cheapest},
		{ScryfallURI: "collectors", Set: "cei", Prices: cheapest},
	} {
		lowest.add(card)
	}
	got, err := json.Marshal(lowest)
	if err != nil {
		t.Fatalf("marshal prices: %v", err)
	}
	want := `{"usd":{"price":"9.50","finish":"etched","scryfall_url":"etched"},` +
		`"eur":{"price":"0.60","finish":"foil","scryfall_url":"foil"}}`
	if string(got) != want {
		t.Errorf("lowest prices = %s, want %s", got, want)
	}
}
