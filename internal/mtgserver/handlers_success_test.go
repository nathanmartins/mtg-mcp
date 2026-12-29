package mtgserver

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/nathanmartins/mtg-mcp/v4/archidekt"
	"github.com/nathanmartins/mtg-mcp/v4/edhrec"
	"github.com/nathanmartins/mtg-mcp/v4/formats"
	"github.com/nathanmartins/mtg-mcp/v4/moxfield"
)

// jsonServer starts a test server that replies to every request with the given value as JSON.
func jsonServer(t *testing.T, status int, body any) string {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		if status == http.StatusOK {
			encodeJSON(t, w, body)
		}
	}))
	t.Cleanup(ts.Close)
	return ts.URL
}

func TestHandleGetMoxfieldDeckSuccess(t *testing.T) {
	t.Parallel()
	deck := moxfield.Deck{
		PublicID: testDeckID,
		Name:     "Atraxa Superfriends",
		Format:   defaultFormat,
		Commanders: map[string]moxfield.CardEntry{
			"atraxa": {
				Quantity: 1,
				Card:     moxfield.CardInfo{Name: testAtraxa, TypeLine: "Legendary Creature"},
			},
		},
		Mainboard: map[string]moxfield.CardEntry{
			testSol: {Quantity: 1, Card: moxfield.CardInfo{Name: testSolRing, TypeLine: "Artifact"}},
		},
	}
	s := &Server{moxfield: &moxfield.Client{BaseURL: jsonServer(t, http.StatusOK, deck)}}

	res, err := s.handleGetMoxfieldDeck(t.Context(), toolRequest(map[string]any{argDeckID: testDeckID}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.IsError {
		t.Fatal("unexpected error result")
	}
	if !strings.Contains(resultText(t, res), "Atraxa Superfriends") {
		t.Errorf("expected deck name in output:\n%s", resultText(t, res))
	}
}

func TestHandleGetMoxfieldDeckFailure(t *testing.T) {
	t.Parallel()
	s := &Server{moxfield: &moxfield.Client{BaseURL: jsonServer(t, http.StatusInternalServerError, nil)}}
	res, _ := s.handleGetMoxfieldDeck(t.Context(), toolRequest(map[string]any{argDeckID: testDeckID}))
	if !res.IsError {
		t.Error("expected error result on fetch failure")
	}
}

func TestHandleGetMoxfieldUserDecksSuccess(t *testing.T) {
	t.Parallel()
	resp := moxfield.UserDecksResponse{
		PageNumber:   1,
		PageSize:     20,
		TotalResults: 1,
		TotalPages:   1,
		Data: []moxfield.DeckSummary{
			{
				PublicID:  "d1",
				Name:      "Deck One",
				Format:    defaultFormat,
				PublicURL: "https://moxfield.com/d1",
				ViewCount: 10,
				LikeCount: 2,
			},
		},
	}
	s := &Server{moxfield: &moxfield.Client{SearchURL: jsonServer(t, http.StatusOK, resp)}}

	// A page_size of 200 exercises the cap at 100.
	res, err := s.handleGetMoxfieldUserDecks(
		t.Context(),
		toolRequest(map[string]any{argUsername: testUsername, argPageSize: float64(200)}),
	)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	text := resultText(t, res)
	for _, want := range []string{"Decks by tester", "Deck One", "Deck ID: d1"} {
		if !strings.Contains(text, want) {
			t.Errorf("output missing %q\n%s", want, text)
		}
	}
}

// TestHandleGetMoxfieldUserDecksPages checks that a later page is requested, that its decks are numbered
// on from the pages before, and that the output names the next page only if there is one.
func TestHandleGetMoxfieldUserDecksPages(t *testing.T) {
	t.Parallel()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, err := strconv.Atoi(r.URL.Query().Get("pageNumber"))
		if err != nil {
			t.Errorf("pageNumber: %v", err)
		}
		encodeJSON(t, w, moxfield.UserDecksResponse{
			PageNumber: page, TotalResults: 41, TotalPages: 3,
			Data: []moxfield.DeckSummary{{Name: "Some Deck", Format: defaultFormat}},
		})
	}))
	t.Cleanup(ts.Close)
	s := &Server{moxfield: &moxfield.Client{SearchURL: ts.URL}}
	call := func(page float64) *mcp.CallToolResult {
		res, err := s.handleGetMoxfieldUserDecks(t.Context(), toolRequest(map[string]any{
			argUsername: testUsername, argPage: page,
		}))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	const nextPage = "More decks: call again with `page` "
	assertContainsAll(t, resultText(t, call(2)), "(Page 2 of 3)", "21. **Some Deck**", nextPage+"3")
	last := resultText(t, call(3))
	assertContainsAll(t, last, "(Page 3 of 3)", "41. **Some Deck**")
	if strings.Contains(last, nextPage) {
		t.Errorf("the last page names another one:\n%s", last)
	}
	if res := call(0); !res.IsError {
		t.Error("page 0 was accepted")
	}
}

func TestHandleGetMoxfieldUserDecksFailure(t *testing.T) {
	t.Parallel()
	s := &Server{moxfield: &moxfield.Client{SearchURL: jsonServer(t, http.StatusInternalServerError, nil)}}
	res, _ := s.handleGetMoxfieldUserDecks(t.Context(), toolRequest(map[string]any{argUsername: testUsername}))
	if !res.IsError {
		t.Error("expected error result on fetch failure")
	}
}

