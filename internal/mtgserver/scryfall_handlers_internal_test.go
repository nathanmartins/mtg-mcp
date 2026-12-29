package mtgserver

import (
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/BlueMonday/go-scryfall"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/nathanmartins/mtg-mcp/v4/internal/cardlookup"
	"github.com/nathanmartins/mtg-mcp/v4/internal/formats"
)

// newTestScryfallServer spins up an httptest server with the given handler and
// returns an Server whose Scryfall client targets it.
func newTestScryfallServer(t *testing.T, handler http.HandlerFunc) *Server {
	t.Helper()

	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)

	client, err := scryfall.NewClient(scryfall.WithBaseURL(ts.URL), scryfall.WithLimiter(nil))
	if err != nil {
		t.Fatalf("failed to create scryfall test client: %v", err)
	}

	// Stub the currency API so handler tests never reach it; tests of the failure path
	// override the field on their own server.
	return &Server{
		scryfallClient:    cardlookup.Wrap(client),
		fetchExchangeRate: func(context.Context) (float64, error) { return 5.0, nil },
	}
}

// toolRequest builds a CallToolRequest carrying the supplied arguments.
func toolRequest(args map[string]any) mcp.CallToolRequest {
	var req mcp.CallToolRequest
	req.Params.Arguments = args
	return req
}

// resultText extracts the text payload from a tool result.
func resultText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()

	if res == nil {
		t.Fatal("result is nil")
	}
	if len(res.Content) == 0 {
		t.Fatal("result has no content")
	}

	tc, ok := mcp.AsTextContent(res.Content[0])
	if !ok {
		t.Fatalf("result content is not text: %T", res.Content[0])
	}

	return tc.Text
}

// scryfallList is a Scryfall list holding data, with further fields from extra.
func scryfallList(data any, extra map[string]any) map[string]any {
	list := map[string]any{"object": "list", "data": data}
	maps.Copy(list, extra)
	return list
}

// jsonResponse writes a 200 JSON body.
func jsonResponse(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, body)
}

// scryfallError writes a Scryfall-style error response with the given status.
func scryfallError(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `{"object":"error","code":"error","status":%d,"details":"test error"}`, status)
}

const solRingJSON = `{
	"id": "sol-ring-id",
	"name": "Sol Ring",
	"mana_cost": "{1}",
	"type_line": "Artifact",
	"oracle_text": "{T}: Add {C}{C}.",
	"set": "cmr",
	"set_name": "Commander Legends",
	"collector_number": "472",
	"rarity": "uncommon",
	"color_identity": [],
	"scryfall_uri": "https://scryfall.com/card/cmr/472",
	"legalities": {
		"standard": "not_legal",
		"pioneer": "not_legal",
		"modern": "not_legal",
		"legacy": "legal",
		"vintage": "legal",
		"pauper": "not_legal",
		"commander": "legal"
	},
	"prices": {"usd": "1.50", "usd_foil": "5.00", "eur": "1.20", "eur_foil": "4.10", "tix": "0.05"}
}`

