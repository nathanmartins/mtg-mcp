package mtgserver

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/nathanmartins/mtg-mcp/v4/internal/prices"
	"github.com/nathanmartins/mtg-mcp/v4/internal/spellbook"
)

const (
	promptBuildCommanderDeck = "build_commander_deck"

	paramBracket = "bracket"
	paramBudget  = "budget"

	minBracket = 1
	maxBracket = 5
	// minComboBracket is the lowest bracket that allows two-card combos.
	minComboBracket = 4

	// maxPromptArgLength bounds the free-text arguments, in characters. The longest card names
	// are well below it; anything longer is not a card name or a theme.
	maxPromptArgLength = 200

	defaultBudgetCurrency = "USD"
	currencyBRL           = "BRL"
)

// bracketGuidance returns one line per Commander bracket, keyed by bracket number.
//
// Condensed from the official Wizards of the Coast description, as of December 14, 2026:
// https://magic.wizards.com/en/news/announcements/commander-brackets-beta-update-december-14-2026
// The current Game Changer limits are also on the format page:
// https://magic.wizards.com/en/formats/commander
// Brackets are still a beta, so check both pages when changing this text.
func bracketGuidance() map[int]string {
	return map[int]string{
		1: "Bracket 1 (Exhibition): theme before power; expect about nine turns of setup before anyone loses. " +
			"No Game Changers, no two-card combos, no mass land denial, no more than one intended extra turn.",
		2: "Bracket 2 (Battlecruiser): focused but unhurried, with wins set up over several turns; expect about " +
			"eight turns of setup before anyone loses. " +
			"No Game Changers, no two-card combos, no mass land denial, no more than one intended extra turn.",
		3: "Bracket 3 (Clash): more disruption, consistency and power; expect about seven turns of setup before " +
			"anyone loses. Up to three Game Changers, none of them permanent fast mana. " +
			"No two-card combos, no mass land denial, no more than one intended extra turn.",
		4: "Bracket 4 (High-Power): explosive and well tuned; expect about five turns of setup before anyone " +
			"loses. Up to six Game Changers, at most three of them permanent fast mana. " +
			"Two-card combos and extra turns are fine; no mass land denial.",
		5: "Bracket 5 (Unlimited): the strongest deck you can build, cEDH included. " +
			"No restrictions beyond the format's own rules and banned list.",
	}
}

// deckPromptArgs are the validated arguments of the build_commander_deck prompt.
type deckPromptArgs struct {
	commander string
	partner   string // empty for a single commander
	bracket   int    // 0 when not given
	budget    string // "150 USD"; empty when not given
	theme     string // empty when not given
}

// invalidPromptArgError reports a rejected prompt argument as the JSON-RPC "invalid params"
// error the MCP specification asks for. mcp-go would otherwise send an internal error.
type invalidPromptArgError struct {
	err error
}

func (e *invalidPromptArgError) Error() string { return e.err.Error() }

func (e *invalidPromptArgError) Unwrap() error { return e.err }

// JSONRPCError implements server.JSONRPCErrorProvider.
func (e *invalidPromptArgError) JSONRPCError() mcp.JSONRPCError {
	return mcp.NewJSONRPCError(mcp.RequestId{}, mcp.INVALID_PARAMS, e.Error(), nil)
}

// registerPrompts registers MCP prompts.
func (s *Server) registerPrompts(mcpServer *server.MCPServer) {
	deckPrompt := mcp.NewPrompt(
		promptBuildCommanderDeck,
		mcp.WithPromptTitle("Build a Commander deck"),
		mcp.WithPromptDescription(
			"Build a legal 100-card Commander deck step by step with this server's card, EDHREC and validation tools",
		),
		mcp.WithArgument(paramCommander,
			mcp.RequiredArgument(),
			mcp.ArgumentDescription("Commander card name (e.g., 'Atraxa, Praetors' Voice')"),
		),
		mcp.WithArgument(paramPartner,
			mcp.ArgumentDescription("Second commander card name, for decks with two commanders (optional)"),
		),
		mcp.WithArgument(paramBracket,
			mcp.ArgumentDescription(fmt.Sprintf("Target Commander bracket, %d-%d (optional)", minBracket, maxBracket)),
		),
		mcp.WithArgument(paramBudget,
			mcp.ArgumentDescription(
				"Budget for the whole deck: an amount with an optional currency, USD (default), EUR or BRL "+
					"(e.g., '150' or '150 EUR')",
			),
		),
		mcp.WithArgument(paramTheme,
			mcp.ArgumentDescription("Theme or strategy to build around (optional, e.g., 'infect')"),
		),
	)
	mcpServer.AddPrompt(deckPrompt, s.handleBuildCommanderDeck)
	s.registerConstructedPrompt(mcpServer)
}

