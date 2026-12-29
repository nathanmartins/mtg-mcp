package mtgserver

import (
	"encoding/json/v2"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/server"

	"github.com/nathanmartins/mtg-mcp/v4/internal/spellbook"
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

func TestHandleSearchCombosByFormat(t *testing.T) {
	t.Parallel()
	for format, want := range map[string]string{"": "legal:commander", testPauper: "legal:pauper"} {
		var query string
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			query = r.URL.Query().Get("q")
			jsonResponse(w, `{"count":1,"results":[{"id":"1-2"}]}`)
		}))
		t.Cleanup(ts.Close)
		args := map[string]any{spellbookCardsArg: testOracle}
		if format != "" {
			args[paramFormat] = format
		}
		s := &Server{spellbook: &spellbook.Client{BaseURL: ts.URL}}
		res, err := s.handleSearchCombos(t.Context(), toolRequest(args))
		if err != nil || res.IsError {
			t.Fatalf("unexpected failure: %v %s", err, resultText(t, res))
		}
		if !strings.HasSuffix(query, want) {
			t.Errorf("format %q: query %q does not end in %s", format, query, want)
		}
	}
}

// TestHandleSearchCombosWithoutCards checks that any filter is enough for a search, and that the
// query then holds only that filter and the format.
func TestHandleSearchCombosWithoutCards(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		args      map[string]any
		wantQuery string
		wantTitle string
	}{
		"format": {
			map[string]any{paramFormat: testPauper, spellbookCardsArg: ""}, "legal:pauper", "# Pauper combos\n",
		},
		"default format named": {
			map[string]any{paramFormat: defaultFormat}, "legal:commander", "# Commander combos\n",
		},
		"colors": {
			map[string]any{spellbookColorsArg: "ub"}, "ci<=UB legal:commander", "# Commander combos\n",
		},
		"result": {
			map[string]any{spellbookResultArg: " infinite  mana "},
			`result:"infinite" result:"mana" legal:commander`,
			"# Commander combos\n\n**Result contains:** infinite  mana\n",
		},
		"all filters": {
			map[string]any{
				paramFormat: testPauper, spellbookResultArg: "infinite", spellbookMaxCardsArg: 2.0, spellbookColorsArg: "g",
			},
			`result:"infinite" cards<=2 ci<=G legal:pauper`,
			"# Pauper combos\n\n**Result contains:** infinite\n\n**Cards needed:** at most 2\n\n**Within color identity:** G\n",
		},
		"result cannot add query terms": {
			map[string]any{paramFormat: testPauper, spellbookResultArg: `x" or legal:vintage`},
			`result:"x\"" result:"or" result:"legal:vintage" legal:pauper`,
			"# Pauper combos\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var queries []string
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				queries = append(queries, r.URL.Query().Get("q"))
				jsonResponse(w, `{"count":0,"results":[]}`)
			}))
			t.Cleanup(ts.Close)
			s := &Server{spellbook: &spellbook.Client{BaseURL: ts.URL}}
			res, err := s.handleSearchCombos(t.Context(), toolRequest(tt.args))
			if err != nil || res.IsError {
				t.Fatalf("unexpected failure: %v %s", err, resultText(t, res))
			}
			// Without cards there are no names to retry more loosely, so one query is enough.
			if !slices.Equal(queries, []string{tt.wantQuery}) {
				t.Errorf("queries = %q, want only %q", queries, tt.wantQuery)
			}
			if text := resultText(t, res); !strings.HasPrefix(text, tt.wantTitle) {
				t.Errorf("output does not start with %q:\n%s", tt.wantTitle, text)
			}
		})
	}
}

