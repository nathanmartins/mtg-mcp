package mtgserver

import (
	"maps"
	"strings"
	"testing"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/internal/prices"
	"github.com/nathanmartins/mtg-mcp/v4/internal/spellbook"
)

// euroCard is a card that is legal in Commander, with its price on Cardmarket.
func euroCard(name, price string) scryfall.Card {
	return scryfall.Card{
		ID: name, Name: name, Prices: scryfall.Prices{EUR: price},
		Legalities: scryfall.Legalities{Commander: scryfall.LegalityLegal},
	}
}

// budgetAnalysis is a deck of €16.50: a commander at €8, cards at €5, €2 and €1, a card without a
// price, and basic lands for €0.50.
func budgetAnalysis(budget prices.Money) *deckAnalysis {
	forest := euroCard("Forest", "0.05")
	forest.TypeLine = "Basic Land — Forest"
	return &deckAnalysis{
		market: prices.Cardmarket, budget: budget, target: bracketClash,
		commanders: []scryfall.Card{euroCard("Leader", "8.00")},
		cards: []deckCard{
			{card: forest, copies: 10, land: true},
			{card: euroCard("One", "1.00"), copies: 1},
			{card: euroCard("Five", "5.00"), copies: 1},
			{card: euroCard("Two", "2.00"), copies: 1},
			{card: euroCard("Unknown", ""), copies: 1},
		},
	}
}

func TestBudget(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		budget prices.Money
		left   prices.Money
		stats  string
		tip    string
	}{
		"within":  {2000, 350, "the deck costs €16.50 of €20.00, commanders included: €3.50 left;", ""},
		"met":     {1650, 0, "€16.50 of €16.50, commanders included: €0.00 left;", ""},
		"by cent": {1649, 499, "⚠️ over by €0.01", "Without the first one, €4.99 are left for all new cards together."},
		"by more": {
			1000, 50, "⚠️ over by €6.50",
			"**Over budget by €6.50.** Consider cheaper cards for the most expensive ones: Five €5.00, Two €2.00, " +
				"One €1.00. Without the first 2, €0.50 are left for all new cards together.",
		},
		// The commander and the basic lands alone cost €8.50.
		"out of reach": {800, 0, "⚠️ over by €8.50", "Even without all of these the deck is over budget"},
	} {
		analysis := budgetAnalysis(tt.budget)
		if check := analysis.checkBudget(); check.left != tt.left {
			t.Errorf("%s: %d left, want %d", name, check.left, tt.left)
		}
		var stats strings.Builder
		analysis.writeBudget(&stats)
		assertContainsAll(t, stats.String(), tt.stats, "the price of 1 card (Unknown) is unknown and comes on top")
		tips := analysis.budgetTips()
		if tt.tip == "" {
			if len(tips) > 0 {
				t.Errorf("%s: tips = %v, want none", name, tips)
			}
			continue
		}
		if len(tips) != 1 {
			t.Fatalf("%s: %d tips, want 1", name, len(tips))
		}
		assertContainsAll(t, tips[0].text, tt.tip)
	}
}

// TestBudgetWithoutReplaceableCards checks the tip for a deck in which only the commander costs money.
func TestBudgetWithoutReplaceableCards(t *testing.T) {
	t.Parallel()
	analysis := budgetAnalysis(100)
	analysis.cards = analysis.cards[:1]
	tips := analysis.budgetTips()
	if len(tips) != 1 {
		t.Fatalf("%d tips, want 1", len(tips))
	}
	assertContainsAll(t, tips[0].text, "No card with a known price can be named to replace")
}

// TestSuggestionsShareTheBudget checks that the picks of several tips and the combos draw on the same
// money, that a card is paid once, and that a card without a price is not suggested.
func TestSuggestionsShareTheBudget(t *testing.T) {
	t.Parallel()
	analysis := budgetAnalysis(2000) // €3.50 left
	for _, card := range []scryfall.Card{
		euroCard("No Price", ""), euroCard("Dear", "3.51"), euroCard("First", "2.00"), euroCard("Second", "1.60"),
		euroCard("Third", "1.50"), euroCard("Fourth", "0.01"),
	} {
		analysis.popular = append(analysis.popular, popularCard{name: card.Name, inclusion: 0.5, card: &card})
	}
	missing := func(name string) spellbook.DeckCombo {
		return spellbook.DeckCombo{Uses: []spellbook.CardUse{{Quantity: 3}}, Missing: name}
	}
	analysis.combos = &spellbook.DeckCombos{MissingOne: []spellbook.DeckCombo{
		missing("Not Looked Up"), missing("Second"), missing("First"), missing("Third"),
	}}

	add := analysis.newSuggester()
	anyCard := func(scryfall.Card) bool { return true }
	if picked := analysis.formatPopular(add.pick(1, anyCard)); picked != "First (50%, €2.00)" {
		t.Errorf("picked %s, want First", picked)
	}
	combos := analysis.comboTips(add)
	if len(combos) != 1 {
		t.Fatalf("%d combo tips, want 1", len(combos))
	}
	assertContainsAll(t, combos[0].text, "add First at €2.00 for", "add Third at €1.50 for")
	for _, unwanted := range []string{"Not Looked Up", "Second"} {
		if strings.Contains(combos[0].text, unwanted) {
			t.Errorf("the combos name %s: %s", unwanted, combos[0].text)
		}
	}
	// Third is paid for, and nothing is left for Fourth.
	if picked := analysis.formatPopular(add.pick(5, anyCard)); picked != "Third (50%, €1.50)" {
		t.Errorf("picked %s, want Third only", picked)
	}
}

