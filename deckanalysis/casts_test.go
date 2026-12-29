package deckanalysis

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/prices"
)

const (
	testBasicLand = "Basic Land"
	testTriCost   = "{W}{U}{B}"
)

// landsMaking returns copies of a land that makes the colors, given by their letters.
func landsMaking(copies int, colors string) deckCard {
	land := scryfall.Card{Name: "Land " + colors, TypeLine: testBasicLand}
	for _, color := range colors {
		land.ProducedMana = append(land.ProducedMana, scryfall.Color(string(color)))
	}
	return deckCard{card: land, copies: copies, land: true}
}

func spell(name, cost string, value float64) scryfall.Card {
	return scryfall.Card{Name: name, TypeLine: "Sorcery", ManaCost: cost, CMC: value}
}

// castDeck returns a deck of 99 cards with 37 lands in white, blue and black, few of them black.
func castDeck(cards ...scryfall.Card) *Analysis {
	return filledDeck([]deckCard{
		landsMaking(14, "W"), landsMaking(8, "U"), landsMaking(4, "B"), landsMaking(5, "WU"), landsMaking(2, "UB"),
		landsMaking(2, "WB"), landsMaking(2, "WUB"),
	}, cards...)
}

// filledDeck adds the cards and as much filler as 99 cards need to the lands.
func filledDeck(lands []deckCard, cards ...scryfall.Card) *Analysis {
	analysis := &Analysis{
		identity: []scryfall.Color{scryfall.ColorWhite, scryfall.ColorBlue, scryfall.ColorBlack},
		target:   3, turn: DefaultTurn, cards: lands,
	}
	for _, card := range cards {
		analysis.cards = append(analysis.cards, deckCard{card: card, copies: 1})
	}
	analysis.cards = append(analysis.cards,
		deckCard{card: spell("Filler", "{2}", 2), copies: 99 - copies(analysis.cards)})
	return analysis
}

func TestCastPips(t *testing.T) {
	t.Parallel()
	for cost, want := range map[string]string{
		"{2}{U}{U}":            "{U}{U}",
		"{X}{W/U}{W}":          "{W/U}{W}",
		"{C}{C/G}{1}":          "{C}{G/C}",
		"{B/P}{2/W}{G/U/P}{S}": "",
		"":                     "",
	} {
		if got := (cardCast{pips: castPips(scryfall.Card{ManaCost: cost})}).cost(); got != want {
			t.Errorf("castPips(%q) = %q, want %q", cost, got, want)
		}
	}
	faces := scryfall.Card{CardFaces: []scryfall.CardFace{{ManaCost: "{C}"}, {ManaCost: "{G}"}}}
	if got := (cardCast{pips: castPips(faces)}).cost(); got != "{C}" {
		t.Errorf("a double-faced card counts its front face only, got %s", got)
	}
}

// TestHardCastsJointColors checks that a card is rated by all its colors together, and that the color
// that holds it back the most is found.
func TestHardCastsJointColors(t *testing.T) {
	t.Parallel()
	stats := castDeck(
		spell("Three Colors", testTriCost, 3), spell("White", "{2}{W}", 3), spell("Hybrid", "{1}{W/U}{W/U}", 3),
		spell("Colorless", "{1}{C}", 2),
	).manaStats()
	if len(stats.hardCasts) != 2 {
		t.Fatalf("hard casts = %+v, want the colorless and the three-colored card", stats.hardCasts)
	}
	colorless, three := stats.hardCasts[0], stats.hardCasts[1]
	if colorless.name != "Colorless" || colorless.chance != 0 ||
		!slices.Equal(colorless.colors, []scryfall.Color{colorlessMana}) {
		t.Errorf("without a land that makes {C}: %+v", colorless)
	}
	if math.Abs(three.chance-0.442) > 0.001 || math.Abs(three.landChance-0.735) > 0.001 ||
		!slices.Equal(three.colors, []scryfall.Color{scryfall.ColorBlack}) {
		t.Errorf("three colors: %+v, want 44.2%% of 73.5%%, held back by black", three)
	}
}

// TestCastsWithTappedLands checks that a land that always enters tapped cannot pay on the turn it is played.
func TestCastsWithTappedLands(t *testing.T) {
	t.Parallel()
	tapped := landsMaking(10, "U")
	tapped.card.Name, tapped.card.OracleText = "Tapped", "This land enters tapped."
	commander := spell("Commander", "{U}", 1)
	stats := func(lands ...deckCard) manaStats {
		deck := filledDeck(lands)
		deck.commanders = []scryfall.Card{commander}
		return deck.manaStats()
	}
	fast, slow := stats(landsMaking(37, "U")), stats(landsMaking(27, "U"), tapped)
	// With 27 untapped lands, a card for {U} is castable on turn 1 if one of them is among eight cards.
	want := slow.library
	want.Lands = 27
	if got := slow.commanderCasts[0]; math.Abs(got.chance-want.LandsOnCurve(1)) > 1e-9 || got.chance != got.landChance {
		t.Errorf("commander with tapped lands: %+v, want %.4f and no blame for the color", got, want.LandsOnCurve(1))
	}
	if fast.tappedCost != 0 || fast.tappedNote() != "" {
		t.Errorf("without tapped lands: cost %v, note %q", fast.tappedCost, fast.tappedNote())
	}
	if slow.tappedCost <= 0 || !strings.Contains(slow.tappedNote(), "because of the lands that always enter tapped") {
		t.Errorf("with tapped lands: cost %v, note %q", slow.tappedCost, slow.tappedNote())
	}
}

