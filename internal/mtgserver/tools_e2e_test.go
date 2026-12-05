//go:build e2e

package mtgserver

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/nathanmartins/mtg-mcp/v4/moxfield"
)

// toolE2ECase calls one MCP tool against the live APIs and lists text its output must contain.
type toolE2ECase struct {
	args map[string]any
	want []string
}

// toolE2ECases is the real-API counterpart of the mocked handler tests: one call per registered
// tool. TestEveryToolHasAnE2ECase keeps it in step with the registered tools. The Moxfield deck
// and user-deck tools need IDs discovered at run time, so TestMoxfieldToolsE2E covers them.
func toolE2ECases() map[string]toolE2ECase {
	return map[string]toolE2ECase{
		"search_cards":             {map[string]any{argQuery: testSolRingQuery, argLimit: 3.0}, []string{testSolRing}},
		"get_card_details":         {map[string]any{paramName: testSolRing}, []string{testSolRing, "Commander: legal"}},
		"check_commander_legality": {map[string]any{paramName: testManaCrypt}, []string{testManaCrypt, "BANNED"}},
		"get_card_rulings":         {map[string]any{paramName: testDoublingSeason}, []string{testDoublingSeason}},
		"get_card_price":           {map[string]any{paramName: testSolRing}, []string{testSolRing, "USD"}},
		"get_banned_list":          {map[string]any{}, []string{"Banned List", testManaCrypt}},
		// Colorless keeps the filter in play; The One Ring is a colorless Game Changer.
		"get_game_changers": {
			map[string]any{paramColorIdentity: "C"},
			[]string{"Total Game Changers: ", "The One Ring"},
		},
		"validate_deck": {
			map[string]any{
				paramCommander: testAtraxa,
				// Delver checks that a double-faced card named by its front face resolves on the
				// real collection endpoint; the snow basics must not count as duplicates.
				argDecklist: "1 Sol Ring\n1 Lightning Bolt\n1 Mana Crypt\n1 Delver of Secrets\n" +
					"4 Snow-Covered Island\n30 Forest",
			},
			[]string{"Lightning Bolt (R)", "Mana Crypt (banned)", "Every card was found", "No duplicates"},
		},
		"get_card_image": {map[string]any{paramName: testSolRing, paramSize: "small"}, []string{testSolRing}},
		// Krark-Clan Ironworks; the view depends on searching by oracle ID.
		cardPrintingsTool: {
			map[string]any{paramOracleID: "68e1f7e0-a9b3-437f-8086-0c0cb85f2880"},
			[]string{"Printings found: "},
		},
		// The full name of a double-faced card must resolve, and both faces must have a picture.
		"show_cards": {
			map[string]any{
				paramCards:       "1 Sol Ring\n1 Delver of Secrets // Insectile Aberration\n9 Island",
				paramGroupByType: true,
			},
			[]string{
				"**Creatures (1):**", "**Artifacts (1):**", "**Lands (9):**", "{1}",
				"[picture of Sol Ring](" + scryfallImageOrigin + "/grid/front/",
				"[picture of Insectile Aberration](" + scryfallImageOrigin + "/grid/back/",
			},
		},
		"search_moxfield_decks": {
			map[string]any{paramCommander: testAtraxa, argLimit: 1.0},
			[]string{testAtraxaShort},
		},
		"get_archidekt_deck":       {map[string]any{argDeckID: "18257175"}, []string{"Deathstar Hearthhull"}},
		"get_archidekt_user_decks": {map[string]any{argUsername: "nathanmartins"}, []string{"nathanmartins"}},
		"search_archidekt_decks": {
			map[string]any{paramCommander: testAtraxa, argLimit: 3.0},
			[]string{"Archidekt Decks: Atraxa"},
		},
		"get_rule": {map[string]any{"rule": "702.19"}, []string{testTrample}},
		// Matches come back in rulebook order, so with a small limit 702.19 is not among them.
		"search_rules": {
			map[string]any{argKeyword: testKeywordTrample, argLimit: 2.0},
			[]string{`Rules matching "trample" (2)`},
		},
		"get_glossary_term": {map[string]any{"term": testTrample}, []string{testTrample}},
		"get_edhrec_recommendations": {
			map[string]any{paramCommander: testAtraxa, argLimit: 3.0},
			[]string{testAtraxaShort},
		},
		// Letters, not a page name: checks the WUBRG mapping against the live pages.
		"get_edhrec_combos": {map[string]any{argColors: "uw", argLimit: 3.0}, []string{"Popular Combos"}},
		"search_combos": {
			map[string]any{spellbookCardsArg: "Thassa's Oracle\nDemonic Consultation", spellbookColorsArg: "UB"},
			[]string{"Win the game", "Spellbook tag: Ruthless", "commanderspellbook.com/combo/"},
		},
		// Birgi is double-faced and named by the front face, which only resolves through Scryfall;
		// with off-color Birgi in the list, the API alone would count red as playable.
		"find_deck_combos": {
			map[string]any{
				paramCommander: "Thrasios, Triton Hero", paramPartner: "Tymna the Weaver",
				argDecklist: "1 Thassa's Oracle\n1 Demonic Consultation\n1 Birgi, God of Storytelling\n1 Notacard Foo",
			},
			[]string{
				"identity:** GWUB", "Complete in this deck (1)", "Win the game", "Missing: **Tainted Pact**",
				"recognize these names:**\n- Notacard Foo\n\n",
			},
		},
		"estimate_bracket": {
			map[string]any{
				paramCommander: "Thrasios, Triton Hero",
				paramPartner:   "Tymna the Weaver",
				argDecklist:    "1 Thassa's Oracle\n1 Demonic Consultation\n1 Armageddon\n1 Time Warp\n5 Island\n1 Notacard Foo",
			},
			[]string{
				"checked here:** 5 (Unlimited)", "**Cards rated:** 11", "Armageddon", "Time Warp",
				"lowest bracket 4, two-card combo", "- Notacard Foo\n",
			},
		},
		// Loads the tag file, Atraxa's EDHREC page and Commander Spellbook's estimate and combos.
		toolAnalyzeDeck: {
			map[string]any{
				paramCommander: testAtraxa, argDecklist: "1 Doubling Season\n1 Sol Ring\n10 Forest", paramBracket: 2.0,
			},
			[]string{
				"# Deck analysis: " + testAtraxa, "**Main deck:** 12 cards, 10 lands", "Ramp 1/10 ⚠️",
				"**Lands: 10**: aim for 36-39 in bracket 2", "most expensive: " + testDoublingSeason,
			},
		},
		// Both cases load the real tag file; the second one also checks the otag search.
		toolFindCardTags: {
			map[string]any{paramName: testDoublingSeason},
			[]string{"Tags of Doubling Season", "**" + testCounterDoubler + "** ("},
		},
		toolSuggestCardsByTag: {
			map[string]any{
				paramTag:       testCounterDoubler,
				paramCommander: testAtraxa,
				argDecklist:    "1 Doubling Season",
				argLimit:       3.0,
			},
			[]string{"**Already in the deck (1):** Doubling Season\n", "3. **", "Color identity:** WUBG"},
		},
		"get_edhrec_set_cards": {map[string]any{paramSet: "blb", argLimit: 3.0}, []string{"EDHREC Set Overview"}},
		// Mono-colour slugs differ between sections (top/white vs commanders/mono-white): one live call each.
		"get_edhrec_top_cards": {map[string]any{paramColor: "w", argLimit: 3.0}, []string{"(white)"}},
		"get_edhrec_top_commanders": {
			map[string]any{paramColor: "w", argLimit: 3.0},
			[]string{"(mono-white)"},
		},
	}
}

