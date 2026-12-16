package mtgserver

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/nathanmartins/mtg-mcp/internal/edhrec"
	"github.com/nathanmartins/mtg-mcp/internal/httpx"
	"github.com/nathanmartins/mtg-mcp/internal/logging"
)

// optionalStringArg returns the trimmed value of an optional string argument. A missing argument
// yields "", a present non-string argument is an error rather than a silent default.
func optionalStringArg(args map[string]any, key string) (string, error) {
	raw, present := args[key]
	if !present || raw == nil {
		return "", nil
	}

	str, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("%w %s: expected a string", errInvalid, key)
	}

	return strings.TrimSpace(str), nil
}

// recFilterFromArgs builds a recommendation filter from raw MCP arguments, rejecting wrong-typed
// values and unknown price tiers instead of silently ignoring them.
func recFilterFromArgs(args map[string]any) (edhrec.RecFilter, error) {
	theme, err := optionalStringArg(args, paramTheme)
	if err != nil {
		return edhrec.RecFilter{}, err
	}
	theme = strings.ToLower(theme)

	tier, err := optionalStringArg(args, paramPriceTier)
	if err != nil {
		return edhrec.RecFilter{}, err
	}
	tier = strings.ToLower(tier)

	if tier != "" && tier != edhrec.PriceTierBudget && tier != edhrec.PriceTierExpensive {
		return edhrec.RecFilter{}, fmt.Errorf(
			"%w %s %q (accepted: %s, %s)",
			errInvalid,
			paramPriceTier,
			tier,
			edhrec.PriceTierBudget,
			edhrec.PriceTierExpensive,
		)
	}

	return edhrec.RecFilter{Theme: theme, PriceTier: tier}, nil
}

func (s *Server) handleGetEDHRECRecommendations(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	commander, err := request.RequireString(paramCommander)
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "get_edhrec_recommendations").Msg("Missing commander parameter")
		return mcp.NewToolResultError(err.Error()), nil
	}

	partner, err := optionalStringArg(request.GetArguments(), paramPartner)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if partner != "" {
		commander += " " + partner
	}

	filter, err := recFilterFromArgs(request.GetArguments())
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "get_edhrec_recommendations").Msg("Invalid filter arguments")
		return mcp.NewToolResultError(err.Error()), nil
	}

	// 0 means no limit for the EDHREC tools.
	limit, err := cappedIntArg(request.GetArguments(), "limit", edhrec.DefaultLimit, 0, math.MaxInt32)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	logging.Get().Info().
		Str("tool", "get_edhrec_recommendations").
		Str(paramCommander, commander).
		Str(paramTheme, filter.Theme).
		Str(paramPriceTier, filter.PriceTier).
		Int("limit", limit).
		Msg("Fetching EDHREC recommendations")

	page, err := s.commanderPage(ctx, commander, filter)
	if err != nil {
		logging.Get().Error().
			Err(err).
			Str("tool", "get_edhrec_recommendations").
			Str(paramCommander, commander).
			Str(paramTheme, filter.Theme).
			Str(paramPriceTier, filter.PriceTier).
			Msg("Failed to fetch EDHREC recommendations")

		if filter.Theme != "" {
			if hint := s.edhrec.CommanderThemeHint(ctx, commander, filter.Theme); hint != "" {
				return mcp.NewToolResultError(hint), nil
			}
		}

		return mcp.NewToolResultError(nameErrorText("Failed to fetch EDHREC recommendations", err)), nil
	}

	logging.Get().Info().
		Str("tool", "get_edhrec_recommendations").
		Str(paramCommander, commander).
		Str(paramTheme, filter.Theme).
		Str(paramPriceTier, filter.PriceTier).
		Int("num_decks", page.Container.JSONDict.Card.NumDecks).
		Int("card_lists", len(page.Container.JSONDict.CardLists)).
		Msg("Successfully fetched EDHREC recommendations")

	output := edhrec.FormatCommanderRecs(page, filter, limit)
	if filter == (edhrec.RecFilter{}) { // the first call for a commander; the next ones need no repetition
		output += bracketNote()
	}
	return mcp.NewToolResultText(output), nil
}

// commanderPage fetches a commander's EDHREC page. EDHREC only knows full names, so if it refuses the
// name, Scryfall completes a partial one, or the error lists the cards it could mean. With a theme or
// a price tier, the filter is the likelier cause, so the error stays as it is.
func (s *Server) commanderPage(
	ctx context.Context,
	commander string,
	filter edhrec.RecFilter,
) (*edhrec.Response, error) {
	page, err := s.edhrec.GetCommanderPage(ctx, commander, filter)
	unknownPage := httpx.HasStatus(err, http.StatusForbidden) || httpx.HasStatus(err, http.StatusNotFound)
	if !unknownPage || filter != (edhrec.RecFilter{}) {
		return page, err
	}
	card, nameErr := s.findCard(ctx, commander)
	if ambiguous, ok := errors.AsType[*ambiguousNameError](nameErr); ok {
		return nil, ambiguous
	}
	if nameErr != nil || sameCard(card.Name, commander) {
		return nil, err
	}
	return s.edhrec.GetCommanderPage(ctx, frontName(card.Name), filter)
}

func (s *Server) handleGetEDHRECCombos(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	colors, err := request.RequireString("colors")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	// 0 means no limit for the EDHREC tools.
	limit, err := cappedIntArg(request.GetArguments(), "limit", edhrec.DefaultLimit, 0, math.MaxInt32)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	data, err := s.edhrec.GetCombosForColors(ctx, colors)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to fetch EDHREC combos: %v", err)), nil
	}

	output := edhrec.FormatCombos(data, limit)
	return mcp.NewToolResultText(output), nil
}

func (s *Server) handleGetEDHRECSetCards(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	setCode, err := request.RequireString(paramSet)
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "get_edhrec_set_cards").Msg("Missing set parameter")
		return mcp.NewToolResultError(err.Error()), nil
	}

	code := strings.ToLower(strings.TrimSpace(setCode))
	if code == "" {
		return mcp.NewToolResultError(fmt.Sprintf("argument %q must not be empty", paramSet)), nil
	}

	// 0 means no limit for the EDHREC tools.
	limit, err := cappedIntArg(request.GetArguments(), "limit", edhrec.DefaultSetCardsLimit, 0, math.MaxInt32)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	logging.Get().Info().
		Str("tool", "get_edhrec_set_cards").
		Str(paramSet, code).
		Int("limit", limit).
		Msg("Fetching EDHREC set cards")

	page, err := s.edhrec.GetSetCards(ctx, code)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf(
			"Failed to fetch EDHREC data for set %q: %v. "+
				"EDHREC keys set pages by lowercase short code (e.g. 'rna', 'c21'); unknown codes answer HTTP 403.",
			code, err,
		)), nil
	}

	logging.Get().Info().
		Str("tool", "get_edhrec_set_cards").
		Str(paramSet, code).
		Int("card_lists", len(page.Container.JSONDict.CardLists)).
		Msg("Successfully fetched EDHREC set cards")

	return mcp.NewToolResultText(edhrec.FormatSetCards(page, code, limit)), nil
}
