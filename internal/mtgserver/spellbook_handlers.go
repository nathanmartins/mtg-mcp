package mtgserver

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/nathanmartins/mtg-mcp/v4/internal/cardlookup"
	"github.com/nathanmartins/mtg-mcp/v4/internal/decklist"
	"github.com/nathanmartins/mtg-mcp/v4/internal/formats"
	"github.com/nathanmartins/mtg-mcp/v4/internal/logging"
	"github.com/nathanmartins/mtg-mcp/v4/internal/spellbook"
)

// Argument names of the Commander Spellbook tools.
const (
	spellbookCardsArg    = "cards"
	spellbookColorsArg   = "color_identity"
	spellbookResultArg   = "result"
	spellbookMaxCardsArg = "max_cards"
)

var (
	errNoComboCriterion = errors.New("nothing to search for: give at least one of cards, result, color_identity " +
		"or format (for example format 'commander' to browse all Commander combos)")
	errEmptyDecklist    = errors.New("the decklist contains no card names")
	errUnknownCommander = errors.New("commander not recognized by Commander Spellbook (check the spelling)")
	errNotCommanderDeck = errors.New("not a Commander deck")
)

// spellbookColors reads the optional color identity filter as upper-case WUBRG letters, or "C"
// for colorless. Only these letters pass, so the value is safe to place in a search query.
func spellbookColors(args map[string]any) (string, error) {
	value, err := optionalStringArg(args, spellbookColorsArg)
	if err != nil {
		return "", err
	}
	colors := strings.ToUpper(value)
	if colors != "C" && strings.Trim(colors, "WUBRG") != "" {
		return "", fmt.Errorf("%w %s %q (accepted: letters from WUBRG such as 'WU', or 'C' for colorless)",
			errInvalid, spellbookColorsArg, value)
	}
	return colors, nil
}

// distinctNames trims names and drops empty and repeated ones, ignoring case.
func distinctNames(names []string) []string {
	seen := make(map[string]bool, len(names))
	var distinct []string
	for _, name := range names {
		key := cardlookup.Key(name)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		distinct = append(distinct, strings.TrimSpace(name))
	}
	return distinct
}

// comboSearchParams reads the arguments of search_combos. Every filter is optional, but one must be
// given: a call without any is more likely a mistake than a wish to browse every Commander combo.
func comboSearchParams(args map[string]any) (spellbook.SearchParams, error) {
	var params spellbook.SearchParams
	rawCards, err := optionalStringArg(args, spellbookCardsArg)
	if err != nil {
		return params, err
	}
	names, err := parseDecklistString(rawCards)
	if err != nil {
		return params, err
	}
	params.Cards = distinctNames(names)
	if len(params.Cards) > spellbook.MaxSearchCards {
		return params, fmt.Errorf("%w %s: expected at most %d card names, got %d",
			errInvalid, spellbookCardsArg, spellbook.MaxSearchCards, len(params.Cards))
	}
	if params.Colors, err = spellbookColors(args); err != nil {
		return params, err
	}
	if params.Result, err = optionalStringArg(args, spellbookResultArg); err != nil {
		return params, err
	}
	if params.MaxCards, err = cappedIntArg(args, spellbookMaxCardsArg, 0, 0, math.MaxInt32); err != nil {
		return params, err
	}
	params.Limit, err = cappedIntArg(args, "limit", spellbook.DefaultSearchLimit, 1, spellbook.MaxSearchLimit)
	if err != nil {
		return params, err
	}
	if params.Offset, err = cappedIntArg(args, "offset", 0, 0, math.MaxInt32); err != nil {
		return params, err
	}
	if params.Format, err = formatArg(args, formats.OnSpellbook); err != nil {
		return params, err
	}
	_, formatGiven := args[paramFormat]
	if !formatGiven && len(params.Cards) == 0 && params.Colors == "" && params.Result == "" {
		return params, errNoComboCriterion
	}
	return params, nil
}

func (s *Server) handleSearchCombos(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	params, err := comboSearchParams(request.GetArguments())
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	result, err := s.spellbook.SearchCombos(ctx, params)
	if err != nil {
		logging.Get().
			Error().
			Err(err).
			Str("tool", "search_combos").
			Strs("cards", params.Cards).
			Msg("Combo search failed")
		return mcp.NewToolResultError(fmt.Sprintf("Failed to search combos: %v", err)), nil
	}
	return mcp.NewToolResultText(spellbook.FormatSearchResult(result, params)), nil
}

// spellbookDeck is a decklist whose names were checked against Commander Spellbook.
type spellbookDeck struct {
	args     *deckArgs
	deck     spellbook.Deck
	estimate *spellbook.Estimate
	// unknown lists the names Commander Spellbook does not know and therefore ignores.
	unknown []string
}