func TestHandleSearchCards(t *testing.T) {
	t.Parallel()
	t.Run("missing query returns error", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(http.ResponseWriter, *http.Request) {
			t.Error("scryfall should not be called when query is missing")
		})

		res, err := s.handleSearchCards(t.Context(), toolRequest(nil))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !res.IsError {
			t.Error("expected error result for missing query")
		}
	})

	t.Run("successful search renders cards", func(t *testing.T) {
		t.Parallel()
		body := `{"object":"list","total_cards":1,"has_more":false,"data":[` + solRingJSON + `]}`
		s := newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/cards/search") {
				t.Errorf("unexpected path %q", r.URL.Path)
			}
			jsonResponse(w, body)
		})

		res, err := s.handleSearchCards(t.Context(), toolRequest(map[string]any{argQuery: testSolRingQuery}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.IsError {
			t.Fatal("unexpected error result")
		}
		text := resultText(t, res)
		for _, want := range []string{testSolRing, "Found 1 cards", "Type: Artifact", "Commander Legal: legal"} {
			if !strings.Contains(text, want) {
				t.Errorf("output missing %q\n%s", want, text)
			}
		}
	})

	t.Run("no results", func(t *testing.T) {
		t.Parallel()
		body := `{"object":"list","total_cards":0,"has_more":false,"data":[]}`
		s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
			jsonResponse(w, body)
		})

		res, err := s.handleSearchCards(t.Context(), toolRequest(map[string]any{argQuery: "zzzz"}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(resultText(t, res), "No cards found") {
			t.Error("expected no-cards message")
		}
	})

	t.Run("limit is clamped and applied", func(t *testing.T) {
		t.Parallel()
		var sb strings.Builder
		sb.WriteString(`{"object":"list","total_cards":3,"has_more":false,"data":[`)
		sb.WriteString(solRingJSON + "," + solRingJSON + "," + solRingJSON)
		sb.WriteString(`]}`)
		s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
			jsonResponse(w, sb.String())
		})

		// limit above maxSearchLimit gets clamped; only 1 card requested via small limit here.
		res, err := s.handleSearchCards(
			t.Context(),
			toolRequest(map[string]any{argQuery: testSolRingQuery, argLimit: float64(1)}),
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		text := resultText(t, res)
		if strings.Count(text, "**Sol Ring**") != 1 {
			t.Errorf("expected limit to trim to 1 card, got:\n%s", text)
		}
		if !strings.Contains(text, "showing first 1") {
			t.Errorf("expected 'showing first 1', got:\n%s", text)
		}
	})

	t.Run("search failure returns error result", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
			scryfallError(w, http.StatusInternalServerError)
		})

		res, err := s.handleSearchCards(t.Context(), toolRequest(map[string]any{argQuery: "x"}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !res.IsError {
			t.Error("expected error result on search failure")
		}
	})
}

func TestHandleGetCardDetails(t *testing.T) {
	t.Parallel()
	t.Run("missing name", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(http.ResponseWriter, *http.Request) {})
		res, _ := s.handleGetCardDetails(t.Context(), toolRequest(nil))
		if !res.IsError {
			t.Error("expected error for missing name")
		}
	})

	t.Run("full card details", func(t *testing.T) {
		t.Parallel()
		power, toughness, loyalty, artist := "2", "3", "4", "Some Artist"
		card := `{
			"id":"id1","name":"Test Walker","mana_cost":"{2}{G}","type_line":"Legendary Planeswalker",
			"oracle_text":"Do things.","set":"tst","set_name":"Test Set","collector_number":"1","rarity":"mythic",
			"power":"` + power + `","toughness":"` + toughness + `","loyalty":"` + loyalty + `",
			"color_identity":["G","U"],"artist":"` + artist + `","scryfall_uri":"https://scryfall.com/x",
			"legalities":{"commander":"legal","legacy":"legal","vintage":"legal","modern":"legal","standard":"legal"}
		}`
		s := newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/cards/named") {
				t.Errorf("unexpected path %q", r.URL.Path)
			}
			jsonResponse(w, card)
		})

		res, err := s.handleGetCardDetails(t.Context(), toolRequest(map[string]any{paramName: "Test Walker"}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		text := resultText(t, res)
		for _, want := range []string{
			"# Test Walker", "Legendary Planeswalker", "Power/Toughness:** 2/3",
			"Loyalty:** 4", "Color Identity:** G, U", "Artist:** Some Artist", "Commander: legal",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("output missing %q\n%s", want, text)
			}
		}
	})

	t.Run("card not found", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
			scryfallError(w, http.StatusNotFound)
		})
		res, _ := s.handleGetCardDetails(t.Context(), toolRequest(map[string]any{paramName: testUnknownCard}))
		if !res.IsError {
			t.Error("expected error result for missing card")
		}
	})
}

