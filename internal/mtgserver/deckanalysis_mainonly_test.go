package mtgserver

import (
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/nathanmartins/mtg-mcp/v4/internal/archidekt"
	"github.com/nathanmartins/mtg-mcp/v4/internal/decklist"
	"github.com/nathanmartins/mtg-mcp/v4/internal/formats"
)

const (
	testAnalyzedPauper  = "# Deck analysis: Pauper deck"
	testSideboardHeader = "Sideboard"
)

// mainDeckList is a 60-card deck of 17 lands, five of which enter tapped, and only two red sources
// for four Lightning Bolts.
func mainDeckList() string {
	return "4 Coral Atoll\n1 Halimar Depths\n10 Island\n2 Mountain\n4 Counterspell\n4 Ponder\n4 Lightning Bolt\n" +
		"4 Pongify\n4 Rhystic Study\n11 Filler Golem\n4 Arcane Signet\n4 Mystic Remora\n4 Sol Ring"
}

func TestHandleAnalyzeMainDeck(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		args    map[string]any
		want    []string
		notWant []string
	}{
		{
			name: "Pauper with a sideboard",
			args: map[string]any{
				paramFormat: testPauper, paramSideboard: "2 Lightning Bolt\n1 Mystic Remora\n1 Notacard",
			},
			want: []string{
				testAnalyzedPauper,
				"**Format:** Pauper\n",
				"**Main deck:** 60 cards, 17 lands · **Sideboard:** 3 cards",
				"**Not found on Scryfall, left out:** Notacard",
				"0: 0 · 1: 20 · 2: 8 · 3: 4 · 4: 0 · 5: 11 · 6: 0 · 7+: 0; average mana value 2.40",
				"always enter tapped: 5 (Coral Atoll, Halimar Depths), may enter tapped: 0; nonland cards castable " +
					"on curve by the lands alone: 65% on average",
				"{U} 15 / 24 · {R} 2 / 4",
				// 10 cards seen on the play, not 11.
				"**By turn 4 on the play (10 cards seen):** 2.8 lands expected; mana screw (2 or fewer) 41%",
				"Ramp 8 · Card draw 8 · Spot removal 4 · Board wipes 0 · Counterspells 4 · Tutors 0 · Protection 0",
				"**Price of the main deck, Cardmarket:** €147.20; most expensive: 4 Rhystic Study €140.00",
				"**Price of the main deck, TCGplayer:** $239.05; most expensive: 4 Rhystic Study $160.00",
				"**Price of the sideboard, Cardmarket:** no prices for these cards",
				"**Price of the sideboard, TCGplayer:** $12.00; most expensive: Mystic Remora $10.00, " +
					"2 Lightning Bolt $2.00",
				"1. **Lands: 17**: by the lands alone, the nonland cards can be cast on curve in 65% of games on " +
					"average, below 70% (mana screw by turn 4: 41%). About 3 more lands in place of spells reach it (73%).",
				"**Hard to cast for {R}:** 2 of 17 lands make {R}, which holds these cards back the most. " +
					"Chance to cast on curve: Lightning Bolt",
				"**5 lands always enter tapped**: Coral Atoll, Halimar Depths.",
				"all as untapped. They assume you are on the play",
				"call `search_combos` with `format` pauper",
			},
			notWant: []string{"Target bracket", "/10", "Popular with", "Cut candidates", "Combos one card away",
				"suggest_cards_by_tag", anRemora + " (", "Game Changers,"},
		},
		{
			name: "Modern without a sideboard on another turn",
			args: map[string]any{paramFormat: "Modern", paramTurn: 3.0},
			want: []string{
				"# Deck analysis: Modern deck", "**Sideboard:** 0 cards", "**By turn 3 on the play (9 cards seen):**",
				"call `search_combos` with `format` modern",
			},
			notWant: []string{"Price of the sideboard", "Not found on Scryfall"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fixture := &analysisFixture{}
			s := fixture.server(t)
			args := map[string]any{argDecklist: mainDeckList()}
			maps.Copy(args, tt.args)
			res, err := s.handleAnalyzeDeck(t.Context(), toolRequest(args))
			if err != nil {
				t.Fatal(err)
			}
			text := resultText(t, res)
			if res.IsError {
				t.Fatalf("error result: %s", text)
			}
			assertContainsAll(t, text, tt.want...)
			for _, unwanted := range tt.notWant {
				if strings.Contains(text, unwanted) {
					t.Errorf("output contains %q:\n%s", unwanted, text)
				}
			}
			calls := [4]int32{fixture.named.Load(), fixture.collection.Load(), fixture.edhrec.Load(),
				fixture.spellbook.Load()}
			if want := [4]int32{0, 1, 0, 0}; calls != want {
				t.Errorf("requests to Scryfall named, collection, EDHREC, Spellbook = %v, want %v", calls, want)
			}
		})
	}
}

// gladiator returns Gladiator, a format of 100-card singleton decks without a commander.
func gladiator(t *testing.T) formats.Format {
	t.Helper()
	format, ok := formats.FromArchidekt(21)
	if !ok || format.HasCommander {
		t.Fatalf("Archidekt format 21 = %+v, want Gladiator", format)
	}
	return format
}

