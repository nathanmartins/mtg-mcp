package mtgserver

import (
	"encoding/json/v2"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/nathanmartins/mtg-mcp/v4/internal/prices"
)

// cardViewCollectionJSON answers a collection lookup out of request order, with a double-faced
// card, a card without pictures and a name containing markup.
const cardViewCollectionJSON = `{"object":"list","not_found":[],"data":[
	{"id":"delver","name":"Delver of Secrets // Insectile Aberration","scryfall_uri":"https://scryfall.com/card/delver",
		"card_faces":[
			{"name":"Delver of Secrets","image_uris":{"grid":"https://img.test/front.webp"}},
			{"name":"Insectile Aberration","image_uris":{"grid":"https://img.test/back.webp"}}
		]},
	{"id":"sol","name":"Sol Ring","scryfall_uri":"https://scryfall.com/card/sol",
		"oracle_id":"sol-oracle","set":"c21","collector_number":"263",
		"prices":{"usd":"1.58","usd_foil":null,"eur":"1.46"},
		"image_uris":{"grid":"https://img.test/sol.webp","art":"https://img.test/art.webp"}},
	{"id":"blank","name":"<b>Blank</b>","scryfall_uri":"https://scryfall.com/card/blank"}
]}`

func showCards(t *testing.T, s *Server, cards string) *mcp.CallToolResult {
	t.Helper()
	res, err := s.handleShowCards(t.Context(), toolRequest(map[string]any{paramCards: cards}))
	if err != nil {
		t.Fatalf("handleShowCards() error = %v", err)
	}
	return res
}

func TestHandleShowCards(t *testing.T) {
	t.Parallel()
	var requested []string
	s := newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Identifiers []struct {
				Name string `json:"name"`
			} `json:"identifiers"`
		}
		if err := json.UnmarshalRead(r.Body, &body); err != nil {
			t.Errorf("read request: %v", err)
		}
		for _, identifier := range body.Identifiers {
			requested = append(requested, identifier.Name)
		}
		jsonResponse(w, cardViewCollectionJSON)
	})

	// The back face, the repeated name and the full double-faced name must not add cards.
	res := showCards(t, s, `["sol ring", "Delver of Secrets // Insectile Aberration", "Sol Ring",
		"Insectile Aberration", "<b>Blank</b>", "nope"]`)
	if res.IsError {
		t.Fatalf("unexpected error result: %s", resultText(t, res))
	}

	wantRequested := []string{testSolRingQuery, testDelver, testInsectileAberration, "<b>Blank</b>", testUnknownCard}
	if !slices.Equal(requested, wantRequested) {
		t.Errorf("requested names = %q, want %q", requested, wantRequested)
	}

	got, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var data cardViewData
	if err = json.Unmarshal(got, &data); err != nil {
		t.Fatalf("unmarshal structured content: %v", err)
	}
	wantNames := []string{testSolRing, testDelver + " // " + testInsectileAberration, "<b>Blank</b>"}
	wantImages := [][]cardViewImage{
		{{Name: testSolRing, URL: "https://img.test/sol.webp"}},
		{
			{Name: testDelver, URL: "https://img.test/front.webp"},
			{Name: testInsectileAberration, URL: "https://img.test/back.webp"},
		},
		{},
	}
	if len(data.Cards) != len(wantNames) {
		t.Fatalf("cards = %+v, want %q", data.Cards, wantNames)
	}
	for i, card := range data.Cards {
		if card.Name != wantNames[i] || !slices.Equal(card.Images, wantImages[i]) {
			t.Errorf("card %d = %+v, want %q with %+v", i, card, wantNames[i], wantImages[i])
		}
	}
	if sol := data.Cards[0]; sol.OracleID != "sol-oracle" || sol.Set != "c21" || sol.CollectorNumber != "263" ||
		sol.Quantity != 2 || sol.Prices != (prices.Printing{USD: "1.58", EUR: "1.46"}) {
		t.Errorf("Sol Ring misses what the view needs: %+v", sol)
	}
	if !slices.Equal(data.NotFound, []string{testUnknownCard}) {
		t.Errorf("not found = %q, want %q", data.NotFound, testUnknownCard)
	}
	if count := strings.Count(string(got), `"prices"`); count != 1 {
		t.Errorf("structured content has %d prices, want none for the cards without: %s", count, got)
	}
	if strings.Contains(string(got), "base64") {
		t.Error("structured content must not carry image data")
	}

	assertContainsAll(t, resultText(t, res),
		"[Sol Ring](https://scryfall.com/card/sol) | $1.58 / €1.46 | [picture of Sol Ring](https://img.test/sol.webp)",
		"[picture of Insectile Aberration](https://img.test/back.webp)",
		"(no picture available)",
		"Not found: nope")
}