func TestHandleCheckLegality(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		legality  string
		wantInOut string
	}{
		{testLegal, testLegal, "LEGAL"},
		{testBanned, testBanned, "BANNED"},
		{"not legal", "not_legal", "NOT LEGAL"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			card := `{"id":"id","name":"Card X","type_line":"Creature","legalities":{"commander":"` +
				tc.legality + `","standard":"legal","pioneer":"legal","modern":"legal","legacy":"legal",` +
				`"vintage":"legal","pauper":"legal"}}`
			s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
				jsonResponse(w, card)
			})
			res, err := s.handleCheckLegality(t.Context(), toolRequest(map[string]any{paramName: "Card X"}))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			text := resultText(t, res)
			if !strings.Contains(text, tc.wantInOut) {
				t.Errorf("expected %q in output:\n%s", tc.wantInOut, text)
			}
		})
	}

	t.Run("missing name", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(http.ResponseWriter, *http.Request) {})
		res, _ := s.handleCheckLegality(t.Context(), toolRequest(nil))
		if !res.IsError {
			t.Error("expected error for missing name")
		}
	})

	t.Run("card not found", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
			scryfallError(w, http.StatusNotFound)
		})
		res, _ := s.handleCheckLegality(t.Context(), toolRequest(map[string]any{paramName: testUnknownCard}))
		if !res.IsError {
			t.Error("expected error result")
		}
	})
}

// TestHandleCheckLegalityByFormat checks the verdict per format against a card whose status differs
// between formats, and that leaving format out still gives the Commander verdict.
func TestHandleCheckLegalityByFormat(t *testing.T) {
	t.Parallel()
	s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
		jsonResponse(w, `{"id":"id","name":"Card X","legalities":{"commander":"legal","vintage":"restricted",`+
			`"duel":"restricted","legacy":"banned","pauper":"legal","paupercommander":"not_legal","pioneer":"not_legal"}}`)
	})
	const commanderVerdict = "# Legality Check: Card X\n\n**Commander Format:** Legal\n\n" +
		"✅ This card is **LEGAL** in Commander format.\n\n**All Format Legalities:**\n"
	for name, tt := range map[string]struct {
		args map[string]any
		want []string
	}{
		"default":   {nil, []string{commanderVerdict, "- Pauper Commander: not_legal\n", "- Vintage: restricted\n"}},
		"commander": {map[string]any{paramFormat: defaultFormat}, []string{commanderVerdict}},
		"pauper": {
			map[string]any{paramFormat: testPauper},
			[]string{"**Pauper Format:** Legal\n", "**LEGAL** in Pauper format."},
		},
		"banned": {map[string]any{paramFormat: "Legacy"}, []string{"**BANNED** in Legacy format."}},
		"not legal": {
			map[string]any{paramFormat: "pioneer"},
			[]string{"**NOT LEGAL** in Pioneer format.\n\n**All Format"},
		},
		"restricted to one copy": {
			map[string]any{paramFormat: testVintage},
			[]string{"**Vintage Format:** Restricted", "**RESTRICTED** in Vintage format: at most one copy per deck."},
		},
		"restricted as commander": {
			map[string]any{paramFormat: testDuel},
			[]string{"**RESTRICTED** in Duel Commander format: allowed in the deck, but not as the commander."},
		},
		"uncommon commander": {
			map[string]any{paramFormat: formats.PauperCommander},
			[]string{
				"**NOT LEGAL** in Pauper Commander format.", "This status covers the 99 cards besides the commander.",
				"**As the commander:** ❌ It cannot be the commander: in Pauper Commander it must be a creature",
			},
		},
		"status missing": {map[string]any{paramFormat: "tlr"}, []string{"**Tiny Leaders Format:** Unknown"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			args := map[string]any{paramName: "Card X"}
			maps.Copy(args, tt.args)
			res, err := s.handleCheckLegality(t.Context(), toolRequest(args))
			if err != nil || res.IsError {
				t.Fatalf("unexpected failure: %v %s", err, resultText(t, res))
			}
			assertContainsAll(t, resultText(t, res), tt.want...)
		})
	}
}

