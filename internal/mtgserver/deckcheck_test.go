package mtgserver

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/BlueMonday/go-scryfall"

	"github.com/nathanmartins/mtg-mcp/v4/internal/cardlookup"
)

// scryfallCardJSON is the subset of a Scryfall card object the validate_deck fixtures need.
type scryfallCardJSON struct {
	Object        string             `json:"object"`
	ID            string             `json:"id"`
	OracleID      string             `json:"oracle_id,omitempty"`
	Name          string             `json:"name"`
	TypeLine      string             `json:"type_line"`
	OracleText    string             `json:"oracle_text"`
	ColorIdentity []string           `json:"color_identity"`
	Legalities    map[string]string  `json:"legalities"`
	CardFaces     []scryfallFaceJSON `json:"card_faces,omitempty"`
}

type scryfallFaceJSON struct {
	Name     string `json:"name"`
	TypeLine string `json:"type_line"`
}

// fixtureCard renders a minimal Scryfall card object.
func fixtureCard(name, typeLine, oracle string, identity []string, legality string) *scryfallCardJSON {
	return &scryfallCardJSON{
		Object: "card", ID: strings.ReplaceAll(strings.ToLower(name), " ", "-"),
		Name: name, TypeLine: typeLine, OracleText: oracle,
		ColorIdentity: identity, Legalities: map[string]string{defaultFormat: legality},
	}
}

// deckCheckFixture emulates the two Scryfall endpoints validate_deck uses: /cards/named for the
// commander and /cards/collection for the decklist. Cards are looked up by lowercase name.
type deckCheckFixture struct {
	commander        *scryfallCardJSON
	partner          *scryfallCardJSON // answers /cards/named when asked for by its exact name
	cards            map[string]*scryfallCardJSON
	collectionStatus int
	collectionCalls  atomic.Int32
	// uncommon answers /cards/search for the cards whose Oracle ID the query names; searchStatus
	// makes every search fail.
	uncommon     []*scryfallCardJSON
	searchStatus int
}

func (f *deckCheckFixture) server(t *testing.T) *Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/cards/named"):
			if f.partner != nil && r.URL.Query().Get("fuzzy") == f.partner.Name {
				writeJSON(t, w, f.partner)
				return
			}
			if f.commander == nil {
				scryfallError(w, http.StatusNotFound)
				return
			}
			writeJSON(t, w, f.commander)
		case strings.HasSuffix(r.URL.Path, "/cards/collection"):
			f.collectionCalls.Add(1)
			if f.collectionStatus != 0 {
				scryfallError(w, f.collectionStatus)
				return
			}
			var req struct {
				Identifiers []struct {
					Name string `json:"name"`
				} `json:"identifiers"`
			}
			if err := json.UnmarshalRead(r.Body, &req); err != nil {
				t.Errorf("bad collection request: %v", err)
			}
			if len(req.Identifiers) > cardlookup.CollectionBatchSize {
				t.Errorf("collection request has %d identifiers, Scryfall accepts %d",
					len(req.Identifiers), cardlookup.CollectionBatchSize)
			}
			data, notFound := []*scryfallCardJSON{}, []map[string]string{}
			for _, id := range req.Identifiers {
				if card, ok := f.cards[strings.ToLower(id.Name)]; ok {
					data = append(data, card)
				} else {
					notFound = append(notFound, map[string]string{"name": id.Name})
				}
			}
			writeJSON(t, w, scryfallList(data, map[string]any{"not_found": notFound}))
		case strings.HasSuffix(r.URL.Path, "/cards/search"):
			f.search(t, w, r.URL.Query().Get("q"))
		default:
			t.Errorf("unexpected Scryfall request %s %s", r.Method, r.URL.Path)
		}
	}))
	t.Cleanup(ts.Close)

	client, err := scryfall.NewClient(scryfall.WithBaseURL(ts.URL), scryfall.WithLimiter(nil))
	if err != nil {
		t.Fatalf("failed to create scryfall test client: %v", err)
	}
	return &Server{scryfallClient: cardlookup.Wrap(client)}
}

