package mtgserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/nathanmartins/mtg-mcp/v4/formats"
)

const (
	promptBuildConstructedDeck = "build_constructed_deck"

	paramIdea          = "idea"
	paramWantSideboard = "sideboard"

	constructedMinDeckSize  = 60
	constructedMaxCopies    = 4
	constructedSideboardMax = 15
)

func hasCommander(f formats.Format) bool { return f.HasCommander }

// constructedPromptArgs are the validated arguments of the build_constructed_deck prompt.
type constructedPromptArgs struct {
	format    formats.Format
	idea      string // empty when not given
	budget    string // "50 USD"; empty when not given
	sideboard bool
}

// registerConstructedPrompt registers the prompt for 60-card formats.
func (s *Server) registerConstructedPrompt(mcpServer *server.MCPServer) {
	prompt := mcp.NewPrompt(
		promptBuildConstructedDeck,
		mcp.WithPromptTitle("Build a 60-card deck"),
		mcp.WithPromptDescription(
			"Build a legal 60-card deck for Pauper, Modern, Legacy, Vintage, Pioneer, Standard or another format "+
				"without a commander, step by step with this server's card, combo and deck tools",
		),
		mcp.WithArgument(paramFormat,
			mcp.RequiredArgument(),
			mcp.ArgumentDescription("Format (accepted: "+formats.Names(formats.HasSixtyCardDecks)+")"),
		),
		mcp.WithArgument(paramIdea,
			mcp.ArgumentDescription(
				"Deck idea: a card, a strategy or archetype such as 'mono-blue tempo', or colors (optional)",
			),
		),
		mcp.WithArgument(paramBudget,
			mcp.ArgumentDescription(
				"Budget for the whole deck: an amount with an optional currency, USD (default), EUR or BRL "+
					"(e.g., '50' or '50 EUR')",
			),
		),
		mcp.WithArgument(paramWantSideboard,
			mcp.ArgumentDescription("Whether to build a 15-card sideboard: yes (default) or no"),
		),
	)
	mcpServer.AddPrompt(prompt, s.handleBuildConstructedDeck)
}

func (s *Server) handleBuildConstructedDeck(
	_ context.Context,
	request mcp.GetPromptRequest,
) (*mcp.GetPromptResult, error) {
	args, err := parseConstructedPromptArgs(request.Params.Arguments)
	if err != nil {
		return nil, fmt.Errorf(
			"%s: %w",
			promptBuildConstructedDeck,
			server.NewHandlerError(&invalidPromptArgError{err: err}),
		)
	}
	return mcp.NewGetPromptResult(
		"Build a "+args.format.Label+" deck",
		[]mcp.PromptMessage{
			mcp.NewPromptMessage(mcp.RoleUser, mcp.NewTextContent(renderConstructedPrompt(args))),
		},
	), nil
}

// parseConstructedPromptArgs validates the raw prompt arguments. As in the Commander prompt, a
// blank optional argument counts as not given.
func parseConstructedPromptArgs(raw map[string]string) (constructedPromptArgs, error) {
	var args constructedPromptArgs
	name := strings.TrimSpace(raw[paramFormat])
	if name == "" {
		return constructedPromptArgs{}, fmt.Errorf("%w %s: a format is required (accepted: %s)",
			errInvalid, paramFormat, formats.Names(formats.HasSixtyCardDecks))
	}
	format, err := formats.Find(name, formats.HasSixtyCardDecks)
	if err != nil {
		err = fmt.Errorf("%w %s: %w", errInvalid, paramFormat, err)
		if _, isCommander := formats.Find(name, hasCommander); isCommander == nil {
			err = fmt.Errorf("%w; it has a commander, for Commander use %s", err, promptBuildCommanderDeck)
		}
		return constructedPromptArgs{}, err
	}
	args.format = format

	if args.idea, err = promptTextArg(raw, paramIdea); err != nil {
		return constructedPromptArgs{}, err
	}
	if args.budget, err = parseBudget(raw[paramBudget]); err != nil {
		return constructedPromptArgs{}, err
	}
	if args.sideboard, err = parseYesNo(raw[paramWantSideboard], paramWantSideboard, true); err != nil {
		return constructedPromptArgs{}, err
	}
	return args, nil
}

// parseYesNo reads a yes/no prompt argument. Prompt arguments are strings, so the usual spellings
// of a boolean are accepted too. A blank value yields fallback.
func parseYesNo(raw, key string, fallback bool) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return fallback, nil
	case "yes", "y", "true":
		return true, nil
	case "no", "n", "false":
		return false, nil
	default:
		return false, fmt.Errorf("%w %s %q (accepted: yes or no)", errInvalid, key, raw)
	}
}

