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

	"github.com/nathanmartins/mtg-mcp/v4/brackets"
	"github.com/nathanmartins/mtg-mcp/v4/spellbook"
)

// Card, paths and response field of the Commander Spellbook fixtures.
const (
	testOracle       = "Thassa's Oracle"
	pathFindMyCombos = "/find-my-combos"
	pathVariants     = "/variants/"
	identityField    = "identity"
)

func TestHandleSearchCombos(t *testing.T) {
	t.Parallel()
	page := map[string]any{countField: 7, resultsField: []spellbook.Variant{{
		ID:      "742-1295",
		Uses:    []spellbook.CardUse{{Card: spellbook.NamedRef{Name: testOracle}, Quantity: 1}},
		Bracket: 4,
	}}}
	s := &Server{spellbook: &spellbook.Client{BaseURL: jsonServer(t, http.StatusOK, page)}}

	res, err := s.handleSearchCombos(t.Context(), toolRequest(map[string]any{
		spellbookCardsArg: `["Thassa's Oracle", "thassa's oracle"]`, spellbookColorsArg: "bu",
	}))
	if err != nil || res.IsError {
		t.Fatalf("unexpected failure: %v %s", err, resultText(t, res))
	}
	text := resultText(t, res)
	for _, want := range []string{
		"# Combos with Thassa's Oracle\n", "Showing 1 of 7", "identity:** BU", "Lowest bracket: 4 (High-Power)",
	} {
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

// estimateJSON answers like /estimate-bracket: the verdicts follow from the reasons.
func estimateJSON(reasons ...spellbook.BracketReason) spellbook.Estimate {
	estimate := spellbook.Estimate{Reasons: reasons}
	for bracket := brackets.Min; bracket <= brackets.Max; bracket++ {
		verdict := spellbook.VerdictAllowed
		for _, reason := range reasons {
			if slices.Contains(reason.NotAllowed, bracket) {
				verdict = spellbook.VerdictNotAllowed
				break
			}
			if slices.Contains(reason.JudgementCall, bracket) {
				verdict = spellbook.VerdictJudgementCall
			}
		}
		estimate.Verdicts = append(estimate.Verdicts, spellbook.BracketVerdict{Bracket: bracket, Verdict: verdict})
	}
	return estimate
}

// judgedCombo is a reason that leaves the combo of spellbookServer to a judgement call in brackets 1 to 3.
func judgedCombo() spellbook.BracketReason {
	return spellbook.BracketReason{
		Rule: "contextual_two_card_combo", JudgementCall: []int{1, 2, 3}, Variants: []string{"1-2"},
	}
}

// spellbookServer emulates the API for decks with one combo. The real API silently drops names it does
// not know, so a request with any name but the known ones fails the test.
func spellbookServer(t *testing.T, known []string, reasons ...spellbook.BracketReason) *spellbook.Client {
	t.Helper()
	combo := spellbook.Variant{
		ID: "1-2", Identity: "U",
		Uses: []spellbook.CardUse{{Card: spellbook.NamedRef{Name: testOracle}, Quantity: 1}},
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var deck spellbook.Deck
			if err := json.UnmarshalRead(r.Body, &deck); err != nil {
				t.Errorf("bad request body: %v", err)
			}
			for _, card := range slices.Concat(deck.Commanders, deck.Main) {
				if !slices.Contains(known, card.Card) {
					t.Errorf("%s was sent the unknown name %q", r.URL.Path, card.Card)
				}
			}
		}
		switch r.URL.Path {
		case "/estimate-bracket":
			encodeJSON(t, w, estimateJSON(reasons...))
		case pathVariants:
			encodeJSON(t, w, map[string]any{countField: 1, resultsField: []spellbook.Variant{combo}})
		case pathFindMyCombos:
			encodeJSON(t, w, map[string]any{countField: 1, resultsField: map[string]any{
				identityField: "WUBG",
				"included":    []spellbook.Variant{combo},
			}})
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	t.Cleanup(ts.Close)
	return &spellbook.Client{BaseURL: ts.URL}
}

// spellbookFixture knows Atraxa, Sol Ring and Thassa's Oracle, a Game Changer, on Scryfall.
func spellbookFixture() *deckCheckFixture {
	oracle := fixtureCard(testOracle, "Creature — Merfolk Wizard", "", []string{"U"}, testLegal)
	oracle.GameChanger = true
	return &deckCheckFixture{cards: map[string]*scryfallCardJSON{
		strings.ToLower(testAtraxa): fixtureCard(
			testAtraxa,
			"Legendary Creature — Phyrexian Angel",
			"",
			nil,
			testLegal,
		),
		strings.ToLower(testSolRing): fixtureCard(testSolRing, "Artifact", "", nil, testLegal),
		strings.ToLower(testOracle):  oracle,
	}}
}

// TestHandleFindDeckCombosResolvesDoubleFacedCards checks that a front-face name is sent
// under the full name Scryfall supplies, and that a truly unknown name is reported.
func TestHandleFindDeckCombosResolvesDoubleFacedCards(t *testing.T) {
	t.Parallel()
	delver := fixtureCard(testDelver+" // "+testInsectileAberration, "Creature", "", []string{"U"}, testLegal)
	delver.CardFaces = []scryfallFaceJSON{{Name: testDelver}, {Name: testInsectileAberration}}
	fixture := spellbookFixture()
	fixture.cards[strings.ToLower(testDelver)] = delver
	s := fixture.server(t)
	s.spellbook = spellbookServer(t, []string{testAtraxa, testOracle, delver.Name})

	res, err := s.handleFindDeckCombos(t.Context(), toolRequest(map[string]any{
		paramCommander: testAtraxa, argDecklist: "1 Thassa's Oracle\n1 Delver of Secrets\n1 " + testUnknownCard,
	}))
	if err != nil || res.IsError {
		t.Fatalf("unexpected failure: %v %s", err, resultText(t, res))
	}
	text := resultText(t, res)
	assertContainsAll(t, text, "Complete in this deck (1)", "- "+testUnknownCard+"\n", comboStepsNote())
	if strings.Contains(text, testDelver) {
		t.Errorf("the double-faced card should have been recognized:\n%s", text)
	}
}

// TestHandleFindDeckCombosWithoutScryfall checks that a failed Scryfall lookup fails the call: without it,
// a misspelled name would go unnoticed.
func TestHandleFindDeckCombosWithoutScryfall(t *testing.T) {
	t.Parallel()
	s := (&deckCheckFixture{collectionStatus: http.StatusInternalServerError}).server(t)
	s.spellbook = spellbookServer(t, nil)
	res, err := s.handleFindDeckCombos(t.Context(), toolRequest(map[string]any{
		paramCommander: testAtraxa, argDecklist: testDecklistSolRing,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if text := resultText(t, res); !res.IsError || !strings.Contains(text, "check the card names") {
		t.Errorf("result = %q (error %v), want an error about the card names", text, res.IsError)
	}
}

// TestHandleFindDeckCombosRequests checks that finding combos does not depend on the bracket estimate.
func TestHandleFindDeckCombosRequests(t *testing.T) {
	t.Parallel()
	var paths []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		encodeJSON(t, w, map[string]any{countField: 0, resultsField: map[string]any{identityField: "WUBG"}})
	}))
	t.Cleanup(ts.Close)
	s := spellbookFixture().server(t)
	s.spellbook = &spellbook.Client{BaseURL: ts.URL}
	res, err := s.handleFindDeckCombos(t.Context(), toolRequest(map[string]any{
		paramCommander: testAtraxa, argDecklist: testDecklistSolRing,
	}))
	if err != nil || res.IsError {
		t.Fatalf("unexpected failure: %v %s", err, resultText(t, res))
	}
	if want := []string{pathFindMyCombos, pathFindMyCombos}; !slices.Equal(paths, want) {
		t.Errorf("requests = %q, want %q", paths, want)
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
	s.spellbook = spellbookServer(t, nil)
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
		"unknown commander": {deck(nil), "commander not found on Scryfall"},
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
	s := spellbookFixture().server(t)
	s.spellbook = spellbookServer(t, []string{testAtraxa, testSolRing, testOracle}, judgedCombo())
	res, err := s.handleEstimateBracket(t.Context(), toolRequest(map[string]any{
		paramCommander: testAtraxa, argDecklist: "1 Sol Ring\n1 Thassa's Oracle\n1 " + testUnknownCard,
	}))
	if err != nil || res.IsError {
		t.Fatalf("unexpected failure: %v %s", err, resultText(t, res))
	}
	assertContainsAll(t, resultText(t, res),
		"bracket:** 1 (Exhibition), if your table agrees on 1 judgement call\n",
		"**Without judgement calls:** 4 (High-Power)", "**Cards sent:** 3", "- "+testUnknownCard,
		"- contextual two-card combo: [Thassa's Oracle](", "**Game Changers (1):** Thassa's Oracle")

	for name, args := range map[string]map[string]any{
		"bad limit":         {paramCommander: testAtraxa, argDecklist: testDecklistSolRing, argLimit: -1.0},
		"unknown commander": {paramCommander: testUnknownCard, argDecklist: testDecklistSolRing},
	} {
		if res, err = s.handleEstimateBracket(t.Context(), toolRequest(args)); err != nil || !res.IsError {
			t.Errorf("%s: want an error result, got %v", name, err)
		}
	}
}

// TestHandleEstimateBracketNamesShownCombos checks that the names of exactly the combos within limit are
// looked up, by their IDs.
func TestHandleEstimateBracketNamesShownCombos(t *testing.T) {
	t.Parallel()
	for limit, want := range map[float64]string{1: "sid:1-1", 2: "sid:1-1 or sid:2-2"} {
		var queries []string
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == pathVariants {
				queries = append(queries, r.URL.Query().Get("q"))
				encodeJSON(t, w, map[string]any{countField: 0, resultsField: []spellbook.Variant{}})
				return
			}
			encodeJSON(t, w, estimateJSON(spellbook.BracketReason{
				Rule: "two_card_combo", NotAllowed: []int{1, 2, 3}, Variants: []string{"1-1", "2-2", "3-3"},
			}))
		}))
		t.Cleanup(ts.Close)
		s := spellbookFixture().server(t)
		s.spellbook = &spellbook.Client{BaseURL: ts.URL}
		res, err := s.handleEstimateBracket(t.Context(), toolRequest(map[string]any{
			paramCommander: testAtraxa, argDecklist: testDecklistSolRing, argLimit: limit,
		}))
		if err != nil || res.IsError {
			t.Fatalf("unexpected failure: %v %s", err, resultText(t, res))
		}
		if !slices.Equal(queries, []string{want}) {
			t.Errorf("limit %v: queries = %q, want only %q", limit, queries, want)
		}
	}
}

// TestHandleEstimateBracketWithoutComboNames checks that the estimate survives a failed lookup of the
// combos, which are then linked by their IDs.
func TestHandleEstimateBracketWithoutComboNames(t *testing.T) {
	t.Parallel()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == pathVariants {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		encodeJSON(t, w, estimateJSON(judgedCombo()))
	}))
	t.Cleanup(ts.Close)
	s := spellbookFixture().server(t)
	s.spellbook = &spellbook.Client{BaseURL: ts.URL}
	res, err := s.handleEstimateBracket(t.Context(), toolRequest(map[string]any{
		paramCommander: testAtraxa, argDecklist: testDecklistSolRing,
	}))
	if err != nil || res.IsError {
		t.Fatalf("unexpected failure: %v %s", err, resultText(t, res))
	}
	assertContainsAll(
		t,
		resultText(t, res),
		"1 (Exhibition), if",
		"[combo 1-2](https://commanderspellbook.com/combo/1-2/)",
	)
}

// TestHandleEstimateBracketUnexpectedFormat checks that a response in another format is an error and not
// a deck of bracket 1.
func TestHandleEstimateBracketUnexpectedFormat(t *testing.T) {
	t.Parallel()
	s := spellbookFixture().server(t)
	s.spellbook = &spellbook.Client{BaseURL: jsonServer(t, http.StatusOK, map[string]any{"bracketTag": "R"})}
	res, err := s.handleEstimateBracket(t.Context(), toolRequest(map[string]any{
		paramCommander: testAtraxa, argDecklist: testDecklistSolRing,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if text := resultText(t, res); !res.IsError || !strings.Contains(text, "unexpected response format") {
		t.Errorf("result = %q (error %v), want an error about the format", text, res.IsError)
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
