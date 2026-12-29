package mtgserver

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/nathanmartins/mtg-mcp/v4/internal/formats"
	"github.com/nathanmartins/mtg-mcp/v4/internal/moxfield"
)

const (
	testCaseNoFormat        = "no format"
	testCasePauperCommander = "pauper commander"
	testCaseUnknownFormat   = "unknown format"
	testMoxfieldPauper      = "Mono Red Madness"
	testMoxfieldNotCard     = "Counterspell"
	testPauperEdh           = "pauperEdh"
	testUnknownFormat       = "pdh"
)

// TestMoxfieldSearchFromRequest covers every format rule and argument combination: what reaches
// Moxfield as format and card name, and how many decks are asked for.
func TestMoxfieldSearchFromRequest(t *testing.T) {
	t.Parallel()
	bolt := map[string]any{paramFormat: testPauper, paramCard: testLightningBolt}
	for name, tt := range map[string]struct {
		args map[string]any
		// want is format|Moxfield format|card name sent|commander|card|limit.
		want string
	}{
		testCaseNoFormat:  {map[string]any{paramCommander: testAtraxa}, "commander|commander|" + testAtraxa + "|" + testAtraxa + "||10"},
		"commander, card": {map[string]any{paramCommander: testAtraxa, paramCard: testSolRing}, "commander|commander|" + testAtraxa + "|" + testAtraxa + "|Sol Ring|10"},
		"pauper, card":    {bolt, "pauper|pauper|Lightning Bolt||Lightning Bolt|10"},
		"pauper, blank commander": {
			map[string]any{paramFormat: testPauper, paramCard: testLightningBolt, paramCommander: " "},
			"pauper|pauper|Lightning Bolt||Lightning Bolt|10",
		},
		"modern, any case": {map[string]any{paramFormat: "Modern", paramCard: testSolRing}, "modern|modern|Sol Ring||Sol Ring|10"},
		testCasePauperCommander: {
			map[string]any{paramFormat: formats.PauperCommander, paramCommander: testTymna},
			"paupercommander|pauperEdh|Tymna the Weaver|Tymna the Weaver||10",
		},
		"brawl is Moxfield's historic brawl": {
			map[string]any{paramFormat: "brawl", paramCommander: testAtraxa}, "brawl|historicBrawl|" + testAtraxa + "|" + testAtraxa + "||10",
		},
		"standard brawl is Moxfield's brawl": {
			map[string]any{paramFormat: "standardbrawl", paramCommander: testAtraxa},
			"standardbrawl|brawl|" + testAtraxa + "|" + testAtraxa + "||10",
		},
		"card search, largest page": {
			map[string]any{paramFormat: testPauper, paramCard: testLightningBolt, argLimit: 100.0},
			"pauper|pauper|Lightning Bolt||Lightning Bolt|100",
		},
		"commander search, largest page": {
			map[string]any{paramCommander: testAtraxa, argLimit: 20.0}, "commander|commander|" + testAtraxa + "|" + testAtraxa + "||20",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			search, err := moxfieldSearchFromRequest(tt.args)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			got := strings.Join([]string{
				search.format.Name, search.params.Format, search.params.CardName, search.commander, search.card,
				strconv.Itoa(search.limit),
			}, "|")
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestMoxfieldSearchFromRequestRejects(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		args map[string]any
		want string
	}{
		"commander missing": {nil, "invalid commander: Commander decks are searched by commander"},
		"commander missing, other format": {
			map[string]any{paramFormat: formats.PauperCommander, paramCard: testSolRing},
			"invalid commander: Pauper Commander decks are searched by commander",
		},
		"commander has wrong type": {map[string]any{paramCommander: 1.0}, "invalid commander: expected a string"},
		"card missing":             {map[string]any{paramFormat: testPauper}, "invalid card: Pauper decks have no commander"},
		"commander without one": {
			map[string]any{paramFormat: testModern, paramCard: testSolRing, paramCommander: testAtraxa},
			"invalid commander: Modern decks have no commander, use card instead",
		},
		"card has wrong type": {map[string]any{paramFormat: testPauper, paramCard: 1.0}, "invalid card"},
		testCaseUnknownFormat: {
			map[string]any{paramFormat: testUnknownFormat, paramCard: testSolRing},
			`unsupported format "pdh" (accepted: standard, pioneer, modern, legacy, vintage, pauper, commander,`,
		},
		"Moxfield's own name": {
			map[string]any{paramFormat: testPauperEdh, paramCommander: testTymna},
			`Moxfield's "pauperEdh" is "paupercommander" here`,
		},
		"Moxfield's own name, any case": {
			map[string]any{paramFormat: "HISTORICBRAWL", paramCommander: testAtraxa}, `"HISTORICBRAWL" is "brawl" here`,
		},
		"empty format": {map[string]any{paramFormat: "", paramCommander: testAtraxa}, "invalid format"},
		"limit beyond verification": {
			map[string]any{paramCommander: testAtraxa, argLimit: 21.0}, "invalid limit 21 (accepted: 1-20)",
		},
		"limit beyond a page": {
			map[string]any{paramFormat: testPauper, paramCard: testSolRing, argLimit: 101.0},
			"invalid limit 101 (accepted: 1-100)",
		},
		"page zero": {map[string]any{paramFormat: testPauper, paramCard: testSolRing, argPage: 0.0}, "invalid page 0"},
		"sort":      {map[string]any{paramFormat: testPauper, paramCard: testSolRing, argSort: "price"}, "unsupported sort"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := moxfieldSearchFromRequest(tt.args); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want one containing %q", err, tt.want)
			}
		})
	}
}

