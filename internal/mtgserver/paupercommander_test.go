package mtgserver

import (
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/nathanmartins/mtg-mcp/v4/internal/archidekt"
	"github.com/nathanmartins/mtg-mcp/v4/internal/formats"
)

const (
	testTatyova    = "Tatyova, Benthic Druid"
	testForest     = "Forest"
	testPDHDeck    = "# Pauper Commander Deck Validation"
	testNotPDH     = "not_legal"
	testGreenBlue  = "G"
	testPDHUncommn = "it must be printed at uncommon"
	testPDHList    = "1 Llanowar Elves\n98 Forest"
	testOneProblem = "Found 1 problem"
	// testBannedListOK is the line of a deck without banned or illegal cards.
	testBannedListOK = "**Banned List:** ✅"
)

// pdhCard is a card with an Oracle ID and its legality in Commander and Pauper Commander.
func pdhCard(name, typeLine, oracle string, identity []string, pauperCommander string) *scryfallCardJSON {
	card := fixtureCard(name, typeLine, oracle, identity, testLegal)
	card.OracleID = "oracle-" + card.ID
	card.Legalities[formats.PauperCommander] = pauperCommander
	return card
}

func tatyova() *scryfallCardJSON {
	return pdhCard(testTatyova, "Legendary Creature — Merfolk Druid",
		"Landfall — Whenever a land you control enters, you gain 1 life and draw a card.",
		[]string{testGreenBlue, "U"}, testNotPDH)
}

// pdhFixture knows a few commons for the 99 and answers uncommon searches for the given cards.
func pdhFixture(commander *scryfallCardJSON, uncommon ...*scryfallCardJSON) *deckCheckFixture {
	return &deckCheckFixture{commander: commander, uncommon: uncommon, cards: map[string]*scryfallCardJSON{
		"forest": pdhCard(testForest, "Basic Land — Forest", "", nil, testLegal),
		"llanowar elves": pdhCard("Llanowar Elves", "Creature — Elf Druid", "{T}: Add {G}.",
			[]string{testGreenBlue}, testLegal),
		"rhystic study":                    pdhCard("Rhystic Study", "Enchantment", "", []string{"U"}, testBanned),
		strings.ToLower(testLightningBolt): pdhCard(testLightningBolt, "Instant", "", []string{"R"}, testLegal),
		"tatyova, benthic druid":           tatyova(),
	}}
}

func TestValidatePauperCommanderDeck(t *testing.T) {
	t.Parallel()
	grizzly := pdhCard("Grizzly Bears", "Creature — Bear", "", []string{testGreenBlue}, testLegal)
	uncommonBear := pdhCard("Uncommon Bear", "Creature — Bear", "", []string{testGreenBlue}, testNotPDH)
	arbor := pdhCard("Dryad Arbor", "Land Creature — Forest Dryad", "", []string{testGreenBlue}, testLegal)
	for name, tt := range map[string]struct {
		fixture  *deckCheckFixture
		decklist string
		want     []string
	}{
		"legal deck": {
			pdhFixture(tatyova(), tatyova()), testPDHList,
			[]string{
				testPDHDeck, "**Commander:** " + testTatyova, "**Rarity:** ✅ Tatyova, Benthic Druid was printed at uncommon",
				"**Deck Size:** 99 cards ✅", "**Singleton Rule:** ✅", "**Color Identity:** ✅", testBannedListOK,
				testPassesEveryCheck,
			},
		},
		"commander that is not legendary": {
			pdhFixture(uncommonBear, uncommonBear), testPDHList,
			[]string{"**Rarity:** ✅ Uncommon Bear", testPassesEveryCheck},
		},
		"commander printed at common only": {
			pdhFixture(grizzly), testPDHList,
			[]string{"❌ **ERROR:** Grizzly Bears cannot be a commander: " + testPDHUncommn, testOneProblem},
		},
		"land creature": {
			pdhFixture(arbor, arbor), testPDHList,
			[]string{"This card cannot be a commander: in Pauper Commander it must be a creature that is not a land"},
		},
		"errors in the 99": {
			pdhFixture(tatyova(), tatyova()), "2 Llanowar Elves\n1 Rhystic Study\n1 Lightning Bolt\n2 Tatyova, Benthic Druid\n90 Forest",
			[]string{
				"**Deck Size:** 95 cards ❌", "Llanowar Elves (x2)", testLightningBolt + " (R)",
				"Rhystic Study (banned)", "Tatyova, Benthic Druid (not legal in Pauper Commander)",
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			args := map[string]any{
				paramFormat:    formats.PauperCommander,
				paramCommander: tt.fixture.commander.Name,
				argDecklist:    tt.decklist,
			}
			text, isError := validateFormatDeck(t, tt.fixture.server(t), args)
			if isError {
				t.Fatalf("unexpected error: %s", text)
			}
			assertContainsAll(t, text, tt.want...)
			if strings.Contains(text, "legendary creature") {
				t.Errorf("the Commander requirement is shown:\n%s", text)
			}
		})
	}
}

