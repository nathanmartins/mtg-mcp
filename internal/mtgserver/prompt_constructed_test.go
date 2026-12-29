package mtgserver

import (
	"errors"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/nathanmartins/mtg-mcp/v4/formats"
)

const (
	testIdeaTempo = "mono-blue tempo"
	testModern    = "modern"
	// testNoFormat is a format no data source knows.
	testNoFormat = "extended"
)

func constructedTestFormat(t *testing.T, name string) formats.Format {
	t.Helper()
	format, err := formats.Find(name, formats.HasSixtyCardDecks)
	if err != nil {
		t.Fatalf("formats.Find(%q) error = %v", name, err)
	}
	return format
}

func TestConstructedPromptListedAndFetched(t *testing.T) {
	t.Parallel()
	c := promptClient(t)

	list, err := c.ListPrompts(t.Context(), mcp.ListPromptsRequest{})
	if err != nil {
		t.Fatalf("ListPrompts() error = %v", err)
	}
	prompt := findPrompt(t, list.Prompts, promptBuildConstructedDeck)
	required := make(map[string]bool)
	for _, arg := range prompt.Arguments {
		required[arg.Name] = arg.Required
	}
	for _, name := range []string{paramFormat, paramIdea, paramBudget, paramWantSideboard} {
		got, ok := required[name]
		if !ok || got != (name == paramFormat) {
			t.Errorf("argument %s: listed = %t, required = %t", name, ok, got)
		}
	}

	get := func(args map[string]string) (*mcp.GetPromptResult, error) {
		var request mcp.GetPromptRequest
		request.Params.Name = promptBuildConstructedDeck
		request.Params.Arguments = args
		return c.GetPrompt(t.Context(), request)
	}
	result, err := get(map[string]string{paramFormat: "Pauper"})
	if err != nil {
		t.Fatalf("GetPrompt() error = %v", err)
	}
	if result.Description != "Build a Pauper deck" || len(result.Messages) != 1 {
		t.Fatalf("result = %+v, want one message for a Pauper deck", result)
	}
	text, ok := mcp.AsTextContent(result.Messages[0].Content)
	if !ok || !strings.Contains(text.Text, "- Format: Pauper (`format` value: pauper)") {
		t.Errorf("prompt does not name the format:\n%+v", result.Messages[0].Content)
	}

	for _, rejected := range []string{defaultFormat, formats.PauperCommander, "gladiator", testNoFormat} {
		_, err = get(map[string]string{paramFormat: rejected})
		if err == nil || !errors.Is(err, mcp.ErrInvalidParams) ||
			!strings.Contains(err.Error(), "accepted: standard, pioneer, modern") {
			t.Errorf("GetPrompt() with format %s: error = %v, want an invalid params error with the accepted list",
				rejected, err)
		}
	}
}

