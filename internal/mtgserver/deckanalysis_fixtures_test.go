package mtgserver

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	scryfall "github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/archidekt"
	"github.com/nathanmartins/mtg-mcp/v4/cardlookup"
	"github.com/nathanmartins/mtg-mcp/v4/cardtags"
	"github.com/nathanmartins/mtg-mcp/v4/edhrec"
	"github.com/nathanmartins/mtg-mcp/v4/formats"
	"github.com/nathanmartins/mtg-mcp/v4/spellbook"
)

// analyzeText runs analyze_deck on the fixture deck and returns the text and whether it is an error.
func analyzeText(t *testing.T, s *Server, args map[string]any) (string, bool) {
	t.Helper()
	res, err := s.handleAnalyzeDeck(t.Context(), toolRequest(args))
	if err != nil {
		t.Fatal(err)
	}
	return resultText(t, res), res.IsError
}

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

// gladiator returns Gladiator, a format of 100-card singleton decks without a commander.
func gladiator(t *testing.T) formats.Format {
	t.Helper()
	format, ok := formats.FromArchidekt(21)
	if !ok || format.HasCommander {
		t.Fatalf("Archidekt format 21 = %+v, want Gladiator", format)
	}
	return format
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
	// estimate replaces the bracket estimate of the deck, if set.
	estimate any
	// included holds the combos the deck contains.
	included []spellbook.Variant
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
			if f.estimate != nil {
				encodeJSON(t, w, f.estimate)
				return
			}
			var reasons []spellbook.BracketReason
			if slices.ContainsFunc(deck.Main, func(card spellbook.DeckCard) bool { return card.Card == anRhystic }) {
				reasons = append(reasons, spellbook.BracketReason{
					Rule: "game_changers", NotAllowed: []int{1, 2}, Cards: []string{anRhystic},
				})
			}
			encodeJSON(t, w, estimateJSON(reasons...))
		case pathFindMyCombos:
			encodeJSON(t, w, map[string]any{countField: 2, resultsField: map[string]any{
				identityField: "U",
				"included":    f.included,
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