func writeJSON(t *testing.T, w http.ResponseWriter, v any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.MarshalWrite(w, v); err != nil {
		t.Errorf("writing fixture: %v", err)
	}
}

// search answers a search for uncommon printings with the cards in f.uncommon that it names.
func (f *deckCheckFixture) search(t *testing.T, w http.ResponseWriter, query string) {
	t.Helper()
	if f.searchStatus != 0 {
		scryfallError(w, f.searchStatus)
		return
	}
	var data []*scryfallCardJSON
	for _, card := range f.uncommon {
		if strings.Contains(query, "oracleid:"+card.OracleID) {
			data = append(data, card)
		}
	}
	if len(data) == 0 {
		scryfallError(w, http.StatusNotFound)
		return
	}
	writeJSON(t, w, scryfallList(data, map[string]any{"total_cards": len(data)}))
}

func atraxa() *scryfallCardJSON {
	return fixtureCard(testAtraxa, "Legendary Creature — Phyrexian Angel Horror",
		"Flying, vigilance", []string{"W", "U", "B", "G"}, testLegal)
}

func validateDeck(t *testing.T, s *Server, commander, decklist string) string {
	t.Helper()
	res, err := s.handleValidateDeck(
		t.Context(),
		toolRequest(map[string]any{paramCommander: commander, argDecklist: decklist}),
	)
	if err != nil {
		t.Fatalf("handleValidateDeck() error = %v", err)
	}
	return resultText(t, res)
}

func TestHandleValidateDeckArguments(t *testing.T) {
	t.Parallel()
	fixture := &deckCheckFixture{commander: atraxa()}
	s := fixture.server(t)

	for name, args := range map[string]map[string]any{
		"missing commander": {"decklist": testDecklistSolRing},
		"missing decklist":  {defaultFormat: testAtraxaShort},
	} {
		res, _ := s.handleValidateDeck(t.Context(), toolRequest(args))
		if !res.IsError {
			t.Errorf("%s: expected an error result", name)
		}
	}

	missing := (&deckCheckFixture{}).server(t)
	res, _ := missing.handleValidateDeck(
		t.Context(),
		toolRequest(map[string]any{paramCommander: testUnknownCard, argDecklist: testDecklistSolRing}),
	)
	if !res.IsError {
		t.Error("expected an error result when the commander is not found")
	}
}

func TestHandleValidateDeckBatchesLookupsAndPassesALegalDeck(t *testing.T) {
	t.Parallel()
	fixture := &deckCheckFixture{commander: atraxa(), cards: map[string]*scryfallCardJSON{
		"forest": fixtureCard("Forest", "Basic Land — Forest", "({T}: Add {G}.)", nil, testLegal),
	}}
	var deck strings.Builder
	deck.WriteString("19 Forest\n")
	for i := range 80 {
		name := fmt.Sprintf("Test Card %d", i)
		fixture.cards[strings.ToLower(name)] = fixtureCard(name, "Creature — Elf", "", []string{"G"}, testLegal)
		_, _ = fmt.Fprintf(&deck, "1 %s\n", name)
	}

	text := validateDeck(t, fixture.server(t), testAtraxa, deck.String())

	// 81 distinct names: one batch of 75 and one of 6.
	if got := fixture.collectionCalls.Load(); got != 2 {
		t.Errorf("collection requests = %d, want 2", got)
	}
	for _, want := range []string{"**Deck Size:** 99 cards ✅", "No duplicates", "within the commander's color identity",
		"No banned or illegal cards", "Every card was found", "The deck passes every check", showDeckHint()} {
		if !strings.Contains(text, want) {
			t.Errorf("output missing %q\n%s", want, text)
		}
	}
}