func TestHandleAnalyzeDeckBudget(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		setting prices.Market
		args    map[string]any
		want    []string
		notWant []string
	}{
		// $1.25 left: Pongify and Arcane Signet cost $0.50 each, Halimar Depths $0.30, Mystic Remora $10.
		"money left": {
			args: map[string]any{paramPriceMarket: string(prices.TCGplayer), paramBudget: 50.0},
			want: []string{
				"- **Budget, TCGplayer:** the deck costs $48.75 of $50.00, commanders included: $1.25 left; " +
					"the price of 2 cards (Evolving Wilds, Notacard) is unknown and comes on top",
				"All suggested cards together fit the money left",
			},
			notWant: []string{anRemora, "Over budget", "Third Piece"},
		},
		"over budget with the server setting": {
			setting: prices.TCGplayer,
			args:    map[string]any{paramBudget: 20.0, paramBracket: 2.0},
			want: []string{
				"⚠️ over by $28.75",
				"1. **Over budget by $28.75.** Consider cheaper cards for the most expensive ones: Rhystic Study $40.00, " +
					"Ponder $3.00,",
				"Without the first one, $11.25 are left for all new cards together.",
				"Mystic Remora (70%, $10.00)",
			},
		},
		"euros": {
			args: map[string]any{paramPriceMarket: "cardmarket", paramBudget: 40.0},
			want: []string{"the deck costs €36.80 of €40.00, commanders included: €3.20 left; the price of 8 cards ("},
			// None of the popular cards has a price in euros.
			notWant: []string{anSignet, anPongify, "$"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fixture := &analysisFixture{}
			s := fixture.server(t)
			WithPriceMarket(tt.setting)(s)
			args := map[string]any{paramCommander: anTalrand, argDecklist: analysisDecklist()}
			maps.Copy(args, tt.args)
			text, failed := analyzeText(t, s, args)
			if failed {
				t.Fatalf("error result: %s", text)
			}
			assertContainsAll(t, text, tt.want...)
			for _, unwanted := range tt.notWant {
				if strings.Contains(text, unwanted) {
					t.Errorf("output contains %q:\n%s", unwanted, text)
				}
			}
			if calls := fixture.collection.Load(); calls != 1 {
				t.Errorf("%d collection requests, want 1", calls)
			}
		})
	}
}

// TestHandleAnalyzeMainDeckBudget checks that the budget of a deck without a commander covers the
// sideboard, whose copies count with those of the main deck.
func TestHandleAnalyzeMainDeckBudget(t *testing.T) {
	t.Parallel()
	text, failed := analyzeText(t, (&analysisFixture{}).server(t), map[string]any{
		argDecklist: mainDeckList(), paramFormat: testPauper, paramSideboard: "1 Rhystic Study\n1 Counterspell",
		paramPriceMarket: string(prices.TCGplayer), paramBudget: 100.0,
	})
	if failed {
		t.Fatalf("error result: %s", text)
	}
	assertContainsAll(t, text,
		"the deck costs $280.55 of $100.00, sideboard included: ⚠️ over by $180.55\n",
		"## Tips on the budget and the mana base (most impact first)",
		"1. **Over budget by $180.55.** Consider cheaper cards for the most expensive ones: 5 Rhystic Study $200.00,",
		"Without the first one, $19.45 are left for all new cards together.",
	)
}

func TestBudgetArg(t *testing.T) {
	t.Parallel()
	got, err := budgetArg(map[string]any{paramBudget: 99.99}, prices.Cardmarket)
	if err != nil || got != 9999 {
		t.Errorf("budgetArg(99.99) = %d, %v", got, err)
	}
	if got, err = budgetArg(map[string]any{}, ""); err != nil || got != 0 {
		t.Errorf("budgetArg() = %d, %v; want none", got, err)
	}
	const wantPositive = "accepted: a positive amount"
	for name, tt := range map[string]struct {
		value  any
		market prices.Market
		want   string
	}{
		"zero":        {0.0, prices.Cardmarket, wantPositive},
		"negative":    {-5.0, prices.Cardmarket, wantPositive},
		"below cent":  {0.001, prices.Cardmarket, wantPositive},
		"too high":    {1e12, prices.Cardmarket, "up to 1000000"},
		"text":        {"100", prices.Cardmarket, "expected a number"},
		"no currency": {100.0, "", "pass price_market as well"},
	} {
		if _, err = budgetArg(map[string]any{paramBudget: tt.value}, tt.market); err == nil ||
			!strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error = %v, want one containing %q", name, err, tt.want)
		}
	}
}
