package mtgserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/nathanmartins/mtg-mcp/internal/logging"
	"github.com/nathanmartins/mtg-mcp/internal/spellbook"
)

// Argument names of the Commander Spellbook tools.
const (
	spellbookCardsArg  = "cards"
	spellbookColorsArg = "color_identity"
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

	params := spellbook.SearchParams{Cards: cards, Colors: colors, Limit: limit}
	result, err := s.spellbook.SearchCombos(ctx, params)
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "search_combos").Strs("cards", cards).Msg("Combo search failed")
		return mcp.NewToolResultError(fmt.Sprintf("Failed to search combos: %v", err)), nil
	}
	return mcp.NewToolResultText(spellbook.FormatSearchResult(result, params)), nil
}
