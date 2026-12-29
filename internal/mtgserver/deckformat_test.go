package mtgserver

import (
	"net/http"
	"strings"
	"testing"

	"github.com/nathanmartins/mtg-mcp/v4/internal/archidekt"
	"github.com/nathanmartins/mtg-mcp/v4/internal/formats"
)

const (
	testPyroblast  = "Pyroblast"
	testPauperDeck = "# Pauper Deck Validation"
	// testPassesEveryCheck is the verdict of a deck without problems.
	testPassesEveryCheck = "passes every check"
)

// constructedCard is a card with its legality in Pauper and Vintage.
func constructedCard(name, typeLine, oracle, pauper, vintage string) *scryfallCardJSON {
	card := fixtureCard(name, typeLine, oracle, nil, testLegal)
	card.Legalities[testPauper] = pauper
	card.Legalities[testVintage] = vintage
	return card
}

// constructedFixture knows the cards of the Pauper and Vintage tests. Scryfall's /cards/named is
// never asked, because a deck without a commander has no card to look up alone.
func constructedFixture() *deckCheckFixture {
	return &deckCheckFixture{cards: map[string]*scryfallCardJSON{
		"mountain": constructedCard(testMountain, "Basic Land — Mountain", "", testLegal, testLegal),
		"lightning bolt": constructedCard(testLightningBolt, "Instant",
			"Lightning Bolt deals 3 damage to any target.", testLegal, testLegal),
		"pyroblast": constructedCard(testPyroblast, "Instant", "", testLegal, testLegal),
		"sol ring":  constructedCard(testSolRing, "Artifact", "", "not_legal", "restricted"),
		"cranial plating": constructedCard("Cranial Plating", "Artifact — Equipment", "",
			"banned", testLegal),
		"relentless rats": constructedCard("Relentless Rats", "Creature — Rat",
			"A deck can have any number of cards named Relentless Rats.", testLegal, testLegal),
		"seven dwarves": constructedCard("Seven Dwarves", "Creature — Dwarf",
			"A deck can have up to seven cards named Seven Dwarves.", testLegal, testLegal),
	}}
}

func validateFormatDeck(t *testing.T, s *Server, args map[string]any) (string, bool) {
	t.Helper()
	res, err := s.handleValidateDeck(t.Context(), toolRequest(args))
	if err != nil {
		t.Fatalf("handleValidateDeck() error = %v", err)
	}
	return resultText(t, res), res.IsError
}

func TestValidatePauperDeck(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		args   map[string]any
		want   []string
		reject []string
	}{
		"legal deck with a sideboard": {
			args: map[string]any{
				paramFormat:    testPauper,
				argDecklist:    "4 Lightning Bolt\n20 Mountain\n20 Relentless Rats\n7 Seven Dwarves\n9 Mountain",
				paramSideboard: "3 Pyroblast",
			},
			want: []string{
				testPauperDeck, "**Format:** Pauper\n", "**Main Deck:** 60 cards ✅", "**Sideboard:** 3 cards ✅",
				"**Copy Limit:** ✅", "**Banned List:** ✅", testPassesEveryCheck,
			},
			reject: []string{"**Commander:**", "Color Identity", "Singleton"},
		},
		"deck with an error of every kind": {
			args: map[string]any{
				paramFormat:    testPauper,
				argDecklist:    "3 Lightning Bolt\n1 Sol Ring\n1 Cranial Plating\n8 Seven Dwarves\n45 Mountain\n1 Nope",
				paramSideboard: "2 Lightning Bolt\n14 Pyroblast",
			},
			want: []string{
				"**Main Deck:** 59 cards ❌ (should be at least 60)",
				"**Sideboard:** 16 cards ❌ (should be at most 15)",
				"Lightning Bolt (x5, at most 4)", "Seven Dwarves (x8, at most 7)", "Pyroblast (x14, at most 4)",
				"Sol Ring (not legal in Pauper)", "Cranial Plating (banned)", "**Card Names:** ❌\n  - Nope",
				"Found 5 problem area(s)",
			},
		},
		"restricted card in Vintage": {
			args: map[string]any{
				paramFormat:    testVintage,
				argDecklist:    "1 Sol Ring\n59 Mountain",
				paramSideboard: "1 Sol Ring",
			},
			want: []string{"# Vintage Deck Validation", "Sol Ring (x2, at most 1)", "**Banned List:** ✅"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			text, isError := validateFormatDeck(t, constructedFixture().server(t), tt.args)
			if isError {
				t.Fatalf("unexpected error: %s", text)
			}
			assertContainsAll(t, text, tt.want...)
			for _, unwanted := range tt.reject {
				if strings.Contains(text, unwanted) {
					t.Errorf("output contains %q:\n%s", unwanted, text)
				}
			}
		})
	}
}

