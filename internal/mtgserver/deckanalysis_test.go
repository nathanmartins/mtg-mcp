package mtgserver

import (
	"encoding/json/v2"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/internal/cardlookup"
	"github.com/nathanmartins/mtg-mcp/v4/internal/cardrules"
	"github.com/nathanmartins/mtg-mcp/v4/internal/cardtags"
	"github.com/nathanmartins/mtg-mcp/v4/internal/edhrec"
	"github.com/nathanmartins/mtg-mcp/v4/internal/spellbook"
)

// Cards of the analyze_deck fixture: a mono-blue deck and the cards EDHREC suggests for it.
const (
	anTalrand      = "Talrand, Sky Summoner"
	anCoralAtoll   = "Coral Atoll"
	anWilds        = "Evolving Wilds"
	anCounterspell = "Counterspell"
	anPonder       = "Ponder"
	anRhystic      = "Rhystic Study"
	anFiller       = "Filler Golem"
	anRemora       = "Mystic Remora"
	anPongify      = "Pongify"
	anSignet       = "Arcane Signet"
	anBolt         = "Lightning Bolt"
	anCrypt        = "Mana Crypt"
	anHalimar      = "Halimar Depths"
	anReversal     = "Dramatic Reversal"
	anPiece        = "Third Piece"
	// countField is the number of combos in a /find-my-combos answer.
	countField = "count"
	// resultsField holds the groups of combos in that answer.
	resultsField = "results"
)

// analysisCard renders a Scryfall card with the fields analyze_deck reads.
func analysisCard(name, typeLine, cost string, value float64, text string, identity, produced []string,
	usd string,
) map[string]any {
	return map[string]any{
		"id": "id-" + name, "oracle_id": "oracle-" + name, paramName: name,
		"type_line": typeLine, "mana_cost": cost, "cmc": value, "oracle_text": text,
		"color_identity": identity, "produced_mana": produced, "prices": scryfallPrices(usd, ""),
		"legalities": map[string]string{defaultFormat: testLegal},
	}
}

func scryfallPrices(usd, eur string) map[string]string {
	return map[string]string{"usd": usd, "eur": eur}
}

func analysisCards() map[string]map[string]any {
	blue := []string{"U"}
	cards := map[string]map[string]any{
		anTalrand: analysisCard(
			anTalrand, "Legendary Creature — Merfolk Wizard", "{2}{U}{U}", 4, "", blue, nil, "1.00"),
		testIsland: analysisCard(
			testIsland, "Basic Land — Island", "", 0, "", nil, blue, "0.10"),
		anCoralAtoll: analysisCard(
			anCoralAtoll, "Land", "", 0, "This land enters tapped.", blue, blue, "0.20"),
		anWilds: analysisCard(
			anWilds, "Land", "", 0, "Search your library for a basic land card.", nil, nil, ""),
		testSolRing: analysisCard(
			testSolRing, "Artifact", "{1}", 1, "Add {C}{C}.", nil, []string{"C"}, "2.00"),
		anCounterspell: analysisCard(
			anCounterspell, "Instant", "{U}{U}", 2, "Counter target spell.", blue, nil, "1.50"),
		anPonder: analysisCard(
			anPonder, "Sorcery", "{U}", 1, "Draw a card.", blue, nil, "3.00"),
		anRhystic: analysisCard(
			anRhystic, "Enchantment", "{2}{U}", 3, "", blue, nil, "40.00"),
		anFiller: analysisCard(
			anFiller, "Artifact Creature — Golem", "{5}", 5, "", nil, nil, "0.25"),
		anRemora: analysisCard(
			anRemora, "Enchantment", "{U}", 1, "", blue, nil, "10.00"),
		anPongify: analysisCard(
			anPongify, "Instant", "{U}", 1, "", blue, nil, "0.50"),
		anSignet: analysisCard(
			anSignet, "Artifact", "{2}", 2, "", nil, blue, "0.50"),
		anBolt: analysisCard(
			anBolt, "Instant", "{R}", 1, "", []string{"R"}, nil, "1.00"),
		anCrypt: analysisCard(
			anCrypt, "Artifact", "{0}", 0, "", nil, []string{"C"}, "200.00"),
		anHalimar: analysisCard(
			anHalimar, "Land", "", 0, "This land enters tapped.", blue, blue, "0.30"),
		testMountain: analysisCard(
			testMountain, "Basic Land — Mountain", "", 0, "", nil, []string{"R"}, "0.10"),
	}
	cards[anRhystic]["game_changer"] = true
	cards[anRhystic]["prices"] = scryfallPrices("40.00", "35.00")
	cards[testSolRing]["prices"] = scryfallPrices("2.00", "1.80")
	cards[anCrypt]["legalities"] = map[string]string{defaultFormat: "banned"}
	return cards
}