// TestHandleShowCardsGroupsDeck checks the groups, their order and the sorting within them.
func TestHandleShowCardsGroupsDeck(t *testing.T) {
	t.Parallel()
	s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
		jsonResponse(w, `{"object":"list","data":[
			{"name":"Boss","type_line":"Legendary Creature — Elf","mana_cost":"{1}{G}","cmc":2},
			{"name":"Big","type_line":"Creature — Wurm","mana_cost":"{5}{G}","cmc":6},
			{"name":"Small B","type_line":"Artifact Creature — Golem","mana_cost":"{1}","cmc":1},
			{"name":"Small A // Back","cmc":1,"card_faces":[
				{"name":"Small A","type_line":"Creature — Elf","mana_cost":"{G}"},
				{"name":"Back","type_line":"Land"}]},
			{"name":"Forest","type_line":"Basic Land — Forest","cmc":0}
		]}`)
	})

	res, err := s.handleShowCards(t.Context(), toolRequest(map[string]any{
		paramCards:       "1 Boss\n9 Forest\n1 Big\n1 Small B\n1 Small A\n1 Forest",
		paramCommander:   "Boss",
		paramGroupByType: true,
	}))
	if err != nil || res.IsError {
		t.Fatalf("handleShowCards() = %+v, %v", res, err)
	}
	data, ok := res.StructuredContent.(cardViewData)
	if !ok || !data.Grouped || !slices.Equal(data.Groups, []string{groupCommander, "Creatures", "Lands"}) {
		t.Fatalf("structured content = %+v", res.StructuredContent)
	}
	if boss := data.Cards[0]; boss.Quantity != 1 || boss.Group != groupCommander {
		t.Errorf("commander = %+v, want one copy in its own group", boss)
	}

	text := resultText(t, res)
	at := -1
	for _, want := range []string{
		"**Commander (1):**", "[Boss]", "**Creatures (3):**", "[Small A // Back]() {G}", "[Small B]() {1}", "[Big]() {5}{G}",
		"**Lands (10):**", "- 10x [Forest]",
	} {
		next := strings.Index(text, want)
		if next <= at {
			t.Errorf("%q is missing or out of order in:\n%s", want, text)
		}
		at = next
	}
}

// TestHandleShowCardsFullNames covers a double-faced card whose front face shares its name with
// another card, and one given both by its full name and by its front face. The second call comes
// from the card cache and must find the same cards.
func TestHandleShowCardsFullNames(t *testing.T) {
	t.Parallel()
	byName := map[string]string{
		"Armed":     `{"name":"Armed","set":"fmsc"}`,
		"Dangerous": `{"name":"Armed // Dangerous","card_faces":[{"name":"Armed"},{"name":"Dangerous"}]}`,
		testDelver: `{"name":"Delver of Secrets // Insectile Aberration",
			"card_faces":[{"name":"Delver of Secrets"},{"name":"Insectile Aberration"}]}`,
	}
	var requests atomic.Int32
	s := newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		var body struct {
			Identifiers []struct {
				Name string `json:"name"`
			} `json:"identifiers"`
		}
		if err := json.UnmarshalRead(r.Body, &body); err != nil {
			t.Errorf("read request: %v", err)
		}
		var cards []string
		for _, identifier := range body.Identifiers {
			if card, ok := byName[identifier.Name]; ok {
				cards = append(cards, card)
			}
		}
		jsonResponse(w, `{"object":"list","data":[`+strings.Join(cards, ",")+`]}`)
	})

	for call := range 2 {
		if call == 1 {
			requests.Store(0)
		}
		res, err := s.handleShowCards(t.Context(), toolRequest(map[string]any{
			paramCommander: "Armed // Dangerous",
			paramCards:     "1 Delver of Secrets // Insectile Aberration\n1 Delver of Secrets\n1 Armed // Dangerous",
		}))
		if err != nil || res.IsError {
			t.Fatalf("call %d: handleShowCards() = %+v, %v", call, res, err)
		}
		data, ok := res.StructuredContent.(cardViewData)
		if !ok || len(data.Cards) != 2 || len(data.NotFound) != 0 {
			t.Fatalf("structured content = %+v, want 2 cards and none missing", res.StructuredContent)
		}
		if commander := data.Cards[0]; commander.Name != "Armed // Dangerous" || commander.Group != groupCommander {
			t.Errorf("commander = %+v, want Armed // Dangerous", commander)
		}
		if delver := data.Cards[1]; delver.Name != testDelver+" // "+testInsectileAberration || delver.Quantity != 2 {
			t.Errorf("card = %+v, want Delver of Secrets twice", delver)
		}
	}
	if got := requests.Load(); got != 0 {
		t.Errorf("the second call made %d requests, want none", got)
	}
}

func TestCountCards(t *testing.T) {
	t.Parallel()
	names := []string{
		testDelver + " // " + testInsectileAberration,
		testDelver,
		strings.ToLower(testDelver),
		testSolRing,
	}
	if got := countCards(names); got != 2 {
		t.Errorf("countCards(%q) = %d, want 2", names, got)
	}
}

