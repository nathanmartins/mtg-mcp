package mtgserver

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mark3labs/mcp-go/server"

	"github.com/nathanmartins/mtg-mcp/v4/archidekt"
	"github.com/nathanmartins/mtg-mcp/v4/cardtags"
	"github.com/nathanmartins/mtg-mcp/v4/decklist"
	"github.com/nathanmartins/mtg-mcp/v4/edhrec"
	"github.com/nathanmartins/mtg-mcp/v4/formats"
	"github.com/nathanmartins/mtg-mcp/v4/moxfield"
)

const (
	testKraum         = "Kraum, Ludevic's Opus"
	testMoxfieldURL   = "https://moxfield.com/decks/abc123"
	testArchidektURL  = "https://archidekt.com/decks/12345"
	testArchidektPath = "/decks/12345/"
	testCommanderCat  = "Commander"
	testPairDeckName  = "Blue Farm"
)

func TestParseDeckLink(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		testMoxfieldURL:                                                testMoxfieldURL,
		"http://www.moxfield.com/decks/abc123/":                        testMoxfieldURL,
		"moxfield.com/decks/abc123/primer?tab=x#top":                   testMoxfieldURL,
		"https://MOXFIELD.com/decks/j-0aJl_uOUm9":                      "https://moxfield.com/decks/j-0aJl_uOUm9",
		testArchidektURL:                                               testArchidektURL,
		"https://www.archidekt.com/decks/12345/blue_farm?view=text#c1": testArchidektURL,
		"archidekt.com/decks/12345":                                    testArchidektURL,

		// Not a link to a deck page.
		"abc123":                                "",
		"12345":                                 "",
		"https://moxfield.com/":                 "",
		"https://moxfield.com/decks/":           "",
		"https://moxfield.com/users/abc123":     "",
		"https://moxfield.com/x/decks/abc123":   "",
		"https://archidekt.com/decks/abc":       "",
		"https://archidekt.com/decks/-5":        "",
		"https://archidekt.com/search/12345":    "",
		"ftp://moxfield.com/decks/abc123":       "",
		"file:///decks/abc123":                  "",
		"https://moxfield.com/decks/%2e%2e":     "",
		"https://moxfield.com/decks/a%2F..%2Fb": testMoxfieldURLFor("a"),
		"https://[moxfield.com/decks/abc123":    "",

		// Not one of the two sites, however similar.
		"https://example.org/decks/12345":                             "",
		"https://moxfield.com.example.org/decks/abc123":               "",
		"https://notmoxfield.com/decks/abc123":                        "",
		"https://evil-archidekt.com/decks/12345":                      "",
		"https://archidekt.com.evil.test/decks/12345":                 "",
		"https://moxfield.com@example.org/decks/abc123":               "",
		"https://user@moxfield.com/decks/abc123":                      "",
		"https://api.moxfield.com/decks/abc123":                       "",
		"https://moxfield.com:8443/decks/abc123":                      "",
		"https://example.org/?next=https://moxfield.com/decks/abc123": "",
		"https://m\u043exfield.com/decks/abc123":                      "", // Cyrillic o
		"http://127.0.0.1/decks/12345":                                "",
	} {
		link, err := parseDeckLink(raw)
		if link.url != want || (err != nil) != (want == "") {
			t.Errorf("parseDeckLink(%q) = %q, %v; want %q", raw, link.url, err, want)
		}
		if err != nil && !strings.Contains(err.Error(), paramDeckURL) {
			t.Errorf("the error for %q does not name the argument: %v", raw, err)
		}
	}
}

func testMoxfieldURLFor(id string) string {
	return "https://moxfield.com/decks/" + id
}

func cards(names ...string) []decklist.Card {
	list := make([]decklist.Card, len(names))
	for i, name := range names {
		list[i] = decklist.Card{Name: name, Quantity: 1}
	}
	return list
}

