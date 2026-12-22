package mtgserver

import (
	"encoding/json/v2"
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
			prices:   scryfall.Prices{USDFoil: "34.11", USDEtched: "3.03", EURFoil: "36.07"},
			wantJSON: `{"usd":"34.11","eur":"36.07","finish":"foil"}`,
			wantText: "$34.11 / €36.07 (foil)",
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
			if text := prices.text(); text != tc.wantText {
				t.Errorf("text = %q, want %q", text, tc.wantText)
			}
		})
	}
}