// resolveSpellbookDeck reads the deck arguments and checks every name. Commander Spellbook silently
// drops names it does not know, and knows double-faced cards only by their full "Front // Back"
// name, while decklists usually give the front face. Dropped names are therefore looked up on
// Scryfall and sent again in full. purpose says why the tool takes Commander decks only.
func (s *Server) resolveSpellbookDeck(
	ctx context.Context,
	request mcp.CallToolRequest,
	purpose string,
) (*spellbookDeck, error) {
	args, err := s.readDeckArgsIn(ctx, request, commanderDeckOnly(purpose))
	if err != nil {
		return nil, err
	}

	resolved, err := s.checkSpellbookDeck(ctx, args.commanders, args.main)
	if err != nil {
		return nil, err
	}
	if fullNames := s.doubleFacedNames(ctx, resolved.unknown); len(fullNames) > 0 {
		resolved, err = s.checkSpellbookDeck(
			ctx, renameCards(args.commanders, fullNames), renameCards(args.main, fullNames))
		if err != nil {
			return nil, err
		}
	}

	for _, card := range resolved.deck.Commanders {
		if slices.Contains(resolved.unknown, card.Card) {
			return nil, fmt.Errorf("%w: %s", errUnknownCommander, card.Card)
		}
	}
	resolved.args = args
	return resolved, nil
}

// commanderDeckOnly checks decks by the Commander rules, as before there was a format parameter. It
// refuses a linked deck of a format without a commander, with purpose as the reason. Commander-like
// formats pass, and the output warns about them.
func commanderDeckOnly(purpose string) deckFormatChooser {
	return func(linked *decklist.Deck) (formats.Format, error) {
		if linked == nil {
			return formats.Commander(), nil
		}
		format, err := formats.Find(linked.FormatName, formats.OnScryfall)
		if err == nil && !format.HasCommander {
			return formats.Format{}, fmt.Errorf(
				"%w: %q is a %s deck, and %s. validate_deck checks it by the %s rules",
				errNotCommanderDeck,
				strings.Join(strings.Fields(linked.Name), " "),
				format.Label,
				purpose,
				format.Label,
			)
		}
		return formats.Commander(), nil
	}
}

func (s *Server) checkSpellbookDeck(ctx context.Context, commanders, main []string) (*spellbookDeck, error) {
	deck, err := spellbook.NewDeck(commanders, main)
	if err != nil {
		return nil, err
	}
	if len(deck.Commanders) == 0 {
		return nil, fmt.Errorf("%w %s: expected a card name", errInvalid, paramCommander)
	}
	if len(deck.Main) == 0 {
		return nil, errEmptyDecklist
	}
	estimate, err := s.spellbook.EstimateBracket(ctx, deck)
	if err != nil {
		return nil, fmt.Errorf("check the decklist: %w", err)
	}
	return &spellbookDeck{deck: deck, estimate: estimate, unknown: estimate.Unrecognized(deck)}, nil
}

// doubleFacedNames maps the names that are one face of a card, keyed by cardlookup.Key, to the card's
// full name. A failed lookup only means those names stay unrecognized, which the output reports.
func (s *Server) doubleFacedNames(ctx context.Context, names []string) map[string]string {
	if len(names) == 0 {
		return nil
	}
	cards, _, err := s.scryfallClient.Lookup(ctx, names)
	if err != nil {
		logging.Get().Warn().Err(err).Msg("Looking up double-faced card names failed")
		return nil
	}
	fullNames := make(map[string]string)
	for _, name := range names {
		if card, ok := cards[cardlookup.Key(name)]; ok && cardlookup.Key(card.Name) != cardlookup.Key(name) {
			fullNames[cardlookup.Key(name)] = card.Name
		}
	}
	return fullNames
}

func renameCards(names []string, fullNames map[string]string) []string {
	renamed := make([]string, len(names))
	for i, name := range names {
		renamed[i] = name
		if fullName, ok := fullNames[cardlookup.Key(name)]; ok {
			renamed[i] = fullName
		}
	}
	return renamed
}

func (s *Server) handleFindDeckCombos(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	limit, err := cappedIntArg(request.GetArguments(), "limit", spellbook.DefaultDeckLimit, 1, spellbook.MaxDeckLimit)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	resolved, err := s.resolveSpellbookDeck(ctx, request,
		"find_deck_combos looks for combos in Commander decks only (search_combos with a format "+
			"finds combos legal in other formats)")
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "find_deck_combos").Msg("Reading the deck failed")
		return mcp.NewToolResultError(err.Error()), nil
	}

	combos, err := s.spellbook.FindDeckCombos(ctx, resolved.deck, resolved.estimate.Cards)
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "find_deck_combos").Msg("Finding deck combos failed")
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find deck combos: %v", err)), nil
	}
	return mcp.NewToolResultText(resolved.args.describe(
		spellbook.FormatDeckCombos(combos, resolved.deck, resolved.unknown, limit),
	)), nil
}

func (s *Server) handleEstimateBracket(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	limit, err := cappedIntArg(request.GetArguments(), "limit", spellbook.DefaultDeckLimit, 1, spellbook.MaxDeckLimit)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	resolved, err := s.resolveSpellbookDeck(ctx, request, "brackets exist only in Commander")
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "estimate_bracket").Msg("Estimating the bracket failed")
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText(resolved.args.describe(
		spellbook.FormatEstimate(resolved.estimate, resolved.deck, resolved.unknown, limit),
	)), nil
}
