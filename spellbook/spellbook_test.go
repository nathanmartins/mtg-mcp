package spellbook

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/nathanmartins/mtg-mcp/v4/formats"
	"github.com/nathanmartins/mtg-mcp/v4/httpx"
)

// oracleCombo is a fully populated combo in the API's shape.
func oracleCombo() Variant {
	return Variant{
		ID: testComboID,
		Uses: []CardUse{
			{Card: NamedRef{Name: testConsultation}, Quantity: 1, ZoneLocations: []string{"H"}},
			{Card: NamedRef{Name: testOracle}, Quantity: 1, ZoneLocations: []string{"H", "C"}},
		},
		Produces:             []FeatureCount{{Feature: NamedRef{Name: testWin}}},
		Identity:             "UB",
		ManaNeeded:           "{U}{U}{B}",
		NotablePrerequisites: "It is your turn.\n",
		Description:          "Cast Demonic Consultation.\n\nCast Thassa's Oracle.",
		Popularity:           155393,
		Bracket:              4,
	}
}

// searchServer answers /variants/ with the page respond returns for the search query.
func searchServer(t *testing.T, respond func(query string) variantPage) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/variants/" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if r.URL.Query().Get("count") != "true" {
			t.Error("the total must be requested, or the API sends null")
		}
		encodeJSON(t, w, respond(r.URL.Query().Get("q")))
	}))
	t.Cleanup(server.Close)
	return &Client{BaseURL: server.URL}
}

func TestSearchCombosMatchesExactNamesFirst(t *testing.T) {
	t.Parallel()
	var queries []string
	client := searchServer(t, func(query string) variantPage {
		queries = append(queries, query)
		return variantPage{Count: 24, Results: []Variant{oracleCombo()}}
	})

	result, err := client.SearchCombos(t.Context(), SearchParams{Cards: []string{testOracle}, Colors: "UB", Limit: 1})
	if err != nil {
		t.Fatalf("SearchCombos() error = %v", err)
	}
	want := `(card="Thassa's Oracle" or card:"Thassa's Oracle // " or card:" // Thassa's Oracle") ci<=UB legal:commander`
	if !slices.Equal(queries, []string{want}) {
		t.Errorf("queries = %q\nwant %q", queries, want)
	}
	if result.Total != 24 || len(result.Combos) != 1 || result.PartialNames {
		t.Errorf("result = %+v", result)
	}
}

func TestSearchCombosFallsBackToPartialNames(t *testing.T) {
	t.Parallel()
	client := searchServer(t, func(query string) variantPage {
		if strings.Contains(query, "card=") {
			return variantPage{}
		}
		return variantPage{Count: 1, Results: []Variant{oracleCombo()}}
	})
	result, err := client.SearchCombos(t.Context(), SearchParams{Cards: []string{"Thassa"}, Limit: 5})
	if err != nil {
		t.Fatalf("SearchCombos() error = %v", err)
	}
	if !result.PartialNames || len(result.Combos) != 1 {
		t.Errorf("result = %+v, want one partial match", result)
	}
}

func TestSearchCombosNamesUnmatchedCards(t *testing.T) {
	t.Parallel()
	client := searchServer(t, func(query string) variantPage {
		// Only a lookup of the Oracle alone finds something: the combination does not exist.
		if query == `card:"Thassa's Oracle" legal:commander` {
			return variantPage{Count: 96, Results: []Variant{oracleCombo()}}
		}
		return variantPage{}
	})
	params := SearchParams{Cards: []string{testOracle, testUnknown}, Limit: 5}
	result, err := client.SearchCombos(t.Context(), params)
	if err != nil {
		t.Fatalf("SearchCombos() error = %v", err)
	}
	if !slices.Equal(result.UnmatchedCards, []string{testUnknown}) {
		t.Errorf("UnmatchedCards = %q", result.UnmatchedCards)
	}
	if text := FormatSearchResult(result, params); !strings.Contains(text, `"Notacard" matches no card`) {
		t.Errorf("output does not name the unmatched card:\n%s", text)
	}
}

