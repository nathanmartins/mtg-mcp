package mtgserver

import (
	"net/http"
	"strings"
	"testing"

	"github.com/nathanmartins/mtg-mcp/internal/spellbook"
)

const testOracle = "Thassa's Oracle"

func TestHandleSearchCombos(t *testing.T) {
	t.Parallel()
	page := map[string]any{"count": 7, "results": []spellbook.Variant{{
		ID:         "742-1295",
		Uses:       []spellbook.CardUse{{Card: spellbook.NamedRef{Name: testOracle}, Quantity: 1}},
		BracketTag: spellbook.TagRuthless,
	}}}
	s := &Server{spellbook: &spellbook.Client{BaseURL: jsonServer(t, http.StatusOK, page)}}

	res, err := s.handleSearchCombos(t.Context(), toolRequest(map[string]any{
		spellbookCardsArg: `["Thassa's Oracle", "thassa's oracle"]`, spellbookColorsArg: "bu",
	}))
	if err != nil || res.IsError {
		t.Fatalf("unexpected failure: %v %s", err, resultText(t, res))
	}
	text := resultText(t, res)
	for _, want := range []string{"# Combos with Thassa's Oracle\n", "Showing 1 of 7", "identity:** BU"} {
		if !strings.Contains(text, want) {
			t.Errorf("output missing %q:\n%s", want, text)
		}
	}
}

func TestHandleSearchCombosRejectsBadArguments(t *testing.T) {
	t.Parallel()
	s := &Server{spellbook: &spellbook.Client{BaseURL: unreachableURL}}
	for name, tt := range map[string]struct {
		args map[string]any
		want string
	}{
		"missing cards": {map[string]any{}, spellbookCardsArg},
		"blank cards":   {map[string]any{spellbookCardsArg: " \n "}, "got 0"},
		"too many cards": {
			map[string]any{spellbookCardsArg: "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk"}, "got 11",
		},
		"bad colors":    {map[string]any{spellbookCardsArg: testSolRing, spellbookColorsArg: "UX"}, "WUBRG"},
		"wrong type":    {map[string]any{spellbookCardsArg: testSolRing, spellbookColorsArg: 3.0}, "string"},
		"zero limit":    {map[string]any{spellbookCardsArg: testSolRing, argLimit: 0.0}, argLimit},
		"upstream down": {map[string]any{spellbookCardsArg: testSolRing}, "Failed to search combos"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			res, err := s.handleSearchCombos(t.Context(), toolRequest(tt.args))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if text := resultText(t, res); !res.IsError || !strings.Contains(text, tt.want) {
				t.Errorf("result = %q (error %v), want an error containing %q", text, res.IsError, tt.want)
			}
		})
	}
}