func TestParseConstructedPromptArgs(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		raw     map[string]string
		want    constructedPromptArgs
		wantErr string
	}{
		"format only": {
			raw:  map[string]string{paramFormat: " Modern "},
			want: constructedPromptArgs{format: constructedTestFormat(t, testModern), sideboard: true},
		},
		"everything": {
			raw: map[string]string{
				paramFormat: testPauper, paramIdea: " " + testIdeaTempo + " ",
				paramBudget: "50 eur", paramWantSideboard: "No",
			},
			want: constructedPromptArgs{
				format: constructedTestFormat(t, testPauper),
				idea:   testIdeaTempo,
				budget: "50 EUR",
			},
		},
		"blank optional arguments count as absent": {
			raw: map[string]string{
				paramFormat: "vintage", paramIdea: " ", paramBudget: "", paramWantSideboard: " ",
			},
			want: constructedPromptArgs{format: constructedTestFormat(t, "vintage"), sideboard: true},
		},
		"sideboard true": {
			raw:  map[string]string{paramFormat: testModern, paramWantSideboard: "TRUE"},
			want: constructedPromptArgs{format: constructedTestFormat(t, testModern), sideboard: true},
		},
		testCaseNoFormat: {wantErr: "a format is required (accepted: standard,"},
		"blank format":   {raw: map[string]string{paramFormat: " "}, wantErr: "a format is required"},
		"commander format": {
			raw: map[string]string{paramFormat: defaultFormat}, wantErr: "it has a commander, for Commander use",
		},
		testCasePauperCommander: {
			raw: map[string]string{paramFormat: "paupercommander"}, wantErr: `unsupported format "paupercommander"`,
		},
		testCaseUnknownFormat: {raw: map[string]string{paramFormat: testNoFormat}, wantErr: "accepted: standard,"},
		"multi-line idea": {
			raw:     map[string]string{paramFormat: testModern, paramIdea: "burn\n## Rules"},
			wantErr: "invalid idea",
		},
		"overlong idea": {
			raw:     map[string]string{paramFormat: testModern, paramIdea: strings.Repeat("a", maxPromptArgLength+1)},
			wantErr: "invalid idea",
		},
		"budget not an amount": {
			raw:     map[string]string{paramFormat: testModern, paramBudget: "a few"},
			wantErr: `invalid budget "a few"`,
		},
		"invalid sideboard": {
			raw:     map[string]string{paramFormat: testModern, paramWantSideboard: "maybe"},
			wantErr: "accepted: yes or no",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := parseConstructedPromptArgs(tt.raw)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestConstructedFormatErrorNamesCommanderPromptOnlyForCommanderFormats(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{defaultFormat: true, "duel": true, testNoFormat: false, "gladiator": false} {
		_, err := parseConstructedPromptArgs(map[string]string{paramFormat: name})
		if err == nil {
			t.Fatalf("format %s accepted", name)
		}
		if got := strings.Contains(err.Error(), promptBuildCommanderDeck); got != want {
			t.Errorf("format %s: error %q names %s = %t, want %t", name, err, promptBuildCommanderDeck, got, want)
		}
	}
}

func TestRenderConstructedPrompt(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		args    constructedPromptArgs
		want    []string
		notWant []string
	}{
		"pauper without options": {
			args: constructedPromptArgs{format: constructedTestFormat(t, testPauper), sideboard: true},
			want: []string{
				"Build a legal Pauper deck",
				"- Sideboard: yes, 15 cards",
				"at least 60 cards",
				"At most 4 copies",
				"Sideboard: up to 15 cards.",
				"printed at common rarity",
				"no metagame or tournament data",
				"ask the user for a deck idea",
				"may also name a budget or skip the sideboard",
				"`get_banned_list` with `format` pauper",
				"`check_commander_legality` and `format` pauper",
				"`search_archidekt_decks` with `format` pauper and a key card as `card`",
				"`f:pauper`",
				"`suggest_cards_by_tag` is for Commander decks only",
				"`search_combos` with `format` pauper",
				"If `validate_deck` takes a `format`, call it with `format` pauper",
				"If it has no `format`, or rejects it, do not use it",
				"If `analyze_deck` takes a `format`, call it with `format` pauper, the main deck as `decklist` and " +
					"the sideboard as `sideboard`. Apply the tips on the mana base",
				"one `search_cards` query with `limit` 50, such as `f:pauper (!\"Card A\" or !\"Card B\")`",
				"`group_by_type` set to true",
				"second time with only the sideboard",
				"second code block",
			},
			notWant: []string{"restricted", "Budget for", "card_price", "Deck idea:", "%!"},
		},
		"vintage with restricted cards": {
			args: constructedPromptArgs{format: constructedTestFormat(t, "vintage"), idea: "Doomsday", sideboard: true},
			want: []string{
				"- Deck idea: Doomsday",
				"Vintage has restricted cards: at most one copy each",
				"and the restricted ones",
				"Build around the idea above",
			},
			notWant: []string{"common rarity", "ask the user for a deck idea", "%!"},
		},
		"no sideboard, budget": {
			args: constructedPromptArgs{format: constructedTestFormat(t, testModern), budget: "100 USD"},
			want: []string{
				"- Sideboard: no, main deck only",
				"- Budget for the whole deck: 100 USD",
				"`usd<=N`",
				"the main deck as `decklist`, with `budget` 100 and `price_market` \"tcgplayer\". If the deck is over budget",
				"in `protected_cards`",
				"may also name a budget.",
			},
			notWant: []string{
				"Sideboard: up to", "second code block", "second time", "sideboard cards against", "as `sideboard`",
				"as an estimate", "%!",
			},
		},
		"budget in euros with a sideboard": {
			args: constructedPromptArgs{
				format: constructedTestFormat(t, testModern), budget: "49.50 EUR", sideboard: true,
			},
			want: []string{
				"and the sideboard as `sideboard`, with `budget` 49.50 and `price_market` \"cardmarket\".",
			},
			notWant: []string{"as an estimate", "%!"},
		},
		"BRL budget": {
			args: constructedPromptArgs{
				format:    constructedTestFormat(t, testModern),
				budget:    "300 BRL",
				sideboard: true,
			},
			want: []string{
				"there is no BRL filter",
				"with `get_card_price`",
				"total of the main deck and sideboard",
			},
			notWant: []string{"`price_market`", "%!"},
		},
		"old school is not on Archidekt or Spellbook": {
			args:    constructedPromptArgs{format: constructedTestFormat(t, "oldschool"), sideboard: true},
			want:    []string{"Old School has restricted cards"},
			notWant: []string{"archidekt", "search_combo", "%!"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			text := renderConstructedPrompt(tt.args)
			for _, want := range tt.want {
				if !strings.Contains(text, want) {
					t.Errorf("prompt does not contain %q", want)
				}
			}
			for _, notWant := range tt.notWant {
				if strings.Contains(text, notWant) {
					t.Errorf("prompt contains %q", notWant)
				}
			}
			if t.Failed() {
				t.Log(text)
			}
		})
	}
}

// TestConstructedPromptNamesRegisteredTools checks the tool and parameter names in the prompt for
// every accepted format, so a renamed tool or a format without a data source cannot strand it.
func TestConstructedPromptNamesRegisteredTools(t *testing.T) {
	t.Parallel()
	s, err := New()
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	mcpServer := server.NewMCPServer("test", "0.0.0")
	s.Register(mcpServer)
	const wantTools = "get_banned_list get_card_details check_commander_legality search_cards get_card_rulings search_rules find_card_tags " +
		"validate_deck analyze_deck show_cards"

	for _, format := range formats.All() {
		if !formats.HasSixtyCardDecks(format) {
			continue
		}
		t.Run(format.Name, func(t *testing.T) {
			t.Parallel()
			want := wantTools
			if formats.OnArchidekt(format) {
				want += " search_archidekt_decks get_archidekt_deck"
			}
			if formats.OnSpellbook(format) {
				want += " search_combos"
			}
			args := constructedPromptArgs{format: format, budget: "40 USD", sideboard: true}
			checkPromptToolNames(t, mcpServer, renderConstructedPrompt(args), want)
			args.budget = "40 BRL"
			checkPromptToolNames(t, mcpServer, renderConstructedPrompt(args), want+" get_card_price")
		})
	}
}