func TestHandleSearchMoxfieldDecks(t *testing.T) {
	t.Parallel()
	t.Run("with results and overrides", func(t *testing.T) {
		t.Parallel()
		resp := moxfield.SearchResponse{
			PageNumber:   3,
			TotalResults: 1,
			TotalPages:   3,
			Data: []moxfield.DeckSummary{
				{PublicID: "s1", Name: "Found Deck", Format: defaultFormat, PublicURL: "https://moxfield.com/s1"},
			},
		}
		// Capture the outgoing request: the MCP argument names must map onto the
		// Moxfield parameters, and every value below differs from the handler default.
		var gotQuery url.Values
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotQuery = r.URL.Query()
			encodeJSON(t, w, resp)
		}))
		t.Cleanup(ts.Close)

		// Verification fetches every candidate, so the deck read has to confirm the commander.
		deckServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := strings.TrimPrefix(r.URL.Path, "/decks/all/")
			encodeJSON(t, w, moxfieldCommanderDeck(id, testAtraxaShort))
		}))
		t.Cleanup(deckServer.Close)

		s := &Server{moxfield: &moxfield.Client{SearchURL: ts.URL, BaseURL: deckServer.URL}}
		res, err := s.handleSearchMoxfieldDecks(
			t.Context(),
			toolRequest(
				map[string]any{
					paramCommander:   testAtraxaShort,
					paramFormat:      formats.PauperCommander,
					argSort:          testSortViews,
					argSortDirection: sortDirectionAsc,
					argLimit:         float64(5),
					argPage:          float64(3),
				},
			),
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		// pageSize is the over-fetch (limit × moxfield.CandidateFactor) clamped to
		// moxfield.VerifyMaxChecks: 5 × 5 = 25 candidates, but verification can only read 20,
		// and asking for more would strand the surplus (page 2 resumes past them).
		want := map[string]string{
			"cardName":      testAtraxaShort,
			"fmt":           testPauperEdh,
			"sortType":      testSortViews,
			"sortDirection": "Ascending",
			"pageSize":      "20",
			"pageNumber":    "3",
		}
		for key, value := range want {
			if gotQuery.Get(key) != value {
				t.Errorf("%s = %q, want %q", key, gotQuery.Get(key), value)
			}
		}
		if !strings.Contains(resultText(t, res), "Found Deck") {
			t.Errorf("expected deck in output:\n%s", resultText(t, res))
		}
	})

	t.Run("default limit never asks for more candidates than verification can read", func(t *testing.T) {
		t.Parallel(
		// The default limit of 10 would over-fetch 50 candidates, but only the first 20 can
		// ever be verified and page 2 starts after candidate 50, so 21-50 would be lost.
		)

		var gotQuery url.Values
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotQuery = r.URL.Query()
			encodeJSON(t, w, moxfield.SearchResponse{PageNumber: 1, TotalPages: 0})
		}))
		t.Cleanup(ts.Close)

		s := &Server{moxfield: &moxfield.Client{SearchURL: ts.URL}}
		if _, err := s.handleSearchMoxfieldDecks(
			t.Context(), toolRequest(map[string]any{paramCommander: testAtraxaShort}),
		); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := gotQuery.Get("pageSize"); got != "20" {
			t.Errorf("pageSize = %q, want %q (the verification budget)", got, "20")
		}
		if got := gotQuery.Get("sortType"); got != searchSortDefault {
			t.Errorf("sortType = %q, want %q (the default shared with the Archidekt tool)",
				got, searchSortDefault)
		}
	})

	t.Run("no results", func(t *testing.T) {
		t.Parallel()
		resp := moxfield.SearchResponse{PageNumber: 1, TotalResults: 0, TotalPages: 0, Data: nil}
		s := &Server{moxfield: &moxfield.Client{SearchURL: jsonServer(t, http.StatusOK, resp)}}
		res, _ := s.handleSearchMoxfieldDecks(t.Context(), toolRequest(map[string]any{paramCommander: "Nobody"}))
		if !strings.Contains(resultText(t, res), "No decks with this commander were found") {
			t.Error("expected no-decks message")
		}
	})

	t.Run("failure", func(t *testing.T) {
		t.Parallel()
		s := &Server{moxfield: &moxfield.Client{SearchURL: jsonServer(t, http.StatusInternalServerError, nil)}}
		res, _ := s.handleSearchMoxfieldDecks(t.Context(), toolRequest(map[string]any{paramCommander: testAtraxaShort}))
		if !res.IsError {
			t.Error("expected error result")
		}
	})

	t.Run("invalid sort is rejected", func(t *testing.T) {
		t.Parallel(
		// The stub answers 200 on any path, so only local validation can make this an error.
		)

		s := &Server{moxfield: &moxfield.Client{SearchURL: jsonServer(t, http.StatusOK, moxfield.SearchResponse{})}}
		res, _ := s.handleSearchMoxfieldDecks(
			t.Context(),
			toolRequest(map[string]any{paramCommander: testAtraxaShort, argSort: "price"}),
		)
		if !res.IsError {
			t.Error("expected an error result for a sort Moxfield rejects")
		}
		if !strings.Contains(resultText(t, res), moxfield.SortValues()) {
			t.Errorf("error should list the accepted sorts:\n%s", resultText(t, res))
		}
	})

	t.Run("limit beyond the verification budget is rejected", func(t *testing.T) {
		t.Parallel(
		// Verification confirms at most moxfield.VerifyMaxChecks decks per call, so a
		// larger limit could never be honoured and must not be silently truncated.
		)

		s := &Server{moxfield: &moxfield.Client{SearchURL: jsonServer(t, http.StatusOK, moxfield.SearchResponse{})}}
		res, _ := s.handleSearchMoxfieldDecks(
			t.Context(),
			toolRequest(
				map[string]any{paramCommander: testAtraxaShort, argLimit: float64(moxfield.VerifyMaxChecks + 1)},
			),
		)
		if !res.IsError {
			t.Fatal("expected an error result for a limit beyond the verification budget")
		}
		want := fmt.Sprintf("invalid limit %d (accepted: 1-%d)", moxfield.VerifyMaxChecks+1, moxfield.VerifyMaxChecks)
		if !strings.Contains(resultText(t, res), want) {
			t.Errorf("error should read %q:\n%s", want, resultText(t, res))
		}
	})

	t.Run("limit at the verification budget is accepted", func(t *testing.T) {
		t.Parallel()
		var gotQuery url.Values
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotQuery = r.URL.Query()
			encodeJSON(t, w, moxfield.SearchResponse{PageNumber: 1, TotalPages: 1})
		}))
		t.Cleanup(ts.Close)

		s := &Server{moxfield: &moxfield.Client{SearchURL: ts.URL}}
		res, err := s.handleSearchMoxfieldDecks(
			t.Context(),
			toolRequest(map[string]any{paramCommander: testAtraxaShort, argLimit: float64(moxfield.VerifyMaxChecks)}),
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.IsError {
			t.Fatalf("limit %d is the documented maximum and must be accepted:\n%s",
				moxfield.VerifyMaxChecks, resultText(t, res))
		}
		if got := gotQuery.Get("pageSize"); got != strconv.Itoa(moxfield.VerifyMaxChecks) {
			t.Errorf("pageSize = %q, want %q", got, strconv.Itoa(moxfield.VerifyMaxChecks))
		}
	})

	t.Run("wrong-typed page is rejected", func(t *testing.T) {
		t.Parallel()
		s := &Server{moxfield: &moxfield.Client{SearchURL: unreachableURL}}
		res, _ := s.handleSearchMoxfieldDecks(
			t.Context(),
			toolRequest(map[string]any{paramCommander: testAtraxaShort, argPage: true}),
		)
		if !res.IsError || !strings.Contains(resultText(t, res), "expected a number") {
			t.Errorf("a boolean page must be rejected, got: %s", resultText(t, res))
		}
	})
}