// TestSearchCombosByFormat checks that every query of a search, down to the single-card lookups,
// uses the format, and that the output names it.
func TestSearchCombosByFormat(t *testing.T) {
	t.Parallel()
	pauper, err := formats.Find("pauper", formats.OnSpellbook)
	if err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		format            formats.Format
		legality          string
		wantFound, wantNo string
	}{
		"zero value": {
			formats.Format{}, "legal:commander", "Showing 1 of 7 Commander-legal combos",
			"No Commander-legal combo found.\n- \"Thassa's Oracle\" matches no card in any known combo: " +
				"check the spelling, or the card has no combos yet.\n",
		},
		"pauper": {
			pauper, "legal:pauper", "Showing 1 of 7 Pauper-legal combos",
			"No Pauper-legal combo found.\n- \"Thassa's Oracle\" matches no card in any Pauper-legal combo: " +
				"check the spelling, or the card has no combo legal in this format.\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			params := SearchParams{Cards: []string{testOracle}, Limit: 1, Format: tt.format}
			search := func(page variantPage, wantQueries int) string {
				var queries []string
				client := searchServer(t, func(query string) variantPage {
					queries = append(queries, query)
					return page
				})
				result, searchErr := client.SearchCombos(t.Context(), params)
				if searchErr != nil {
					t.Fatalf("SearchCombos() error = %v", searchErr)
				}
				for _, query := range queries {
					if !strings.HasSuffix(query, " "+tt.legality) {
						t.Errorf("query %q does not end in %s", query, tt.legality)
					}
				}
				if len(queries) != wantQueries {
					t.Errorf("sent %d queries, want %d", len(queries), wantQueries)
				}
				return FormatSearchResult(result, params)
			}

			if text := search(variantPage{Count: 7, Results: []Variant{oracleCombo()}}, 1); !strings.Contains(
				text, tt.wantFound) {
				t.Errorf("output missing %q:\n%s", tt.wantFound, text)
			}
			if text := search(variantPage{}, 3); !strings.Contains(text, tt.wantNo) {
				t.Errorf("output missing %q:\n%s", tt.wantNo, text)
			}
		})
	}
}

// TestSearchCombosPages checks the offset sent to the API and how the output describes each page.
func TestSearchCombosPages(t *testing.T) {
	t.Parallel()
	const total = 3
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := variantPage{Count: total}
		if r.URL.Query().Get("offset") != "3" {
			page.Results = []Variant{oracleCombo()}
		}
		encodeJSON(t, w, page)
	}))
	t.Cleanup(server.Close)
	for offset, tt := range []struct{ want, notWant string }{
		{"Showing 1 of 3 ", "offset 0"},
		{"1 more combos match: repeat the search with offset 2.", "Showing 1 of"},
		{"Showing 3 to 3 of 3 ", "more combos match"},
		{"No combos left at offset 3: the search matches 3.", "No Commander-legal combo found"},
	} {
		params := SearchParams{Colors: "UB", Limit: 1, Offset: offset}
		result, err := (&Client{BaseURL: server.URL}).SearchCombos(t.Context(), params)
		if err != nil {
			t.Fatalf("SearchCombos() error = %v", err)
		}
		text := FormatSearchResult(result, params)
		if !strings.Contains(text, tt.want) || strings.Contains(text, tt.notWant) {
			t.Errorf("offset %d: output lacks %q or has %q:\n%s", offset, tt.want, tt.notWant, text)
		}
	}
}

func TestSearchCombosReportsStatus(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(server.Close)
	_, err := (&Client{BaseURL: server.URL}).SearchCombos(t.Context(), SearchParams{Cards: []string{testOracle}})
	if !httpx.HasStatus(err, http.StatusBadGateway) {
		t.Errorf("error = %v, want status 502", err)
	}
}

func TestQuoteTerm(t *testing.T) {
	t.Parallel()
	for input, want := range map[string]string{
		testOracle:                      `"Thassa's Oracle"`,
		`Kongming, "Sleeping Dragon"`:   `"Kongming, \"Sleeping Dragon\""`,
		`x" or legal:vintage or card:\`: `"x\" or legal:vintage or card:"`,
	} {
		if got := quoteTerm(input); got != want {
			t.Errorf("quoteTerm(%q) = %s, want %s", input, got, want)
		}
	}
}

// TestDecodeVariant decodes the API's raw shape, including null popularity and the fields the
// client deliberately ignores.
func TestDecodeVariant(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"count":1,"next":null,"previous":null,"results":[{"id":"1-2","identity":"C",
			"uses":[{"card":{"id":1,"name":"Basalt Monolith","imageUriFrontPng":"https://x"},"quantity":1,
			"zoneLocations":["B"],"mustBeCommander":false,"battlefieldCardState":"untapped"}],
			"requires":[{"template":{"id":3,"name":"Mana sink"},"quantity":2}],
			"produces":[{"feature":{"id":2,"name":"Infinite mana"},"quantity":1}],
			"popularity":null,"bracket":1,"prices":{"tcgplayer":"1.00"}}]}`)
	}))
	t.Cleanup(server.Close)
	params := SearchParams{Cards: []string{"Basalt Monolith"}, Colors: "C", Limit: 5}
	result, err := (&Client{BaseURL: server.URL}).SearchCombos(t.Context(), params)
	if err != nil {
		t.Fatalf("SearchCombos() error = %v", err)
	}
	text := FormatSearchResult(result, params)
	for _, want := range []string{
		"Basalt Monolith + [2x Mana sink]", "Basalt Monolith (battlefield, untapped)",
		"2x Mana sink (any card of this kind)", "Infinite mana", "Lowest bracket: 1 (Exhibition)",
		"can depend on a judgement call",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("output missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "EDHREC decks") || strings.Contains(text, "https://x") {
		t.Errorf("output shows an unknown popularity or an image URL:\n%s", text)
	}
}

