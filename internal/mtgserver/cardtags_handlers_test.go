package mtgserver

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/nathanmartins/mtg-mcp/v4/internal/cardtags"
	"github.com/nathanmartins/mtg-mcp/v4/internal/moxfield"
)

const testTagData = `{"id":"1","slug":"counter-doubler","label":"counter doubler","description":"Doubles counters.",` +
	`"parent_ids":[],"aliases":[],"taggings":[{"oracle_id":"season"},{"oracle_id":"hydra"}]}
{"id":"2","slug":"counters-matter","label":"counters matter","description":null,"parent_ids":[],"aliases":[],` +
	`"taggings":[{"oracle_id":"season"}]}
`

// testTagSearch is Scryfall's answer to the tag search: three cards, most played first.
const testTagSearch = `{"object":"list","total_cards":3,"has_more":%t,"data":[` +
	`{"id":"1","name":"Doubling Season","type_line":"Enchantment","edhrec_rank":50},` +
	`{"id":"2","name":"Kalonian Hydra","mana_cost":"{3}{G}{G}","type_line":"Creature","oracle_text":"Trample\nMore",` +
	`"edhrec_rank":900},` +
	`{"id":"3","name":"Front // Back","type_line":"Creature","card_faces":[` +
	`{"name":"Front","oracle_text":"Front text"},{"name":"Back"}]}]}`

// tagServer answers the tag search with search, and card lookups by the cards' real identities. The
// returned function gives the last search query.
func tagServer(t *testing.T, search http.HandlerFunc) (*Server, func() url.Values) {
	t.Helper()
	identities := map[string][]string{
		testAtraxa:         {"W", "U", "B", "G"},
		testTymna:          {"W", "B"},
		testKraum:          {"U", "R"},
		"Kozilek":          {},
		testDoublingSeason: {"G"},
	}
	var query url.Values
	s := newTestScryfallServer(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/cards/search") {
			query = r.URL.Query()
			search(w, r)
			return
		}
		name := r.URL.Query().Get("fuzzy")
		identity, ok := identities[name]
		if !ok {
			scryfallError(w, http.StatusNotFound)
			return
		}
		writeJSON(t, w, map[string]any{"oracle_id": "season", paramName: name, "color_identity": identity})
	})
	tags, err := cardtags.Parse(strings.NewReader(testTagData))
	if err != nil {
		t.Fatalf("parsing the test tags failed: %v", err)
	}
	s.cardTags = cardtags.NewSeededCache(tags)
	return s, func() url.Values { return query }
}

func tagResults(hasMore bool) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		jsonResponse(w, fmt.Sprintf(testTagSearch, hasMore))
	}
}

func TestHandleFindCardTags(t *testing.T) {
	t.Parallel()
	s, _ := tagServer(t, tagResults(false))
	for name, tt := range map[string]struct {
		args    map[string]any
		want    []string
		wantErr bool
	}{
		"theme": {
			args: map[string]any{paramTheme: testThemeCounters, argLimit: 1.0},
			want: []string{
				"Found 2 tags (showing first 1)", "- **counter-doubler** (2 cards): Doubles counters.\n",
				"**Next 1 tags (number of cards):** counters-matter (1)\n", "q=otag%3Acounter-doubler", tagSourceNote,
			},
		},
		"one card": {
			args: map[string]any{paramName: testDoublingSeason},
			want: []string{
				"# Tags of Doubling Season", "- **counters-matter** (1 cards)\n- **counter-doubler** (2 cards)",
			},
		},
		"no match":     {args: map[string]any{paramTheme: testGibberish}, want: []string{"No tag matches"}},
		"unknown card": {args: map[string]any{paramName: testUnknownCard}, want: []string{"not found"}, wantErr: true},
		"neither":      {args: nil, want: []string{errThemeOrCard.Error()}, wantErr: true},
		"both": {
			args: map[string]any{paramTheme: testThemeCounters, paramName: testSolRing},
			want: []string{errThemeOrCard.Error()}, wantErr: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			res, err := s.handleFindCardTags(t.Context(), toolRequest(tt.args))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if res.IsError != tt.wantErr {
				t.Errorf("IsError = %v, want %v", res.IsError, tt.wantErr)
			}
			assertContainsAll(t, resultText(t, res), tt.want...)
		})
	}
}