func TestHandleShowCardsErrors(t *testing.T) {
	t.Parallel()
	tooMany := strings.Repeat("x", maxCardViewCards+1)
	cases := map[string]struct {
		args map[string]any
		body string
		want string
	}{
		"missing argument": {want: paramCards},
		"no names":         {args: map[string]any{paramCards: " \n"}, want: "got 0"},
		"too many names": {
			args: map[string]any{paramCards: strings.Join(distinctSuffixes(tooMany), "\n")},
			want: "got 101",
		},
		"nothing found": {
			args: map[string]any{paramCards: testUnknownCard},
			body: `{"object":"list","data":[]}`,
			want: "Cards not found: nope",
		},
		"unknown price market": {
			args: map[string]any{paramCards: testSolRing, paramPriceMarket: "ebay"},
			want: "expected cardmarket or tcgplayer",
		},
		"lookup failure": {
			args: map[string]any{paramCards: testSolRing},
			body: "not json",
			want: "Failed to look up the cards",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newTestScryfallServer(t, func(w http.ResponseWriter, _ *http.Request) {
				if tc.body == "" {
					t.Error("Scryfall must not be called for invalid arguments")
				}
				jsonResponse(w, tc.body)
			})
			res, err := s.handleShowCards(t.Context(), toolRequest(tc.args))
			if err != nil {
				t.Fatalf("handleShowCards() error = %v", err)
			}
			if !res.IsError {
				t.Fatal("expected an error result")
			}
			assertContainsAll(t, resultText(t, res), tc.want)
		})
	}
}

// distinctSuffixes returns every suffix of s, so its length many different names.
func distinctSuffixes(s string) []string {
	suffixes := make([]string, 0, len(s))
	for i := range s {
		suffixes = append(suffixes, s[i:])
	}
	return suffixes
}

// TestCardViewWire checks the linked metadata as a client receives it.
func TestCardViewWire(t *testing.T) {
	t.Parallel()
	s := newTestScryfallServer(t, func(http.ResponseWriter, *http.Request) {
		t.Error("listing and reading the view must not call Scryfall")
	})
	mcpServer := server.NewMCPServer("test", "0.0.0")
	s.registerCardView(mcpServer)

	call := func(message string) string {
		reply, err := json.Marshal(mcpServer.HandleMessage(t.Context(), []byte(message)))
		if err != nil {
			t.Fatalf("marshal reply: %v", err)
		}
		return string(reply)
	}
	assertContainsAll(t, call(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`),
		`"_meta":{"ui":{"resourceUri":"ui://mtg-cards"}}`,
		`"_meta":{"ui":{"visibility":["app"]}}`)
	assertContainsAll(t, call(`{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{"uri":"ui://mtg-cards"}}`),
		`"resourceDomains":["https://cards.scryfall.io"]`,
		`"permissions":{"clipboardWrite":{}}`,
		`"mimeType":"text/html;profile=mcp-app"`)
}

// TestCardViewDocumentHoldsSymbols checks that the mana symbols reach the view intact.
func TestCardViewDocumentHoldsSymbols(t *testing.T) {
	t.Parallel()
	document, err := cardViewDocument()
	if err != nil {
		t.Fatalf("cardViewDocument() error = %v", err)
	}
	start, _, _ := strings.Cut(symbolsPlaceholder, "{}")
	_, rest, ok := strings.Cut(document, start)
	if !ok {
		t.Fatal("the view has no place for the symbols")
	}
	data, _, _ := strings.Cut(rest, "</script>")
	var symbols map[string]string
	if err = json.Unmarshal([]byte(data), &symbols); err != nil {
		t.Fatalf("symbols are not valid JSON: %v", err)
	}
	for _, name := range []string{"W", "U", "B", "R", "G", "C", "S", "X", "0", "16", "GW", "2W", "CW", "UP", "GUP"} {
		if !strings.HasPrefix(symbols[name], "<svg") {
			t.Errorf("symbol %s = %.20q, want an SVG", name, symbols[name])
		}
	}
}

// TestCardViewHTMLIsSelfContained guards the rules the view has to keep: no addresses that load
// anything from elsewhere, and card data never parsed as HTML.
func TestCardViewHTMLIsSelfContained(t *testing.T) {
	t.Parallel()
	forbidden := regexp.MustCompile(
		`(?i)https?://|<link|<iframe|\ssrc=|@import|innerHTML|outerHTML|insertAdjacentHTML|eval\(`,
	)
	if match := forbidden.FindString(cardViewHTML); match != "" {
		t.Errorf("view contains %q", match)
	}
	assertContainsAll(t, cardViewHTML, "<!doctype html>", "ui/initialize", "textContent",
		`"`+cardPrintingsTool+`", { `+paramOracleID+`: `,
		string(prices.Cardmarket)+": {", string(prices.TCGplayer)+": {",
		"data."+paramPriceMarket)
}
