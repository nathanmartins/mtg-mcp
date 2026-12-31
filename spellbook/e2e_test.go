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

// TestSpellbookDeckCombosE2E runs a deck through the live API: name recognition, the
// commanders' combined identity, and a fully included combo.
func TestSpellbookDeckCombosE2E(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	client := NewClient()
	deck := mustDeck(t,
		[]string{testCommander, testPartner},
		[]string{testOracle, testConsultation, "Lim-Dul's Vault", "Notacard Foo"},
	)

	estimate, err := client.EstimateBracket(ctx, deck)
	if err != nil {
		t.Fatalf("EstimateBracket() failed: %v", err)
	}
	if unknown := estimate.Unrecognized(deck); len(unknown) != 1 || unknown[0] != "Notacard Foo" {
		t.Errorf("Unrecognized() = %q, want only the invented card", unknown)
	}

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

// TestSpellbookEstimateE2E checks that pushesTo, which repeats the backend's combo rules, still
// agrees with the live estimate: with no card that raises the bracket, the strongest combo
// alone must decide the tag.
func TestSpellbookEstimateE2E(t *testing.T) {
	for name, main := range map[string][]string{
		"fast combo": {"Exquisite Blood", "Sanguine Bond", "Dramatic Reversal", "Isochron Scepter"},
		"no combo":   {"Grizzly Bears", testIsland},
	} {
		t.Run(name, func(t *testing.T) {
			estimate, err := NewClient().EstimateBracket(t.Context(), mustDeck(t, []string{testCommander}, main))
			if err != nil {
				t.Fatalf("EstimateBracket() failed: %v", err)
			}
			for _, card := range estimate.Cards {
				if card.Banned || card.GameChanger || card.MassLandDenial || card.ExtraTurn {
					t.Skipf("%s now raises the bracket by itself", card.Card.Name)
				}
			}
			strongest := TagExhibition
			for _, tag := range []BracketTag{TagCore, TagOddball, TagPowerful, TagSpicy, TagRuthless} {
				for i := range estimate.Combos {
					if estimate.Combos[i].pushesTo() == tag {
						strongest = tag
					}
				}
			}
			if strongest != estimate.BracketTag {
				t.Errorf("combos explain tag %s, the API says %s", strongest, estimate.BracketTag)
			}
		})
	}
}