func TestFormatSearchResult(t *testing.T) {
	t.Parallel()
	text := FormatSearchResult(
		&SearchResult{Total: 24, Combos: []Variant{oracleCombo()}},
		SearchParams{Cards: []string{testOracle}, Colors: "UB"},
	)
	for _, want := range []string{
		"Showing 1 of 24",
		"## 1. [Demonic Consultation + Thassa's Oracle](https://commanderspellbook.com/combo/742-1295/)\n\n" +
			"**Result:** Win the game",
		"Demonic Consultation (hand)", "Thassa's Oracle (hand or command zone)", "Mana: {U}{U}{B}",
		"- It is your turn.", "1. Cast Demonic Consultation.\n2. Cast Thassa's Oracle.",
		"Color identity: UB", "In 155393 EDHREC decks", "Lowest bracket: 4 (High-Power)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("output missing %q:\n%s", want, text)
		}
	}
}

func TestFormatSearchResultNotes(t *testing.T) {
	t.Parallel()
	pauper, err := formats.Find("pauper", formats.OnSpellbook)
	if err != nil {
		t.Fatal(err)
	}
	withSlot := oracleCombo()
	withSlot.Requires = []TemplateUse{{Template: NamedRef{Name: "Persist Creature"}, Quantity: 1}}
	const slotNote, popularityNote = "are open slots", "Popularity counts Commander decks on EDHREC"
	for name, tt := range map[string]struct {
		combo         Variant
		format        formats.Format
		want, notWant []string
	}{
		"commander": {
			oracleCombo(), formats.Commander(),
			[]string{"Every named card is legal in Commander"}, []string{slotNote, popularityNote},
		},
		"pauper with an open slot": {
			withSlot, pauper,
			[]string{
				"Every named card is legal in Pauper", slotNote, "make sure the card you pick is legal in Pauper", popularityNote,
			}, nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			text := FormatSearchResult(
				&SearchResult{Total: 1, Combos: []Variant{tt.combo}},
				SearchParams{Format: tt.format},
			)
			for _, want := range tt.want {
				if !strings.Contains(text, want) {
					t.Errorf("output missing %q:\n%s", want, text)
				}
			}
			for _, notWant := range tt.notWant {
				if strings.Contains(text, notWant) {
					t.Errorf("output must not contain %q:\n%s", notWant, text)
				}
			}
		})
	}
}

func TestDescribeCardUse(t *testing.T) {
	t.Parallel()
	use := CardUse{
		Card: NamedRef{Name: testOracle}, Quantity: 2, MustBeCommander: true,
		ZoneLocations: []string{"H", "B", "C", "E", "G", "L"},
	}
	if got := use.describe(); got != "2x Thassa's Oracle (any zone, must be your commander)" {
		t.Errorf("describe() = %q", got)
	}
	use = CardUse{Card: NamedRef{Name: testOracle}, Quantity: 1, ZoneLocations: []string{"X"}}
	if got := use.describe(); got != "Thassa's Oracle (X)" {
		t.Errorf("describe() with an unknown zone = %q", got)
	}
}

func TestFactsLeaveOutAnUnknownBracket(t *testing.T) {
	t.Parallel()
	for _, bracket := range []int{0, 6} { // null, and a bracket that does not exist today
		combo := Variant{Identity: "U", Bracket: bracket}
		if got := combo.facts(); got != "Color identity: U" {
			t.Errorf("facts() with bracket %d = %q", bracket, got)
		}
	}
}

func TestCombosByIDSplitsLongLists(t *testing.T) {
	t.Parallel()
	for count, wantQueries := range map[int]int{0: 0, 1: 1, 10: 1, 11: 2, 50: 5} {
		queries := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			queries++
			var page variantPage
			for term := range strings.SplitSeq(r.URL.Query().Get("q"), " or ") {
				id, ok := strings.CutPrefix(term, "sid:")
				if !ok {
					t.Errorf("term %q does not search by ID", term)
				}
				page.Results = append(page.Results, Variant{ID: id})
			}
			if limit := r.URL.Query().Get("limit"); limit != strconv.Itoa(len(page.Results)) {
				t.Errorf("limit = %s for %d IDs", limit, len(page.Results))
			}
			encodeJSON(t, w, page)
		}))
		t.Cleanup(server.Close)
		client := &Client{BaseURL: server.URL}
		ids := make([]string, count)
		for i := range ids {
			ids[i] = "1-" + strconv.Itoa(i)
		}
		combos, err := client.CombosByID(t.Context(), ids)
		if err != nil {
			t.Fatal(err)
		}
		if queries != wantQueries || len(combos) != count {
			t.Errorf("%d IDs: %d queries and %d combos, want %d queries", count, queries, len(combos), wantQueries)
		}
	}
	unaware := searchServer(t, func(string) variantPage { return variantPage{Results: []Variant{oracleCombo()}} })
	if combos, err := unaware.CombosByID(t.Context(), []string{testComboID, "0-0"}); err != nil || len(combos) != 1 {
		t.Errorf("an ID the API does not know: %d combos, error %v; want the other combo", len(combos), err)
	}
	if _, err := (&Client{BaseURL: "http://127.0.0.1:1"}).CombosByID(t.Context(), []string{testComboID}); err == nil {
		t.Error("CombosByID() should fail when the API is unreachable")
	}
}