func TestHandleAnalyzeMainDeckRejects(t *testing.T) {
	t.Parallel()
	s := (&analysisFixture{}).server(t)
	for name, tt := range map[string]struct {
		args map[string]any
		want string
	}{
		"Pauper Commander": {
			map[string]any{paramFormat: formats.PauperCommander, paramCommander: anTalrand},
			"cannot analyze Pauper Commander decks yet",
		},
		"Gladiator": {map[string]any{paramFormat: gladiator(t).Name}, "cannot analyze Gladiator decks yet"},
		"PreDH":     {map[string]any{paramFormat: "predh"}, "accepted: standard, pioneer"},
		"a bracket": {
			map[string]any{paramFormat: testPauper, paramBracket: 3.0},
			"brackets are for Commander decks, not Pauper",
		},
		"a commander": {
			map[string]any{paramFormat: testPauper, paramCommander: anTalrand},
			"Pauper decks have none",
		},
		"a sideboard for Commander": {
			map[string]any{paramCommander: anTalrand, paramSideboard: anBolt},
			errNoSideboard.Error(),
		},
		"an empty deck": {map[string]any{paramFormat: testPauper, argDecklist: "\n"}, errEmptyDecklist.Error()},
	} {
		args := map[string]any{argDecklist: mainDeckList()}
		maps.Copy(args, tt.args)
		res, err := s.handleAnalyzeDeck(t.Context(), toolRequest(args))
		if err != nil {
			t.Fatal(err)
		}
		if text := resultText(t, res); !res.IsError || !strings.Contains(text, tt.want) {
			t.Errorf("%s: IsError = %t, want an error containing %q:\n%s", name, res.IsError, tt.want, text)
		}
	}
}

// analysisArchidektDeck is mainDeckList's deck on Archidekt, with a sideboard, in the format with the id.
func analysisArchidektDeck(format int) archidekt.Deck {
	return archidekt.Deck{
		Name: "Blue", DeckFormat: format,
		Categories: []archidekt.Category{
			{Name: testSideboardHeader, IncludedInDeck: true},
			{Name: "Spells", IncludedInDeck: true},
			{Name: testLand, IncludedInDeck: true},
		},
		Cards: []archidekt.CardEntry{
			archidektCard(testIsland, 20, testLand),
			archidektCard(anCounterspell, 4, "Spells"),
			archidektCard(anPonder, 36, "Spells"),
			archidektCard(anBolt, 3, testSideboardHeader),
		},
	}
}

func TestHandleAnalyzeLinkedMainDeck(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		format int
		args   map[string]any
		want   []string
		error  bool
	}{
		"its own format": {6, nil, []string{
			testAnalyzedPauper, "**Format:** Pauper, the linked deck's format", "**Deck:** Blue — Archidekt",
			"**Main deck:** 60 cards, 20 lands · **Sideboard:** 3 cards", "**Price of the sideboard, TCGplayer:** $3.00",
			"Nothing stands out in the mana base",
		}, false},
		"another format": {6, map[string]any{paramFormat: "legacy"}, []string{
			"# Deck analysis: Legacy deck", "**Format:** Legacy, as given",
			"⚠️ **Not a Legacy deck:** its format on Archidekt is Pauper",
		}, false},
		"Pauper Commander": {17, nil, []string{
			`"Blue" is a Pauper Commander deck`, "Pass format commander to analyze it",
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := (&analysisFixture{}).server(t)
			sites := &deckSites{status: http.StatusOK, archidekt: analysisArchidektDeck(tt.format)}
			sites.connect(t, s)
			args := map[string]any{paramDeckURL: testArchidektURL}
			maps.Copy(args, tt.args)
			res, err := s.handleAnalyzeDeck(t.Context(), toolRequest(args))
			if err != nil {
				t.Fatal(err)
			}
			text := resultText(t, res)
			if res.IsError != tt.error {
				t.Errorf("IsError = %t, want %t:\n%s", res.IsError, tt.error, text)
			}
			assertContainsAll(t, text, tt.want...)
		})
	}
}

func TestAnalyzedFormat(t *testing.T) {
	t.Parallel()
	modern, err := formats.Find("modern", formats.OnScryfall)
	if err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		given  formats.Format
		linked *decklist.Deck
		want   string
	}{
		"a pasted deck":              {formats.Format{}, nil, defaultFormat},
		"a linked Pauper deck":       {formats.Format{}, &decklist.Deck{FormatName: testPauper}, testPauper},
		"a linked Tiny Leaders deck": {formats.Format{}, &decklist.Deck{FormatName: "tlr"}, defaultFormat},
		"a linked Gladiator deck":    {formats.Format{}, &decklist.Deck{FormatName: gladiator(t).Name}, defaultFormat},
		"no format on the site":      {formats.Format{}, &decklist.Deck{}, defaultFormat},
		"the given format wins":      {modern, &decklist.Deck{FormatName: testPauper}, "modern"},
	} {
		got, chooseErr := analyzedFormat(tt.given)(tt.linked)
		if chooseErr != nil || got.Name != tt.want {
			t.Errorf("%s: got %q, %v; want %q", name, got.Name, chooseErr, tt.want)
		}
	}
}