func TestHandleSearchCombosRejectsBadArguments(t *testing.T) {
	t.Parallel()
	s := &Server{spellbook: &spellbook.Client{BaseURL: unreachableURL}}
	for name, tt := range map[string]struct {
		args map[string]any
		want string
	}{
		"no criterion": {map[string]any{argLimit: 3.0, spellbookMaxCardsArg: 2.0}, "at least one of cards"},
		"wrong result": {map[string]any{spellbookResultArg: 1.0}, spellbookResultArg},
		"negative max": {map[string]any{spellbookResultArg: "win", spellbookMaxCardsArg: -1.0}, spellbookMaxCardsArg},
		"blank cards":  {map[string]any{spellbookCardsArg: " \n "}, "at least one of cards"},
		"wrong cards":  {map[string]any{spellbookCardsArg: 1.0}, spellbookCardsArg},
		"too many cards": {
			map[string]any{spellbookCardsArg: "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk"}, "got 11",
		},
		"bad colors":    {map[string]any{spellbookCardsArg: testSolRing, spellbookColorsArg: "UX"}, "WUBRG"},
		"wrong type":    {map[string]any{spellbookCardsArg: testSolRing, spellbookColorsArg: 3.0}, "string"},
		"zero limit":    {map[string]any{spellbookCardsArg: testSolRing, argLimit: 0.0}, argLimit},
		"bad offset":    {map[string]any{spellbookCardsArg: testSolRing, "offset": -1.0}, "offset"},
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

// spellbookServer emulates the deck endpoints: it recognizes only the given names, as the real
// API does, and answers /find-my-combos with one combo included in the deck.
func spellbookServer(t *testing.T, recognized ...string) *spellbook.Client {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var deck spellbook.Deck
		if err := json.UnmarshalRead(r.Body, &deck); err != nil {
			t.Errorf("bad request body: %v", err)
		}
		switch r.URL.Path {
		case "/estimate-bracket":
			cards := []map[string]any{}
			for _, card := range slices.Concat(deck.Commanders, deck.Main) {
				if slices.Contains(recognized, card.Card) {
					cards = append(cards, map[string]any{
						"card": map[string]string{"name": card.Card}, "quantity": card.Quantity,
					})
				}
			}
			encodeJSON(t, w, map[string]any{"bracketTag": "P", "cards": cards, "combos": []any{}})
		case "/find-my-combos":
			encodeJSON(t, w, map[string]any{"count": 1, "results": map[string]any{
				"identity": "WUBG",
				"included": []spellbook.Variant{{
					ID: "1-2", Identity: "U", BracketTag: spellbook.TagPowerful,
					Uses: []spellbook.CardUse{{Card: spellbook.NamedRef{Name: testOracle}, Quantity: 1}},
				}},
			}})
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	t.Cleanup(ts.Close)
	return &spellbook.Client{BaseURL: ts.URL}
}

// TestHandleFindDeckCombosResolvesDoubleFacedCards checks that a front-face name is retried
// under the full name Scryfall supplies, and that a truly unknown name is reported.
func TestHandleFindDeckCombosResolvesDoubleFacedCards(t *testing.T) {
	t.Parallel()
	delver := fixtureCard(testDelver+" // "+testInsectileAberration, "Creature", "", []string{"U"}, testLegal)
	fixture := &deckCheckFixture{cards: map[string]*scryfallCardJSON{strings.ToLower(testDelver): delver}}
	delver.CardFaces = []scryfallFaceJSON{{Name: testDelver}, {Name: testInsectileAberration}}
	s := fixture.server(t)
	s.spellbook = spellbookServer(t, testAtraxa, testOracle, delver.Name)

	res, err := s.handleFindDeckCombos(t.Context(), toolRequest(map[string]any{
		paramCommander: testAtraxa, argDecklist: "1 Thassa's Oracle\n1 Delver of Secrets\n1 " + testUnknownCard,
	}))
	if err != nil || res.IsError {
		t.Fatalf("unexpected failure: %v %s", err, resultText(t, res))
	}
	text := resultText(t, res)
	if !strings.Contains(text, "Complete in this deck (1)") || !strings.Contains(text, "- "+testUnknownCard+"\n") {
		t.Errorf("output lacks the combo or the unknown name:\n%s", text)
	}
	if strings.Contains(text, testDelver) {
		t.Errorf("the double-faced card should have been recognized:\n%s", text)
	}
}

// TestHandleFindDeckCombosWithoutScryfall checks that a failed Scryfall lookup leaves the names
// reported as unrecognized rather than failing the call.
func TestHandleFindDeckCombosWithoutScryfall(t *testing.T) {
	t.Parallel()
	fixture := &deckCheckFixture{collectionStatus: http.StatusInternalServerError}
	s := fixture.server(t)
	s.spellbook = spellbookServer(t, testAtraxa, testOracle)
	res, err := s.handleFindDeckCombos(t.Context(), toolRequest(map[string]any{
		paramCommander: testAtraxa, argDecklist: "1 Thassa's Oracle\n1 Delver of Secrets",
	}))
	if err != nil || res.IsError {
		t.Fatalf("unexpected failure: %v %s", err, resultText(t, res))
	}
	if text := resultText(t, res); !strings.Contains(text, "- "+testDelver+"\n") {
		t.Errorf("output does not report the unresolved name:\n%s", text)
	}
}

func TestHandleFindDeckCombosRejectsBadArguments(t *testing.T) {
	t.Parallel()
	deck := func(extra map[string]any) map[string]any {
		args := map[string]any{paramCommander: testAtraxa, argDecklist: testDecklistSolRing}
		maps.Copy(args, extra)
		return args
	}
	fixture := &deckCheckFixture{}
	s := fixture.server(t)
	s.spellbook = spellbookServer(t, testSolRing)
	for name, tt := range map[string]struct {
		args map[string]any
		want string
	}{
		"missing commander": {map[string]any{argDecklist: testDecklistSolRing}, paramCommander},
		"missing decklist":  {map[string]any{paramCommander: testAtraxa}, argDecklist},
		"blank commander":   {deck(map[string]any{paramCommander: " "}), "expected a card name"},
		"empty decklist":    {deck(map[string]any{argDecklist: "\n"}), "no card names"},
		"wrong partner":     {deck(map[string]any{paramPartner: 1.0}), paramPartner},
		"zero limit":        {deck(map[string]any{argLimit: 0.0}), argLimit},
		"unknown commander": {deck(nil), "commander not recognized by Commander Spellbook"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			res, err := s.handleFindDeckCombos(t.Context(), toolRequest(tt.args))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if text := resultText(t, res); !res.IsError || !strings.Contains(text, tt.want) {
				t.Errorf("result = %q (error %v), want an error containing %q", text, res.IsError, tt.want)
			}
		})
	}
}

func TestHandleEstimateBracket(t *testing.T) {
	t.Parallel()
	s := (&deckCheckFixture{}).server(t)
	s.spellbook = spellbookServer(t, testAtraxa, testSolRing)
	res, err := s.handleEstimateBracket(t.Context(), toolRequest(map[string]any{
		paramCommander: testAtraxa, argDecklist: "1 Sol Ring\n1 " + testUnknownCard,
	}))
	if err != nil || res.IsError {
		t.Fatalf("unexpected failure: %v %s", err, resultText(t, res))
	}
	text := resultText(t, res)
	for _, want := range []string{"checked here:** 1 (Exhibition)", "own tag:** Powerful", "**Cards rated:** 2", "- " + testUnknownCard} {
		if !strings.Contains(text, want) {
			t.Errorf("output missing %q:\n%s", want, text)
		}
	}

	for name, args := range map[string]map[string]any{
		"bad limit":         {paramCommander: testAtraxa, argDecklist: testDecklistSolRing, argLimit: -1.0},
		"unknown commander": {paramCommander: testUnknownCard, argDecklist: testDecklistSolRing},
	} {
		if res, err = s.handleEstimateBracket(t.Context(), toolRequest(args)); err != nil || !res.IsError {
			t.Errorf("%s: want an error result, got %v", name, err)
		}
	}
}

func TestCommanderToolsRefuseOtherFormats(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		handler func(*Server) server.ToolHandlerFunc
		want    string
	}{
		testToolFindDeckCombos: {
			func(s *Server) server.ToolHandlerFunc { return s.handleFindDeckCombos },
			"find_deck_combos looks for combos in Commander decks only",
		},
		testToolEstimateBracket: {
			func(s *Server) server.ToolHandlerFunc { return s.handleEstimateBracket },
			"brackets exist only in Commander",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := &Server{}
			sites := &deckSites{status: http.StatusOK, archidekt: pauperArchidektDeck()}
			sites.connect(t, s)
			res, err := tt.handler(s)(t.Context(), toolRequest(map[string]any{paramDeckURL: testArchidektURL}))
			if err != nil {
				t.Fatalf("handler error = %v", err)
			}
			text := resultText(t, res)
			if !res.IsError {
				t.Fatalf("want an error, got:\n%s", text)
			}
			assertContainsAll(t, text, tt.want,
				`"Burn" is a Pauper deck`, "validate_deck checks it by the Pauper rules")
		})
	}
}
