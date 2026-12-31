package mtgserver

import (
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/nathanmartins/mtg-mcp/v4/decklist"
	"github.com/nathanmartins/mtg-mcp/v4/edhrec"
	"github.com/nathanmartins/mtg-mcp/v4/formats"
	"github.com/nathanmartins/mtg-mcp/v4/prices"
	"github.com/nathanmartins/mtg-mcp/v4/spellbook"
)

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
}

// TestAnalyzeDeckPriceMarket checks that the argument beats the server setting, and that a chosen
// marketplace leaves out the other one.
func TestAnalyzeDeckPriceMarket(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		setting       prices.Market
		argument      string
		want, notWant string
	}{
		"argument":              {"", "cardmarket", "**Price, Cardmarket:** €36.80", "$"},
		"server setting":        {prices.TCGplayer, "", "**Price, TCGplayer:** $47.95", "€"},
		"argument over setting": {prices.TCGplayer, "Cardmarket", "**Price, Cardmarket:** €36.80", "$"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := (&analysisFixture{}).server(t)
			WithPriceMarket(tt.setting)(s)
			text, failed := analyzeText(t, s, map[string]any{
				paramCommander: anTalrand, argDecklist: analysisDecklist(), paramPriceMarket: tt.argument,
			})
			if failed || !strings.Contains(text, tt.want) || strings.Contains(text, tt.notWant) {
				t.Errorf("want %q and no %q:\n%s", tt.want, tt.notWant, text)
			}
		})
	}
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
					"on curve by the lands alone: 60% on average",
				"{U} 15 / 24 · {R} 2 / 4",
				// 10 cards seen on the play, not 11.
				"**By turn 4 on the play (10 cards seen):** 2.8 lands expected; mana screw (2 or fewer) 41%",
				"Ramp 8 · Card draw 8 · Spot removal 4 · Board wipes 0 · Counterspells 4 · Tutors 0 · Protection 0",
				"**Price of the main deck, Cardmarket:** €147.20; most expensive: 4 Rhystic Study €140.00",
				"**Price of the main deck, TCGplayer:** $237.85; most expensive: 4 Rhystic Study $160.00",
				"**Price of the sideboard, Cardmarket:** no prices for these cards",
				"**Price of the sideboard, TCGplayer:** $12.00; most expensive: Mystic Remora $10.00, " +
					"2 Lightning Bolt $2.00",
				"1. **Lands: 17**: by the lands alone, the nonland cards can be cast on curve in 60% of games on " +
					"average, below 65% (mana screw by turn 4: 41%). About 2 more lands in place of spells reach it (65%).",
				"**Hard to cast for {R}:** 2 of 17 lands make {R}, which holds these cards back the most. " +
					"Chance to cast on curve: Lightning Bolt",
				"**5 lands always enter tapped**: Coral Atoll, Halimar Depths.",
				"one of the lands that pay must be untapped", "The odds assume you are on the play",
				"60% on average, 6 points less because of the lands that always enter tapped",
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