func TestHandleValidateDeckReportsEveryProblem(t *testing.T) {
	t.Parallel()
	fixture := &deckCheckFixture{
		commander: atraxa(),
		cards: map[string]*scryfallCardJSON{
			testSolRingQuery: fixtureCard(testSolRing, "Artifact", "{T}: Add {C}{C}.", nil, testLegal),
			"lightning bolt": fixtureCard(
				testLightningBolt,
				"Instant",
				"Deal 3 damage.",
				[]string{"R"},
				testLegal,
			),
			"mana crypt":          fixtureCard(testManaCrypt, "Artifact", "", nil, testBanned),
			"ach! hans, run!":     fixtureCard("Ach! Hans, Run!", "Enchantment", "", []string{"R", "G"}, "not_legal"),
			"snow-covered forest": fixtureCard("Snow-Covered Forest", "Basic Snow Land — Forest", "", nil, testLegal),
			"relentless rats": fixtureCard("Relentless Rats", "Creature — Rat",
				"A deck can have any number of cards named Relentless Rats.", []string{"B"}, testLegal),
			"seven dwarves": fixtureCard("Seven Dwarves", "Creature — Dwarf",
				"A deck can have up to seven cards named Seven Dwarves.", []string{"R"}, testLegal),
		},
	}
	decklist := "2 Sol Ring\n1 Lightning Bolt\n1 Mana Crypt\n1 Ach! Hans, Run!\n1 Not A Real Card\n" +
		"3 Snow-Covered Forest\n12 Relentless Rats\n8 Seven Dwarves\n"

	text := validateDeck(t, fixture.server(t), testAtraxa, decklist)

	for _, want := range []string{
		"Sol Ring (x2)", "Seven Dwarves (x8)", // over the singleton / "up to seven" limits
		"Lightning Bolt (R)", "Seven Dwarves (R)", // outside W/U/B/G
		"Mana Crypt (banned)", "Ach! Hans, Run! (not legal in Commander)",
		"Not A Real Card",
		"should be 99 cards",
		"**Result:** ❌",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("output missing %q\n%s", want, text)
		}
	}
	for _, unwanted := range []string{"Snow-Covered Forest (x", "Relentless Rats (x", showDeckHint()} {
		if strings.Contains(text, unwanted) {
			t.Errorf("output wrongly flags %q\n%s", unwanted, text)
		}
	}
	// Lists are sorted, so the output is stable between calls.
	if strings.Index(text, "Lightning Bolt (R)") > strings.Index(text, "Seven Dwarves (R)") {
		t.Errorf("color identity list is not sorted\n%s", text)
	}
}

// TestHandleValidateDeckListedCommanders covers decklists that repeat the commanders, which must
// neither hide surplus cards nor count as second copies.
func TestHandleValidateDeckListedCommanders(t *testing.T) {
	t.Parallel()
	const (
		passes  = "The deck passes every check"
		note    = "Commanders listed in the decklist are counted separately"
		sizeErr = "should be 99 cards plus commander"
		pairErr = "should be 98 cards plus two commanders"
	)
	tymna := fixtureCard(testTymna, typeLegendaryHuman, textPartner, []string{"B", "W"}, testLegal)
	kraum := fixtureCard(testKraum, typeLegendaryHuman, textPartner, []string{"R", "U"}, testLegal)
	for name, tt := range map[string]struct {
		partner        *scryfallCardJSON
		decklist       string
		want, unwanted []string
	}{
		"not listed":           {nil, "99 Forest", []string{passes}, []string{note}},
		"listed":               {nil, "1 " + testTymna + "\n99 Forest", []string{note, "99 cards ✅", passes}, nil},
		"100 other cards":      {nil, "100 Forest", []string{sizeErr}, []string{note, passes}},
		"listed, one short":    {nil, "1 " + testTymna + "\n98 Forest", []string{note, sizeErr}, []string{passes}},
		"listed twice":         {nil, "2 " + testTymna + "\n98 Forest", []string{testTymna + " (x2)"}, []string{passes}},
		"both listed":          {kraum, "1 " + testTymna + "\n1 " + testKraum + "\n98 Forest", []string{note, passes}, nil},
		"one of two listed":    {kraum, "1 " + testKraum + "\n98 Forest", []string{note, passes}, nil},
		"two, 100 other cards": {kraum, "100 Forest", []string{pairErr}, []string{note, passes}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fixture := &deckCheckFixture{commander: tymna, partner: tt.partner, cards: map[string]*scryfallCardJSON{
				cardlookup.Key(testForest): fixtureCard(testForest, "Basic Land — Forest", "", nil, testLegal),
				cardlookup.Key(testTymna):  tymna,
				cardlookup.Key(testKraum):  kraum,
			}}
			var text string
			if tt.partner == nil {
				text = validateDeck(t, fixture.server(t), testTymna, tt.decklist)
			} else {
				text = validatePair(t, fixture, tt.decklist)
			}
			assertContainsAll(t, text, tt.want...)
			for _, unwanted := range tt.unwanted {
				if strings.Contains(text, unwanted) {
					t.Errorf("output wrongly contains %q\n%s", unwanted, text)
				}
			}
		})
	}
}

