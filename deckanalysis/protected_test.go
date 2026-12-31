package deckanalysis

import (
	"slices"
	"strings"
	"testing"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/spellbook"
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
		analysis := &Analysis{protected: tt.protected}
		excess := spellbook.Excess{Cards: []string{"A", "B // C", "D"}, Remove: tt.remove}
		if got := analysis.excessAction(excess); got != tt.want {
			t.Errorf("%s: %s\nwant %s", name, got, tt.want)
		}
	}
	unnamed := spellbook.Excess{Reason: "two-card combo: [combo 1-2](…)", Remove: 1}
	if got := (&Analysis{}).excessAction(unnamed); got != "Cut one of its cards" {
		t.Errorf("combo without known cards: %s", got)
	}
	if got := (&Analysis{}).excessAction(spellbook.Excess{Reason: "new rule"}); !strings.Contains(got, "does not say") {
		t.Errorf("rule without cards: %s", got)
	}
}

// TestNamesTypedWithoutAccents checks that a card counts as protected, and as part of the deck, under the
// name it was typed with.
func TestNamesTypedWithoutAccents(t *testing.T) {
	t.Parallel()
	const typed, printed = "Anduril, Flame of the West", "Andúril, Flame of the West"
	analysis := &Analysis{protected: []string{typed}, deck: Deck{Main: []string{typed}}}
	if !analysis.isProtected(printed) {
		t.Errorf("%q does not protect %q", typed, printed)
	}
	if !analysis.has(printed) {
		t.Errorf("a deck with %q lacks %q", typed, printed)
	}
	excess := spellbook.Excess{Cards: []string{printed, "Sol Ring"}, Remove: 1}
	if got := analysis.excessAction(excess); got != "Cut: Sol Ring" {
		t.Errorf("excessAction() = %q, want only the unprotected card", got)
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
	analysis := &Analysis{target: bracketClash, protected: []string{"T1", "T2"}}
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

func TestProtectedCardIsNotReplaceable(t *testing.T) {
	t.Parallel()
	analysis := &Analysis{protected: []string{anPonder}}
	if card := (scryfall.Card{Name: anPonder}); analysis.replaceable(card) {
		t.Error("a protected card is replaceable")
	}
}
