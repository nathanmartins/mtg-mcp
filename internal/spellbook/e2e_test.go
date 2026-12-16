//go:build e2e

package spellbook

import (
	"context"
	"strings"
	"testing"
	"time"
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

// TestSpellbookBracketLabelsE2E fails when the API starts using a tag Label does not know.
func TestSpellbookBracketLabelsE2E(t *testing.T) {
	result, err := NewClient().SearchCombos(t.Context(), SearchParams{Cards: []string{"Sol Ring"}, Limit: 20})
	if err != nil {
		t.Fatalf("SearchCombos() failed: %v", err)
	}
	for _, combo := range result.Combos {
		if strings.Contains(combo.BracketTag.Label(), "unknown") {
			t.Errorf("combo %s has unknown bracket tag %q", combo.ID, combo.BracketTag)
		}
	}
}
