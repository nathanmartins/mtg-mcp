package deckanalysis

import (
	"strings"
	"testing"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/formats"
	"github.com/nathanmartins/mtg-mcp/v4/spellbook"
)

func pauperCommanderDeck(t *testing.T, commander string) *Analysis {
	t.Helper()
	format, err := formats.Find(formats.PauperCommander, formats.OnScryfall)
	if err != nil {
		t.Fatal(err)
	}
	return &Analysis{deck: Deck{Format: format, Commanders: []scryfall.Card{{Name: commander}}}}
}

// TestLegalInPauperCommander checks that a combo with an uncommon creature counts only with that creature as
// the commander.
func TestLegalInPauperCommander(t *testing.T) {
	t.Parallel()
	const uncommon = "Uncommon Creature"
	combo := &spellbook.DeckCombo{}
	combo.Uses = []spellbook.CardUse{
		{Card: spellbook.NamedRef{Name: anPonder}},
		{Card: spellbook.NamedRef{Name: uncommon}},
	}
	for name, tt := range map[string]struct {
		legalities spellbook.Legalities
		commander  string
		want       bool
	}{
		"all common":             {spellbook.Legalities{PauperCommanderMain: true}, "Other", true},
		"with the commander":     {spellbook.Legalities{PauperCommander: true}, uncommon, true},
		"with another commander": {spellbook.Legalities{PauperCommander: true}, "Other", false},
		"not legal":              {spellbook.Legalities{Commander: true}, uncommon, false},
	} {
		combo.Legalities = tt.legalities
		if got := pauperCommanderDeck(t, tt.commander).legalInPauperCommander(combo); got != tt.want {
			t.Errorf("%s: got %t, want %t", name, got, tt.want)
		}
	}
}

// TestPauperCommanderComboTips checks that combos of two cards are suggested: no bracket rules them out.
func TestPauperCommanderComboTips(t *testing.T) {
	t.Parallel()
	analysis := pauperCommanderDeck(t, "Commander")
	combo := spellbook.DeckCombo{Missing: anPiece,
		Uses: []spellbook.CardUse{{Quantity: 2}}}
	analysis.combos = &spellbook.DeckCombos{MissingOne: []spellbook.DeckCombo{combo}}
	tips := analysis.comboTips(analysis.newSuggester())
	if len(tips) != 1 || !strings.Contains(tips[0].text, "add "+anPiece) {
		t.Errorf("tips = %+v, want the combo", tips)
	}
}