// TestHandleSearchMoxfieldDecksByCard checks that a format without a commander makes one request:
// Moxfield's card filter is the answer, so no deck is fetched.
func TestHandleSearchMoxfieldDecksByCard(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		decks []moxfield.DeckSummary
		want  []string
	}{
		"decks": {
			[]moxfield.DeckSummary{{PublicID: "p1", Name: testMoxfieldPauper, Format: testPauper}},
			[]string{
				"# Moxfield Decks with Lightning Bolt", "**Format:** Pauper", "**Sort:** views (asc)",
				"**Decks containing the card:** 1 (page 2, 10000+ card-name matches", "main deck or sideboard",
				"## 1. " + testMoxfieldPauper, "- **Format:** pauper",
			},
		},
		"none": {nil, []string{"No Pauper decks with this card were found on this page."}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var gotQuery url.Values
			search := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotQuery = r.URL.Query()
				encodeJSON(
					t,
					w,
					moxfield.SearchResponse{PageNumber: 2, TotalResults: moxfield.TotalCap, Data: tt.decks},
				)
			}))
			t.Cleanup(search.Close)
			decks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("deck %s fetched, but a card search needs no verification", r.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}))
			t.Cleanup(decks.Close)

			s := &Server{moxfield: &moxfield.Client{SearchURL: search.URL, BaseURL: decks.URL}}
			res, err := s.handleSearchMoxfieldDecks(t.Context(), toolRequest(map[string]any{
				paramFormat: testPauper, paramCard: testLightningBolt,
				argPage: 2.0, argLimit: 30.0, argSortDirection: sortDirectionAsc,
			}))
			if err != nil || res.IsError {
				t.Fatalf("unexpected failure: %v %s", err, resultText(t, res))
			}
			for key, value := range map[string]string{
				"fmt": testPauper, "cardName": testLightningBolt, "pageSize": "30", "pageNumber": "2",
				"sortType": testSortViews, "sortDirection": moxfield.DirectionAscending,
			} {
				if gotQuery.Get(key) != value {
					t.Errorf("%s = %q, want %q", key, gotQuery.Get(key), value)
				}
			}
			text := resultText(t, res)
			for _, want := range tt.want {
				if !strings.Contains(text, want) {
					t.Errorf("output lacks %q:\n%s", want, text)
				}
			}
		})
	}
}

// TestHandleSearchMoxfieldDecksByCommanderAndCard checks that card narrows a commander search: the
// search still asks for the commander, and only decks that also hold the card are kept.
func TestHandleSearchMoxfieldDecksByCommanderAndCard(t *testing.T) {
	t.Parallel()
	var gotCard string
	search := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCard = r.URL.Query().Get("cardName")
		encodeJSON(
			t,
			w,
			moxfield.SearchResponse{PageNumber: 1, TotalResults: 2, TotalPages: 1, Data: []moxfield.DeckSummary{
				{PublicID: "with", Name: "Tymna with Bolt", Format: testPauperEdh},
				{PublicID: "without", Name: "Tymna with Counterspell", Format: testPauperEdh},
			}},
		)
	}))
	t.Cleanup(search.Close)
	decks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/decks/all/")
		deck := moxfieldCommanderDeck(id, testTymna)
		deck.Sideboard = moxfieldBoard(cards(testMoxfieldNotCard)...)
		if id == "with" {
			deck.Sideboard = moxfieldBoard(cards(testLightningBolt)...)
		}
		encodeJSON(t, w, deck)
	}))
	t.Cleanup(decks.Close)

	s := &Server{moxfield: &moxfield.Client{SearchURL: search.URL, BaseURL: decks.URL}}
	res, err := s.handleSearchMoxfieldDecks(t.Context(), toolRequest(map[string]any{
		paramFormat: formats.PauperCommander, paramCommander: testTymna, paramCard: testLightningBolt,
	}))
	if err != nil || res.IsError {
		t.Fatalf("unexpected failure: %v %s", err, resultText(t, res))
	}
	if gotCard != testTymna {
		t.Errorf("searched for card %q, want the commander %q", gotCard, testTymna)
	}
	text := resultText(t, res)
	for _, want := range []string{
		"# Moxfield Decks for Tymna the Weaver with Lightning Bolt", "**Format:** Pauper Commander",
		"**Verified as commander, with the card:** 1 of 2 checked", "Tymna with Bolt", "- **Format:** paupercommander",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("output lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Tymna with Counterspell") {
		t.Errorf("a deck without the card must be filtered out:\n%s", text)
	}
}