// renderConstructedPrompt writes the workflow text. As in renderDeckPrompt, tool and parameter
// names are in backticks, which the tests check against the registered tools.
func renderConstructedPrompt(args constructedPromptArgs) string {
	var out strings.Builder
	write := func(format string, a ...any) { _, _ = fmt.Fprintf(&out, format, a...) }
	format := args.format

	write("Build a legal %s deck with the tools of this server.\n\n", format.Label)
	write("- Format: %s (`format` value: %s)\n", format.Label, format.Name)
	if args.idea != "" {
		write("- Deck idea: %s\n", args.idea)
	}
	if args.budget != "" {
		write("- Budget for the whole deck: %s\n", args.budget)
	}
	if args.sideboard {
		write("- Sideboard: yes, %d cards\n", constructedSideboardMax)
	} else {
		write("- Sideboard: no, main deck only\n")
	}

	write("\n## Rules\n\n")
	for _, rule := range constructedRules(args) {
		write("- %s\n", rule)
	}

	write("\n## Deck idea\n\n%s", ideaSection(args))

	write("\n## Steps\n\n")
	for i, step := range constructedSteps(args) {
		write("%d. %s\n", i+1, step)
	}

	write("\n## Final answer\n\n")
	write("Give the main deck in one code block, one card per line as `N Card Name`, with basic lands on one line " +
		"per name. No headings, comments, set codes or blank lines inside the block, so it imports into Moxfield " +
		"and Archidekt as is.")
	if args.sideboard {
		write(" Give the sideboard in a second code block of the same kind, headed Sideboard outside the block, " +
			"and tell the user to import it as the sideboard.")
	}
	write("\n\nOutside the blocks, say briefly how the deck wins, what it is weak against")
	if args.sideboard {
		write(", what the sideboard answers")
	}
	write(", and anything you could not verify.\n")
	return out.String()
}

// constructedRules lists the deck-construction rules of the format, short.
func constructedRules(args constructedPromptArgs) []string {
	format := args.format
	rules := []string{
		fmt.Sprintf("Main deck: at least %d cards; aim for exactly %d.",
			constructedMinDeckSize, constructedMinDeckSize),
		fmt.Sprintf("At most %d copies of each card in main deck and sideboard together, except basic lands and "+
			"cards whose own text allows more.", constructedMaxCopies),
	}
	if args.sideboard {
		rules = append(rules, fmt.Sprintf("Sideboard: up to %d cards.", constructedSideboardMax))
	}
	if format.HasRestricted {
		rules = append(rules, format.Label+" has restricted cards: at most one copy each. "+
			"`get_banned_list` lists them next to the banned cards.")
	}
	if format.Name == "pauper" {
		rules = append(rules, "Pauper allows only cards printed at common rarity. A card's rarity in one printing "+
			"does not settle it; the legality from the tools does.")
	}
	rules = append(rules,
		"Bans and the card pool change; take legality and card facts from the tools, not from memory.",
		readCardsHint(),
		"This server has no metagame or tournament data. Do not claim win rates, tiers or tournament results; "+
			"decks found on Archidekt are lists people published, not results.",
		"Lands, as rough guidance: about 16-20 for a low curve (most spells at one or two mana), 21-24 for a "+
			"middle curve, 24-27 for control or expensive spells. Cheap card draw and mana sources can lower it.",
	)
	return rules
}

// ideaSection asks for a deck idea unless one was given.
func ideaSection(args constructedPromptArgs) string {
	if args.idea != "" {
		return "Build around the idea above. If it names a card, it is a key card of the deck; if it names colors, " +
			"stay in them; if it names a strategy, choose cards that carry it out.\n"
	}
	open := "Before the first step, ask the user for a deck idea: a card to build around, a strategy such as " +
		"aggro, tempo, control or combo, or colors. In the same question, mention that they may also name a budget"
	if !args.sideboard {
		open += "."
	} else {
		open += " or skip the sideboard."
	}
	return open + " Do not ask for more details. If they leave it to you, pick an idea that suits the format and " +
		"name it.\n"
}

// constructedSteps returns the workflow steps in order.
func constructedSteps(args constructedPromptArgs) []string {
	name := args.format.Name
	steps := []string{
		fmt.Sprintf("Call `get_banned_list` with `format` %s to see the cards you may not play%s.",
			name, restrictedSuffix(args.format)),
		fmt.Sprintf("Look up each key card with `get_card_details`, and check that it is legal with "+
			"`check_commander_legality` and `format` %s. If a key card is not legal, tell the user and suggest "+
			"another idea.", name),
	}
	if formats.OnArchidekt(args.format) {
		steps = append(steps, fmt.Sprintf("See how others built the idea: call `search_archidekt_decks` with "+
			"`format` %s and a key card as `card`, then read one or two lists with `get_archidekt_deck`. "+
			"Use them for ideas, not as proof that a deck is strong.", name))
	}
	steps = append(steps, constructedSearchStep(args))
	if formats.OnSpellbook(args.format) {
		steps = append(steps, fmt.Sprintf("If the deck should win with a combo, call `search_combos` with "+
			"`format` %s, `color_identity` for the deck's colors, and `cards` for a key card or `result` such as "+
			"\"infinite\" or \"win the game\". Its popularity numbers count Commander decks, not this format.", name))
	}
	steps = append(steps,
		fmt.Sprintf("Draft the %d main-deck cards: most important cards as four copies, a curve that fits the plan, "+
			"and the lands from the rules above.", constructedMinDeckSize),
	)
	if args.sideboard {
		steps = append(steps, fmt.Sprintf("Draft up to %d sideboard cards against strategies the deck is weak to, "+
			"such as fast aggro, graveyard decks, artifacts or counterspells. Name the matchup each card is for.",
			constructedSideboardMax))
	}
	if args.budget != "" && budgetParams(args.budget) == "" {
		steps = append(steps, budgetStep(args))
	}
	steps = append(steps,
		constructedValidateStep(args),
		"Fix every problem, keep the counts right, and check again until the deck passes.",
		constructedAnalyzeStep(args),
		constructedShowStep(args),
	)
	return steps
}