// registeredE2EServer returns the production server registered on a fresh MCP server.
func registeredE2EServer(t *testing.T) *server.MCPServer {
	t.Helper()
	s, err := New()
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	mcpServer := server.NewMCPServer("e2e", "0.0.0")
	s.Register(mcpServer)
	return mcpServer
}

func callTool(t *testing.T, mcpServer *server.MCPServer, name string, args map[string]any) string {
	t.Helper()
	tool := mcpServer.GetTool(name)
	if tool == nil {
		t.Fatalf("tool %q is not registered", name)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	var req mcp.CallToolRequest
	req.Params.Name = name
	req.Params.Arguments = args
	res, err := tool.Handler(ctx, req)
	if err != nil {
		t.Fatalf("%s returned a Go error: %v", name, err)
	}
	text := resultText(t, res)
	if res.IsError {
		t.Fatalf("%s returned an error result: %s", name, text)
	}
	return text
}

func TestEveryToolHasAnE2ECase(t *testing.T) {
	covered := slices.Collect(maps.Keys(toolE2ECases()))
	covered = append(covered, "get_moxfield_deck", "get_moxfield_user_decks") // TestMoxfieldToolsE2E
	slices.Sort(covered)
	registered := slices.Sorted(maps.Keys(registeredE2EServer(t).ListTools()))
	if !slices.Equal(covered, registered) {
		t.Errorf("e2e cases cover %v\nregistered tools are %v", covered, registered)
	}
}

func TestToolsE2E(t *testing.T) {
	mcpServer := registeredE2EServer(t)
	for _, name := range slices.Sorted(maps.Keys(toolE2ECases())) {
		tc := toolE2ECases()[name]
		t.Run(name, func(t *testing.T) {
			text := callTool(t, mcpServer, name, tc.args)
			for _, want := range tc.want {
				if !strings.Contains(text, want) {
					t.Errorf("%s output missing %q:\n%s", name, want, text)
				}
			}
		})
	}
}

// TestGameChangersE2E checks the unfiltered list, the color identity filter and the card flag.
func TestGameChangersE2E(t *testing.T) {
	mcpServer := registeredE2EServer(t)

	full := callTool(t, mcpServer, "get_game_changers", nil)
	assertContainsAll(t, full, "Rhystic Study", "Demonic Tutor")

	blue := callTool(t, mcpServer, "get_game_changers", map[string]any{paramColorIdentity: "U"})
	assertContainsAll(t, blue, "Rhystic Study")
	if strings.Contains(blue, "Demonic Tutor") {
		t.Errorf("blue list contains a black card:\n%s", blue)
	}

	details := callTool(t, mcpServer, "get_card_details", map[string]any{paramName: "Rhystic Study"})
	assertContainsAll(t, details, "**Game Changer:** Yes")
}

// TestFormatsE2E calls each tool with a format argument once outside Commander, so a source that
// renames or drops a format shows up.
func TestFormatsE2E(t *testing.T) {
	s, err := New()
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	for _, tc := range []struct {
		handler server.ToolHandlerFunc
		args    map[string]any
		want    []string
	}{
		{
			s.handleCheckLegality, map[string]any{paramName: testSolRing, paramFormat: testVintage},
			[]string{"**RESTRICTED** in Vintage format"},
		},
		{s.handleGetBannedList, map[string]any{paramFormat: testVintage}, []string{"Chaos Orb", "## Restricted Cards", testSolRing}},
		{
			s.handleSearchCombos, map[string]any{spellbookCardsArg: "Ivy Lane Denizen", paramFormat: testPauper},
			[]string{"Pauper-legal combos"},
		},
		{
			s.handleSearchArchidektDecks, map[string]any{paramCard: "Tolarian Terror", paramFormat: testPauper, argLimit: 3.0},
			[]string{"**Format:** Pauper", "https://archidekt.com/decks/"},
		},
	} {
		res, callErr := tc.handler(t.Context(), toolRequest(tc.args))
		if callErr != nil {
			t.Fatalf("%v: %v", tc.args, callErr)
		}
		assertContainsAll(t, resultText(t, res), tc.want...)
	}
}

// TestValidateDeckPairE2E runs validate_deck on real pairs, so a change in how Scryfall words the
// partner abilities shows up. Each pair costs three requests; keep the list short, because Scryfall
// rate-limits longer bursts.
func TestValidateDeckPairE2E(t *testing.T) {
	mcpServer := registeredE2EServer(t)
	for _, tc := range []struct{ commander, partner, want string }{
		{testTymna, "Kraum, Ludevic's Opus", "**Commander Pair:** ✅ Partner\n"},
		{"Pir, Imaginative Rascal", "Toothy, Imaginary Friend", "✅ Partner with Toothy, Imaginary Friend"},
		{"Guild Artisan", "Volo, Itinerant Scholar", "✅ " + labelBackground},
		{"The Tenth Doctor", "Rose Tyler", "✅ Doctor's companion"},
		{testTymna, "Pir, Imaginative Rascal", "cannot be commanders together"},
	} {
		text := callTool(t, mcpServer, "validate_deck", map[string]any{
			paramCommander: tc.commander, paramPartner: tc.partner, argDecklist: "1 Lightning Bolt\n97 Island",
		})
		if !strings.Contains(text, tc.want) {
			t.Errorf("%s + %s: output missing %q:\n%s", tc.commander, tc.partner, tc.want, text)
		}
	}
}

// TestDeckLinkE2E reads the same preconstructed deck from both sites. The card count fails if a site
// changes how it marks commanders or cards outside the deck, and the names check fails if Scryfall
// stops finding double-faced cards by the names the sites use.
func TestDeckLinkE2E(t *testing.T) {
	mcpServer := registeredE2EServer(t)
	for _, link := range []string{
		"https://moxfield.com/decks/lrrdWuKxM0KM9uE9-x4LJw", "https://archidekt.com/decks/13107079",
	} {
		text := callTool(t, mcpServer, testToolValidateDeck, map[string]any{paramDeckURL: link})
		assertContainsAll(t, text, "**Deck:** Counter Blitz", link, "Tidus, Yuna's Guardian", "99 cards ✅",
			"Every card was found")
		if strings.Contains(text, "Not a Commander deck") {
			t.Errorf("a Commander precon is reported as another format:\n%s", text)
		}
	}
}

// TestMoxfieldToolsE2E covers the two Moxfield tools whose arguments must be discovered live:
// it finds a deck through search, reads it with get_moxfield_deck, and lists its author's decks.
func TestMoxfieldToolsE2E(t *testing.T) {
	mcpServer := registeredE2EServer(t)

	search, err := moxfield.NewClient().SearchDecks(t.Context(), moxfield.SearchParams{
		CardName: testSolRing, Format: defaultFormat, PageSize: 5, PageNumber: 1,
	})
	if err != nil || len(search.Data) == 0 {
		t.Fatalf("finding a Moxfield deck failed: %v", err)
	}

	deckText := callTool(t, mcpServer, "get_moxfield_deck", map[string]any{argDeckID: search.Data[0].PublicID})
	if !strings.Contains(deckText, search.Data[0].Name) {
		t.Errorf("get_moxfield_deck output missing the deck name %q:\n%s", search.Data[0].Name, deckText)
	}

	author := regexp.MustCompile(`\*\*Author:\*\* ([^,\n]+)`).FindStringSubmatch(deckText)
	if author == nil {
		t.Skip("the deck lists no author, so there is no username to look up")
	}
	decksText := callTool(t, mcpServer, "get_moxfield_user_decks",
		map[string]any{argUsername: author[1], argPageSize: 5.0})
	if decksText == "" {
		t.Errorf("get_moxfield_user_decks returned no text for %q", author[1])
	}
}

func TestResourcesE2E(t *testing.T) {
	mcpServer := registeredE2EServer(t)
	want := map[string]string{
		testRulesURI:              "Commander Format Rules",
		"commander://banned-list": testManaCrypt,
		"rules://comprehensive":   "Comprehensive Rules",
		cardImageWidgetURI:        "<html",
		cardViewURI:               "<html",
	}
	resources := mcpServer.ListResources()
	if got := slices.Sorted(maps.Keys(resources)); !slices.Equal(got, slices.Sorted(maps.Keys(want))) {
		t.Fatalf("registered resources %v, e2e covers %v", got, slices.Sorted(maps.Keys(want)))
	}
	for uri, substring := range want {
		t.Run(uri, func(t *testing.T) {
			var req mcp.ReadResourceRequest
			req.Params.URI = uri
			contents, err := resources[uri].Handler(t.Context(), req)
			if err != nil {
				t.Fatalf("reading %s: %v", uri, err)
			}
			text, ok := contents[0].(*mcp.TextResourceContents)
			if !ok {
				t.Fatalf("%s returned %T, want text contents", uri, contents[0])
			}
			if !strings.Contains(text.Text, substring) {
				t.Errorf("%s missing %q", uri, substring)
			}
		})
	}
}