func TestValidatePauperCommanderPair(t *testing.T) {
	t.Parallel()
	first := pdhCard("First Mate", "Legendary Creature — Human Pirate", "Partner", []string{testGreenBlue}, testNotPDH)
	second := pdhCard("Second Mate", "Legendary Creature — Human Pirate", "Partner", []string{"U"}, testNotPDH)
	fixture := pdhFixture(first, first)
	fixture.partner = second
	args := map[string]any{
		paramFormat: formats.PauperCommander, paramCommander: first.Name, paramPartner: second.Name,
		argDecklist: "1 Llanowar Elves\n97 Forest",
	}
	text, _ := validateFormatDeck(t, fixture.server(t), args)
	assertContainsAll(t, text, "**Commander Pair:** ✅ Partner", "**Rarity:** ✅ First Mate",
		"Second Mate cannot be a commander: "+testPDHUncommn, "**Deck Size:** 98 cards ✅")
	if got := strings.Count(text, "**Rarity:**"); got != 1 {
		t.Errorf("%d rarity lines, want 1:\n%s", got, text)
	}
}

func TestValidatePauperCommanderRarityUnknown(t *testing.T) {
	t.Parallel()
	fixture := pdhFixture(tatyova())
	fixture.searchStatus = http.StatusInternalServerError
	args := map[string]any{
		paramFormat: formats.PauperCommander, paramCommander: testTatyova, argDecklist: testPDHList,
	}
	text, _ := validateFormatDeck(t, fixture.server(t), args)
	assertContainsAll(t, text, "⚠️ **Could not check the commander's rarity:**", testOneProblem)
}

func TestValidateLinkedPauperCommanderDeck(t *testing.T) {
	t.Parallel()
	s := pdhFixture(tatyova(), tatyova()).server(t)
	sites := &deckSites{status: http.StatusOK, archidekt: archidekt.Deck{
		Name: "Landfall", DeckFormat: 17,
		Categories: []archidekt.Category{
			{Name: testCommanderCat, IsPremier: true, IncludedInDeck: true},
			{Name: testLand, IncludedInDeck: true},
		},
		Cards: []archidekt.CardEntry{
			archidektCard(testTatyova, 1, testCommanderCat),
			archidektCard("Llanowar Elves", 1, "Ramp"),
			archidektCard(testForest, 98, testLand),
		},
	}}
	sites.connect(t, s)
	text, _ := validateFormatDeck(t, s, map[string]any{paramDeckURL: testArchidektURL})
	assertContainsAll(t, text, testPDHDeck, "**Deck:** Landfall — Archidekt", "**Rarity:** ✅", testPassesEveryCheck)
	if strings.Contains(text, "Not a") {
		t.Errorf("a warning about the format is shown:\n%s", text)
	}
}

func TestCheckLegalityPauperCommander(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		card     *scryfallCardJSON
		uncommon bool
		want     string
	}{
		"uncommon creature": {tatyova(), true, "**As the commander:** ✅ It can be the commander: it was printed at uncommon"},
		"common creature": {
			pdhCard("Grizzly Bears", "Creature — Bear", "", nil, testLegal), false,
			"**As the commander:** ❌ It cannot be the commander: " + testPDHUncommn,
		},
		"banned card": {
			pdhCard("Rhystic Study", "Enchantment", "", nil, testBanned), false, "**BANNED** in Pauper Commander",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fixture := &deckCheckFixture{commander: tt.card}
			if tt.uncommon {
				fixture.uncommon = append(fixture.uncommon, tt.card)
			}
			args := map[string]any{paramName: tt.card.Name}
			maps.Copy(args, map[string]any{paramFormat: formats.PauperCommander})
			res, err := fixture.server(t).handleCheckLegality(t.Context(), toolRequest(args))
			if err != nil || res.IsError {
				t.Fatalf("unexpected failure: %v %s", err, resultText(t, res))
			}
			text := resultText(t, res)
			assertContainsAll(t, text, tt.want)
			if tt.card.Legalities[formats.PauperCommander] == testBanned && strings.Contains(text, "As the commander") {
				t.Errorf("a banned card is judged as commander:\n%s", text)
			}
		})
	}
}