// TestFormatArgIsRejectedBeforeAnyRequest covers bad format values in every tool that takes one.
func TestFormatArgIsRejectedBeforeAnyRequest(t *testing.T) {
	t.Parallel()
	s := &Server{} // no clients: reaching for one would panic
	for name, tt := range map[string]struct {
		handler func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error)
		args    map[string]any
		want    string
	}{
		"legality, unknown": {
			s.handleCheckLegality, map[string]any{paramName: testSolRing, paramFormat: "pdh"},
			`unsupported format "pdh" (accepted: standard`,
		},
		"legality, empty": {
			s.handleCheckLegality, map[string]any{paramName: testSolRing, paramFormat: ""}, "non-empty",
		},
		"legality, wrong type": {
			s.handleCheckLegality, map[string]any{paramName: testSolRing, paramFormat: 6.0}, "expected a string",
		},
		"combos, unsupported": {
			s.handleSearchCombos,
			map[string]any{spellbookCardsArg: testSolRing, paramFormat: formats.PauperCommander}, "accepted: standard",
		},
		"banned list, unknown": {s.handleGetBannedList, map[string]any{paramFormat: "pdh"}, "paupercommander"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			res, err := tt.handler(t.Context(), toolRequest(tt.args))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !res.IsError {
				t.Fatalf("expected an error result, got:\n%s", resultText(t, res))
			}
			assertContainsAll(t, resultText(t, res), tt.want)
		})
	}
}

// TestLegalitiesByFormatCoversAllFormats fails when a known format has no Scryfall legality.
func TestLegalitiesByFormatCoversAllFormats(t *testing.T) {
	t.Parallel()
	legalities := legalitiesByFormat(scryfall.Legalities{})
	for _, format := range formats.All() {
		if _, ok := legalities[format.Name]; !ok {
			t.Errorf("format %s has no legality", format.Name)
		}
	}
	if len(legalities) != len(formats.All()) {
		t.Errorf("%d legalities for %d formats", len(legalities), len(formats.All()))
	}
}

func TestHandleGetRulings(t *testing.T) {
	t.Parallel()
	cardJSON := `{"id":"ruling-card","name":"Doubling Season","legalities":{"commander":"legal"}}`

	t.Run("missing name", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(http.ResponseWriter, *http.Request) {})
		res, _ := s.handleGetRulings(t.Context(), toolRequest(nil))
		if !res.IsError {
			t.Error("expected error for missing name")
		}
	})

	t.Run("rulings present", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasPrefix(r.URL.Path, "/cards/named"):
				jsonResponse(w, cardJSON)
			case strings.HasSuffix(r.URL.Path, "/rulings"):
				jsonResponse(w, `{"object":"list","has_more":false,"data":[`+
					`{"source":"wotc","published_at":"2017-09-29","comment":"It works like this."}]}`)
			default:
				t.Errorf("unexpected path %q", r.URL.Path)
			}
		})

		res, err := s.handleGetRulings(t.Context(), toolRequest(map[string]any{paramName: testDoublingSeason}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		text := resultText(t, res)
		for _, want := range []string{testDoublingSeason, "Found 1 ruling", "It works like this."} {
			if !strings.Contains(text, want) {
				t.Errorf("output missing %q\n%s", want, text)
			}
		}
	})

	t.Run("no rulings", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/cards/named") {
				jsonResponse(w, cardJSON)
				return
			}
			jsonResponse(w, `{"object":"list","has_more":false,"data":[]}`)
		})
		res, _ := s.handleGetRulings(t.Context(), toolRequest(map[string]any{paramName: testDoublingSeason}))
		if !strings.Contains(resultText(t, res), "No official rulings") {
			t.Error("expected no-rulings message")
		}
	})

	t.Run("card not found", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
			scryfallError(w, http.StatusNotFound)
		})
		res, _ := s.handleGetRulings(t.Context(), toolRequest(map[string]any{paramName: testUnknownCard}))
		if !res.IsError {
			t.Error("expected error result")
		}
	})

	t.Run("rulings fetch fails", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/cards/named") {
				jsonResponse(w, cardJSON)
				return
			}
			scryfallError(w, http.StatusInternalServerError)
		})
		res, _ := s.handleGetRulings(t.Context(), toolRequest(map[string]any{paramName: testDoublingSeason}))
		if !res.IsError {
			t.Error("expected error result when rulings fetch fails")
		}
	})
}

