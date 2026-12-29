package mtgserver

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/nathanmartins/mtg-mcp/v4/internal/archidekt"
	"github.com/nathanmartins/mtg-mcp/v4/internal/formats"
	"github.com/nathanmartins/mtg-mcp/v4/internal/logging"
)

func (s *Server) handleGetArchidektDeck(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	deckIDStr, err := request.RequireString("deck_id")
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "get_archidekt_deck").Msg("Missing deck_id parameter")
		return mcp.NewToolResultError(err.Error()), nil
	}

	deckID, err := archidekt.ExtractDeckID(deckIDStr)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Invalid deck ID: %v", err)), nil
	}

	logging.Get().Info().
		Str("tool", "get_archidekt_deck").
		Int("deck_id", deckID).
		Msg("Fetching Archidekt deck")

	deck, err := s.archidekt.GetDeck(ctx, deckID)
	if err != nil {
		logging.Get().Error().
			Err(err).
			Str("tool", "get_archidekt_deck").
			Int("deck_id", deckID).
			Msg("Failed to fetch Archidekt deck")
		return mcp.NewToolResultError(fmt.Sprintf("Failed to fetch Archidekt deck: %v", err)), nil
	}

	landsOnly := false
	args := request.GetArguments()
	if v, hasLandsOnly := args["lands_only"]; hasLandsOnly {
		if b, isBool := v.(bool); isBool {
			landsOnly = b
		}
	}

	logging.Get().Info().
		Str("tool", "get_archidekt_deck").
		Int("deck_id", deckID).
		Str("deck_name", deck.Name).
		Int("card_count", len(deck.Cards)).
		Bool("lands_only", landsOnly).
		Msg("Successfully fetched Archidekt deck")

	var output string
	if landsOnly {
		output = archidekt.FormatLands(deck)
	} else {
		output = archidekt.FormatDeck(deck)
	}
	return mcp.NewToolResultText(output), nil
}

func (s *Server) handleGetArchidektUserDecks(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	username, err := request.RequireString("username")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	page, err := cappedIntArg(request.GetArguments(), "page", 1, 1, math.MaxInt32)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	logging.Get().Info().
		Str("tool", "get_archidekt_user_decks").
		Str("username", username).
		Int("page", page).
		Msg("Fetching Archidekt user decks")

	result, err := s.archidekt.GetUserDecks(ctx, username, page)
	if err != nil {
		logging.Get().Error().
			Err(err).
			Str("tool", "get_archidekt_user_decks").
			Str("username", username).
			Msg("Failed to fetch Archidekt user decks")
		return mcp.NewToolResultError(fmt.Sprintf("Failed to fetch Archidekt user decks: %v", err)), nil
	}

	var output strings.Builder
	_, _ = fmt.Fprintf(&output, "# Archidekt Decks by %s\n\n", username)
	_, _ = fmt.Fprintf(&output, "**Total Decks:** %d\n", result.Count)
	_, _ = fmt.Fprintf(&output, "**Page:** %d\n\n", page)

	if len(result.Results) == 0 {
		output.WriteString("No public decks found for this user.\n")
	} else {
		for i, deck := range result.Results {
			_, _ = fmt.Fprintf(&output, "## %d. %s\n", i+1, deck.Name)
			_, _ = fmt.Fprintf(&output, "- **Format:** %s\n", archidekt.FormatName(deck.DeckFormat))
			_, _ = fmt.Fprintf(&output, "- **Views:** %d\n", deck.ViewCount)
			_, _ = fmt.Fprintf(&output, "- **Last Updated:** %s\n", deck.UpdatedAt)
			_, _ = fmt.Fprintf(&output, "- **URL:** https://archidekt.com/decks/%d\n\n", deck.ID)
		}
	}

	if result.Next != "" {
		_, _ = fmt.Fprintf(&output, "*More decks available — use page %d to continue.*\n", page+1)
	}

	return mcp.NewToolResultText(output.String()), nil
}