// analysisTagData tags the fixture cards: draw below card advantage, and cantrips below it.
func analysisTagData() string {
	line := func(id, slug, parents string, cards ...string) string {
		var taggings []string
		for _, card := range cards {
			taggings = append(taggings, `{"oracle_id":"oracle-`+card+`"}`)
		}
		return `{"id":"` + id + `","slug":"` + slug + `","label":"` + slug + `","parent_ids":[` + parents +
			`],"aliases":[],"taggings":[` + strings.Join(taggings, ",") + "]}\n"
	}
	return line("1", "ramp", "", testSolRing, anSignet) +
		line("2", "card-advantage", "") +
		line("3", "draw", `"2"`, anRhystic, anRemora) +
		line("4", "cantrip", `"3"`, anPonder) +
		line("5", "counterspell", "", anCounterspell) +
		line("6", "spot-removal", "", anPongify)
}

// analysisFixture serves Scryfall, EDHREC and Commander Spellbook for analyze_deck and counts the
// requests to each.
type analysisFixture struct {
	named, collection, edhrec, spellbook atomic.Int32
}

func (f *analysisFixture) server(t *testing.T) *Server {
	t.Helper()
	cards := analysisCards()
	scryfallServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/cards/named"):
			f.named.Add(1)
			writeJSON(t, w, cards[anTalrand])
		case strings.HasSuffix(r.URL.Path, "/cards/collection"):
			f.collection.Add(1)
			var req struct {
				Identifiers []struct {
					Name string `json:"name"`
				} `json:"identifiers"`
			}
			if err := json.UnmarshalRead(r.Body, &req); err != nil {
				t.Errorf("bad collection request: %v", err)
			}
			data := []map[string]any{}
			for _, id := range req.Identifiers {
				if card, ok := cards[id.Name]; ok {
					data = append(data, card)
				}
			}
			writeJSON(t, w, scryfallList(data, nil))
		default:
			t.Errorf("unexpected Scryfall request %s", r.URL.Path)
		}
	}))
	t.Cleanup(scryfallServer.Close)
	client, err := scryfall.NewClient(scryfall.WithBaseURL(scryfallServer.URL), scryfall.WithLimiter(nil))
	if err != nil {
		t.Fatal(err)
	}

	views := []edhrec.CardView{}
	for name, decks := range map[string]int{
		testSolRing: 900, anRhystic: 800, anRemora: 700, anPongify: 600, anSignet: 500, anBolt: 950,
		anCrypt: 990, anHalimar: 450, anPonder: 300,
	} {
		views = append(views, edhrec.CardView{Name: name, NumDecks: decks, PotentialDecks: 1000})
	}
	edhrecServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		f.edhrec.Add(1)
		page := edhrec.Response{}
		page.Container.JSONDict.Card = edhrec.CardInfo{Name: anTalrand, NumDecks: 1000}
		page.Container.JSONDict.CardLists = []edhrec.CardList{{Header: "Top Cards", CardViews: views}}
		encodeJSON(t, w, page)
	}))
	t.Cleanup(edhrecServer.Close)

	tags, err := cardtags.Parse(strings.NewReader(analysisTagData()))
	if err != nil {
		t.Fatal(err)
	}
	return &Server{
		scryfallClient: cardlookup.Wrap(client),
		edhrec:         &edhrec.Client{BaseURL: edhrecServer.URL},
		spellbook:      f.spellbookServer(t),
		cardTags:       cardtags.NewSeededCache(tags),
	}
}