func TestHandleSuggestCardsByTagColors(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		args map[string]any
		want string
	}{
		"one commander":       {map[string]any{paramCommander: testAtraxa}, "wubg"},
		"commander pair":      {map[string]any{paramCommander: testTymna, paramPartner: testKraum}, "wubr"},
		"colorless commander": {map[string]any{paramCommander: "Kozilek"}, "c"},
		"color identity":      {map[string]any{paramColorIdentity: "GU"}, "gu"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, query := tagServer(t, tagResults(false))
			tt.args[paramTag] = "Counter Doubler"
			res, err := s.handleSuggestCardsByTag(t.Context(), toolRequest(tt.args))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			text := resultText(t, res)
			if got, want := query().Get("q"), "otag:counter-doubler f:commander id<="+tt.want; got != want {
				t.Errorf("query = %q, want %q", got, want)
			}
			if got := query().Get("order"); got != "edhrec" {
				t.Errorf("order = %q, want edhrec", got)
			}
			assertContainsAll(t, text, "**Color identity:** "+strings.ToUpper(tt.want)+"\n", "1. **Doubling Season**")
		})
	}
}

func TestHandleSuggestCardsByTagLeavesOutTheDeck(t *testing.T) {
	t.Parallel()
	s, _ := tagServer(t, tagResults(true))
	res, err := s.handleSuggestCardsByTag(t.Context(), toolRequest(map[string]any{
		paramTag:       testCounterDoubler,
		paramCommander: testAtraxa,
		argDecklist:    "1 doubling season\n1 Front",
		argLimit:       1.0,
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	text := resultText(t, res)
	assertContainsAll(t, text,
		"**Commander:** Atraxa, Praetors' Voice\n",
		"**Tag:** **counter-doubler** (2 cards): Doubles counters.\n",
		"within these colors:** 3\n",
		"**Already in the deck (2):** Doubling Season; Front // Back\n",
		"only its 3 most played cards",
		"1. **Kalonian Hydra** {3}{G}{G}\n   Type: Creature\n   Text: Trample / More\n   EDHREC rank: 900\n",
		tagSourceNote,
		"https://scryfall.com/search?order=edhrec&q=otag%3Acounter-doubler+f%3Acommander+id%3C%3Dwubg",
	)
}

func TestHandleSuggestCardsByTagDeckLink(t *testing.T) {
	t.Parallel()
	s, _ := tagServer(t, tagResults(false))
	sites := &deckSites{status: http.StatusOK, moxfield: moxfield.Deck{
		Name: "My Counters", Format: defaultFormat,
		Commanders: moxfieldBoard(cards(testAtraxa)...), Mainboard: moxfieldBoard(cards(testDoublingSeason)...),
		Companions: moxfieldBoard(cards("Kalonian Hydra")...),
	}}
	sites.connect(t, s)
	res, err := s.handleSuggestCardsByTag(t.Context(), toolRequest(map[string]any{
		paramTag: testCounterDoubler, paramDeckURL: testMoxfieldURL,
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertContainsAll(t, resultText(t, res), "**Deck:** My Counters", "**Color identity:** WUBG",
		"**Already in the deck (2):** Doubling Season; Kalonian Hydra\n", "1. **Front // Back**", "Front text")
}

func TestHandleSuggestCardsByTagNoCards(t *testing.T) {
	t.Parallel()
	s, _ := tagServer(t, func(w http.ResponseWriter, _ *http.Request) { scryfallError(w, http.StatusNotFound) })
	res, err := s.handleSuggestCardsByTag(t.Context(), toolRequest(map[string]any{
		paramTag: testCounterDoubler, paramColorIdentity: "R",
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.IsError {
		t.Error("a tag without playable cards should not be an error")
	}
	assertContainsAll(t, resultText(t, res), "within these colors:** 0\n", "No further cards to suggest")
}

func TestHandleSuggestCardsByTagErrors(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		args map[string]any
		want string
	}{
		"no tag":               {map[string]any{paramColorIdentity: "G"}, paramTag},
		"similar tags":         {map[string]any{paramTag: testThemeCounters}, "similar tags: counter-doubler, counters-matter"},
		"nothing similar":      {map[string]any{paramTag: testGibberish}, "look it up with find_card_tags"},
		"no color identity":    {map[string]any{paramTag: testCounterDoubler}, errMissingIdentity.Error()},
		"two color sources":    {map[string]any{paramColorIdentity: "G", paramCommander: testAtraxa}, errTwoIdentities.Error()},
		"decklist only":        {map[string]any{argDecklist: testDecklistSolRing}, errMissingDeck.Error()},
		"misspelled commander": {map[string]any{paramCommander: testUnknownCard}, `commander "nope" not found`},
		"invalid color":        {map[string]any{paramColorIdentity: "g or is:land"}, "invalid color_identity"},
		"failing card search":  {map[string]any{paramColorIdentity: "G"}, "search for cards failed"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, _ := tagServer(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"object":"error","code":"server_error","status":500,"details":"down"}`))
			})
			if _, given := tt.args[paramTag]; !given && name != "no tag" {
				tt.args[paramTag] = testCounterDoubler
			}
			res, err := s.handleSuggestCardsByTag(t.Context(), toolRequest(tt.args))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !res.IsError {
				t.Error("expected an error result")
			}
			assertContainsAll(t, resultText(t, res), tt.want)
		})
	}
}