func TestHandleSearchMoxfieldDecksDisclosesUnexaminedCandidates(t *testing.T) {
	t.Parallel(
	// limit 1 is satisfied by the first candidate, so the other two are never fetched.
	// Page 2 resumes after this whole candidate page, so they are not merely deferred:
	// nothing will ever look at them, and the output must admit it.
	)

	searchServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		encodeJSON(t, w, moxfield.SearchResponse{
			PageNumber: 1, TotalResults: 3, TotalPages: 1,
			Data: []moxfield.DeckSummary{
				{PublicID: "a", Name: "First Atraxa", Format: defaultFormat},
				{PublicID: "b", Name: "Second Atraxa", Format: defaultFormat},
				{PublicID: "c", Name: "Third Atraxa", Format: defaultFormat},
			},
		})
	}))
	defer searchServer.Close()

	deckServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/decks/all/")
		encodeJSON(t, w, moxfieldCommanderDeck(id, testAtraxa))
	}))
	defer deckServer.Close()

	s := &Server{moxfield: &moxfield.Client{SearchURL: searchServer.URL, BaseURL: deckServer.URL}}
	res, err := s.handleSearchMoxfieldDecks(
		t.Context(),
		toolRequest(map[string]any{paramCommander: testAtraxa, argLimit: float64(1)}),
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	text := resultText(t, res)
	if !strings.Contains(text, "**Not examined on this page:** 2 candidate(s)") {
		t.Errorf("output must report the candidates paging will skip\n%s", text)
	}
	// Getting every requested deck is a success; only a 429, an exhausted budget or an
	// unreadable deck makes a run incomplete.
	if strings.Contains(text, "Verification incomplete") {
		t.Errorf("reaching the match limit must not be flagged as incomplete\n%s", text)
	}
}

func TestHandleSearchMoxfieldDecksVerifiesCommander(t *testing.T) {
	t.Parallel()
	matching := moxfield.DeckSummary{PublicID: "yes1", Name: "Atraxa Superfriends", Format: defaultFormat}
	other := moxfield.DeckSummary{PublicID: "no1", Name: "Winota Blink", Format: defaultFormat}

	searchServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		encodeJSON(t, w, moxfield.SearchResponse{
			PageNumber: 1, PageSize: 50, TotalResults: 2, TotalPages: 1,
			Data: []moxfield.DeckSummary{matching, other},
		})
	}))
	defer searchServer.Close()

	deckServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/decks/all/")
		commander := "Winota, Joiner of Forces"
		if id == "yes1" {
			commander = testAtraxa
		}
		encodeJSON(t, w, moxfieldCommanderDeck(id, commander))
	}))
	defer deckServer.Close()

	s := &Server{moxfield: &moxfield.Client{SearchURL: searchServer.URL, BaseURL: deckServer.URL}}
	res, err := s.handleSearchMoxfieldDecks(
		t.Context(),
		toolRequest(map[string]any{paramCommander: testAtraxa, argLimit: float64(5)}),
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	text := resultText(t, res)
	if !strings.Contains(text, "Atraxa Superfriends") {
		t.Errorf("verified deck missing from output\n%s", text)
	}
	if strings.Contains(text, "Winota Blink") {
		t.Errorf("deck with a different commander must be filtered out\n%s", text)
	}
	if !strings.Contains(text, "Verified") {
		t.Errorf("output must state how many candidates were verified\n%s", text)
	}
}