func TestHandleGetPrice(t *testing.T) {
	t.Parallel()
	t.Run("missing name", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(http.ResponseWriter, *http.Request) {})
		res, _ := s.handleGetPrice(t.Context(), toolRequest(nil))
		if !res.IsError {
			t.Error("expected error for missing name")
		}
	})

	t.Run("price by name with all currencies", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/cards/named") {
				t.Errorf("unexpected path %q", r.URL.Path)
			}
			jsonResponse(w, solRingJSON)
		})
		res, err := s.handleGetPrice(t.Context(), toolRequest(map[string]any{paramName: testSolRing}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		text := resultText(t, res)
		for _, want := range []string{
			"Pricing for Sol Ring", "USD:** $1.50", "BRL:** R$ 7.50", "USD (Foil):** $5.00",
			"EUR:** €1.20", "EUR (Foil):** €4.10", "MTGO Tix:** 0.05", "1 USD = 5.0000 BRL",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("output missing %q\n%s", want, text)
			}
		}
	})

	t.Run("price by set uses search", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/cards/search") {
				t.Errorf("expected search path, got %q", r.URL.Path)
			}
			jsonResponse(w, `{"object":"list","total_cards":1,"has_more":false,"data":[`+solRingJSON+`]}`)
		})
		res, err := s.handleGetPrice(t.Context(), toolRequest(map[string]any{paramName: testSolRing, paramSet: "cmr"}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(resultText(t, res), "Pricing for Sol Ring") {
			t.Error("expected pricing output for set lookup")
		}
	})

	t.Run("card not found in set", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
			jsonResponse(w, `{"object":"list","total_cards":0,"has_more":false,"data":[]}`)
		})
		res, _ := s.handleGetPrice(
			t.Context(),
			toolRequest(map[string]any{paramName: testSolRing, paramSet: testGibberish}),
		)
		if !res.IsError {
			t.Error("expected error result for missing card in set")
		}
	})

	t.Run("no pricing data", func(t *testing.T) {
		t.Parallel()
		card := `{"id":"id","name":"No Price","set":"x","set_name":"X","collector_number":"1",` +
			`"legalities":{"commander":"legal"},"prices":{}}`
		s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
			jsonResponse(w, card)
		})
		res, _ := s.handleGetPrice(t.Context(), toolRequest(map[string]any{paramName: "No Price"}))
		if !strings.Contains(resultText(t, res), "No pricing data available") {
			t.Error("expected no-pricing message")
		}
	})

	t.Run("card not found by name", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
			scryfallError(w, http.StatusNotFound)
		})
		res, _ := s.handleGetPrice(t.Context(), toolRequest(map[string]any{paramName: testUnknownCard}))
		if !res.IsError {
			t.Error("expected error result")
		}
	})

	t.Run("falls back when rate fetch fails", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
			jsonResponse(w, solRingJSON)
		})
		s.fetchExchangeRate = func(context.Context) (float64, error) {
			return 0, io.ErrUnexpectedEOF
		}
		res, err := s.handleGetPrice(t.Context(), toolRequest(map[string]any{paramName: testSolRing}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		// Fallback rate is 5.40 -> 1.50 * 5.40 = 8.10
		if !strings.Contains(resultText(t, res), "BRL:** R$ 8.10") {
			t.Errorf("expected fallback rate conversion, got:\n%s", resultText(t, res))
		}
		if !strings.Contains(resultText(t, res), "fallback rate of 5.40") {
			t.Errorf("expected the output to disclose the fallback rate, got:\n%s", resultText(t, res))
		}
	})
}