// spellbookServer rates Rhystic Study a Game Changer and offers a two-card and a three-card combo,
// each one card away.
func (f *analysisFixture) spellbookServer(t *testing.T) *spellbook.Client {
	t.Helper()
	combo := func(id string, cards ...string) spellbook.Variant {
		variant := spellbook.Variant{ID: id, Identity: "U", Legalities: spellbook.Legalities{Commander: true},
			Produces: []spellbook.FeatureCount{{Feature: spellbook.NamedRef{Name: "Infinite mana"}}}}
		for _, card := range cards {
			variant.Uses = append(variant.Uses, spellbook.CardUse{Card: spellbook.NamedRef{Name: card}, Quantity: 1})
		}
		return variant
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.spellbook.Add(1)
		var deck spellbook.Deck
		if err := json.UnmarshalRead(r.Body, &deck); err != nil {
			t.Errorf("bad request body: %v", err)
		}
		switch r.URL.Path {
		case "/estimate-bracket":
			cards := []spellbook.ClassifiedCard{}
			for _, card := range slices.Concat(deck.Commanders, deck.Main) {
				cards = append(cards, spellbook.ClassifiedCard{
					Card: spellbook.NamedRef{Name: card.Card}, Quantity: card.Quantity,
					GameChanger: card.Card == anRhystic,
				})
			}
			encodeJSON(t, w, spellbook.Estimate{BracketTag: spellbook.TagPowerful, Cards: cards})
		case "/find-my-combos":
			encodeJSON(t, w, map[string]any{countField: 2, resultsField: map[string]any{
				"identity": "U",
				"almostIncluded": []spellbook.Variant{
					combo("two", anCounterspell, anReversal), combo("three", anPonder, anFiller, anPiece),
				},
			}})
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	t.Cleanup(ts.Close)
	return &spellbook.Client{BaseURL: ts.URL}
}

func analysisDecklist() string {
	return "8 Island\n1 Coral Atoll\n1 Evolving Wilds\n1 Sol Ring\n1 Counterspell\n1 Ponder\n1 Rhystic Study\n" +
		"1 Filler Golem\n1 Notacard"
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
					"not counted, without a price: 7 cards (Island, Coral Atoll, Evolving Wilds, Counterspell, Ponder, …)",
				"- **Price, TCGplayer:** $48.75; most expensive: Rhystic Study $40.00",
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
		"(default, the deck could not be estimated)", "No EDHREC data", "No bracket estimate or combos",
		"**Card draw: 1 of 10** for bracket 3. More:",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("output lacks %q:\n%s", want, text)
		}
	}
}

func TestPips(t *testing.T) {
	t.Parallel()
	format := func(counts map[scryfall.Color]int) string {
		var out strings.Builder
		for _, color := range cardrules.WUBRG() {
			if counts[color] > 0 {
				out.WriteString(strings.Repeat(string(color), counts[color]))
			}
		}
		return out.String()
	}
	for cost, want := range map[string]string{
		"{2}{U}{U}":     "UU",
		"{X}{G}{G}{G}":  "GGG",
		"{W/U}{B/P}{C}": "",
		"{1}{B}{W}":     "WB",
	} {
		if got := format(pips(scryfall.Card{ManaCost: cost})); got != want {
			t.Errorf("pips(%s) = %s, want %s", cost, got, want)
		}
	}
	faces := scryfall.Card{ManaCost: "{R} // {G}", CardFaces: []scryfall.CardFace{{ManaCost: "{R}"}, {ManaCost: "{G}"}}}
	if got := format(pips(faces)); got != "R" {
		t.Errorf("a double-faced card counts its front face only, got %s", got)
	}
}

