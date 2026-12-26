package mtgserver

import (
	"math"
	"testing"

	"github.com/BlueMonday/go-scryfall"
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
func castDeck(cards ...scryfall.Card) *deckAnalysis {
	return filledDeck([]deckCard{
		landsMaking(14, "W"), landsMaking(8, "U"), landsMaking(4, "B"), landsMaking(5, "WU"), landsMaking(2, "UB"),
		landsMaking(2, "WB"), landsMaking(2, "WUB"),
	}, cards...)
}

// filledDeck adds the cards and as much filler as 99 cards need to the lands.
func filledDeck(lands []deckCard, cards ...scryfall.Card) *deckAnalysis {
	analysis := &deckAnalysis{
		identity: []scryfall.Color{scryfall.ColorWhite, scryfall.ColorBlue, scryfall.ColorBlack},
		target:   3, turn: defaultAnalysisTurn, cards: lands,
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
		if got := (hardCast{pips: castPips(scryfall.Card{ManaCost: cost})}).cost(); got != want {
			t.Errorf("castPips(%q) = %q, want %q", cost, got, want)
		}
	}
	faces := scryfall.Card{CardFaces: []scryfall.CardFace{{ManaCost: "{C}"}, {ManaCost: "{G}"}}}
	if got := (hardCast{pips: castPips(faces)}).cost(); got != "{C}" {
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
	if colorless.name != "Colorless" || colorless.chance != 0 || colorless.color != colorlessMana {
		t.Errorf("without a land that makes {C}: %+v", colorless)
	}
	if math.Abs(three.chance-0.506) > 0.001 || math.Abs(three.landChance-0.800) > 0.001 ||
		three.color != scryfall.ColorBlack {
		t.Errorf("three colors: %+v, want 50.6%% of 80.0%%, held back by black", three)
	}
}