func restrictedSuffix(f formats.Format) string {
	if f.HasRestricted {
		return " and the restricted ones"
	}
	return ""
}

func constructedSearchStep(args constructedPromptArgs) string {
	step := fmt.Sprintf("Fill the roles with `search_cards`, which takes Scryfall syntax; always include "+
		"`f:%s`. For example, `f:%s c<=UB otag:removal` finds removal in blue and black. ",
		args.format.Name, args.format.Name) +
		"Useful tags are `otag:removal`, `otag:counterspell`, `otag:card-advantage` and `otag:ramp`; " +
		"`find_card_tags` with a `theme` finds more. " +
		"`suggest_cards_by_tag` is for Commander decks only, so do not use it here."
	if args.budget != "" {
		step += " To stay in budget, cap the price per card with `usd<=N` or `eur<=N`"
		if strings.HasSuffix(args.budget, currencyBRL) {
			step += " (there is no BRL filter, so convert the cap to USD)"
		}
		step += "."
	}
	return step
}

// budgetStep adds up the price by hand, for a budget in a currency that analyze_deck has no prices in.
func budgetStep(args constructedPromptArgs) string {
	cards := "main deck"
	if args.sideboard {
		cards = "main deck and sideboard"
	}
	return fmt.Sprintf("Check the budget of %s: look up the cards likely to cost most with `get_card_price`, "+
		"multiply by their copies, and give the total of the %s as an estimate. Swap cards if it is over.",
		args.budget, cards)
}

// constructedValidateStep asks for validate_deck where it knows the format, and for the same checks
// by hand where it does not: older versions of the tool check Commander decks only. One search with
// exact names checks the legality of the whole deck in a single request.
func constructedValidateStep(args constructedPromptArgs) string {
	sideboard := ""
	if args.sideboard {
		sideboard = " and the sideboard, if the tool has a parameter for it"
	}
	return fmt.Sprintf("Check the deck. If `validate_deck` takes a `format`, call it with `format` %s, the main "+
		"deck as `decklist`%s. If it has no `format`, or rejects it, do not use it: check the rules yourself. "+
		"Count the cards and copies, and check the legality of every card other than a basic land in one "+
		"`search_cards` query with `limit` 50, such as `f:%s (!\"Card A\" or !\"Card B\")`: a card missing from the result is not "+
		"legal, or misspelled. Check those with `check_commander_legality` and `format` %s.",
		args.format.Name, sideboard, args.format.Name, args.format.Name)
}

// constructedAnalyzeStep asks for the mana base tips of analyze_deck, where the tool takes the format, and
// for its comparison with the budget.
// Older versions of the tool analyze Commander decks only.
func constructedAnalyzeStep(args constructedPromptArgs) string {
	sideboard := ""
	if args.sideboard {
		sideboard = " and the sideboard as `sideboard`"
	}
	withBudget, overBudget := "", ""
	if budget := budgetParams(args.budget); budget != "" {
		withBudget = ", with " + budget
		overBudget = "If the deck is over budget, swap the cards it names for cheaper ones; list cards the user " +
			"wants to keep in `protected_cards`. "
	}
	return fmt.Sprintf(
		"If `analyze_deck` takes a `format`, call it with `format` %s, the main deck as `decklist`%s%s. %s"+
			"Apply the tips on the mana base that fit the plan, such as more lands or more sources of a color, and "+
			"check the deck again after changes. If it has no `format`, skip this step.",
		args.format.Name,
		sideboard,
		withBudget,
		overBudget,
	)
}

// constructedShowStep presents the finished deck. One card per line keeps the quantities.
func constructedShowStep(args constructedPromptArgs) string {
	step := "When the deck is final, call `show_cards` with the main deck as `cards` in lines such as `4 Card Name`, " +
		"and `group_by_type` set to true."
	if args.sideboard {
		step += " Then call it a second time with only the sideboard, so the two stay apart."
	}
	return step + " Do not show drafts."
}