func TestHandleValidateDeckCommanderNotLegal(t *testing.T) {
	t.Parallel()
	fixture := &deckCheckFixture{
		commander: fixtureCard(testTymna, typeLegendaryHuman, "", nil, "not_legal"),
		cards: map[string]*scryfallCardJSON{
			cardlookup.Key(testForest): fixtureCard(testForest, "Basic Land — Forest", "", nil, testLegal),
		},
	}
	assertContainsAll(t, validateDeck(t, fixture.server(t), testTymna, "99 Forest"),
		"Your commander "+testTymna+" is not legal in Commander format", "Found 1 problem")
}

// The fixture knows the card by its front face only, as Scryfall's collection endpoint does.
func TestHandleValidateDeckMatchesDoubleFacedCards(t *testing.T) {
	t.Parallel()
	delver := fixtureCard("Delver of Secrets // Insectile Aberration", "Creature — Human Wizard // Creature — Insect",
		"", []string{"U"}, testLegal)
	delver.CardFaces = []scryfallFaceJSON{
		{Name: testDelver, TypeLine: "Creature — Human Wizard"},
		{Name: testInsectileAberration, TypeLine: "Creature — Human Insect"},
	}
	fixture := &deckCheckFixture{commander: atraxa(), cards: map[string]*scryfallCardJSON{"delver of secrets": delver}}

	s := fixture.server(t)
	for _, name := range []string{testDelver, delver.Name} {
		if text := validateDeck(t, s, testAtraxa, "1 "+name); !strings.Contains(text, "Every card was found") {
			t.Errorf("%q should be found\n%s", name, text)
		}
	}
}

// TestLookupCardsFindsShadowedSplitCards covers a card whose front face shares its name with another
// card: the collection endpoint answers "Armed" with that card, and only "Dangerous" with the split card.
func TestLookupCardsFindsShadowedSplitCards(t *testing.T) {
	t.Parallel()
	const splitName = "Armed // Dangerous"
	shadow := fixtureCard("Armed", "Card", "", nil, "not_legal")
	split := fixtureCard(splitName, "Sorcery // Sorcery", "", []string{"G", "R"}, testLegal)
	split.CardFaces = []scryfallFaceJSON{{Name: "Armed"}, {Name: "Dangerous"}}
	ring := fixtureCard(testSolRing, "Artifact", "", nil, testLegal)

	for name, tt := range map[string]struct {
		names       []string
		unknown     []string
		wantRequest int32
	}{
		"shadowed":                  {[]string{testSolRing, splitName}, nil, 2},
		"nothing missing":           {[]string{testSolRing}, nil, 1},
		"single-faced name unknown": {[]string{testSolRing, testUnknownCard}, []string{testUnknownCard}, 1},
		"back face of another card": {[]string{"Nope // Dangerous"}, []string{"Nope // Dangerous"}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fixture := &deckCheckFixture{cards: map[string]*scryfallCardJSON{
				"armed": shadow, "dangerous": split, strings.ToLower(testSolRing): ring,
			}}
			cards, unknown, err := fixture.server(t).scryfallClient.Lookup(t.Context(), tt.names)
			if err != nil || !slices.Equal(unknown, tt.unknown) {
				t.Fatalf("unknown names = %q, error %v; want %q", unknown, err, tt.unknown)
			}
			for _, name := range tt.names {
				if slices.Contains(tt.unknown, name) {
					continue
				}
				if got := cards[cardlookup.Key(name)].Name; got != name {
					t.Errorf("%q was resolved to %q", name, got)
				}
			}
			if got := fixture.collectionCalls.Load(); got != tt.wantRequest {
				t.Errorf("made %d collection requests, want %d", got, tt.wantRequest)
			}
		})
	}
}