func TestLandColorsAndTapState(t *testing.T) {
	t.Parallel()
	identity := []scryfall.Color{scryfall.ColorBlue, scryfall.ColorBlack}
	tests := []struct {
		text     string
		produced []scryfall.Color
		colors   string
		state    tapState
	}{
		{"{T}: Add {U}.", []scryfall.Color{scryfall.ColorBlue}, "U", entersUntapped},
		{
			"This land enters tapped.", []scryfall.Color{scryfall.ColorBlue, scryfall.ColorBlack}, "UB",
			entersTappedAlways,
		},
		{"Islandwalk", nil, "", entersUntapped},
		{"Search your library for an Island or Swamp card, put it onto the battlefield.", nil, "UB", entersUntapped},
		{"This land enters tapped. When it enters, search your library for a basic land card.", nil, "UB",
			entersTappedAlways},
		{"As this land enters, you may pay 2 life. If you don't, it enters tapped.", nil, "", entersTappedSometimes},
		{"This land enters tapped unless you control an Island.", nil, "", entersTappedSometimes},
		{"Glacial Fortress enters the battlefield tapped unless you control a Plains or an Island.", nil, "",
			entersTappedSometimes},
	}
	for _, tt := range tests {
		card := scryfall.Card{OracleText: tt.text, ProducedMana: tt.produced}
		colors := landColors(card, identity)
		slices.Sort(colors)
		var letters strings.Builder
		for _, color := range []scryfall.Color{scryfall.ColorBlue, scryfall.ColorBlack} {
			if slices.Contains(colors, color) {
				letters.WriteString(string(color))
			}
		}
		if letters.String() != tt.colors || len(colors) != len(tt.colors) {
			t.Errorf("landColors(%q) = %v, want %s", tt.text, colors, tt.colors)
		}
		if got := landTapState(card); got != tt.state {
			t.Errorf("landTapState(%q) = %d, want %d", tt.text, got, tt.state)
		}
	}
}

func TestRoleTargets(t *testing.T) {
	t.Parallel()
	blue := []scryfall.Color{scryfall.ColorBlue}
	green := []scryfall.Color{scryfall.ColorGreen}
	var counterspells, wipes deckRole
	for _, role := range deckRoles() {
		switch role.name {
		case roleCounters:
			counterspells = role
		case roleWipes:
			wipes = role
		}
	}
	for _, tt := range []struct {
		role     deckRole
		bracket  int
		identity []scryfall.Color
		want     int
	}{
		{counterspells, 4, blue, 4},
		{counterspells, 4, green, 0}, // no target without blue
		{counterspells, 1, blue, 0},
		{wipes, 3, green, 3},
		{wipes, 5, green, 0},
	} {
		if got := tt.role.target(tt.bracket, tt.identity); got != tt.want {
			t.Errorf("%s target in bracket %d for %v = %d, want %d",
				tt.role.name, tt.bracket, tt.identity, got, tt.want)
		}
	}
	for bracket := minBracket; bracket <= maxBracket; bracket++ {
		if low, high := landRange(bracket); low >= high || maxTappedLands(bracket) < 0 {
			t.Errorf("bracket %d: land range %d-%d, tapped lands %d", bracket, low, high, maxTappedLands(bracket))
		}
	}
}

// TestCardsWithALandFace checks that a modal double-faced card with a land back is neither hard to
// cast nor a cut candidate: it can always be played as a land.
func TestCardsWithALandFace(t *testing.T) {
	t.Parallel()
	tags, err := cardtags.Parse(strings.NewReader(analysisTagData()))
	if err != nil {
		t.Fatal(err)
	}
	const sorcery = "Sorcery"
	blue := []scryfall.Color{scryfall.ColorBlue}
	island := scryfall.Card{Name: testIsland, TypeLine: "Basic Land — Island", ProducedMana: blue}
	spell := func(name string, faces ...scryfall.CardFace) scryfall.Card {
		return scryfall.Card{Name: name, TypeLine: sorcery, ManaCost: "{U}{U}{U}", CMC: 3, CardFaces: faces}
	}
	modal := spell("Front // Back",
		scryfall.CardFace{Name: "Front", TypeLine: sorcery, ManaCost: "{U}{U}{U}"},
		scryfall.CardFace{Name: "Back", TypeLine: "Land"})
	modal.Layout = scryfall.LayoutModalDFC
	transforming := spell("Quest // Reward", modal.CardFaces...)
	transforming.Layout = scryfall.LayoutTransform
	analysis := &deckAnalysis{
		identity: blue, target: 3, tags: tags, edhrecSet: true,
		cards: []deckCard{
			{card: island, copies: 10, land: true}, {card: modal, copies: 1}, {card: spell("Plain Spell"), copies: 1},
			{card: transforming, copies: 1},
		},
	}
	wastes := scryfall.Card{Name: "Wastes", TypeLine: "Basic Land", ProducedMana: []scryfall.Color{"C"}}
	analysis.cards = append(analysis.cards, deckCard{card: wastes, copies: 25, land: true},
		deckCard{card: scryfall.Card{Name: "Filler", CMC: 2}, copies: 61})
	stats := analysis.manaStats()
	if len(stats.hardCasts) != 2 || stats.hardCasts[0].name != "Plain Spell" ||
		stats.hardCasts[1].name != transforming.Name {
		t.Errorf("hard casts = %+v, want all but the modal card", stats.hardCasts)
	}
	for _, cut := range analysis.cutCandidates() {
		if strings.HasPrefix(cut, "Front") {
			t.Errorf("cut candidates include the modal card: %v", analysis.cutCandidates())
		}
	}
}