func TestFormatMoxfieldCommanderSearchReportsUnfetchableCandidates(t *testing.T) {
	t.Parallel(
	// SortDirection holds Moxfield's wire value, which the handler produces; the output
	// must be rendered back in the asc/desc vocabulary the caller actually passed.
	)

	search := moxfieldSearch{format: formats.Commander(), commander: testAtraxa, params: moxfield.SearchParams{
		Format: defaultFormat, SortType: testSortViews, SortDirection: moxfield.DirectionDescending,
	}}
	results := &moxfield.SearchResponse{PageNumber: 1, TotalPages: 1, TotalResults: 3}

	t.Run("unreadable decks are named", func(t *testing.T) {
		t.Parallel()
		text := formatMoxfieldCommanderSearch(search, results, moxfield.CommanderSearch{
			Candidates: 3,
			Checked:    3,
			Failed:     2,
			Incomplete: true,
			Reason:     "2 candidate deck(s) could not be fetched",
		})
		if !strings.Contains(text, "**Verified as commander:** 0 of 3 checked, 2 could not be fetched") {
			t.Errorf("checked count must disclose the unreadable decks\n%s", text)
		}
		if !strings.Contains(text, "Verification incomplete") {
			t.Errorf("unreadable decks make the verification incomplete\n%s", text)
		}
	})

	t.Run("a clean verification says nothing about fetch failures", func(t *testing.T) {
		t.Parallel()
		text := formatMoxfieldCommanderSearch(search, results, moxfield.CommanderSearch{
			Candidates: 3,
			Checked:    3,
		})
		if !strings.Contains(text, "**Verified as commander:** 0 of 3 checked\n") {
			t.Errorf("clean verification must report the bare counts\n%s", text)
		}
		if strings.Contains(text, "could not be fetched") || strings.Contains(text, "incomplete") {
			t.Errorf("nothing failed, so nothing may be flagged\n%s", text)
		}
	})

	t.Run("the sort direction is echoed in the caller's vocabulary", func(t *testing.T) {
		t.Parallel()
		text := formatMoxfieldCommanderSearch(search, results,
			moxfield.CommanderSearch{Candidates: 3, Checked: 3})
		if !strings.Contains(text, "**Sort:** views (desc)") {
			t.Errorf("direction must read desc, not Moxfield's wire value\n%s", text)
		}

		ascending := search
		ascending.params.SortDirection = moxfield.DirectionAscending
		text = formatMoxfieldCommanderSearch(ascending, results,
			moxfield.CommanderSearch{Candidates: 3, Checked: 3})
		if !strings.Contains(text, "**Sort:** views (asc)") {
			t.Errorf("an ascending search must read asc\n%s", text)
		}
	})
}

func sampleArchidektDeck() archidekt.Deck {
	return archidekt.Deck{
		ID:         123,
		Name:       "Test Deck",
		DeckFormat: 3,
		Cards: []archidekt.CardEntry{
			{
				Quantity:   1,
				Categories: []string{"Commander"},
				Card: archidekt.Card{
					OracleCard: archidekt.OracleCard{Name: testAtraxa, Types: []string{"Creature"}},
				},
			},
			{
				Quantity:   1,
				Categories: []string{testLand},
				Card: archidekt.Card{
					OracleCard: archidekt.OracleCard{Name: "Command Tower", Types: []string{testLand}},
				},
			},
		},
	}
}

