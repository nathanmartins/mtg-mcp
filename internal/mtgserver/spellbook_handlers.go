package mtgserver

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/nathanmartins/mtg-mcp/internal/formats"
	"github.com/nathanmartins/mtg-mcp/internal/logging"
	"github.com/nathanmartins/mtg-mcp/internal/spellbook"
)

// Argument names of the Commander Spellbook tools.
const (
	spellbookCardsArg    = "cards"
	spellbookColorsArg   = "color_identity"
	spellbookPartnerArg  = "partner"
	spellbookDecklistArg = "decklist"
)

var (
	errEmptyDecklist    = errors.New("the decklist contains no card names")
	errUnknownCommander = errors.New("commander not recognized by Commander Spellbook (check the spelling)")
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
		key := cardKey(name)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		distinct = append(distinct, strings.TrimSpace(name))
	}
	return distinct
}

func (s *Server) handleSearchCombos(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	rawCards, err := request.RequireString(spellbookCardsArg)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	cards := distinctNames(parseDecklistString(rawCards))
	if len(cards) == 0 || len(cards) > spellbook.MaxSearchCards {
		return mcp.NewToolResultError(fmt.Sprintf("invalid %s: expected 1 to %d card names, got %d",
			spellbookCardsArg, spellbook.MaxSearchCards, len(cards))), nil
	}

	colors, err := spellbookColors(request.GetArguments())
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	limit, err := cappedIntArg(request.GetArguments(), "limit",
		spellbook.DefaultSearchLimit, 1, spellbook.MaxSearchLimit)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	format, err := formatArg(request.GetArguments(), formats.OnSpellbook)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	params := spellbook.SearchParams{Cards: cards, Colors: colors, Limit: limit, Format: format}
	result, err := s.spellbook.SearchCombos(ctx, params)
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "search_combos").Strs("cards", cards).Msg("Combo search failed")
		return mcp.NewToolResultError(fmt.Sprintf("Failed to search combos: %v", err)), nil
	}
	return mcp.NewToolResultText(spellbook.FormatSearchResult(result, params)), nil
}

// spellbookDeck is a decklist whose names were checked against Commander Spellbook.
type spellbookDeck struct {
	deck     spellbook.Deck
	estimate *spellbook.Estimate
	// unknown lists the names Commander Spellbook does not know and therefore ignores.
	unknown []string
}

// resolveSpellbookDeck reads the commander, partner and decklist arguments and checks every
// name. Commander Spellbook silently drops names it does not know, and knows double-faced cards
// only by their full "Front // Back" name, while decklists usually give the front face. Dropped
// names are therefore looked up on Scryfall and sent again in full.
func (s *Server) resolveSpellbookDeck(ctx context.Context, request mcp.CallToolRequest) (*spellbookDeck, error) {
	commander, err := request.RequireString(paramCommander)
	if err != nil {
		return nil, fmt.Errorf("read arguments: %w", err)
	}
	partner, err := optionalStringArg(request.GetArguments(), spellbookPartnerArg)
	if err != nil {
		return nil, err
	}
	decklist, err := request.RequireString(spellbookDecklistArg)
	if err != nil {
		return nil, fmt.Errorf("read arguments: %w", err)
	}
	commanders, main := []string{commander, partner}, parseDecklistString(decklist)

	resolved, err := s.checkSpellbookDeck(ctx, commanders, main)
	if err != nil {
		return nil, err
	}
	if fullNames := s.doubleFacedNames(ctx, resolved.unknown); len(fullNames) > 0 {
		resolved, err = s.checkSpellbookDeck(ctx, renameCards(commanders, fullNames), renameCards(main, fullNames))
		if err != nil {
			return nil, err
		}
	}

	for _, card := range resolved.deck.Commanders {
		if slices.Contains(resolved.unknown, card.Card) {
			return nil, fmt.Errorf("%w: %s", errUnknownCommander, card.Card)
		}
	}
	return resolved, nil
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

// doubleFacedNames maps the names that are one face of a card, keyed by cardKey, to the card's
// full name. A failed lookup only means those names stay unrecognized, which the output reports.
func (s *Server) doubleFacedNames(ctx context.Context, names []string) map[string]string {
	if len(names) == 0 {
		return nil
	}
	cards, _, err := s.lookupCards(ctx, names)
	if err != nil {
		logging.Get().Warn().Err(err).Msg("Looking up double-faced card names failed")
		return nil
	}
	fullNames := make(map[string]string)
	for _, name := range names {
		if card, ok := cards[cardKey(name)]; ok && cardKey(card.Name) != cardKey(name) {
			fullNames[cardKey(name)] = card.Name
		}
	}
	return fullNames
}

func renameCards(names []string, fullNames map[string]string) []string {
	renamed := make([]string, len(names))
	for i, name := range names {
		renamed[i] = name
		if fullName, ok := fullNames[cardKey(name)]; ok {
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
	resolved, err := s.resolveSpellbookDeck(ctx, request)
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "find_deck_combos").Msg("Reading the deck failed")
		return mcp.NewToolResultError(err.Error()), nil
	}

	combos, err := s.spellbook.FindDeckCombos(ctx, resolved.deck, resolved.estimate.Cards)
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "find_deck_combos").Msg("Finding deck combos failed")
		return mcp.NewToolResultError(fmt.Sprintf("Failed to find deck combos: %v", err)), nil
	}
	return mcp.NewToolResultText(spellbook.FormatDeckCombos(combos, resolved.deck, resolved.unknown, limit)), nil
}

func (s *Server) handleEstimateBracket(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	limit, err := cappedIntArg(request.GetArguments(), "limit", spellbook.DefaultDeckLimit, 1, spellbook.MaxDeckLimit)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	resolved, err := s.resolveSpellbookDeck(ctx, request)
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "estimate_bracket").Msg("Estimating the bracket failed")
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText(
		spellbook.FormatEstimate(resolved.estimate, resolved.deck, resolved.unknown, limit),
	), nil
}