func TestNewLinkedDeckArgs(t *testing.T) {
	t.Parallel()
	const delverFull = testDelver + " // " + testInsectileAberration
	for name, tt := range map[string]struct {
		deck               decklist.Deck
		commander, partner string
		wantCommanders     []string
		wantMain           []string
		wantSeparated      bool
		wantErr            string
	}{
		"quantities": {
			deck: decklist.Deck{
				Commanders: cards(testAtraxa), Main: []decklist.Card{{Name: testIsland, Quantity: 3}, {Name: testSolRing, Quantity: 1}},
			},
			wantCommanders: []string{testAtraxa},
			wantMain:       []string{testIsland, testIsland, testIsland, testSolRing},
			wantSeparated:  true,
		},
		"two commanders": {
			deck:           decklist.Deck{Commanders: cards(testKraum, testTymna), Main: cards(testSolRing)},
			wantCommanders: []string{testKraum, testTymna}, wantMain: []string{testSolRing}, wantSeparated: true,
		},
		"surplus copies of the commander": {
			deck: decklist.Deck{
				Commanders: []decklist.Card{{Name: testAtraxa, Quantity: 2}}, Main: cards(testAtraxa, testSolRing),
			},
			wantCommanders: []string{testAtraxa},
			wantMain:       []string{testAtraxa, testSolRing, testAtraxa}, wantSeparated: true,
		},
		"redundant commander argument": {
			deck:           decklist.Deck{Commanders: cards(delverFull, testTymna), Main: cards(testSolRing)},
			commander:      "delver of secrets",
			wantCommanders: []string{delverFull, testTymna}, wantMain: []string{testSolRing}, wantSeparated: true,
		},
		"other commander than the marked one": {
			deck:      decklist.Deck{Commanders: cards(testTymna), Main: cards(testSolRing)},
			commander: testTymna, partner: testKraum, wantErr: testKraum,
		},
		"none marked, taken out of the main deck": {
			deck:      decklist.Deck{Main: cards(testSolRing, delverFull, testTymna)},
			commander: testDelver, partner: testTymna,
			wantCommanders: []string{delverFull, testTymna}, wantMain: []string{testSolRing}, wantSeparated: true,
		},
		"none marked and not in the main deck": {
			deck:      decklist.Deck{Main: cards(testSolRing)},
			commander: testAtraxa, wantCommanders: []string{testAtraxa}, wantMain: []string{testSolRing},
		},
		"none marked, none given": {
			deck: decklist.Deck{Format: "pioneer", Main: cards(testSolRing)}, wantErr: "its format is pioneer",
		},
		"none marked, only a partner given": {
			deck: decklist.Deck{Main: cards(testSolRing)}, partner: testTymna, wantErr: "no commander marked",
		},
		"marked with no copies": {
			deck:    decklist.Deck{Commanders: []decklist.Card{{Name: testAtraxa}}, Main: cards(testSolRing)},
			wantErr: "no commander marked",
		},
		"three commanders": {
			deck:    decklist.Deck{Commanders: cards(testAtraxa, testKraum, testTymna), Main: cards(testSolRing)},
			wantErr: "marks 3 cards as commanders",
		},
		"empty main deck": {deck: decklist.Deck{Commanders: cards(testAtraxa)}, wantErr: "no cards in its main deck"},
		"absurd quantity": {
			deck: decklist.Deck{
				Commanders: cards(testAtraxa), Main: []decklist.Card{{Name: testIsland, Quantity: 1 << 40}},
			},
			wantErr: "more than 1000 cards",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := newLinkedDeckArgs(
				deckLink{site: siteMoxfield, url: testMoxfieldURL},
				tt.deck,
				tt.commander,
				tt.partner,
			)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !slices.Equal(got.commanders, tt.wantCommanders) || !slices.Equal(got.main, tt.wantMain) {
				t.Errorf("commanders %q and main %q,\nwant %q and %q",
					got.commanders, got.main, tt.wantCommanders, tt.wantMain)
			}
			if got.linked.separated != tt.wantSeparated {
				t.Errorf("separated = %v, want %v", got.linked.separated, tt.wantSeparated)
			}
		})
	}
}

