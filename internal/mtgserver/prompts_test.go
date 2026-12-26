package mtgserver

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

const testThrasios = "Thrasios, Triton Hero"

// promptClient returns an initialized MCP client connected to a server built by Register.
func promptClient(t *testing.T) *client.Client {
	t.Helper()
	s, err := New()
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	mcpServer := server.NewMCPServer("test", "0.0.0", server.WithRecovery())
	s.Register(mcpServer)

	c, err := client.NewInProcessClient(mcpServer)
	if err != nil {
		t.Fatalf("NewInProcessClient() error = %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if err = c.Start(t.Context()); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	var init mcp.InitializeRequest
	init.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	init.Params.ClientInfo = mcp.Implementation{Name: "test", Version: "0.0.0"}
	result, err := c.Initialize(t.Context(), init)
	if err != nil {
		t.Fatalf("Initialize() error = %v", err)
	}
	if result.Capabilities.Prompts == nil {
		t.Error("the server does not declare the prompts capability")
	}
	return c
}

func getDeckPrompt(t *testing.T, c *client.Client, args map[string]string) (string, error) {
	t.Helper()
	var request mcp.GetPromptRequest
	request.Params.Name = promptBuildCommanderDeck
	request.Params.Arguments = args
	result, err := c.GetPrompt(t.Context(), request)
	if err != nil {
		return "", fmt.Errorf("get prompt: %w", err)
	}
	if len(result.Messages) != 1 || result.Messages[0].Role != mcp.RoleUser {
		t.Fatalf("messages = %+v, want one user message", result.Messages)
	}
	text, ok := mcp.AsTextContent(result.Messages[0].Content)
	if !ok {
		t.Fatalf("content = %T, want text", result.Messages[0].Content)
	}
	return text.Text, nil
}

func TestPromptListedAndFetched(t *testing.T) {
	t.Parallel()
	c := promptClient(t)

	list, err := c.ListPrompts(t.Context(), mcp.ListPromptsRequest{})
	if err != nil {
		t.Fatalf("ListPrompts() error = %v", err)
	}
	prompt := findPrompt(t, list.Prompts, promptBuildCommanderDeck)
	required := make(map[string]bool)
	for _, arg := range prompt.Arguments {
		required[arg.Name] = arg.Required
	}
	for _, name := range []string{paramCommander, paramPartner, paramBracket, paramBudget, paramTheme} {
		got, ok := required[name]
		if !ok || got != (name == paramCommander) {
			t.Errorf("argument %s: listed = %t, required = %t", name, ok, got)
		}
	}

	text, err := getDeckPrompt(t, c, map[string]string{paramCommander: testAtraxa})
	if err != nil {
		t.Fatalf("GetPrompt() error = %v", err)
	}
	if !strings.Contains(text, "- Commander: "+testAtraxa) {
		t.Errorf("prompt does not name the commander:\n%s", text)
	}

	if _, err = getDeckPrompt(t, c, map[string]string{paramCommander: testAtraxa, paramBracket: "6"}); err == nil ||
		!errors.Is(err, mcp.ErrInvalidParams) || !strings.Contains(err.Error(), `invalid bracket "6"`) {
		t.Errorf("GetPrompt() with bracket 6: error = %v, want an invalid params error naming the bracket", err)
	}
}

// findPrompt returns the listed prompt called name.
func findPrompt(t *testing.T, prompts []mcp.Prompt, name string) mcp.Prompt {
	t.Helper()
	for _, prompt := range prompts {
		if prompt.Name == name {
			return prompt
		}
	}
	t.Fatalf("prompts = %+v, want one called %s", prompts, name)
	return mcp.Prompt{}
}

func TestParseDeckPromptArgs(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		raw     map[string]string
		want    deckPromptArgs
		wantErr string
	}{
		"commander only": {
			raw:  map[string]string{paramCommander: " " + testAtraxa + " "},
			want: deckPromptArgs{commander: testAtraxa},
		},
		"everything": {
			raw: map[string]string{
				paramCommander: testTymna, paramPartner: testThrasios,
				paramBracket: " 4 ", paramBudget: "150.50 eur", paramTheme: testThemeInfect,
			},
			want: deckPromptArgs{
				commander: testTymna, partner: testThrasios,
				bracket: 4, budget: "150.5 EUR", theme: testThemeInfect,
			},
		},
		"blank optional arguments count as absent": {
			raw: map[string]string{
				paramCommander: testAtraxa,
				paramPartner:   "",
				paramBracket:   " ",
				paramBudget:    "",
				paramTheme:     " ",
			},
			want: deckPromptArgs{commander: testAtraxa},
		},
		"no commander":    {wantErr: "a card name is required"},
		"blank commander": {raw: map[string]string{paramCommander: "  "}, wantErr: "a card name is required"},
		"same commander twice": {
			raw:     map[string]string{paramCommander: testTymna, paramPartner: "tymna the weaver"},
			wantErr: "must differ from commander",
		},
		"multi-line second commander": {
			raw:     map[string]string{paramCommander: testTymna, paramPartner: "a\nb"},
			wantErr: "invalid partner",
		},
		"multi-line theme": {
			raw:     map[string]string{paramCommander: testAtraxa, paramTheme: "infect\n## Rules"},
			wantErr: "invalid theme",
		},
		"overlong commander": {
			raw:     map[string]string{paramCommander: strings.Repeat("a", maxPromptArgLength+1)},
			wantErr: "invalid commander",
		},
		"invalid bracket": {
			raw:     map[string]string{paramCommander: testAtraxa, paramBracket: "0"},
			wantErr: "accepted: whole numbers 1 to 5",
		},
		"invalid budget": {
			raw:     map[string]string{paramCommander: testAtraxa, paramBudget: "cheap"},
			wantErr: "invalid budget",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := parseDeckPromptArgs(tt.raw)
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

func TestParseBracket(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]int{"": 0, "1": 1, "5": 5} {
		if got, err := parseBracket(raw); err != nil || got != want {
			t.Errorf("parseBracket(%q) = %d, %v; want %d", raw, got, err, want)
		}
	}
	for _, raw := range []string{"0", "6", "-1", "2.5", "three"} {
		if _, err := parseBracket(raw); err == nil {
			t.Errorf("parseBracket(%q) succeeded, want an error", raw)
		}
	}
}

func TestParseBudget(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		"": "", "150": "150 USD", "$99.5": "99.5 USD", "200 usd": "200 USD", "80 EUR": "80 EUR", "500 brl": "500 BRL",
	} {
		if got, err := parseBudget(raw); err != nil || got != want {
			t.Errorf("parseBudget(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{"0", "-5", "NaN", "Inf", "cheap", "100 GBP", "$100 EUR", "1,000", "$"} {
		if got, err := parseBudget(raw); err == nil {
			t.Errorf("parseBudget(%q) = %q, want an error", raw, got)
		}
	}
}

func TestRenderDeckPrompt(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		args    deckPromptArgs
		want    []string
		notWant []string
	}{
		"single commander": {
			args: deckPromptArgs{commander: testAtraxa},
			want: []string{
				"Exactly 100 cards: 99 in the main deck plus one commander",
				"`validate_deck` with `commander` and a `decklist` of the 99 main-deck cards",
				"Singleton",
				"`N Card Name`",
				"`get_game_changers`",
				"`search_combos`",
				"No target was given",
				"ask the user to choose",
				"Bracket 1 (",
				"Bracket 5 (",
				"may also name a budget or a theme",
				"If it lists several cards instead, show the possible commanders with `show_cards` first",
				"call `show_cards` once with the commander as `commander`",
			},
			notWant: []string{
				"`partner`",
				"Second commander",
				"Budget for",
				"To stay in budget",
				"`analyze_deck`",
				"Theme:",
				"%!",
			},
		},
		"two commanders": {
			args: deckPromptArgs{commander: testTymna, partner: testThrasios},
			want: []string{
				"- Second commander: " + testThrasios,
				"Exactly 100 cards: 98 in the main deck plus two commanders",
				"combined color identity of both commanders",
				"`get_edhrec_recommendations` with `commander` and `partner`, in either order",
				"`validate_deck` with `commander`, `partner` and a `decklist` of the 98 main-deck cards",
				"`estimate_bracket` with `commander`, `partner` and the same `decklist`",
				"both commanders first", "with both commanders, one per line, as `commander`",
			},
			notWant: []string{"99 in the main deck", "%!"},
		},
		"BRL budget": {
			args:    deckPromptArgs{commander: testAtraxa, budget: "500 BRL"},
			want:    []string{"there is no BRL filter", "may also name a theme."},
			notWant: []string{"`analyze_deck`", "%!"},
		},
		"USD budget": {
			args: deckPromptArgs{commander: testAtraxa, budget: "99.5 USD"},
			want: []string{
				"`analyze_deck` with `commander`, the same `decklist`, `budget` 99.5 and `price_market` \"tcgplayer\"",
			},
			notWant: []string{"%!"},
		},
		"all options": {
			args: deckPromptArgs{commander: testAtraxa, bracket: 3, budget: "150 EUR", theme: testThemeInfect},
			want: []string{
				"- Target bracket: 3", "Bracket 3 (", "Up to three Game Changers",
				"Permanent fast mana means these Game Changers: Ancient Tomb, Chrome Mox,",
				"the estimate counts Game Changers and the permanent fast mana among them",
				"- Budget for the whole deck: 150 EUR", "`get_card_price`", "`price_tier`",
				"- Theme: " + testThemeInfect,
				"the same `decklist`, `bracket` 3, `budget` 150 and `price_market` \"cardmarket\"",
			},
			notWant: []string{
				"`search_combos`",
				"No target was given",
				"may also name",
				"Bracket 2 (",
				"Bracket 4 (",
				"count it yourself",
				"%!",
			},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			text := renderDeckPrompt(tt.args)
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

// TestDeckPromptNamesRegisteredTools checks that every name in backticks is a registered tool
// or a parameter of a tool the prompt names, so renaming either one cannot strand the prompt.
func TestDeckPromptNamesRegisteredTools(t *testing.T) {
	t.Parallel()
	s, err := New()
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	mcpServer := server.NewMCPServer("test", "0.0.0")
	s.Register(mcpServer)
	const wantTools = "get_card_details get_edhrec_recommendations search_cards get_game_changers " +
		"validate_deck find_deck_combos estimate_bracket show_cards"

	for name, args := range map[string]deckPromptArgs{
		"single commander": {commander: testAtraxa},
		"all options": {
			commander: testTymna, partner: testThrasios, bracket: 2, budget: "100 USD", theme: testThemeInfect,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkPromptToolNames(t, mcpServer, renderDeckPrompt(args), wantTools)
		})
	}
}

// checkPromptToolNames checks that every name in backticks in text is a registered tool or a
// parameter of a tool the text names, and that the text names each of wantTools.
func checkPromptToolNames(t *testing.T, mcpServer *server.MCPServer, text, wantTools string) {
	t.Helper()
	identifier := regexp.MustCompile("`([a-z_]+)`")
	var tools, params, others []string
	for _, match := range identifier.FindAllStringSubmatch(text, -1) {
		tool := mcpServer.GetTool(match[1])
		if tool == nil {
			others = append(others, match[1])
			continue
		}
		tools = append(tools, match[1])
		for param := range tool.Tool.InputSchema.Properties {
			params = append(params, param)
		}
	}
	for _, other := range others {
		if !slices.Contains(params, other) {
			t.Errorf("`%s` is neither a registered tool nor a parameter of a named tool", other)
		}
	}
	for want := range strings.FieldsSeq(wantTools) {
		if !slices.Contains(tools, want) {
			t.Errorf("the prompt does not name the tool %s", want)
		}
	}
}

func TestBracketGuidanceCoversEveryBracket(t *testing.T) {
	t.Parallel()
	guidance := bracketGuidance()
	if len(guidance) != maxBracket-minBracket+1 {
		t.Errorf("guidance has %d entries, want %d", len(guidance), maxBracket-minBracket+1)
	}
	for bracket := minBracket; bracket <= maxBracket; bracket++ {
		if guidance[bracket] == "" {
			t.Errorf("no guidance for bracket %d", bracket)
		}
	}
}