func TestHandleGetBannedList(t *testing.T) {
	t.Parallel()
	t.Run("success", func(t *testing.T) {
		t.Parallel()
		body := `{"object":"list","total_cards":2,"has_more":false,"data":[` +
			`{"id":"1","name":"Mana Crypt","legalities":{"commander":"banned"}},` +
			`{"id":"2","name":"Channel","legalities":{"commander":"banned"}}]}`
		s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
			jsonResponse(w, body)
		})
		res, err := s.handleGetBannedList(t.Context(), toolRequest(nil))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		text := resultText(t, res)
		for _, want := range []string{"Banned List", "Total banned cards: 2", testManaCrypt, "Channel"} {
			if !strings.Contains(text, want) {
				t.Errorf("output missing %q\n%s", want, text)
			}
		}
	})

	t.Run("fetch fails", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
			scryfallError(w, http.StatusInternalServerError)
		})
		res, _ := s.handleGetBannedList(t.Context(), toolRequest(nil))
		if !res.IsError {
			t.Error("expected error result")
		}
	})
}

// TestHandleGetBannedListByFormat answers each Scryfall query with its own cards; a query missing
// from cards gets Scryfall's 404 for "no match".
func TestHandleGetBannedListByFormat(t *testing.T) {
	t.Parallel()
	cards := map[string][]string{
		"banned:commander":   {testManaCrypt},
		"banned:pauper":      {"Cranial Plating"},
		"banned:vintage":     {"Chaos Orb"},
		"restricted:vintage": {"Black Lotus", testSolRing},
		"banned:duel":        {testManaCrypt},
		"restricted:duel":    {"Edgar Markov"},
	}
	const footer = "\n*Source: Scryfall (powered by Wizards of the Coast official data)*\n" +
		"*Last updated: This query fetches real-time data*\n"
	for name, tt := range map[string]struct {
		args    map[string]any
		queries []string
		want    string
	}{
		"default": {
			nil, []string{"banned:commander"},
			"# Commander Format Banned List\n\nTotal banned cards: 1\n\n1. Mana Crypt\n",
		},
		testPauper: {
			map[string]any{paramFormat: testPauper}, []string{"banned:pauper"},
			"# Pauper Format Banned List\n\nTotal banned cards: 1\n\n1. Cranial Plating\n",
		},
		testVintage: {
			map[string]any{paramFormat: testVintage}, []string{"banned:vintage", "restricted:vintage"},
			"# Vintage Format Banned List\n\nTotal banned cards: 1\n\n1. Chaos Orb\n\n## Restricted Cards\n\n" +
				"Total restricted cards: 2 (at most one copy per deck)\n\n1. Black Lotus\n2. Sol Ring\n",
		},
		testDuel: {
			map[string]any{paramFormat: testDuel}, []string{"banned:duel", "restricted:duel"},
			"# Duel Commander Format Banned List\n\nTotal banned cards: 1\n\n1. Mana Crypt\n\n## Restricted Cards\n\n" +
				"Total restricted cards: 1 (allowed in the deck, but not as the commander)\n\n1. Edgar Markov\n",
		},
		"nothing banned": {
			map[string]any{paramFormat: "penny"}, []string{"banned:penny"},
			"# Penny Dreadful Format Banned List\n\nTotal banned cards: 0\n\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var queries []string
			s := newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
				query := r.URL.Query().Get("q")
				queries = append(queries, query)
				names, found := cards[query]
				if !found {
					scryfallError(w, http.StatusNotFound)
					return
				}
				data := make([]map[string]string, len(names))
				for i, cardName := range names {
					data[i] = map[string]string{paramName: cardName}
				}
				encodeJSON(t, w, scryfallList(data, map[string]any{"total_cards": len(names)}))
			})
			res, err := s.handleGetBannedList(t.Context(), toolRequest(tt.args))
			if err != nil || res.IsError {
				t.Fatalf("unexpected failure: %v %s", err, resultText(t, res))
			}
			if got := resultText(t, res); got != tt.want+footer {
				t.Errorf("output = %q\nwant %q", got, tt.want+footer)
			}
			if !slices.Equal(queries, tt.queries) {
				t.Errorf("queries = %q, want %q", queries, tt.queries)
			}
		})
	}
}