func TestHandleGetArchidektDeckSuccess(t *testing.T) {
	t.Parallel()
	url := jsonServer(t, http.StatusOK, sampleArchidektDeck())

	t.Run("full deck", func(t *testing.T) {
		t.Parallel()
		s := &Server{archidekt: &archidekt.Client{BaseURL: url}}
		res, err := s.handleGetArchidektDeck(t.Context(), toolRequest(map[string]any{argDeckID: "123"}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(resultText(t, res), "Test Deck") {
			t.Errorf("expected deck name in output:\n%s", resultText(t, res))
		}
	})

	t.Run("lands only", func(t *testing.T) {
		t.Parallel()
		s := &Server{archidekt: &archidekt.Client{BaseURL: url}}
		res, err := s.handleGetArchidektDeck(
			t.Context(),
			toolRequest(map[string]any{argDeckID: "123", "lands_only": true}),
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(resultText(t, res), "Command Tower") {
			t.Errorf("expected land in lands-only output:\n%s", resultText(t, res))
		}
	})
}

func TestHandleGetArchidektDeckFailure(t *testing.T) {
	t.Parallel()
	s := &Server{archidekt: &archidekt.Client{BaseURL: jsonServer(t, http.StatusInternalServerError, nil)}}
	res, _ := s.handleGetArchidektDeck(t.Context(), toolRequest(map[string]any{argDeckID: "123"}))
	if !res.IsError {
		t.Error("expected error result on fetch failure")
	}
}

func TestHandleGetArchidektUserDecks(t *testing.T) {
	t.Parallel()
	t.Run("with results and pagination", func(t *testing.T) {
		t.Parallel()
		resp := archidekt.UserDecksResponse{
			Count: 2,
			Next:  "https://archidekt.com/api/decks/v3/?page=2",
			Results: []archidekt.DeckSummary{
				{ID: 1, Name: "Deck A", DeckFormat: 3, ViewCount: 5, UpdatedAt: "2024-01-01"},
			},
		}
		s := &Server{archidekt: &archidekt.Client{BaseURL: jsonServer(t, http.StatusOK, resp)}}
		res, err := s.handleGetArchidektUserDecks(
			t.Context(),
			toolRequest(map[string]any{argUsername: testUsername, argPage: float64(1)}),
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		text := resultText(t, res)
		for _, want := range []string{"Archidekt Decks by tester", "Deck A", "use page 2 to continue"} {
			if !strings.Contains(text, want) {
				t.Errorf("output missing %q\n%s", want, text)
			}
		}
	})

	t.Run("no results", func(t *testing.T) {
		t.Parallel()
		resp := archidekt.UserDecksResponse{Count: 0, Next: "", Results: nil}
		s := &Server{archidekt: &archidekt.Client{BaseURL: jsonServer(t, http.StatusOK, resp)}}
		res, _ := s.handleGetArchidektUserDecks(t.Context(), toolRequest(map[string]any{argUsername: testUsername}))
		if !strings.Contains(resultText(t, res), "No public decks found") {
			t.Error("expected no-decks message")
		}
	})

	t.Run("failure", func(t *testing.T) {
		t.Parallel()
		s := &Server{archidekt: &archidekt.Client{BaseURL: jsonServer(t, http.StatusInternalServerError, nil)}}
		res, _ := s.handleGetArchidektUserDecks(t.Context(), toolRequest(map[string]any{argUsername: testUsername}))
		if !res.IsError {
			t.Error("expected error result")
		}
	})
}

func TestArchidektSearchBracketRange(t *testing.T) {
	t.Parallel()
	for bracket := 1; bracket <= 5; bracket++ {
		params, err := archidektSearchParamsFromRequest(testAtraxa, map[string]any{paramBracket: float64(bracket)})
		if err != nil || params.Bracket != bracket {
			t.Errorf("bracket %d: got %d, error %v", bracket, params.Bracket, err)
		}
	}
	for _, bracket := range []float64{-1, 6} {
		_, err := archidektSearchParamsFromRequest(testAtraxa, map[string]any{paramBracket: bracket})
		if err == nil || !strings.Contains(err.Error(), "accepted: 1-5") {
			t.Errorf("bracket %v: error = %v, want one naming the accepted range", bracket, err)
		}
	}
}

func TestHandleSearchArchidektDecks(t *testing.T) {
	t.Parallel()
	t.Run("success", func(t *testing.T) {
		t.Parallel()
		resp := archidekt.UserDecksResponse{
			Count: 1,
			Results: []archidekt.DeckSummary{
				{ID: 9, Name: "Atraxa Brew", DeckFormat: 3, ViewCount: 99, UpdatedAt: "2024-02-02"},
			},
		}
		s := &Server{archidekt: &archidekt.Client{BaseURL: jsonServer(t, http.StatusOK, resp)}}
		res, err := s.handleSearchArchidektDecks(
			t.Context(),
			toolRequest(
				map[string]any{
					paramCommander: testAtraxa,
					"bracket":      float64(4),
					argLimit:       float64(5),
					argPage:        float64(1),
					argSort:        "updated",
				},
			),
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(resultText(t, res), "Atraxa Brew") {
			t.Errorf("expected deck in output:\n%s", resultText(t, res))
		}
	})

	t.Run("colour filter is echoed as it was sent", func(t *testing.T) {
		t.Parallel()
		var gotQuery url.Values
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotQuery = r.URL.Query()
			encodeJSON(t, w, archidekt.UserDecksResponse{Count: 1, Results: []archidekt.DeckSummary{
				{ID: 7, Name: "Budget Atraxa", Owner: archidekt.Owner{Username: "player"}},
			}})
		}))
		t.Cleanup(ts.Close)

		s := &Server{archidekt: &archidekt.Client{BaseURL: ts.URL}}
		res, err := s.handleSearchArchidektDecks(
			t.Context(),
			toolRequest(map[string]any{paramCommander: testAtraxaShort, argColors: " wu"}),
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := gotQuery.Get("colors"); got != "W,U" {
			t.Errorf("colors = %q, want %q", got, "W,U")
		}
		if text := resultText(t, res); !strings.Contains(text, "colors WU") {
			t.Errorf("output must echo the normalised filter:\n%s", text)
		}
	})

	t.Run("failure", func(t *testing.T) {
		t.Parallel()
		s := &Server{archidekt: &archidekt.Client{BaseURL: jsonServer(t, http.StatusInternalServerError, nil)}}
		res, _ := s.handleSearchArchidektDecks(
			t.Context(),
			toolRequest(map[string]any{paramCommander: testAtraxaShort}),
		)
		if !res.IsError {
			t.Error("expected error result")
		}
	})

	t.Run("invalid sort is rejected", func(t *testing.T) {
		t.Parallel()
		s := &Server{archidekt: &archidekt.Client{BaseURL: unreachableURL}}
		res, _ := s.handleSearchArchidektDecks(
			t.Context(),
			toolRequest(map[string]any{paramCommander: testAtraxaShort, argSort: "trending"}),
		)
		if !res.IsError || !strings.Contains(resultText(t, res), "unsupported sort") {
			t.Errorf("expected an unsupported-sort error result, got IsError=%v: %s",
				res.IsError, resultText(t, res))
		}
	})

	t.Run("invalid colors are rejected", func(t *testing.T) {
		t.Parallel()
		s := &Server{archidekt: &archidekt.Client{BaseURL: unreachableURL}}
		res, _ := s.handleSearchArchidektDecks(
			t.Context(),
			toolRequest(map[string]any{paramCommander: testAtraxaShort, argColors: "WX"}),
		)
		if !res.IsError {
			t.Error("expected an error result for an invalid colors value")
		}
	})

	t.Run("wrong-typed limit is rejected", func(t *testing.T) {
		t.Parallel()
		s := &Server{archidekt: &archidekt.Client{BaseURL: unreachableURL}}
		res, _ := s.handleSearchArchidektDecks(
			t.Context(),
			toolRequest(map[string]any{paramCommander: testAtraxaShort, argLimit: "5"}),
		)
		if !res.IsError || !strings.Contains(resultText(t, res), "expected a number") {
			t.Errorf("a string limit must be rejected, got: %s", resultText(t, res))
		}
	})

	t.Run("empty sort is rejected", func(t *testing.T) {
		t.Parallel()
		s := &Server{archidekt: &archidekt.Client{BaseURL: unreachableURL}}
		res, _ := s.handleSearchArchidektDecks(
			t.Context(),
			toolRequest(map[string]any{paramCommander: testAtraxaShort, argSort: ""}),
		)
		if !res.IsError || !strings.Contains(resultText(t, res), "non-empty") {
			t.Errorf("an empty sort must be rejected, got: %s", resultText(t, res))
		}
	})

	t.Run("page beyond the reachable range is rejected", func(t *testing.T) {
		t.Parallel(
		// (page-1)*limit used to overflow int here, producing a negative window offset
		// and panicking on collected[offset:end] after a perfectly successful fetch.
		)

		s := &Server{
			archidekt: &archidekt.Client{BaseURL: jsonServer(t, http.StatusOK, archidekt.UserDecksResponse{
				Count:   5,
				Results: []archidekt.DeckSummary{{ID: 1, Name: "Deck"}},
			})},
		}
		res, err := s.handleSearchArchidektDecks(
			t.Context(),
			toolRequest(
				map[string]any{
					paramCommander: testAtraxaShort,
					argPage:        float64(200000000000000000),
					argLimit:       float64(60),
				},
			),
		)
		if err != nil {
			t.Fatalf("handler returned a transport error: %v", err)
		}
		if !res.IsError || !strings.Contains(resultText(t, res), "invalid page") {
			t.Errorf("an unreachable page must be rejected, got: %s", resultText(t, res))
		}
	})

	t.Run("fractional limit is rejected", func(t *testing.T) {
		t.Parallel()
		s := &Server{archidekt: &archidekt.Client{BaseURL: unreachableURL}}
		res, _ := s.handleSearchArchidektDecks(
			t.Context(),
			toolRequest(map[string]any{paramCommander: testAtraxaShort, argLimit: 7.9}),
		)
		if !res.IsError || !strings.Contains(resultText(t, res), "whole number") {
			t.Errorf("a fractional limit must be rejected, got: %s", resultText(t, res))
		}
	})
}

// TestHandleSearchArchidektDecksByFormat covers the valid combinations of format, commander, card and
// bracket.
func TestHandleSearchArchidektDecksByFormat(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		args map[string]any
		want string
	}{
		testCaseNoFormat:     {map[string]any{paramCommander: testAtraxa}, "3|" + testAtraxa + "||"},
		"commander":          {map[string]any{paramCommander: testAtraxa, paramFormat: defaultFormat}, "3|" + testAtraxa + "||"},
		"commander, bracket": {map[string]any{paramCommander: testAtraxa, paramBracket: 2.0}, "3|" + testAtraxa + "||2"},
		"commander, card": {
			map[string]any{paramCommander: testAtraxa, paramCard: testSolRing}, "3|" + testAtraxa + "|Sol Ring|",
		},
		"pauper": {map[string]any{paramFormat: testPauper, paramCard: testLightningBolt}, "6||Lightning Bolt|"},
		"pauper, blank commander": {
			map[string]any{paramFormat: testPauper, paramCard: testLightningBolt, paramCommander: ""}, "6||Lightning Bolt|",
		},
		testCasePauperCommander: {
			map[string]any{paramFormat: formats.PauperCommander, paramCommander: testTymna}, "17|Tymna the Weaver||",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var got string
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				query := r.URL.Query()
				got = strings.Join([]string{
					query.Get("deckFormat"), query.Get("commanderName"), query.Get("cardName"), query.Get("edhBracket"),
				}, "|")
				encodeJSON(t, w, archidekt.UserDecksResponse{})
			}))
			t.Cleanup(ts.Close)
			s := &Server{archidekt: &archidekt.Client{BaseURL: ts.URL}}
			res, err := s.handleSearchArchidektDecks(t.Context(), toolRequest(tt.args))
			if err != nil || res.IsError {
				t.Fatalf("unexpected failure: %v %s", err, resultText(t, res))
			}
			if got != tt.want {
				t.Errorf("format|commander|card|bracket = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHandleSearchArchidektDecksRejectsBadCombinations(t *testing.T) {
	t.Parallel()
	s := &Server{} // no client: reaching for it would panic
	for name, tt := range map[string]struct {
		args map[string]any
		want string
	}{
		"commander missing": {map[string]any{paramCard: testSolRing}, `required argument "commander" not found`},
		"commander missing, other format": {
			map[string]any{paramFormat: formats.PauperCommander, paramCard: testSolRing}, `required argument "commander" not found`,
		},
		"card missing": {map[string]any{paramFormat: testPauper}, "invalid card: Pauper decks have no commander"},
		"commander without one": {
			map[string]any{paramFormat: testPauper, paramCard: testSolRing, paramCommander: testAtraxa},
			"invalid commander: Pauper decks have no commander, use card instead",
		},
		"card has wrong type": {map[string]any{paramFormat: testPauper, paramCard: 1.0}, "invalid card"},
		"bracket in Pauper": {
			map[string]any{paramFormat: testPauper, paramCard: testSolRing, paramBracket: 2.0},
			"invalid bracket: only Commander decks have a bracket, Pauper decks do not",
		},
		"bracket in Pauper Commander": {
			map[string]any{paramFormat: formats.PauperCommander, paramCommander: testTymna, paramBracket: 2.0},
			"Pauper Commander decks do not",
		},
		"format not on Archidekt": {
			map[string]any{paramFormat: "oldschool", paramCard: testSolRing}, "unsupported format",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			res, err := s.handleSearchArchidektDecks(t.Context(), toolRequest(tt.args))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if text := resultText(t, res); !res.IsError || !strings.Contains(text, tt.want) {
				t.Errorf("result = %q (error %v), want an error containing %q", text, res.IsError, tt.want)
			}
		})
	}
}

func TestHandleGetEDHRECRecommendations(t *testing.T) {
	t.Parallel()
	t.Run("success", func(t *testing.T) {
		t.Parallel()
		resp := edhrec.Response{
			Container: edhrec.Container{
				JSONDict: edhrec.Data{
					Card: edhrec.CardInfo{
						Name: testAtraxa, ColorID: []string{"W", "U", "B", "G"}, NumDecks: 1000,
					},
					CardLists: []edhrec.CardList{
						{
							Header:    "High Synergy Cards",
							CardViews: []edhrec.CardView{{Name: testDoublingSeason, NumDecks: 500}},
						},
					},
				},
			},
		}
		s := &Server{edhrec: &edhrec.Client{BaseURL: jsonServer(t, http.StatusOK, resp)}}
		res, err := s.handleGetEDHRECRecommendations(
			t.Context(),
			toolRequest(map[string]any{paramCommander: testAtraxa, argLimit: float64(5)}),
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.HasSuffix(resultText(t, res), bracketNote()) {
			t.Errorf("the output does not end with the brackets:\n%s", resultText(t, res))
		}
		res, err = s.handleGetEDHRECRecommendations(
			t.Context(),
			toolRequest(map[string]any{paramCommander: testAtraxa, paramTheme: testThemeInfect}),
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if strings.Contains(resultText(t, res), bracketNote()) {
			t.Error("the brackets are repeated for a theme")
		}
		if !strings.Contains(resultText(t, res), testDoublingSeason) {
			t.Errorf("expected recommendation in output:\n%s", resultText(t, res))
		}
	})

	t.Run("failure", func(t *testing.T) {
		t.Parallel()
		s, _ := cardNameServer(t, unknownJSON)
		s.edhrec = &edhrec.Client{BaseURL: jsonServer(t, http.StatusNotFound, nil)}
		res, _ := s.handleGetEDHRECRecommendations(
			t.Context(),
			toolRequest(map[string]any{paramCommander: "Nobody"}),
		)
		if !res.IsError {
			t.Error("expected error result")
		}
	})
}

func TestHandleGetEDHRECCombos(t *testing.T) {
	t.Parallel()
	t.Run("success", func(t *testing.T) {
		t.Parallel()
		resp := edhrec.ComboResponse{
			Container: edhrec.ComboContainer{
				JSONDict: edhrec.ComboData{
					CardLists: []edhrec.ComboList{
						{
							Header:    "Basalt Monolith + Forsaken Monument",
							CardViews: []edhrec.CardView{{Name: "Basalt Monolith"}, {Name: "Forsaken Monument"}},
							Combo:     &edhrec.Combo{ComboID: "c1", Results: []string{"Infinite mana"}},
						},
					},
				},
			},
		}
		s := &Server{edhrec: &edhrec.Client{BaseURL: jsonServer(t, http.StatusOK, resp)}}
		res, err := s.handleGetEDHRECCombos(
			t.Context(),
			toolRequest(map[string]any{argColors: "colorless", argLimit: float64(5)}),
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(resultText(t, res), "Infinite mana") {
			t.Errorf("expected combo in output:\n%s", resultText(t, res))
		}
	})

	t.Run("failure", func(t *testing.T) {
		t.Parallel()
		s := &Server{edhrec: &edhrec.Client{BaseURL: jsonServer(t, http.StatusNotFound, nil)}}
		res, _ := s.handleGetEDHRECCombos(t.Context(), toolRequest(map[string]any{argColors: "zz"}))
		if !res.IsError {
			t.Error("expected error result")
		}
	})
}

func TestHandleGetEDHRECSetCards(t *testing.T) {
	t.Parallel()
	t.Run("success", func(t *testing.T) {
		t.Parallel()
		resp := edhrec.Response{
			Header: "Ravnica Allegiance",
			Container: edhrec.Container{
				JSONDict: edhrec.Data{
					CardLists: []edhrec.CardList{
						{
							Header:    "Commanders",
							CardViews: []edhrec.CardView{{Name: "Teysa Karlov", NumDecks: 21469}},
						},
					},
				},
			},
		}
		s := &Server{edhrec: &edhrec.Client{BaseURL: jsonServer(t, http.StatusOK, resp)}}
		res, err := s.handleGetEDHRECSetCards(t.Context(), toolRequest(map[string]any{paramSet: "rna"}))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(resultText(t, res), "Teysa Karlov") {
			t.Errorf("expected card name in output:\n%s", resultText(t, res))
		}
	})

	t.Run("failure", func(t *testing.T) {
		t.Parallel()
		s := &Server{edhrec: &edhrec.Client{BaseURL: jsonServer(t, http.StatusForbidden, nil)}}
		res, _ := s.handleGetEDHRECSetCards(t.Context(), toolRequest(map[string]any{paramSet: "notaset"}))
		if !res.IsError {
			t.Error("expected error result")
		}
		if !strings.Contains(resultText(t, res), "notaset") {
			t.Errorf("expected set code in error message:\n%s", resultText(t, res))
		}
	})
}

func TestHandleGetEDHRECRecommendationsPartner(t *testing.T) {
	t.Parallel()
	const (
		asked = "/commanders/tymna-the-weaver-thrasios-triton-hero"
		filed = "/commanders/thrasios-triton-hero-tymna-the-weaver"

		header = "Thrasios // Tymna (Commander)"
	)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case asked + ".json":
			encodeJSON(t, w, edhrec.Response{Redirect: filed})
		case filed + ".json":
			encodeJSON(t, w, edhrec.Response{
				Header:    header,
				Container: edhrec.Container{JSONDict: edhrec.Data{Card: edhrec.CardInfo{Name: testThrasios}}},
				TagCounts: []edhrec.TagCount{{Slug: testThemeInfect, Value: "Infect", Count: 4066}},
			})
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	t.Cleanup(ts.Close)
	s := &Server{edhrec: &edhrec.Client{BaseURL: ts.URL}}

	tests := map[string]struct {
		args      map[string]any
		want      string
		wantError bool
	}{
		"partner parameter": {
			args: map[string]any{paramCommander: testTymna, paramPartner: " " + testThrasios + " "},
			want: header,
		},
		"both names in commander": {
			args: map[string]any{paramCommander: testTymna + " " + testThrasios, paramPartner: ""},
			want: header,
		},
		"unknown theme still lists the themes of the pair": {
			args:      map[string]any{paramCommander: testTymna, paramPartner: testThrasios, paramTheme: "infekt"},
			want:      "infect (4066 decks)",
			wantError: true,
		},
		"wrong-typed partner": {
			args:      map[string]any{paramCommander: testTymna, paramPartner: 42},
			want:      "invalid partner",
			wantError: true,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			res, err := s.handleGetEDHRECRecommendations(t.Context(), toolRequest(tt.args))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if res.IsError != tt.wantError || !strings.Contains(resultText(t, res), tt.want) {
				t.Errorf("IsError = %v, want %v; text should contain %q, got:\n%s",
					res.IsError, tt.wantError, tt.want, resultText(t, res))
			}
		})
	}
}

func TestHandleGetEDHRECRecommendationsThemeHint(t *testing.T) {
	t.Parallel()
	t.Run("invalid theme suggests the real slug", func(t *testing.T) {
		t.Parallel()
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/commanders/atraxa-praetors-voice/infekt.json"):
				w.WriteHeader(http.StatusForbidden)
			case strings.HasSuffix(r.URL.Path, "/commanders/atraxa-praetors-voice.json"):
				w.WriteHeader(http.StatusOK)
				encodeJSON(t, w, edhrec.Response{
					Container: edhrec.Container{JSONDict: edhrec.Data{Card: edhrec.CardInfo{Name: testAtraxa}}},
					TagCounts: []edhrec.TagCount{{Slug: testThemeInfect, Value: "Infect", Count: 4066}},
				})
			default:
				w.WriteHeader(http.StatusForbidden)
			}
		}))
		defer ts.Close()

		s := &Server{edhrec: &edhrec.Client{BaseURL: ts.URL}}
		res, err := s.handleGetEDHRECRecommendations(
			t.Context(),
			toolRequest(map[string]any{paramCommander: testAtraxa, paramTheme: "infekt"}),
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !res.IsError {
			t.Fatal("expected error result")
		}
		text := resultText(t, res)
		if !strings.Contains(text, testThemeInfect) || !strings.Contains(text, "4066") {
			t.Errorf("expected theme hint naming infect (4066 decks), got:\n%s", text)
		}
	})

	t.Run("valid-looking theme that still fails does not misreport an outage", func(t *testing.T) {
		t.Parallel()
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}))
		defer ts.Close()

		s := &Server{edhrec: &edhrec.Client{BaseURL: ts.URL}}
		res, err := s.handleGetEDHRECRecommendations(
			t.Context(),
			toolRequest(map[string]any{paramCommander: testAtraxa, paramTheme: testThemeInfect}),
		)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !res.IsError {
			t.Fatal("expected error result")
		}
		if !strings.Contains(resultText(t, res), "Failed to fetch EDHREC recommendations") {
			t.Errorf("expected generic failure message, got:\n%s", resultText(t, res))
		}
	})
}

func TestHandleGetEDHRECRecommendationsBadPriceTier(t *testing.T) {
	t.Parallel()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("no HTTP request should be made for an invalid price tier")
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	s := &Server{edhrec: &edhrec.Client{BaseURL: ts.URL}}
	res, err := s.handleGetEDHRECRecommendations(
		t.Context(),
		toolRequest(map[string]any{paramCommander: testAtraxa, paramPriceTier: "middle"}),
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.IsError {
		t.Error("expected error result")
	}
}

// moxfieldCommanderDeck builds a Moxfield deck whose commander zone holds the given names.
func moxfieldCommanderDeck(publicID string, commanders ...string) moxfield.Deck {
	zone := make(map[string]moxfield.CardEntry, len(commanders))
	for _, name := range commanders {
		zone[name] = moxfield.CardEntry{Quantity: 1, Card: moxfield.CardInfo{Name: name}}
	}
	return moxfield.Deck{PublicID: publicID, Name: "deck-" + publicID, Format: defaultFormat, Commanders: zone}
}