func TestHandleValidateDeckRejectsIneligibleCommander(t *testing.T) {
	t.Parallel()
	fixture := &deckCheckFixture{commander: fixtureCard("Urza's Ruinous Blast", "Legendary Sorcery",
		"(You may cast a legendary sorcery only if you control a legendary creature or planeswalker.)",
		[]string{"W"}, testLegal)}

	text := validateDeck(t, fixture.server(t), "Urza's Ruinous Blast", testDecklistSolRing)

	if !strings.Contains(text, "cannot be a commander") {
		t.Errorf("a Legendary Sorcery must not pass as a commander\n%s", text)
	}
}

func TestHandleValidateDeckStillChecksSingletonWhenLookupFails(t *testing.T) {
	t.Parallel()
	fixture := &deckCheckFixture{commander: atraxa(), collectionStatus: http.StatusInternalServerError}

	text := validateDeck(t, fixture.server(t), testAtraxa, "2 Sol Ring\n4 Snow-Covered Forest")

	for _, want := range []string{"Could not check color identity or card legality", "Sol Ring (x2)"} {
		if !strings.Contains(text, want) {
			t.Errorf("output missing %q\n%s", want, text)
		}
	}
	if strings.Contains(text, "Snow-Covered Forest (x") {
		t.Errorf("snow-covered basics are exempt even without card data\n%s", text)
	}
}

func TestCommanderEligible(t *testing.T) {
	t.Parallel()
	power := "4"
	tests := []struct {
		name string
		card scryfall.Card
		want bool
	}{
		{"legendary creature", scryfall.Card{TypeLine: "Legendary Creature — Elf"}, true},
		{"legendary vehicle", scryfall.Card{TypeLine: "Legendary Artifact — Vehicle"}, true},
		{"spacecraft with power", scryfall.Card{TypeLine: "Legendary Artifact — Spacecraft", Power: &power}, true},
		{"spacecraft without power", scryfall.Card{TypeLine: "Legendary Artifact — Spacecraft"}, false},
		{"legendary sorcery", scryfall.Card{TypeLine: "Legendary Sorcery"}, false},
		{"legendary land", scryfall.Card{TypeLine: "Legendary Land"}, false},
		{"nonlegendary creature", scryfall.Card{TypeLine: "Creature — Elf"}, false},
		{"planeswalker that says so", scryfall.Card{
			TypeLine: "Legendary Planeswalker — Teferi", OracleText: "Teferi can be your commander.",
		}, true},
		{
			"double-faced, judged by front face",
			scryfall.Card{
				TypeLine: "Legendary Creature — Human // Legendary Planeswalker — Nissa",
				CardFaces: []scryfall.CardFace{
					{TypeLine: "Legendary Creature — Elf"},
					{TypeLine: "Legendary Planeswalker"},
				},
			},
			true,
		},
	}
	for _, tt := range tests {
		if got := commanderEligible(tt.card); got != tt.want {
			t.Errorf("%s: commanderEligible() = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestAllowedCopies(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		card scryfall.Card
		want int
	}{
		{"ordinary card", scryfall.Card{TypeLine: "Artifact"}, 1},
		{"basic land", scryfall.Card{TypeLine: "Basic Land — Forest"}, unlimitedCopies},
		{"snow basic", scryfall.Card{TypeLine: "Basic Snow Land — Island"}, unlimitedCopies},
		{"any number", scryfall.Card{OracleText: "A deck can have any number of cards named Relentless Rats."},
			unlimitedCopies},
		{"up to seven", scryfall.Card{OracleText: "A deck can have up to seven cards named Seven Dwarves."}, 7},
		{"up to nine", scryfall.Card{OracleText: "A deck can have up to nine cards named Nazgûl."}, 9},
	}
	for _, tt := range tests {
		if got := allowedCopies(tt.card, 1); got != tt.want {
			t.Errorf("%s: allowedCopies() = %d, want %d", tt.name, got, tt.want)
		}
	}
}