// TestHandleGetBannedListNeverCutsOff covers a list longer than one Scryfall page, and a restricted
// list that fails after the banned list succeeded.
func TestHandleGetBannedListNeverCutsOff(t *testing.T) {
	t.Parallel()
	t.Run("second page", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("page") == "1" {
				jsonResponse(w, `{"object":"list","total_cards":2,"has_more":true,"data":[{"id":"1","name":"Card 1"}]}`)
				return
			}
			jsonResponse(w, `{"object":"list","total_cards":2,"has_more":false,"data":[{"id":"2","name":"Card 2"}]}`)
		})
		res, _ := s.handleGetBannedList(t.Context(), toolRequest(map[string]any{paramFormat: "oathbreaker"}))
		assertContainsAll(t, resultText(t, res), "Total banned cards: 2\n\n1. Card 1\n2. Card 2\n")
	})
	t.Run("restricted list fails", func(t *testing.T) {
		t.Parallel()
		s := newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Query().Get("q"), "restricted:") {
				scryfallError(w, http.StatusInternalServerError)
				return
			}
			jsonResponse(w, `{"object":"list","total_cards":1,"has_more":false,"data":[{"id":"1","name":"Chaos Orb"}]}`)
		})
		res, _ := s.handleGetBannedList(t.Context(), toolRequest(map[string]any{paramFormat: testVintage}))
		if !res.IsError || !strings.Contains(resultText(t, res), "restricted list") {
			t.Errorf("expected an error about the restricted list, got:\n%s", resultText(t, res))
		}
	})
}

func TestGetExchangeRate(t *testing.T) {
	t.Parallel()
	t.Run("success decodes BRL", func(t *testing.T) {
		t.Parallel()
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			jsonResponse(w, `{"amount":1,"base":"USD","rates":{"BRL":5.25}}`)
		}))
		defer ts.Close()

		get := func(ctx context.Context, rawURL string) (*http.Response, error) {
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
			return http.DefaultClient.Do(req)
		}
		rate, err := getExchangeRate(t.Context(), ts.URL, get)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rate != 5.25 {
			t.Errorf("rate = %v, want 5.25", rate)
		}
	})

	t.Run("getter error propagates", func(t *testing.T) {
		t.Parallel()
		get := func(context.Context, string) (*http.Response, error) {
			return nil, io.ErrUnexpectedEOF
		}
		if _, err := getExchangeRate(t.Context(), "x", get); err == nil {
			t.Error("expected error from getter")
		}
	})

	t.Run("decode error", func(t *testing.T) {
		t.Parallel()
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			jsonResponse(w, `not json`)
		}))
		defer ts.Close()
		get := func(ctx context.Context, rawURL string) (*http.Response, error) {
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
			return http.DefaultClient.Do(req)
		}
		if _, err := getExchangeRate(t.Context(), ts.URL, get); err == nil {
			t.Error("expected decode error")
		}
	})
}

func TestGetFirstExchangeRate(t *testing.T) {
	t.Parallel()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(down.Close)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		jsonResponse(w, `{"amount":1,"base":"USD","rates":{"BRL":5.25}}`)
	}))
	t.Cleanup(up.Close)
	get := func(ctx context.Context, rawURL string) (*http.Response, error) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		return http.DefaultClient.Do(req)
	}

	t.Run("second url used when first fails", func(t *testing.T) {
		t.Parallel()
		rate, err := getFirstExchangeRate(t.Context(), []string{down.URL, up.URL}, get)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rate != 5.25 {
			t.Errorf("rate = %v, want 5.25", rate)
		}
	})

	t.Run("error when every url fails", func(t *testing.T) {
		t.Parallel()
		if _, err := getFirstExchangeRate(t.Context(), []string{down.URL, down.URL}, get); err == nil {
			t.Error("expected error when no url answers")
		}
	})
}