// deckSites serves one deck as Moxfield and one as Archidekt, or status when it is not 200, and
// counts the requests.
type deckSites struct {
	status    int
	moxfield  moxfield.Deck
	archidekt archidekt.Deck
	requests  atomic.Int32
}

func (d *deckSites) connect(t *testing.T, s *Server) {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.requests.Add(1)
		if d.status != http.StatusOK {
			w.WriteHeader(d.status)
			return
		}
		switch r.URL.Path {
		case "/decks/all/abc123":
			writeJSON(t, w, d.moxfield)
		case testArchidektPath:
			writeJSON(t, w, d.archidekt)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	t.Cleanup(ts.Close)
	s.moxfield = &moxfield.Client{BaseURL: ts.URL}
	s.archidekt = &archidekt.Client{BaseURL: ts.URL}
}

func moxfieldBoard(cards ...decklist.Card) map[string]moxfield.CardEntry {
	board := make(map[string]moxfield.CardEntry, len(cards))
	for _, card := range cards {
		board[card.Name] = moxfield.CardEntry{Quantity: card.Quantity, Card: moxfield.CardInfo{Name: card.Name}}
	}
	return board
}

func archidektCard(name string, quantity int, categories ...string) archidekt.CardEntry {
	return archidekt.CardEntry{
		Quantity: quantity, Categories: categories,
		Card: archidekt.Card{OracleCard: archidekt.OracleCard{Name: name}},
	}
}

// pairDeckSites holds the same legal deck on both sites: two commanders and 98 more cards, plus cards
// outside the deck that would break every check if they counted.
func pairDeckSites() *deckSites {
	return &deckSites{
		status: http.StatusOK,
		moxfield: moxfield.Deck{
			Name: testPairDeckName, Format: defaultFormat,
			Commanders: moxfieldBoard(cards(testTymna, testKraum)...),
			Mainboard:  moxfieldBoard(decklist.Card{Name: testIsland, Quantity: 97}, cards(testOracle)[0]),
			Sideboard:  moxfieldBoard(decklist.Card{Name: testLightningBolt, Quantity: 4}),
			Maybeboard: moxfieldBoard(cards(testManaCrypt)...),
		},
		archidekt: archidekt.Deck{
			Name: testPairDeckName, DeckFormat: 3,
			Categories: []archidekt.Category{
				{Name: testCommanderCat, IsPremier: true, IncludedInDeck: true},
				{Name: "Combo", IncludedInDeck: true},
				{Name: "Sideboard", IncludedInDeck: true},
				{Name: "Maybeboard"},
			},
			Cards: []archidekt.CardEntry{
				archidektCard(testTymna, 1, testCommanderCat, "Draw"),
				archidektCard(testKraum, 1, testCommanderCat),
				archidektCard(testIsland, 97, testLand),
				archidektCard(testOracle, 1, "Combo", "Maybeboard"),
				archidektCard(
					testLightningBolt,
					4,
					"Sideboard",
					"Combo",
				),
				archidektCard(testManaCrypt, 1, "Maybeboard"),
			},
		},
	}
}

// pairServer knows the cards of pairDeckSites on Scryfall and Commander Spellbook.
func pairServer(t *testing.T, sites *deckSites) *Server {
	t.Helper()
	fixture := &deckCheckFixture{
		commander: fixtureCard(
			testTymna,
			"Legendary Creature — Human Cleric",
			"Partner",
			[]string{"W", "B"},
			testLegal,
		),
		partner: fixtureCard(
			testKraum,
			"Legendary Creature — Zombie Horror",
			"Partner",
			[]string{"U", "R"},
			testLegal,
		),
		cards: map[string]*scryfallCardJSON{
			strings.ToLower(testIsland): fixtureCard(testIsland, "Basic Land — Island", "", nil, testLegal),
			strings.ToLower(testOracle): fixtureCard(testOracle, "Creature — Merfolk", "", []string{"U"}, testLegal),
		},
	}
	fixture.cards[strings.ToLower(testTymna)] = fixture.commander
	fixture.cards[strings.ToLower(testKraum)] = fixture.partner
	s := fixture.server(t)
	s.spellbook = spellbookServer(t, []string{testTymna, testKraum, testIsland, testOracle})
	s.edhrec = &edhrec.Client{BaseURL: jsonServer(t, http.StatusInternalServerError, nil)}
	tags, err := cardtags.Parse(strings.NewReader(analysisTagData()))
	if err != nil {
		t.Fatal(err)
	}
	s.cardTags = cardtags.NewSeededCache(tags)
	sites.connect(t, s)
	return s
}

// deckTools are the handlers that share readDeckArgs, with text only their full output contains.
func deckTools(s *Server) map[string]struct {
	handle server.ToolHandlerFunc
	want   string
} {
	return map[string]struct {
		handle server.ToolHandlerFunc
		want   string
	}{
		testToolValidateDeck:    {s.handleValidateDeck, "98 cards ✅"},
		testToolFindDeckCombos:  {s.handleFindDeckCombos, "Complete in this deck (1)"},
		testToolEstimateBracket: {s.handleEstimateBracket, "**Cards rated:** 100,"},
		testToolAnalyzeDeck:     {s.handleAnalyzeDeck, "**Main deck:** 98 cards, 97 lands"},
	}
}

func TestDeckToolsAcceptDeckLinks(t *testing.T) {
	t.Parallel()
	for link, site := range map[string]string{testMoxfieldURL: siteMoxfield, testArchidektURL: siteArchidekt} {
		s := pairServer(t, pairDeckSites())
		for name, tool := range deckTools(s) {
			res, err := tool.handle(t.Context(), toolRequest(map[string]any{paramDeckURL: link}))
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			text := resultText(t, res)
			if res.IsError {
				t.Fatalf("%s failed on %s: %s", name, link, text)
			}
			assertContainsAll(t, text, tool.want, "\n\n**Deck:** "+testPairDeckName+" — "+site+", "+link+"\n\n")
			if !strings.HasPrefix(text, "# ") {
				t.Errorf("%s: the output no longer starts with its title:\n%s", name, text)
			}
			for _, unwanted := range []string{"Not a Commander deck", testLightningBolt, testManaCrypt, "❌"} {
				if strings.Contains(text, unwanted) {
					t.Errorf("%s on %s: output wrongly contains %q:\n%s", name, site, unwanted, text)
				}
			}
		}
	}
}

// TestDeckToolsRejectArguments uses servers that would answer, so a rejected call must come from the
// arguments, and must not have caused a request to a deck site.
func TestDeckToolsRejectArguments(t *testing.T) {
	t.Parallel()
	sites := pairDeckSites()
	s := pairServer(t, sites)
	for name, tt := range map[string]struct {
		args map[string]any
		want string
	}{
		"nothing":            {map[string]any{}, "pass commander and decklist, or only deck_url"},
		"empty link":         {map[string]any{paramDeckURL: " "}, "pass commander and decklist, or only deck_url"},
		"no commander":       {map[string]any{argDecklist: testDecklistSolRing}, `"commander"`},
		"no decklist":        {map[string]any{paramCommander: testAtraxa}, `"decklist"`},
		"link and decklist":  {map[string]any{paramDeckURL: testMoxfieldURL, argDecklist: testDecklistSolRing}, "not both"},
		"link of wrong type": {map[string]any{paramDeckURL: 5.0}, paramDeckURL},
		"bare ID":            {map[string]any{paramDeckURL: "12345"}, "accepted: a deck link"},
		"lookalike host":     {map[string]any{paramDeckURL: "https://moxfield.com.example.org/decks/abc123"}, "accepted: a deck link"},
		"wrong commander":    {map[string]any{paramDeckURL: testMoxfieldURL, paramCommander: 1.0}, paramCommander},
	} {
		for toolName, tool := range deckTools(s) {
			res, err := tool.handle(t.Context(), toolRequest(tt.args))
			if err != nil {
				t.Fatalf("%s, %s: %v", toolName, name, err)
			}
			if text := resultText(t, res); !res.IsError || !strings.Contains(text, tt.want) {
				t.Errorf("%s, %s: got %q, want an error containing %q", toolName, name, text, tt.want)
			}
		}
	}
	if got := sites.requests.Load(); got != 0 {
		t.Errorf("rejected arguments caused %d requests to the deck sites", got)
	}
}

func TestLinkedDeckFetchErrors(t *testing.T) {
	t.Parallel()
	for status, want := range map[int]string{
		http.StatusNotFound:            "may be private or deleted",
		http.StatusForbidden:           "access refused",
		http.StatusUnauthorized:        "access refused",
		http.StatusTooManyRequests:     "wait a minute",
		http.StatusInternalServerError: "returned status 500",
	} {
		s := pairServer(t, &deckSites{status: status})
		for link, site := range map[string]string{testMoxfieldURL: siteMoxfield, testArchidektURL: siteArchidekt} {
			_, err := s.readDeckArgs(t.Context(), toolRequest(map[string]any{paramDeckURL: link}))
			if err == nil {
				t.Fatalf("status %d: expected an error", status)
			}
			assertContainsAll(t, err.Error(), "could not read "+link+" from "+site, want)
		}
	}

	offline := &Server{moxfield: &moxfield.Client{BaseURL: unreachableURL}}
	_, err := offline.readDeckArgs(t.Context(), toolRequest(map[string]any{paramDeckURL: testMoxfieldURL}))
	if err == nil || !strings.Contains(err.Error(), "could not read "+testMoxfieldURL) {
		t.Errorf("network failure: error = %v", err)
	}
}

// TestValidateDeckCountsLinkedCommanderOnce covers a 100-card list that includes the commander: it is
// a legal deck when the commander is only named by argument, and one card too many when the site
// lists the commander apart as well.
func TestValidateDeckCountsLinkedCommanderOnce(t *testing.T) {
	t.Parallel()
	main := moxfieldBoard(decklist.Card{Name: testIsland, Quantity: 99}, cards(testAtraxa)[0])
	for name, tt := range map[string]struct {
		marked map[string]moxfield.CardEntry
		args   map[string]any
		want   []string
	}{
		"named by argument": {
			nil, map[string]any{paramDeckURL: testMoxfieldURL, paramCommander: testAtraxa},
			[]string{"99 cards ✅", "The deck passes every check"},
		},
		"marked and in the main deck": {
			moxfieldBoard(cards(testAtraxa)...), map[string]any{paramDeckURL: testMoxfieldURL},
			[]string{"100 cards ❌", testAtraxa + " (x2)"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fixture := &deckCheckFixture{commander: atraxa(), cards: map[string]*scryfallCardJSON{
				strings.ToLower(testIsland): fixtureCard(testIsland, "Basic Land — Island", "", nil, testLegal),
				strings.ToLower(testAtraxa): atraxa(),
			}}
			s := fixture.server(t)
			sites := &deckSites{status: http.StatusOK, moxfield: moxfield.Deck{
				Name: "Superfriends", Format: defaultFormat, Commanders: tt.marked, Mainboard: main,
			}}
			sites.connect(t, s)
			res, err := s.handleValidateDeck(t.Context(), toolRequest(tt.args))
			if err != nil {
				t.Fatalf("handleValidateDeck() error = %v", err)
			}
			text := resultText(t, res)
			assertContainsAll(t, text, tt.want...)
			if strings.Contains(text, showDeckHint()) {
				t.Errorf("the hint for a newly built deck is shown for a linked one:\n%s", text)
			}
		})
	}
}

func TestDescribeLinkedDeck(t *testing.T) {
	t.Parallel()
	const output = "# Title\n\nBody\n\nMore\n"
	link := deckLink{site: siteMoxfield, url: testMoxfieldURL}
	for name, tt := range map[string]struct {
		linked *linkedDeck
		want   string
	}{
		"pasted decklist": {nil, output},
		"commander deck": {
			&linkedDeck{link: link, deck: decklist.Deck{
				Name: " Two\n## Lines ", Format: testCommanderCat, FormatName: defaultFormat,
			}},
			"# Title\n\n**Deck:** Two ## Lines — Moxfield, " + testMoxfieldURL + "\n\nBody\n\nMore\n",
		},
		"oathbreaker deck with a companion": {
			&linkedDeck{link: link, deck: decklist.Deck{
				Name: "Oath", Format: "oathbreaker", Companions: cards("Jegantha, the Wellspring"),
				SignatureSpells: cards("Crop Rotation"),
			}},
			"# Title\n\n**Deck:** Oath — Moxfield, " + testMoxfieldURL + "\n" +
				"⚠️ **Not a Commander deck:** its format on Moxfield is oathbreaker. " +
				"It is checked by the Commander rules all the same.\n" +
				"ℹ️ **Companion:** Jegantha, the Wellspring (outside the main deck, not checked)\n" +
				"ℹ️ **Signature spell:** Crop Rotation (outside the main deck, not checked)\n\nBody\n\nMore\n",
		},
	} {
		if got := (&deckArgs{linked: tt.linked}).describe(output); got != tt.want {
			t.Errorf("%s: describe() = %q\nwant %q", name, got, tt.want)
		}
	}
}

func TestDescribeDeckOfAnotherFormat(t *testing.T) {
	t.Parallel()
	const output = "# Title\n\nBody\n"
	link := deckLink{site: siteArchidekt, url: testArchidektURL}
	pauper := decklist.Deck{
		Name: "Elves", Format: "Pauper", FormatName: testPauper, Companions: cards("Jegantha, the Wellspring"),
	}
	for name, tt := range map[string]struct {
		format formats.Format
		want   string
	}{
		"checked by its own format": {
			mustFormat(t, testPauper),
			"# Title\n\n**Deck:** Elves — Archidekt, " + testArchidektURL + "\n\nBody\n",
		},
		"checked by another format": {
			mustFormat(t, "modern"),
			"# Title\n\n**Deck:** Elves — Archidekt, " + testArchidektURL + "\n" +
				"⚠️ **Not a Modern deck:** its format on Archidekt is Pauper. " +
				"It is checked by the Modern rules all the same.\n\nBody\n",
		},
	} {
		deck := &deckArgs{format: tt.format, linked: &linkedDeck{link: link, deck: pauper}}
		if got := deck.describe(output); got != tt.want {
			t.Errorf("%s: describe() = %q\nwant %q", name, got, tt.want)
		}
	}
}

func mustFormat(t *testing.T, name string) formats.Format {
	t.Helper()
	format, err := formats.Find(name, formats.OnScryfall)
	if err != nil {
		t.Fatal(err)
	}
	return format
}

// TestDeckToolsShareTheirArguments checks that no tool declares an argument as required that is not
// needed with a deck link.
func TestDeckToolsShareTheirArguments(t *testing.T) {
	t.Parallel()
	mcpServer := server.NewMCPServer("test", "0.0.0")
	(&Server{}).Register(mcpServer)
	for name := range deckTools(&Server{}) {
		tool := mcpServer.GetTool(name).Tool
		if len(tool.InputSchema.Required) > 0 {
			t.Errorf("%s requires %v, but every argument depends on the others", name, tool.InputSchema.Required)
		}
		for _, param := range []string{paramDeckURL, paramCommander, paramPartner, paramDecklist} {
			if _, ok := tool.InputSchema.Properties[param]; !ok {
				t.Errorf("%s has no %s argument", name, param)
			}
		}
	}
}