func (s *Server) handleBuildCommanderDeck(
	_ context.Context,
	request mcp.GetPromptRequest,
) (*mcp.GetPromptResult, error) {
	args, err := parseDeckPromptArgs(request.Params.Arguments)
	if err != nil {
		return nil, fmt.Errorf(
			"%s: %w",
			promptBuildCommanderDeck,
			server.NewHandlerError(&invalidPromptArgError{err: err}),
		)
	}
	return mcp.NewGetPromptResult(
		"Build a Commander deck for "+args.commanderNames(),
		[]mcp.PromptMessage{
			mcp.NewPromptMessage(mcp.RoleUser, mcp.NewTextContent(renderDeckPrompt(args))),
		},
	), nil
}

// parseDeckPromptArgs validates the raw prompt arguments. Clients that show a form send an
// empty string for a field left blank, so a blank optional argument counts as not given.
func parseDeckPromptArgs(raw map[string]string) (deckPromptArgs, error) {
	var args deckPromptArgs
	var err error
	if args.commander, err = promptTextArg(raw, paramCommander); err != nil {
		return deckPromptArgs{}, err
	}
	if args.partner, err = promptTextArg(raw, paramPartner); err != nil {
		return deckPromptArgs{}, err
	}
	if args.theme, err = promptTextArg(raw, paramTheme); err != nil {
		return deckPromptArgs{}, err
	}

	if args.commander == "" {
		return deckPromptArgs{}, fmt.Errorf("%w %s: a card name is required", errInvalid, paramCommander)
	}
	if strings.EqualFold(args.commander, args.partner) {
		return deckPromptArgs{}, fmt.Errorf("%w %s %q: must differ from %s",
			errInvalid, paramPartner, args.partner, paramCommander)
	}

	if args.bracket, err = parseBracket(raw[paramBracket]); err != nil {
		return deckPromptArgs{}, err
	}
	if args.budget, err = parseBudget(raw[paramBudget]); err != nil {
		return deckPromptArgs{}, err
	}
	return args, nil
}

// promptTextArg returns the trimmed free-text argument stored under key. The value ends up
// inside the prompt, so line breaks and other control characters are rejected.
func promptTextArg(raw map[string]string, key string) (string, error) {
	value := strings.TrimSpace(raw[key])
	if strings.ContainsFunc(value, unicode.IsControl) {
		return "", fmt.Errorf("%w %s: must be a single line of text", errInvalid, key)
	}
	if utf8.RuneCountInString(value) > maxPromptArgLength {
		return "", fmt.Errorf("%w %s: must be at most %d characters", errInvalid, key, maxPromptArgLength)
	}
	return value, nil
}

// parseBracket parses the bracket argument; a blank value yields 0, meaning no target.
func parseBracket(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	bracket, err := strconv.Atoi(raw)
	if err != nil || bracket < minBracket || bracket > maxBracket {
		return 0, fmt.Errorf("%w %s %q (accepted: whole numbers %d to %d)",
			errInvalid, paramBracket, raw, minBracket, maxBracket)
	}
	return bracket, nil
}

// parseBudget normalizes "150", "$150" or "150 eur" to an amount and a currency that
// get_card_price reports. A blank value yields "", meaning no budget.
func parseBudget(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	errBudget := fmt.Errorf("%w %s %q (accepted: a positive amount with an optional currency "+
		"USD, EUR or BRL, e.g. \"150\" or \"150 EUR\")", errInvalid, paramBudget, raw)

	number, currency, hasCurrency := strings.Cut(strings.TrimPrefix(raw, "$"), " ")
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if !hasCurrency {
		currency = defaultBudgetCurrency
	}
	switch currency {
	case defaultBudgetCurrency:
	case "EUR", currencyBRL:
		if strings.HasPrefix(raw, "$") {
			return "", errBudget
		}
	default:
		return "", errBudget
	}

	amount, err := strconv.ParseFloat(number, 64)
	if err != nil || math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 {
		return "", errBudget
	}
	return strconv.FormatFloat(amount, 'f', -1, 64) + " " + currency, nil
}

// commanderNames renders one or both commanders for a heading.
func (a deckPromptArgs) commanderNames() string {
	if a.partner == "" {
		return a.commander
	}
	return a.commander + " and " + a.partner
}

