package spellbook

import (
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func mustDeck(t *testing.T, commanders, main []string) Deck {
	t.Helper()
	deck, err := NewDeck(commanders, main)
	if err != nil {
		t.Fatalf("NewDeck() error = %v", err)
	}
	return deck
}

func TestNewDeck(t *testing.T) {
	t.Parallel()
	deck := mustDeck(t,
		[]string{testCommander, "", testPartner},
		[]string{testIsland, " island ", testOracle, "", "thrasios, triton hero"},
	)
	if want := []DeckCard{{testCommander, 1}, {testPartner, 1}}; !slices.Equal(deck.Commanders, want) {
		t.Errorf("Commanders = %v, want %v", deck.Commanders, want)
	}
	// The commander repeated in the main list must not count as a second copy.
	if want := []DeckCard{{testIsland, 2}, {testOracle, 1}}; !slices.Equal(deck.Main, want) {
		t.Errorf("Main = %v, want %v", deck.Main, want)
	}
}

func TestNewDeckRejectsTooManyCards(t *testing.T) {
	t.Parallel()
	names := make([]string, maxDeckCards+1)
	for i := range names {
		names[i] = "card " + strconv.Itoa(i)
	}
	if _, err := NewDeck([]string{testCommander}, names); !errors.Is(err, ErrDeckTooLarge) {
		t.Errorf("error = %v, want ErrDeckTooLarge", err)
	}
}

func TestUnrecognizedIgnoresCaseAndAccents(t *testing.T) {
	t.Parallel()
	estimate := Estimate{Cards: []ClassifiedCard{
		{
			Card: NamedRef{Name: "Lim-Dûl's Vault"},
		},
		{Card: NamedRef{Name: "Seasoned Pyromancér"}},
		{Card: NamedRef{Name: testCommander}},
	}}
	deck := mustDeck(
		t,
		[]string{"THRASIOS, Triton Hero"},
		[]string{"Lim-Dul’s Vault", "Seasoned Pyromancer", testUnknown},
	)
	if got := estimate.Unrecognized(deck); !slices.Equal(got, []string{testUnknown}) {
		t.Errorf("Unrecognized() = %q, want only Notacard", got)
	}
}

// deckCombo builds a Commander-legal combo of the given cards.
func deckCombo(id, identity string, popularity int, cards ...string) Variant {
	combo := Variant{
		ID: id, Identity: identity, Popularity: popularity, BracketTag: TagRuthless,
		Legalities: Legalities{Commander: true},
		Produces:   []FeatureCount{{Feature: NamedRef{Name: testWin}}},
	}
	for _, card := range cards {
		combo.Uses = append(combo.Uses, CardUse{Card: NamedRef{Name: card}, Quantity: 1})
	}
	return combo
}

// findServer emulates /find-my-combos: identity UG for the commanders alone, and pages of the
// deck's combos otherwise. Every page but the last links to the next one.
func findServer(t *testing.T, total int, page func(offset int) findResults) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/find-my-combos" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		var deck Deck
		if err := json.UnmarshalRead(r.Body, &deck); err != nil {
			t.Errorf("bad request body: %v", err)
		}
		if len(deck.Main) == 0 {
			encodeJSON(t, w, findPage{Results: findResults{Identity: "GU"}})
			return
		}
		offset, err := strconv.Atoi(r.URL.Query().Get("offset"))
		if err != nil {
			t.Errorf("bad offset: %v", err)
		}
		results := page(offset)
		response := findPage{Count: total, Results: results}
		if offset+results.size() < total {
			response.Next = "https://example.invalid/next"
		}
		encodeJSON(t, w, response)
	}))
	t.Cleanup(server.Close)
	return &Client{BaseURL: server.URL}
}