// evenLands returns 37 lands that make white, blue and black about equally.
func evenLands() []deckCard {
	return []deckCard{
		landsMaking(9, "W"), landsMaking(8, "U"), landsMaking(8, "B"), landsMaking(3, "WU"), landsMaking(3, "UB"),
		landsMaking(3, "WB"), landsMaking(3, "WUB"),
	}
}

// TestColorTips checks which lands the tips recommend: sources of the one color that holds cards back,
// or lands of several colors if none stands out, both within the budget.
func TestColorTips(t *testing.T) {
	t.Parallel()
	land := func(name, colors, usd string) popularCard {
		card := landsMaking(1, colors).card
		card.ID, card.Name, card.Prices.USD = name, name, usd
		card.Legalities.Commander = scryfall.LegalityLegal
		return popularCard{name: name, inclusion: 0.5, card: &card}
	}
	popular := []popularCard{
		land("Dear Triome", "WUB", "50.00"), land("Black Land", "B", "1.00"), land("White Land", "W", "1.00"),
		land("Fair Triome", "WUB", "2.00"),
	}
	three := spell("Three Colors", testTriCost, 3)
	for name, tt := range map[string]struct {
		deck    *Analysis
		budget  prices.Money
		want    []string
		notWant []string
	}{
		"one color stands out": {
			// The other cards keep the share of black pips as low as that of black sources.
			deck: castDeck(three, spell("White", "{2}{W}", 3), spell("Blue", "{2}{U}", 3)),
			want: []string{
				"**Hard to cast for {B}:** 10 of 37 lands make {B}, which holds these cards back the most. " +
					"Chance to cast on curve: Three Colors 44% (needs {W}{U}{B}).",
				"Add sources such as Dear Triome (50%), Black Land (50%), Fair Triome (50%), or change basics.",
			},
			notWant: []string{"several colors", "White Land"},
		},
		"no color stands out": {
			deck: filledDeck(evenLands(), three),
			want: []string{
				"**Hard to cast for several colors at once:** no single color holds these cards back. " +
					"Chance to cast on curve: Three Colors 54% (needs {W}{U}{B}).",
				"in place of basics, such as Dear Triome (50%), Fair Triome (50%).",
			},
			notWant: []string{"Hard to cast for {", "White Land", "Black Land"},
		},
		"within the budget": {
			deck:    filledDeck(evenLands(), three),
			budget:  prices.NewMoney(10),
			want:    []string{"in place of basics, such as Fair Triome (50%, $2.00)."},
			notWant: []string{"Dear Triome"},
		},
	} {
		tt.deck.popular, tt.deck.budget, tt.deck.market = popular, tt.budget, prices.TCGplayer
		stats := tt.deck.manaStats()
		var texts []string
		for _, tip := range tt.deck.colorTips(&stats, tt.deck.newSuggester()) {
			texts = append(texts, tip.text)
		}
		text := strings.Join(texts, "\n")
		assertContainsAll(t, text, tt.want...)
		for _, unwanted := range tt.notWant {
			if strings.Contains(text, unwanted) {
				t.Errorf("%s: tips contain %q:\n%s", name, unwanted, text)
			}
		}
	}
}

// TestCommanderCasts checks which commanders are rated, and that a hard one leads the color tip. The
// commander need not be drawn, so more of the cards seen can be lands than for a card of the deck.
func TestCommanderCasts(t *testing.T) {
	t.Parallel()
	deck := castDeck(spell("Three Colors", testTriCost, 3))
	deck.commanders = []scryfall.Card{
		spell("Hard", "{1}{W}{U}{B}", 4), spell("Easy", "{3}{W}", 4), spell("Free", "{0}", 0),
		spell("Late", "{4}{W}{U}{B}", 7),
	}
	stats := deck.manaStats()
	var out strings.Builder
	deck.writeOdds(&out, &stats)
	assertContainsAll(t, out.String(),
		"- **Commander on curve, first cast:** Hard 48% (lands alone: 65%), Easy 64% (lands alone: 65%)\n",
		"- **Hardest to cast on curve (1 cards):** Three Colors 44% (lands alone: 74%)\n")
	tips := deck.colorTips(&stats, deck.newSuggester())
	if len(tips) != 1 {
		t.Fatalf("tips = %+v, want one", tips)
	}
	assertContainsAll(t, tips[0].text,
		"Chance to cast on curve: your commander Hard 48% (needs {W}{U}{B}), Three Colors 44% (needs {W}{U}{B}).")
}