// archidektSearchParamsFromRequest validates MCP arguments into search parameters.
// Invalid values are rejected instead of being clamped, because Archidekt accepts
// bad orderBy values silently and would return a wrongly ordered page.
func archidektSearchParamsFromRequest(commander string, args map[string]any) (archidekt.SearchParams, error) {
	params := archidekt.SearchParams{
		Commander: commander,
		Colors:    stringArg(args, "colors", ""),
		Author:    stringArg(args, "author", ""),
		DeckName:  stringArg(args, paramName, ""),
	}

	bracket, err := intArg(args, "bracket", 0)
	if err != nil {
		return params, err
	}
	params.Bracket = bracket

	page, err := intArg(args, "page", 1)
	if err != nil {
		return params, err
	}
	params.Page = page

	limit, err := intArg(args, "limit", archidekt.SearchDefaultLimit)
	if err != nil {
		return params, err
	}
	params.Limit = limit

	deckSize, err := intArg(args, "deck_size", 0)
	if err != nil {
		return params, err
	}
	params.DeckSize = deckSize

	sortKey, err := enumArg(args, "sort", searchSortDefault)
	if err != nil {
		return params, err
	}
	params.Sort = sortKey

	ascending, err := sortAscendingArg(args)
	if err != nil {
		return params, err
	}
	params.Ascending = ascending

	if params.Bracket != 0 && (params.Bracket < archidekt.MinBracket || params.Bracket > archidekt.MaxBracket) {
		return params, fmt.Errorf("%w bracket %d (accepted: %d-%d, or omit for all brackets)",
			errInvalid, params.Bracket, archidekt.MinBracket, archidekt.MaxBracket)
	}
	if params.Page < 1 || params.Page > archidekt.SearchMaxPage {
		return params, fmt.Errorf("%w page %d (accepted: 1-%d)", errInvalid, params.Page, archidekt.SearchMaxPage)
	}
	if params.Limit < 1 || params.Limit > archidekt.SearchMaxLimit {
		return params, fmt.Errorf("%w limit %d (accepted: 1-%d)", errInvalid, params.Limit, archidekt.SearchMaxLimit)
	}
	if _, err = archidekt.OrderBy(params.Sort, params.Ascending); err != nil {
		return params, err
	}
	colors, err := archidekt.NormalizeColors(params.Colors)
	if err != nil {
		return params, err
	}
	params.Colors = colors
	if params.DeckSize < 0 || params.DeckSize > archidekt.MaxDeckSize {
		return params, fmt.Errorf("%w deck_size %d (accepted: 1-%d, or omit)",
			errInvalid, params.DeckSize, archidekt.MaxDeckSize)
	}

	return params, nil
}

// archidektCommanderFormat reports whether Archidekt has the format and its decks have a commander.
func archidektCommanderFormat(format formats.Format) bool {
	return formats.OnArchidekt(format) && format.HasCommander
}

// archidektFormatParams completes the search parameters with the format and card arguments. Decks of
// a format with a commander are searched by commander, and card only narrows that search; in a
// format without one, card is required and commander rejected. Brackets exist only in Commander.
func archidektFormatParams(
	format formats.Format, commander string, args map[string]any,
) (archidekt.SearchParams, error) {
	card, err := optionalStringArg(args, paramCard)
	if err != nil {
		return archidekt.SearchParams{}, err
	}
	if !format.HasCommander {
		if unwanted, argErr := optionalStringArg(args, paramCommander); argErr != nil || unwanted != "" {
			return archidekt.SearchParams{}, fmt.Errorf("%w %s: %s decks have no commander, use %s instead",
				errInvalid, paramCommander, format.Label, paramCard)
		}
		if card == "" {
			return archidekt.SearchParams{}, fmt.Errorf("%w %s: %s decks have no commander, so a card name is required",
				errInvalid, paramCard, format.Label)
		}
	}

	params, err := archidektSearchParamsFromRequest(commander, args)
	if err != nil {
		return params, err
	}
	if params.Bracket != 0 && format != formats.Commander() {
		return params, fmt.Errorf("%w %s: only Commander decks have a bracket, %s decks do not",
			errInvalid, paramBracket, format.Label)
	}
	params.Format, params.Card = format, card
	return params, nil
}

func (s *Server) handleSearchArchidektDecks(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	format, err := formatArg(request.GetArguments(), formats.OnArchidekt)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	var commander string
	if format.HasCommander {
		if commander, err = request.RequireString(paramCommander); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
	}

	params, err := archidektFormatParams(format, commander, request.GetArguments())
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	logging.Get().Info().
		Str("tool", "search_archidekt_decks").
		Str(paramFormat, params.Format.Name).
		Str(paramCommander, params.Commander).
		Str(paramCard, params.Card).
		Int("bracket", params.Bracket).
		Str("sort", params.Sort).
		Bool("ascending", params.Ascending).
		Int("page", params.Page).
		Int("limit", params.Limit).
		Msg("Searching Archidekt decks")

	result, err := s.archidekt.SearchDecks(ctx, params)
	if err != nil {
		logging.Get().Error().
			Err(err).
			Str("tool", "search_archidekt_decks").
			Str(paramFormat, params.Format.Name).
			Str(paramCommander, params.Commander).
			Str(paramCard, params.Card).
			Msg("Failed to search Archidekt decks")
		return mcp.NewToolResultError(fmt.Sprintf("Failed to search Archidekt decks: %v", err)), nil
	}

	logging.Get().Info().
		Str("tool", "search_archidekt_decks").
		Str(paramCommander, params.Commander).
		Int("results_count", len(result.Decks)).
		Msg("Successfully searched Archidekt decks")

	return mcp.NewToolResultText(archidekt.FormatSearchResults(params, result)), nil
}
