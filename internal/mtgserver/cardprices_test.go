package mtgserver

import (
	"encoding/json/v2"
	"net/http"
	"testing"

	"github.com/BlueMonday/go-scryfall"
)

func TestNewCardPrices(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		prices   scryfall.Prices
		wantJSON string
		wantText string
	}{
		"both currencies": {
			prices:   scryfall.Prices{USD: "2.75", USDFoil: "9.00", EUR: "2.40", EURFoil: "8.00"},
			wantJSON: `{"usd":"2.75","eur":"2.40"}`,
			wantText: "$2.75 / €2.40",
		},
		"one currency is not filled up with the foil price": {
			prices:   scryfall.Prices{USD: "2.75", EURFoil: "8.00"},
			wantJSON: `{"usd":"2.75"}`,
			wantText: "$2.75",
		},
		"foil only": {
			prices:   scryfall.Prices{USDFoil: "34.11", USDEtched: "3.03", EURFoil: "38.20"},
			wantJSON: `{"usd":"34.11","eur":"38.20","finish":"foil"}`,
			wantText: "$34.11 / €38.20 (foil)",
		},
		"etched only": {
			prices:   scryfall.Prices{USDEtched: "0.55"},
			wantJSON: `{"usd":"0.55","finish":"etched"}`,
			wantText: "$0.55 (etched)",
		},
		"online only": {
			prices:   scryfall.Prices{Tix: "0.04"},
			wantJSON: `{}`,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			prices := newCardPrices(tc.prices)
			got, err := json.Marshal(prices)
			if err != nil {
				t.Fatalf("marshal prices: %v", err)
			}
			if string(got) != tc.wantJSON {
				t.Errorf("JSON = %s, want %s", got, tc.wantJSON)
			}
			if text := prices.text(""); text != tc.wantText {
				t.Errorf("text = %q, want %q", text, tc.wantText)
			}
		})
	}
}

// TestShowCardsPriceMarket checks that the marketplace asked for in a call beats the server
// setting, and that the view gets the result.
func TestShowCardsPriceMarket(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		setting  PriceMarket
		argument string
		market   PriceMarket
		want     []string
	}{
		"no choice": {want: []string{"$3.50 / €3.25", "$7.50"}},
		"setting": {
			setting: PriceMarketCardmarket, market: PriceMarketCardmarket,
			want: []string{" | €3.25", " | $7.50"},
		},
		"argument beats setting": {
			setting: PriceMarketCardmarket, argument: "TCGplayer", market: PriceMarketTCGplayer,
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
