package mtgserver

import (
	"net/http"
	"slices"
	"testing"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/internal/prices"
)

const testOracleID = "0f1e2d3c-0000-4000-8000-00000000abcd"

func TestHandleCardPrintings(t *testing.T) {
	t.Parallel()
	s := newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if got := query.Get("q"); got != "oracleid:"+testOracleID {
			t.Errorf("q = %q", got)
		}
		if query.Get("unique") != "prints" || query.Get("order") != "released" ||
			query.Get("include_extras") != "true" {
			t.Errorf("query = %v, want all printings by release", query)
		}
		// The last printing has the artwork of the first, the third one has no pictures.
		jsonResponse(w, `{"object":"list","total_cards":5,"data":[
			{"name":"A","set":"new","set_name":"New Set","collector_number":"11","released_at":"2025-11-03","artist":"Jo","finishes":["foil"],
				"prices":{"usd":null,"usd_foil":"34.11","eur":null,"eur_foil":"36.07"},
				"illustration_id":"art-1","scryfall_uri":"https://scryfall.com/a",
				"image_uris":{"thumb":"https://img.test/a-thumb.webp","grid":"https://img.test/a.webp"}},
			{"name":"A // B","released_at":"2004-06-04","card_faces":[
				{"name":"A","illustration_id":"art-2",
					"image_uris":{"thumb":"https://img.test/b-thumb.webp","grid":"https://img.test/b.webp"}},
				{"name":"B","image_uris":{"grid":"https://img.test/c.webp"}}]},
			{"name":"A","released_at":"2003-01-01"},
			{"name":"A","collector_number":"12","released_at":"2002-01-01","illustration_id":"art-1",
				"image_uris":{"grid":"https://img.test/d.webp"}}
		]}`)
	})

	res, err := s.handleCardPrintings(t.Context(), toolRequest(map[string]any{paramOracleID: testOracleID}))
	if err != nil || res.IsError {
		t.Fatalf("handleCardPrintings() = %+v, %v", res, err)
	}
	data, ok := res.StructuredContent.(cardPrintingsData)
	if !ok || data.Total != 5 || len(data.Printings) != 3 {
		t.Fatalf("structured content = %+v, want 3 printings of 5", res.StructuredContent)
	}

	if lowest := data.Lowest.EUR; lowest == nil || lowest.Price != "36.07" || lowest.URL != "https://scryfall.com/a" {
		t.Errorf("lowest price in euros = %+v, want that of the first printing", lowest)
	}
	first := data.Printings[0]
	if first.Set != "new" || first.SetName != "New Set" || first.CollectorNumber != "11" ||
		first.Released != "2025-11-03" ||
		first.Artist != "Jo" || !slices.Equal(first.Finishes, []scryfall.Finish{scryfall.FinishFoil}) ||
		first.Prices != (prices.Printing{USD: "34.11", EUR: "36.07", Finish: scryfall.FinishFoil}) ||
		first.URL != "https://scryfall.com/a" ||
		first.Thumb != "https://img.test/a-thumb.webp" {
		t.Errorf("first printing = %+v", first)
	}
	if got := data.Printings[1].CollectorNumber; got != "12" {
		t.Errorf("printing beside the first = #%s, want #12 with the same artwork", got)
	}
	last := data.Printings[2]
	wantImages := []cardViewImage{
		{Name: "A", URL: "https://img.test/b.webp"},
		{Name: "B", URL: "https://img.test/c.webp"},
	}
	if last.Thumb != "https://img.test/b-thumb.webp" ||
		!slices.Equal(last.Images, wantImages) {
		t.Errorf("last printing = %+v", last)
	}
}

func TestHandleCardPrintingsErrors(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		args     map[string]any
		want     string
		upstream bool
	}{
		"missing ID": {want: paramOracleID},
		"not an ID":  {args: map[string]any{paramOracleID: "x or set:lea"}, want: "invalid oracle_id"},
		"upstream failure": {
			args:     map[string]any{paramOracleID: testOracleID},
			want:     "Failed to look up the printings",
			upstream: true,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
				if !tc.upstream {
					t.Error("Scryfall must not be called for invalid arguments")
				}
				jsonResponse(w, "not json")
			})
			res, err := s.handleCardPrintings(t.Context(), toolRequest(tc.args))
			if err != nil {
				t.Fatalf("handleCardPrintings() error = %v", err)
			}
			if !res.IsError {
				t.Fatal("expected an error result")
			}
			assertContainsAll(t, resultText(t, res), tc.want)
		})
	}
}

// TestOracleIDOfReversibleCard covers cards that carry the ID on their faces only.
func TestOracleIDOfReversibleCard(t *testing.T) {
	t.Parallel()
	s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
		jsonResponse(w, `{"object":"list","data":[{"name":"Sol Ring // Sol Ring","card_faces":[
			{"name":"Sol Ring","oracle_id":"`+testOracleID+`"},{"name":"Sol Ring"}]}]}`)
	})
	data, ok := showCards(t, s, testSolRing).StructuredContent.(cardViewData)
	if !ok || len(data.Cards) != 1 || data.Cards[0].OracleID != testOracleID {
		t.Errorf("cards = %+v, want the oracle ID of the face", data.Cards)
	}
}