func TestValidateDeckRejectsFormatArguments(t *testing.T) {
	t.Parallel()
	const pauperList = "60 Mountain"
	for name, tt := range map[string]struct {
		args map[string]any
		want string
	}{
		"commander in Pauper": {
			map[string]any{paramFormat: testPauper, paramCommander: testAtraxa, argDecklist: pauperList},
			"Pauper decks have none",
		},
		"partner in Pauper": {
			map[string]any{paramFormat: testPauper, paramPartner: testKraum, argDecklist: pauperList},
			"omit commander and partner",
		},
		"sideboard in Commander": {
			map[string]any{paramCommander: testAtraxa, argDecklist: pauperList, paramSideboard: "1 Island"},
			"pass sideboard only for a pasted deck",
		},
		"sideboard with a link": {
			map[string]any{paramFormat: testPauper, paramDeckURL: testArchidektURL, paramSideboard: "1 Island"},
			"pass sideboard only for a pasted deck",
		},
		"sideboard heading in the decklist": {
			map[string]any{paramFormat: testPauper, argDecklist: pauperList + "\n\nSideboard\n3 Pyroblast"},
			"pass those cards in sideboard",
		},
		"Brawl": {
			map[string]any{paramFormat: "brawl", paramCommander: testAtraxa, argDecklist: pauperList},
			"cannot check Brawl decks yet",
		},
		"Gladiator": {
			map[string]any{paramFormat: formats.Gladiator, argDecklist: pauperList},
			"cannot check Gladiator decks yet",
		},
		testCaseUnknownFormat: {
			map[string]any{paramFormat: "nope", argDecklist: pauperList},
			"unsupported format",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			text, isError := validateFormatDeck(t, constructedFixture().server(t), tt.args)
			if !isError || !strings.Contains(text, tt.want) {
				t.Errorf("IsError = %t, want an error containing %q:\n%s", isError, tt.want, text)
			}
		})
	}
}

// pauperArchidektDeck is a legal Pauper deck on Archidekt, with a sideboard and a maybeboard.
func pauperArchidektDeck() archidekt.Deck {
	return archidekt.Deck{
		Name: "Burn", DeckFormat: 6,
		Categories: []archidekt.Category{
			{Name: "Sideboard", IncludedInDeck: true},
			{Name: "Maybeboard"},
			{Name: "Burn", IncludedInDeck: true},
			{Name: testLand, IncludedInDeck: true},
		},
		Cards: []archidekt.CardEntry{
			archidektCard(testLightningBolt, 4, "Burn"),
			archidektCard(testMountain, 56, testLand),
			archidektCard(testPyroblast, 4, "Sideboard"),
			archidektCard(testSolRing, 1, "Maybeboard"),
		},
	}
}

func TestValidateLinkedPauperDeck(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		format string
		want   []string
	}{
		"its own format": {"", []string{
			testPauperDeck, "**Format:** Pauper, the linked deck's format", "**Deck:** Burn — Archidekt",
			"**Main Deck:** 60 cards ✅", "**Sideboard:** 4 cards ✅", testPassesEveryCheck,
		}},
		"another format": {testVintage, []string{
			"# Vintage Deck Validation", "**Format:** Vintage, as given",
			"⚠️ **Not a Vintage deck:** its format on Archidekt is Pauper", testPassesEveryCheck,
		}},
		"Commander": {defaultFormat, []string{
			"has no commander marked (its format is Pauper)",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := constructedFixture().server(t)
			sites := &deckSites{status: http.StatusOK, archidekt: pauperArchidektDeck()}
			sites.connect(t, s)
			args := map[string]any{paramDeckURL: testArchidektURL}
			if tt.format != "" {
				args[paramFormat] = tt.format
			}
			text, _ := validateFormatDeck(t, s, args)
			assertContainsAll(t, text, tt.want...)
		})
	}
}