// renderDeckPrompt writes the workflow text. Tool and parameter names are in backticks, which
// the tests rely on to check each one against the registered tools.
func renderDeckPrompt(args deckPromptArgs) string {
	var out strings.Builder
	write := func(format string, a ...any) { _, _ = fmt.Fprintf(&out, format, a...) }

	mainDeck := deckValidationBasicCardCount
	commanderCount, commandersFirst := "one commander", "the commander"
	if args.partner != "" {
		mainDeck--
		commanderCount, commandersFirst = "two commanders", "both commanders"
	}

	write("Build a legal Commander deck with the tools of this server.\n\n")
	write("- Commander: %s\n", args.commander)
	if args.partner != "" {
		write("- Second commander: %s\n", args.partner)
	}
	if args.bracket != 0 {
		write("- Target bracket: %d\n", args.bracket)
	}
	if args.budget != "" {
		write("- Budget for the whole deck: %s\n", args.budget)
	}
	if args.theme != "" {
		write("- Theme: %s\n", args.theme)
	}

	write("\n## Rules\n\n")
	write("- Exactly %d cards: %d in the main deck plus %s.\n",
		deckValidationCommanderCount, mainDeck, commanderCount)
	write("- Singleton: one copy of each card, except basic lands and cards whose own text allows more.\n")
	if args.partner == "" {
		write("- Color identity: every card must fit within the commander's color identity.\n")
	} else {
		write("- Color identity: every card must fit within the combined color identity of both commanders.\n")
	}
	write("- Take card facts from the tools, not from memory.\n")

	write("\n## Bracket\n\n%s", bracketSection(args.bracket))
	if open := openOptions(args); args.bracket == 0 && open != "" {
		write("\nIn the same question, mention that the user may also name a %s. Do not ask for more details.\n", open)
	}

	write("\n## Steps\n\n")
	for i, step := range deckPromptSteps(args, mainDeck) {
		write("%d. %s\n", i+1, step)
	}

	write("\n## Final answer\n\n")
	write("Give the finished list in one code block, one card per line as `N Card Name`, %s first. "+
		"Put basic lands on one line per name with their count. The counts must add up to %d. "+
		"No headings, categories, comments, set codes or blank lines inside the block, so it imports into "+
		"Moxfield and Archidekt as is.\n\n", commandersFirst, deckValidationCommanderCount)
	write("Outside the block, say briefly how the deck wins, which bracket it fits and why, and anything you " +
		"could not verify. Remind the user to mark the commander after importing.\n")
	return out.String()
}

// bracketSection describes the target bracket, or all of them when none was chosen.
func bracketSection(bracket int) string {
	var out strings.Builder
	guidance := bracketGuidance()
	if bracket != 0 {
		out.WriteString(guidance[bracket] + "\n")
	} else {
		out.WriteString(
			"No target was given. Before the first step, ask the user to choose one, with a short explanation of each, " +
				"and wait for the answer. If they leave it to you, pick the one that suits the request and name it:\n\n",
		)
		for number := minBracket; number <= maxBracket; number++ {
			out.WriteString("- " + guidance[number] + "\n")
		}
	}
	out.WriteString("\nGame Changers are an official list of especially strong cards; list those you " +
		"can play with `get_game_changers` and its `color_identity`. Permanent fast mana means these Game Changers: " +
		strings.Join(spellbook.PermanentFastMana(), ", ") + ".\n")
	return out.String()
}

// openOptions names the optional arguments that were not given.
func openOptions(args deckPromptArgs) string {
	var open []string
	if args.budget == "" {
		open = append(open, "budget")
	}
	if args.theme == "" {
		open = append(open, "theme")
	}
	return strings.Join(open, " or a ")
}

// deckPromptSteps returns the workflow steps in order.
func deckPromptSteps(args deckPromptArgs, mainDeck int) []string {
	steps := []string{
		commanderStep(args),
		recommendationsStep(args),
		fmt.Sprintf("Draft the %d main-deck cards. Starting points, to adjust to the curve and plan: 36-38 lands, "+
			"about 10 ramp, about 10 card draw, 8-10 targeted removal and 2-4 board wipes. "+
			"Cards can fill two roles; spend the rest on the theme and on ways to win.", mainDeck),
		searchStep(args),
		validateStep(args, mainDeck),
		"Fix every problem it reports, keep the card count right, and run it again until the deck passes.",
		bracketCheckStep(args),
	}
	if step := budgetCheckStep(args); step != "" {
		steps = append(steps, step)
	}
	return append(steps, showDeckStep(args))
}

// partialNameHint covers a commander argument that is only part of a card name.
const partialNameHint = "If it lists several cards instead, show the possible commanders with `show_cards` first, " +
	"then ask the user which one they mean, and use its full name from then on."