func TestFindDeckCombosGroupsAcrossPages(t *testing.T) {
	t.Parallel()
	illegal := deckCombo("illegal", "U", 99, testOracle, "Mana Crypt")
	illegal.Legalities.Commander = false
	pages := map[int]findResults{
		0: {
			// The API's identity covers the whole decklist, so it calls the black combo playable.
			Identity:       "GUB",
			Included:       []Variant{deckCombo("in", "UB", 5, testOracle, testConsultation)},
			AlmostIncluded: []Variant{deckCombo("low", "U", 1, testOracle, "Brainstorm"), illegal},
		},
		3: {
			AlmostIncluded: []Variant{
				deckCombo("black", "UB", 7, testOracle, "Tainted Pact"),
				deckCombo("high", "GU", 9, "Food Chain", testOracle),
			},
			AlmostOffColor: []Variant{deckCombo("red", "UR", 8, testOracle, "Final Fortune")},
			AlmostOther:    []Variant{deckCombo("other", "U", 1, testOracle)},
		},
	}
	client := findServer(t, 7, func(offset int) findResults { return pages[offset] })
	deck := mustDeck(t, []string{testCommander}, []string{testOracle, testConsultation})
	owned := []ClassifiedCard{
		{Card: NamedRef{Name: testOracle}, Quantity: 1}, {Card: NamedRef{Name: testConsultation}, Quantity: 1},
	}

	combos, err := client.FindDeckCombos(t.Context(), deck, owned)
	if err != nil {
		t.Fatalf("FindDeckCombos() error = %v", err)
	}
	describe := func(group []DeckCombo) string {
		parts := make([]string, len(group))
		for i := range group {
			parts[i] = group[i].ID + ":" + group[i].Missing
		}
		return strings.Join(parts, ",")
	}
	if got := describe(combos.Included); got != "in:" {
		t.Errorf("Included = %s", got)
	}
	if got := describe(combos.MissingOne); got != "high:Food Chain,low:Brainstorm" {
		t.Errorf("MissingOne = %s", got)
	}
	if got := describe(combos.MissingOneOffColor); got != "red:Final Fortune,black:Tainted Pact" {
		t.Errorf("MissingOneOffColor = %s", got)
	}
	if combos.IllegalSkipped != 1 || combos.OtherCommander != 1 || combos.Fetched != 7 || combos.Total != 7 {
		t.Errorf("counts = %+v", combos)
	}

	text := FormatDeckCombos(combos, deck, []string{testUnknown}, 1)
	for _, want := range []string{
		"# Combos in the Thrasios, Triton Hero deck", "identity:** GU", "- Notacard",
		"Complete in this deck (1)", "outside the commander's color identity",
		"within the color identity (2)", "Missing: **Food Chain**", "](https://commanderspellbook.com/combo/high/)**\n", "1 more not shown",
		"1 combos missing one card that are not legal", "1 combos that need a different commander",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("output missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Incomplete") || strings.Contains(text, "Mana Crypt") {
		t.Errorf("output claims to be incomplete or suggests a banned card:\n%s", text)
	}
}

func TestFindDeckCombosDisclosesTheRequestCap(t *testing.T) {
	t.Parallel()
	client := findServer(t, 1000, func(int) findResults {
		return findResults{AlmostIncluded: []Variant{deckCombo("x", "U", 1, testOracle)}}
	})
	deck := mustDeck(t, []string{testCommander}, []string{testIsland})
	combos, err := client.FindDeckCombos(t.Context(), deck, nil)
	if err != nil {
		t.Fatalf("FindDeckCombos() error = %v", err)
	}
	if combos.Fetched != maxFindPages || combos.Total != 1000 {
		t.Errorf("Fetched %d of %d, want %d of 1000", combos.Fetched, combos.Total, maxFindPages)
	}
	if text := FormatDeckCombos(combos, deck, nil, 5); !strings.Contains(text, "only 10 of 1000") {
		t.Errorf("output does not disclose the cap:\n%s", text)
	}
}

func TestFindDeckCombosReportsUpstreamFailure(t *testing.T) {
	t.Parallel()
	client := &Client{BaseURL: "http://127.0.0.1:1"}
	if _, err := client.FindDeckCombos(t.Context(), Deck{}, nil); err == nil {
		t.Error("FindDeckCombos() should fail when the API is unreachable")
	}
	if _, err := client.EstimateBracket(t.Context(), Deck{}); err == nil {
		t.Error("EstimateBracket() should fail when the API is unreachable")
	}
}

func TestMissingFrom(t *testing.T) {
	t.Parallel()
	combo := deckCombo("x", "U", 1, testOracle)
	combo.Uses[0].Quantity = 3
	if got := combo.missingFrom(map[string]int{testOracle: 1}); got != "2x "+testOracle {
		t.Errorf("missing copies = %q", got)
	}
	have := map[string]int{testOracle: 3}
	if got := combo.missingFrom(have); got != "unknown" {
		t.Errorf("nothing missing = %q", got)
	}
	combo.Requires = []TemplateUse{{Template: NamedRef{Name: "Mana sink"}}, {Template: NamedRef{Name: "Untapper"}}}
	if got := combo.missingFrom(have); got != "any card of this kind: Mana sink; or: Untapper" {
		t.Errorf("missing kind = %q", got)
	}
}

func TestIdentityWithin(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		identity, allowed string
		want              bool
	}{
		{"UB", "GWUB", true}, {"C", "U", true}, {"C", "C", true}, {"UR", "GU", false}, {"U", "C", false},
	} {
		if got := identityWithin(tt.identity, tt.allowed); got != tt.want {
			t.Errorf("identityWithin(%q, %q) = %v", tt.identity, tt.allowed, got)
		}
	}
}

func TestFindDeckCombosWithinSkipsTheIdentityRequest(t *testing.T) {
	t.Parallel()
	client := findServer(t, 1, func(int) findResults {
		return findResults{AlmostIncluded: []Variant{deckCombo("black", "UB", 1, testOracle, "Tainted Pact")}}
	})
	deck := mustDeck(t, []string{testCommander}, []string{testOracle})
	combos, err := client.FindDeckCombosWithin(t.Context(), deck, nil, "UB")
	if err != nil {
		t.Fatalf("FindDeckCombosWithin() error = %v", err)
	}
	if combos.Identity != "UB" || len(combos.MissingOne) != 1 || len(combos.MissingOneOffColor) != 0 {
		t.Errorf("combos = %+v, want the black combo within the given identity", combos)
	}
}