func TestHandleAnalyzeMainDeckRejects(t *testing.T) {
	t.Parallel()
	s := (&analysisFixture{}).server(t)
	for name, tt := range map[string]struct {
		args map[string]any
		want string
	}{
		"a bracket in Pauper Commander": {
			map[string]any{paramFormat: formats.PauperCommander, paramCommander: anTalrand, paramBracket: 3.0},
			"brackets are for Commander decks, not Pauper Commander",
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
		"Pauper Commander": {17, map[string]any{paramCommander: anTalrand}, []string{
			"# Deck analysis: Talrand, Sky Summoner", "**Format:** Pauper Commander", "**Deck:** Blue — Archidekt",
		}, false},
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

// TestHandleAnalyzePauperCommander checks that the format gets no brackets and no EDHREC data.
func TestHandleAnalyzePauperCommander(t *testing.T) {
	t.Parallel()
	fixture := &analysisFixture{}
	text, failed := analyzeText(t, fixture.server(t), map[string]any{
		paramCommander: anTalrand, argDecklist: analysisDecklist(), paramFormat: formats.PauperCommander,
	})
	if failed {
		t.Fatalf("error result: %s", text)
	}
	assertContainsAll(
		t,
		text,
		"**Format:** Pauper Commander\n",
		"rough range for Pauper Commander: 36-39",
		"of 10** for Pauper Commander. Find some: `search_cards` with `otag:ramp legal:paupercommander id<=u -t:land`.",
		"-otag:cantrip",
		"Board wipes 0 ·",
		"within the colors and legal in Pauper Commander",
		"EDHREC only has decks of regular Commander",
	)
	for _, unwanted := range []string{"racket now", "Target bracket", "bracket 0", "Popular with", "Cut candidates",
		toolSuggestCardsByTag, "Percentages"} {
		if strings.Contains(text, unwanted) {
			t.Errorf("output contains %q:\n%s", unwanted, text)
		}
	}
	if fixture.edhrec.Load() != 0 {
		t.Errorf("%d requests to EDHREC, want none", fixture.edhrec.Load())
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
		"a pasted deck":        {formats.Format{}, nil, defaultFormat},
		"a linked Pauper deck": {formats.Format{}, &decklist.Deck{FormatName: testPauper}, testPauper},
		"a linked PDH deck": {
			formats.Format{}, &decklist.Deck{FormatName: formats.PauperCommander}, formats.PauperCommander,
		},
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

func TestHandleAnalyzeDeckBudget(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		setting prices.Market
		args    map[string]any
		want    []string
		notWant []string
	}{
		// $2.05 left: Pongify and Arcane Signet cost $0.50 each, Halimar Depths $0.30, Mystic Remora $10.
		"money left": {
			args: map[string]any{paramPriceMarket: string(prices.TCGplayer), paramBudget: 50.0},
			want: []string{
				"- **Budget, TCGplayer:** the deck costs $47.95 of $50.00, commanders included: $2.05 left; " +
					"the price of 2 cards (Evolving Wilds, Notacard) is unknown and comes on top",
				"All suggested cards together fit the money left",
			},
			notWant: []string{anRemora, "Over budget", "Third Piece"},
		},
		"over budget with the server setting": {
			setting: prices.TCGplayer,
			args:    map[string]any{paramBudget: 20.0, paramBracket: 2.0},
			want: []string{
				"⚠️ over by $27.95",
				"1. **Over budget by $27.95.** Consider cheaper cards for the most expensive ones: Rhystic Study $40.00, " +
					"Ponder $3.00,",
				"Without the first one, $12.05 are left for all new cards together.",
				"Mystic Remora (70%, $10.00)",
			},
		},
		"euros": {
			args: map[string]any{paramPriceMarket: "cardmarket", paramBudget: 40.0},
			want: []string{"the deck costs €36.80 of €40.00, commanders included: €3.20 left; the price of 7 cards ("},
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
		"the deck costs $279.35 of $100.00, sideboard included: ⚠️ over by $179.35\n",
		"## Tips on the budget and the mana base (most impact first)",
		"1. **Over budget by $179.35.** Consider cheaper cards for the most expensive ones: 5 Rhystic Study $200.00,",
		"Without the first one, $20.65 are left for all new cards together.",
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

func TestHandleAnalyzeDeck(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		args    map[string]any
		want    []string
		notWant []string
	}{
		{
			name: "fits bracket 3 by default",
			args: map[string]any{},
			want: []string{
				"# Deck analysis: " + anTalrand,
				"**Target bracket:** Bracket 3 (Clash) (the lowest the deck fits now",
				"**Main deck:** 15 cards, 10 lands",
				"**Not found on Scryfall, left out:** Notacard",
				"0: 0 · 1: 2 · 2: 1 · 3: 1 · 4: 0 · 5: 1 · 6: 0 · 7+: 0; average mana value 2.40",
				"always enter tapped: 1, may enter tapped: 0",
				"{U} 10 / 4", // the basic land fetch counts for blue
				"Ramp 1/10 ⚠️ · Card draw 1/10 ⚠️ · Spot removal 0/8 ⚠️ · Board wipes 0/3 ⚠️ · Counterspells 1/2 ⚠️",
				"- **Price, Cardmarket:** €36.80; most expensive: Rhystic Study €35.00, Sol Ring €1.80; " +
					"not counted, without a price: 6 cards (Coral Atoll, Evolving Wilds, Counterspell, Ponder, Filler Golem, …)",
				"- **Price, TCGplayer:** $47.95; most expensive: Rhystic Study $40.00",
				"not counted, without a price: 1 card (Evolving Wilds)",
				"Prices are Scryfall's estimates for one printing of each card, without shipping",
				"**Combos:** 0 in the deck, 2 one card away",
				"Add e.g. Arcane Signet (50%).", // ramp
				"Add e.g. Mystic Remora (70%).", // draw, not the cantrip Ponder already in the deck
				"Add e.g. Pongify (60%).",       // spot removal
				"add Third Piece for [Ponder + Filler Golem + Third Piece]",
				"**Cut candidates**",
				"Filler Golem (not on its EDHREC page)",
				"Show suggested cards with `show_cards`",
			},
			notWant: []string{
				anBolt, anCrypt, // off-color and banned
				anReversal, // a two-card combo is not suggested below bracket 4
				"**Bracket 3:**",
			},
		},
		{
			name: "commander listed in the deck",
			args: map[string]any{argDecklist: "1 " + anTalrand + "\n" + analysisDecklist()},
			want: []string{"**Main deck:** 15 cards, 10 lands", "average mana value 2.40"},
		},
		{
			name: "bracket 2 rules out the Game Changer",
			args: map[string]any{paramBracket: 2.0},
			want: []string{
				"**Target bracket:** Bracket 2 (Battlecruiser) (given)",
				"1. **Bracket 2:** 1 Game Changers, bracket 2 allows 0. Cut: Rhystic Study.",
			},
			notWant: []string{anReversal, anPiece},
		},
		{
			name: "bracket 4 allows two-card combos",
			args: map[string]any{paramBracket: 4.0, paramTurn: 2.0},
			want: []string{"add Dramatic Reversal for", "**By turn 2 (9 cards seen):**", "mana screw (0 or fewer)"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fixture := &analysisFixture{}
			s := fixture.server(t)
			args := map[string]any{paramCommander: anTalrand, argDecklist: analysisDecklist()}
			maps.Copy(args, tt.args)
			res, err := s.handleAnalyzeDeck(t.Context(), toolRequest(args))
			if err != nil {
				t.Fatal(err)
			}
			text := resultText(t, res)
			if res.IsError {
				t.Fatalf("error result: %s", text)
			}
			for _, want := range tt.want {
				if !strings.Contains(text, want) {
					t.Errorf("output lacks %q:\n%s", want, text)
				}
			}
			for _, unwanted := range tt.notWant {
				if strings.Contains(text, unwanted) {
					t.Errorf("output contains %q:\n%s", unwanted, text)
				}
			}
			calls := [4]int32{fixture.named.Load(), fixture.collection.Load(), fixture.edhrec.Load(),
				fixture.spellbook.Load()}
			if want := [4]int32{1, 1, 1, 2}; calls != want {
				t.Errorf("requests to Scryfall named, collection, EDHREC, Spellbook = %v, want %v", calls, want)
			}
		})
	}
}

func TestHandleAnalyzeDeckArguments(t *testing.T) {
	t.Parallel()
	s := (&analysisFixture{}).server(t)
	for name, args := range map[string]map[string]any{
		"bracket too high": {paramBracket: 6.0},
		"bracket zero":     {paramBracket: 0.0},
		"turn zero":        {paramTurn: 0.0},
		"unknown market":   {paramPriceMarket: "ebay"},
		"market no text":   {paramPriceMarket: 1.0},
		"no deck":          {},
	} {
		if name != "no deck" {
			args[paramCommander], args[argDecklist] = anTalrand, analysisDecklist()
		}
		res, err := s.handleAnalyzeDeck(t.Context(), toolRequest(args))
		if err != nil {
			t.Fatal(err)
		}
		if !res.IsError {
			t.Errorf("%s: want an error, got %s", name, resultText(t, res))
		}
	}
}

// TestHandleAnalyzeDeckBracketEdges covers estimates that do not say all there is to say about a bracket.
func TestHandleAnalyzeDeckBracketEdges(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		reason spellbook.BracketReason
		args   map[string]any
		want   []string
	}{
		// The API names only the fast mana, but bracket 2 does not allow Rhystic Study either.
		"Game Changers the API does not name": {
			reason: spellbook.BracketReason{
				Rule: "fast_mana_game_changers", NotAllowed: []int{1, 2, 3}, Cards: []string{testSolRing},
			},
			args: map[string]any{paramBracket: 2.0},
			want: []string{"2 Game Changers, bracket 2 allows 0. Cut: Sol Ring, Rhystic Study."},
		},
		"no bracket": {
			reason: spellbook.BracketReason{
				Rule: "brand_new_rule", NotAllowed: []int{1, 2, 3, 4, 5}, Cards: []string{testSolRing},
			},
			want: []string{
				"**Target bracket:** Bracket 3 (Clash) (default, no bracket allows the deck)",
				"**Bracket now:** no bracket allows the deck (see", "**Bracket 3:** brand new rule. Cut: Sol Ring.",
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			args := map[string]any{paramCommander: anTalrand, argDecklist: analysisDecklist()}
			maps.Copy(args, tt.args)
			text, failed := analyzeText(t, (&analysisFixture{estimate: estimateJSON(tt.reason)}).server(t), args)
			if failed {
				t.Fatalf("error result: %s", text)
			}
			assertContainsAll(t, text, tt.want...)
		})
	}
}

func TestHandleAnalyzeDeckJudgementCalls(t *testing.T) {
	t.Parallel()
	// The links carry the ID: the fixture has no complete combos.
	const call = "lock: [combo 7-8](https://commanderspellbook.com/combo/7-8/)"
	lock := func(notAllowed, judgementCall []int, ids ...string) spellbook.Estimate {
		return estimateJSON(spellbook.BracketReason{
			Rule: "lock", NotAllowed: notAllowed, JudgementCall: judgementCall, Variants: ids,
		})
	}
	for name, tt := range map[string]struct {
		estimate spellbook.Estimate
		bracket  float64
		want     []string
		notWant  []string
	}{
		"lowest bracket": {
			estimate: lock([]int{1, 2}, []int{3}, "7-8"),
			want:     []string{"fits Bracket 3 (Clash) at the lowest, if the table agrees on: " + call + " (see"},
			notWant:  []string{"**Bracket 3:**", "**Judgement calls in"},
		},
		"target without any": {
			estimate: lock([]int{1, 2}, []int{3}, "7-8"), bracket: 4,
			want:    []string{"if the table agrees on: " + call},
			notWant: []string{"**Judgement calls in"},
		},
		"target above the lowest": {
			estimate: lock(nil, []int{1, 2}, "7-8"), bracket: 2,
			want: []string{"fits Bracket 1 (Exhibition) at the lowest, if", "**Judgement calls in bracket 2:** " + call + "\n"},
		},
		"many": {
			estimate: lock(nil, []int{1}, "7-8", "1-1", "2-2", "3-3", "4-4"),
			want:     []string{call + "; ", "/2-2/); and 2 more (see"}, notWant: []string{"/3-3/"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			args := map[string]any{paramCommander: anTalrand, argDecklist: analysisDecklist()}
			if tt.bracket > 0 {
				args[paramBracket] = tt.bracket
			}
			text, failed := analyzeText(t, (&analysisFixture{estimate: tt.estimate}).server(t), args)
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

// TestHandleAnalyzeDeckIncludedCombo checks the uses of a combo the deck contains: it gives the judgement
// calls and the bracket tips a name, and its pieces are no cut candidates.
func TestHandleAnalyzeDeckIncludedCombo(t *testing.T) {
	t.Parallel()
	combo := spellbook.Variant{ID: "7-8", Identity: "U", Uses: []spellbook.CardUse{
		{
			Card:     spellbook.NamedRef{Name: anPonder},
			Quantity: 1,
		},
		{Card: spellbook.NamedRef{Name: anFiller}, Quantity: 1},
	}}
	fixture := &analysisFixture{
		included: []spellbook.Variant{combo},
		estimate: estimateJSON(spellbook.BracketReason{
			Rule: "lock", NotAllowed: []int{1, 2}, JudgementCall: []int{3}, Variants: []string{combo.ID},
		}),
	}
	const link = "[Ponder + Filler Golem](https://commanderspellbook.com/combo/7-8/)"
	for bracket, want := range map[float64]string{
		3: "if the table agrees on: lock: " + link,
		2: "**Bracket 2:** lock: " + link + ". Cut 1 of: Ponder, Filler Golem.",
	} {
		text, failed := analyzeText(t, fixture.server(t), map[string]any{
			paramCommander: anTalrand, argDecklist: analysisDecklist(), paramBracket: bracket,
		})
		if failed {
			t.Fatalf("error result: %s", text)
		}
		assertContainsAll(t, text, want, "**Combos:** 1 in the deck")
		if strings.Contains(text, "Filler Golem (not on its EDHREC page)") {
			t.Errorf("a combo piece is a cut candidate:\n%s", text)
		}
	}
}

// TestHandleAnalyzeDeckUnexpectedEstimate guards against the API change that made every deck a bracket 1
// deck: an estimate in another format is reported, and the combos are still there.
func TestHandleAnalyzeDeckUnexpectedEstimate(t *testing.T) {
	t.Parallel()
	fixture := &analysisFixture{estimate: map[string]any{"bracketTag": "P", "cards": []any{}, "combos": []any{}}}
	text, failed := analyzeText(t, fixture.server(t), map[string]any{
		paramCommander: anTalrand, argDecklist: analysisDecklist(),
	})
	if failed {
		t.Fatalf("error result: %s", text)
	}
	assertContainsAll(t, text, "(default, the deck could not be estimated)", "unexpected response format",
		"**Combos:** 0 in the deck, 2 one card away")
	if strings.Contains(text, "Bracket 1") || strings.Contains(text, "Bracket now") {
		t.Errorf("output names a bracket the API did not give:\n%s", text)
	}
}

// TestHandleAnalyzeDeckWithoutOptionalSources checks that the analysis goes on when EDHREC and
// Commander Spellbook fail, and says what is missing.
func TestHandleAnalyzeDeckWithoutOptionalSources(t *testing.T) {
	t.Parallel()
	s := (&analysisFixture{}).server(t)
	s.edhrec = &edhrec.Client{BaseURL: jsonServer(t, http.StatusInternalServerError, nil)}
	s.spellbook = &spellbook.Client{BaseURL: jsonServer(t, http.StatusInternalServerError, nil)}
	res, err := s.handleAnalyzeDeck(t.Context(), toolRequest(map[string]any{
		paramCommander: anTalrand, argDecklist: analysisDecklist(),
	}))
	if err != nil {
		t.Fatal(err)
	}
	text := resultText(t, res)
	for _, want := range []string{
		"(default, the deck could not be estimated)", "No EDHREC data", "No bracket estimate", "No combos",
		"**Card draw: 1 of 10** for bracket 3. More:",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("output lacks %q:\n%s", want, text)
		}
	}
}