func commanderStep(args deckPromptArgs) string {
	if args.partner == "" {
		return "Call `get_card_details` for the commander. Note its color identity, what it rewards, and that it is " +
			"legal and can be a commander. If not, stop and tell the user. " + partialNameHint
	}
	return "Call `get_card_details` for each commander. " + partialNameHint + " Note their combined color identity and what they reward. " +
		"Then check the pair: call `validate_deck` with `commander`, `partner` and any one card as `decklist`, and " +
		"ignore what it says about deck size. If the two cannot lead a deck together, stop and tell the user."
}

func recommendationsStep(args deckPromptArgs) string {
	step := "Call `get_edhrec_recommendations` for the commander."
	if args.partner != "" {
		step = "Call `get_edhrec_recommendations` with `commander` and `partner`, in either order. " +
			"If EDHREC has no page for the pair, call it once per commander instead."
	}
	if args.theme == "" {
		step += " Pick one of the themes it lists that fits the request and call it again with that `theme` slug."
	} else {
		step += " Find the listed theme slug closest to the requested theme and call it again with that `theme`. " +
			"If none fits, build the theme through searches."
	}
	if args.budget != "" {
		step += " If the budget is tight, set `price_tier` to \"budget\"."
	}
	return step + " Popularity is a hint, not a reason to include a card."
}

func searchStep(args deckPromptArgs) string {
	step := "Fill gaps with `search_cards`, which takes Scryfall syntax. For example, " +
		"`f:commander id<=COLORS otag:ramp order:edhrec` finds ramp, with COLORS as the color identity letters " +
		"(`id:c` instead for a colorless deck). Other useful tags are `otag:card-advantage`, `otag:removal` and " +
		"`otag:board-wipe`."
	if args.bracket == 0 || args.bracket >= minComboBracket {
		step += " If the plan includes combos, `search_combos` finds those that use given `cards`."
	}
	if args.budget == "" {
		return step
	}
	step += " To stay in budget, cap the price per card with `usd<=N` or `eur<=N`"
	if strings.HasSuffix(args.budget, currencyBRL) {
		step += " (there is no BRL filter, so convert the cap to USD)"
	}
	return step + ", look up the cards likely " +
		"to cost most with `get_card_price`, and give the total as an estimate."
}

func validateStep(args deckPromptArgs, mainDeck int) string {
	return fmt.Sprintf("Call `validate_deck` with %s and a `decklist` of the %d main-deck cards.",
		commanderParams(args), mainDeck)
}

// bracketCheckStep checks the deck against the target bracket, permanent fast mana included.
func bracketCheckStep(args deckPromptArgs) string {
	return "Call `find_deck_combos` and `estimate_bracket` with " + commanderParams(args) + " and the same " +
		"`decklist`. Judge the combos and the estimated bracket against the bracket above; the estimate counts " +
		"Game Changers and the permanent fast mana among them. If the deck does not fit, " +
		"swap cards and go back to `validate_deck`."
}

// budgetCheckStep checks the price of the deck. It returns "" without a budget, and for one in reais,
// which no marketplace here has prices in.
func budgetCheckStep(args deckPromptArgs) string {
	amount, currency, _ := strings.Cut(args.budget, " ")
	markets := map[string]prices.Market{defaultBudgetCurrency: prices.TCGplayer, "EUR": prices.Cardmarket}
	market, priced := markets[currency]
	if !priced {
		return ""
	}
	bracket := ""
	if args.bracket != 0 {
		bracket = fmt.Sprintf(", `bracket` %d", args.bracket)
	}
	return fmt.Sprintf("Call `analyze_deck` with %s, the same `decklist`%s, `budget` %s and `price_market` \"%s\". "+
		"If the deck is over budget, swap the cards it names and go back to `validate_deck`. "+
		"List cards the user wants to keep in `protected_cards`.",
		commanderParams(args), bracket, amount, market)
}

// showDeckStep presents the finished deck. One card per line keeps the quantities of basic lands.
func showDeckStep(args deckPromptArgs) string {
	commanders := "the commander"
	if args.partner != "" {
		commanders = "both commanders, one per line,"
	}
	return "When the deck is final, call `show_cards` once with " + commanders + " as `commander`, the main deck as " +
		"`cards` in lines such as `9 Island`, and `group_by_type` set to true. Do not show drafts."
}

// commanderParams names the parameters that take the commanders in the deck tools.
func commanderParams(args deckPromptArgs) string {
	if args.partner == "" {
		return "`commander`"
	}
	return "`commander`, `partner`"
}
