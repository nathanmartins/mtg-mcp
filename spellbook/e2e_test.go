//go:build e2e

package spellbook

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nathanmartins/mtg-mcp/v4/formats"
)

// TestSpellbookSearchCombosE2E checks the search query syntax against the real API: exact
// names, a double-faced card named by its front face, a quoted name, and an unknown name.
func TestSpellbookSearchCombosE2E(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	client := NewClient()

	result, err := client.SearchCombos(ctx, SearchParams{
		Cards: []string{testOracle, testConsultation}, Colors: "UB", Limit: 3,
	})
	if err != nil {
		t.Fatalf("SearchCombos() failed: %v", err)
	}
	if result.PartialNames || len(result.Combos) == 0 || result.Total < len(result.Combos) {
		t.Fatalf("unexpected result %+v", result)
	}
	combo := result.Combos[0]
	if combo.ID == "" || combo.Description == "" || combo.Popularity == 0 || len(combo.Produces) == 0 {
		t.Errorf("combo lacks expected fields: %+v", combo)
	}

	result, err = client.SearchCombos(ctx, SearchParams{Cards: []string{"Birgi, God of Storytelling"}, Limit: 1})
	if err != nil || result.PartialNames || result.Total == 0 {
		t.Errorf("front face name: result %+v, error %v; want exact matches", result, err)
	}

	result, err = client.SearchCombos(ctx, SearchParams{Cards: []string{`No "Such" Card\`}, Limit: 1})
	if err != nil || len(result.UnmatchedCards) != 1 {
		t.Errorf("unknown name: result %+v, error %v; want it reported as unmatched", result, err)
	}
}

// TestSpellbookBrowseCombosE2E checks the syntax of every filter except cards, and paging.
func TestSpellbookBrowseCombosE2E(t *testing.T) {
	pauper, err := formats.Find("pauper", formats.OnSpellbook)
	if err != nil {
		t.Fatal(err)
	}
	params := SearchParams{Result: "infinite mana", MaxCards: 2, Colors: "UG", Format: pauper, Limit: 1, Offset: 1}
	result, err := NewClient().SearchCombos(t.Context(), params)
	if err != nil {
		t.Fatalf("SearchCombos() failed: %v", err)
	}
	if result.Total < 2 || len(result.Combos) != 1 {
		t.Fatalf("got %d of %d combos, want the second of at least two", len(result.Combos), result.Total)
	}
	combo := result.Combos[0]
	if cards := len(combo.Uses) + len(combo.Requires); cards > 2 || strings.Trim(combo.Identity, "UG") != "" ||
		!strings.Contains(strings.ToLower(combo.Results()), "mana") {
		t.Errorf("combo breaks a filter: %d cards, identity %s, result %s", cards, combo.Identity, combo.Results())
	}
}

// TestSpellbookBracketsE2E fails when the API stops sending the brackets of combos.
func TestSpellbookBracketsE2E(t *testing.T) {
	result, err := NewClient().SearchCombos(t.Context(), SearchParams{Cards: []string{testSolRing}, Limit: 20})
	if err != nil {
		t.Fatalf("SearchCombos() failed: %v", err)
	}
	for _, combo := range result.Combos { // the search returns only Commander-legal combos
		if combo.Bracket < bracketExhibition || combo.Bracket > bracketUnlimited {
			t.Errorf("combo %s has bracket %d, want 1 to 5", combo.ID, combo.Bracket)
		}
	}
}

// TestSpellbookDeckCombosE2E runs a deck through the live API: the commanders' combined identity, and a
// fully included combo.
func TestSpellbookDeckCombosE2E(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	client := NewClient()
	deck := mustDeck(t,
		[]string{testCommander, testPartner},
		[]string{testOracle, testConsultation, "Lim-Dûl's Vault", "Notacard Foo"},
	)

	combos, err := client.FindDeckCombos(ctx, deck)
	if err != nil {
		t.Fatalf("FindDeckCombos() failed: %v", err)
	}
	if len(combos.Identity) != 4 || strings.Contains(combos.Identity, "R") {
		t.Errorf("Identity = %q, want WUBG in any order", combos.Identity)
	}
	if len(combos.Included) == 0 || len(combos.MissingOne) == 0 || combos.Fetched != combos.Total {
		t.Errorf("unexpected groups: %d included, %d missing one, %d of %d fetched",
			len(combos.Included), len(combos.MissingOne), combos.Fetched, combos.Total)
	}
	for _, combo := range combos.MissingOne {
		if combo.Missing == "" || combo.Missing == "unknown" {
			t.Errorf("combo %s does not name the missing card", combo.ID)
		}
	}
}

// TestSpellbookEstimateE2E checks the response format of the live API. EstimateBracket itself compares the
// verdicts with the reasons, so a few decks whose bracket rests on official limits are enough.
func TestSpellbookEstimateE2E(t *testing.T) {
	for name, tt := range map[string]struct {
		main []string
		want int
	}{
		"nothing against it": {[]string{"Grizzly Bears", testIsland}, bracketExhibition},
		"fast mana":          {[]string{"Mana Vault"}, bracketHighPower},
		"land denial":        {[]string{"Armageddon"}, bracketUnlimited},
	} {
		t.Run(name, func(t *testing.T) {
			estimate, err := NewClient().EstimateBracket(t.Context(), mustDeck(t, []string{testCommander}, tt.main))
			if err != nil {
				t.Fatalf("EstimateBracket() failed: %v", err)
			}
			if got := estimate.LowestBracket(); got != tt.want {
				t.Errorf("LowestBracket() = %d, want %d; reasons: %+v", got, tt.want, estimate.Reasons)
			}
			if estimate.Bracket != tt.want {
				t.Errorf("the API's own bracket is %d, want %d", estimate.Bracket, tt.want)
			}
		})
	}
}

// TestSpellbookCombosByIDE2E checks the ID search with the most IDs one request may hold.
func TestSpellbookCombosByIDE2E(t *testing.T) {
	client := NewClient()
	result, err := client.SearchCombos(t.Context(), SearchParams{Cards: []string{testSolRing}, Limit: maxQueryIDs})
	if err != nil {
		t.Fatalf("SearchCombos() failed: %v", err)
	}
	ids := make([]string, len(result.Combos))
	for i := range result.Combos {
		ids[i] = result.Combos[i].ID
	}
	combos, err := client.CombosByID(t.Context(), ids)
	if err != nil || len(combos) != maxQueryIDs {
		t.Errorf("CombosByID() found %d of %d combos, error %v", len(combos), maxQueryIDs, err)
	}
}
