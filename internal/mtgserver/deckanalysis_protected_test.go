package mtgserver

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/internal/prices"
	"github.com/nathanmartins/mtg-mcp/v4/internal/spellbook"
)

func TestExcessAction(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		protected []string
		remove    int
		want      string
	}{
		"none protected":      {nil, 1, "Cut 1 of: A, B // C, D"},
		"all must go":         {nil, 3, "Cut: A, B // C, D"},
		"the others suffice":  {[]string{"b"}, 2, "Cut: A, D"},
		"one of the others":   {[]string{"B // C"}, 1, "Cut 1 of: A, D"},
		"a protected one too": {[]string{"B", "d"}, 2, "Cut 2 of: A, B // C (protected), D (protected). Protected cards that must go for it: 1"},
		"all protected": {[]string{"A", "B", "D"}, 3,
			"Cut: A (protected), B // C (protected), D (protected). Protected cards that must go for it: 3"},
	} {
		analysis := &deckAnalysis{protected: tt.protected}
		excess := spellbook.Excess{Cards: []string{"A", "B // C", "D"}, Remove: tt.remove}
		if got := analysis.excessAction(excess); got != tt.want {
			t.Errorf("%s: %s\nwant %s", name, got, tt.want)
		}
	}
}

// TestProtectedDoubleFacedCard checks that either form of a double-faced card's name protects it from
// the budget tip and the cut candidates.
func TestProtectedDoubleFacedCard(t *testing.T) {
	t.Parallel()
	const fullName = "Day // Night"
	for _, protected := range []string{fullName, "day"} {
		analysis := budgetAnalysis(1000)
		analysis.cards = append(analysis.cards, deckCard{card: euroCard(fullName, "20.00"), copies: 1})
		if first := analysis.checkBudget().replace[0].name; first != fullName {
			t.Errorf("unprotected: %s is the first card to replace, want %s", first, fullName)
		}
		analysis.protected = []string{protected}
		check := analysis.checkBudget()
		named := func(card pricedCard) bool { return card.name == fullName }
		if slices.ContainsFunc(check.replace, named) || check.enough != 0 || check.left != 0 {
			t.Errorf("%q does not protect the card from the budget tip: %+v", protected, check)
		}
	}
}

// TestProtectedTappedLands checks that the tips on lands name no protected ones.
func TestProtectedTappedLands(t *testing.T) {
	t.Parallel()
	analysis := &deckAnalysis{target: bracketClash, protected: []string{"T1", "T2"}}
	stats := &manaStats{tapped: []string{"T1", "T2", "T3", "T4", "T5"}}
	stats.library.Cards, stats.library.Lands = 99, 45
	var texts []string
	for _, tip := range analysis.landTips(stats, analysis.newSuggester()) {
		texts = append(texts, tip.text)
	}
	text := strings.Join(texts, "\n")
	assertContainsAll(t, text, "starting with lands that enter tapped: T3, T4, T5.",
		"**5 lands always enter tapped**", "T3, T4, T5 (and 2 protected)")
	if strings.Contains(text, "T1") {
		t.Errorf("the tips name a protected land: %s", text)
	}
	if swap := analysis.tappedToSwap([]string{"T1"}); swap != "" {
		t.Errorf("tappedToSwap() = %q, want none", swap)
	}
}

func TestHandleAnalyzeDeckProtected(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		args    map[string]any
		want    []string
		notWant []string
	}{
		"cut candidate as a line": {
			args: map[string]any{paramProtectedCards: "1 filler golem\nLightning Bolt\nTalrand, Sky Summoner\nNotacard"},
			want: []string{
				"**Protected, not suggested to cut:** filler golem; Talrand, Sky Summoner; Notacard\n",
				"⚠️ **Protected, but not in the deck:** Lightning Bolt\n",
			},
			notWant: []string{"Filler Golem (not on"},
		},
		"bracket and budget as JSON": {
			args: map[string]any{
				paramProtectedCards: `["Rhystic Study"]`, paramBracket: 2.0, paramPriceMarket: string(prices.TCGplayer), paramBudget: 47.0,
			},
			want: []string{
				"1 Game Changers, bracket 2 allows 0. Cut: Rhystic Study (protected). Protected cards that must go for it: 1.",
				"for the most expensive ones: Ponder $3.00, Sol Ring $2.00",
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			args := map[string]any{paramCommander: anTalrand, argDecklist: analysisDecklist()}
			maps.Copy(args, tt.args)
			text, failed := analyzeText(t, (&analysisFixture{}).server(t), args)
			if failed {
				t.Fatalf("error result: %s", text)
			}
			assertContainsAll(t, text, tt.want...)
			for _, unwanted := range tt.notWant {
				if strings.Contains(text, unwanted) {
					t.Errorf("output contains %q:\n%s", unwanted, text)
				}
			}
		})
	}
}

func TestHandleAnalyzeMainDeckProtected(t *testing.T) {
	t.Parallel()
	text, failed := analyzeText(t, (&analysisFixture{}).server(t), map[string]any{
		argDecklist: mainDeckList(), paramFormat: testPauper, paramSideboard: "1 " + anHalimar,
		paramProtectedCards: "Coral Atoll\nHalimar Depths\nEvolving Wilds",
	})
	if failed {
		t.Fatalf("error result: %s", text)
	}
	assertContainsAll(t, text, "**Protected, not suggested to cut:** Coral Atoll; Halimar Depths\n",
		"⚠️ **Protected, but not in the deck:** Evolving Wilds\n")
	if strings.Contains(text, "lands always enter tapped**") {
		t.Errorf("a tip asks to swap protected lands:\n%s", text)
	}
}

func TestProtectedArg(t *testing.T) {
	t.Parallel()
	got, err := protectedArg(map[string]any{paramProtectedCards: "Ponder\n\nponder\n Sol Ring "})
	if err != nil || !slices.Equal(got, []string{anPonder, testSolRing}) {
		t.Errorf("protectedArg() = %q, %v", got, err)
	}
	for _, value := range []any{1.0, []any{anPonder}, "5000 Ponder"} {
		if got, err = protectedArg(map[string]any{paramProtectedCards: value}); err == nil {
			t.Errorf("protectedArg(%v) = %q, want an error", value, got)
		}
	}
	analysis := &deckAnalysis{protected: []string{anPonder}}
	if card := (scryfall.Card{Name: anPonder}); analysis.replaceable(card) {
		t.Error("a protected card is replaceable")
	}
}