// TestSuggesterTwoCardCombos checks that a popular card is not suggested where it would complete a
// combo of two cards that the bracket rules out.
func TestSuggesterTwoCardCombos(t *testing.T) {
	t.Parallel()
	missing := func(name string, pieces int) spellbook.DeckCombo {
		return spellbook.DeckCombo{
			Uses: []spellbook.CardUse{{Quantity: pieces}}, Missing: name,
		}
	}
	var popular []popularCard
	for _, name := range []string{anReversal, anPiece} {
		popular = append(popular, popularCard{name: name, card: &scryfall.Card{
			Name: name, Legalities: scryfall.Legalities{Commander: scryfall.LegalityLegal},
		}})
	}
	for target, want := range map[int]int{3: 1, 4: 2} {
		analysis := &deckAnalysis{popular: popular, target: target, combos: &spellbook.DeckCombos{
			MissingOne: []spellbook.DeckCombo{missing(anReversal, 2), missing(anPiece, 3)},
		}}
		picked := analysis.newSuggester().pick(len(popular), func(scryfall.Card) bool { return true })
		if len(picked) != want || picked[len(picked)-1].name != anPiece {
			t.Errorf("bracket %d: picked %v, want %d cards", target, picked, want)
		}
	}
}

// TestSuggesterFastMana checks that suggestions keep to the target's limits on Game Changers and on
// the permanent fast mana among them.
func TestSuggesterFastMana(t *testing.T) {
	t.Parallel()
	card := func(name string, gameChanger bool) scryfall.Card {
		return scryfall.Card{
			Name: name, GameChanger: &gameChanger,
			Legalities: scryfall.Legalities{Commander: scryfall.LegalityLegal},
		}
	}
	deck := []deckCard{{card: card("Mana Vault", true), copies: 1}, {card: card("Ancient Tomb", true), copies: 1}}
	var popular []popularCard
	for _, c := range []scryfall.Card{
		card("Mox Diamond", true), card("Chrome Mox", true), card(anRhystic, true), card(testSolRing, false),
	} {
		popular = append(popular, popularCard{name: c.Name, inclusion: 1, card: &c})
	}
	// A commander that is a Game Changer uses up a slot as well.
	withCommander := &deckAnalysis{
		cards: deck, commanders: []scryfall.Card{card("Tergrid", true)}, popular: popular, target: 3,
	}
	for _, picked := range withCommander.newSuggester().pick(1, func(scryfall.Card) bool { return true }) {
		if picked.name != testSolRing {
			t.Errorf("picked %s beside a Game Changer commander, want %s", picked.name, testSolRing)
		}
	}
	for target, want := range map[int][]string{
		2: {testSolRing},
		3: {anRhystic, testSolRing},
		4: {"Mox Diamond", anRhystic, testSolRing},
		5: {"Mox Diamond", "Chrome Mox", anRhystic, testSolRing},
	} {
		analysis := &deckAnalysis{cards: deck, popular: popular, target: target}
		var got []string
		for _, picked := range analysis.newSuggester().pick(len(popular), func(scryfall.Card) bool { return true }) {
			got = append(got, picked.name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("bracket %d: picked %q, want %q", target, got, want)
		}
	}
}
