package mtgserver

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/nathanmartins/mtg-mcp/v4/edhrec"
	"github.com/nathanmartins/mtg-mcp/v4/logging"
)

const (
	paramColor  = "color"
	paramList   = "list"
	paramPeriod = "period"
)

// exclusiveSelectorSlug resolves a ranking page slug from two mutually exclusive arguments: listKey,
// whose value must be one of listValues, or "color", resolved by resolveColor. Wrong types, unknown
// values, and both-or-neither are errors.
func exclusiveSelectorSlug(
	args map[string]any,
	listKey string,
	listValues []string,
	resolveColor func(string) (string, error),
) (string, error) {
	list, err := optionalStringArg(args, listKey)
	if err != nil {
		return "", err
	}

	color, err := optionalStringArg(args, paramColor)
	if err != nil {
		return "", err
	}

	switch {
	case list != "" && color != "":
		return "", fmt.Errorf("%w arguments: pass either %q or %q, not both", errInvalid, listKey, paramColor)
	case list != "":
		slug := strings.ToLower(list)
		if !slices.Contains(listValues, slug) {
			return "", fmt.Errorf(
				"%w %s %q (accepted: %s)", errInvalid, listKey, list, strings.Join(listValues, ", "),
			)
		}

		return slug, nil
	case color != "":
		return resolveColor(color)
	default:
		return "", fmt.Errorf("%w arguments: one of %q or %q is required", errInvalid, listKey, paramColor)
	}
}

// rankingTool describes one EDHREC ranking tool: its MCP name, the page section it reads, what its
// pages rank (for logs and errors), how it resolves arguments to a slug, and how it formats a page.
type rankingTool struct {
	name         string
	section      string
	subject      string
	slugFromArgs func(map[string]any) (string, error)
	format       func(*edhrec.Response, string, int) string
}

// handleRankingTool validates a ranking tool's arguments before any request, fetches the resolved
// page, and formats it.
func (s *Server) handleRankingTool(
	ctx context.Context,
	request mcp.CallToolRequest,
	tool rankingTool,
) (*mcp.CallToolResult, error) {
	slug, err := tool.slugFromArgs(request.GetArguments())
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", tool.name).Msg("Invalid arguments")
		return mcp.NewToolResultError(err.Error()), nil
	}

	// 0 shows everything on the page.
	limit, err := cappedIntArg(request.GetArguments(), "limit", edhrec.DefaultLimit, 0, math.MaxInt32)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	logging.Get().Info().
		Str("tool", tool.name).
		Str("page", slug).
		Int("limit", limit).
		Msg("Fetching EDHREC " + tool.subject)

	page, err := s.edhrec.GetRankingPage(ctx, tool.section, slug)
	if err != nil {
		return mcp.NewToolResultError(
			fmt.Sprintf("Failed to fetch EDHREC %s page %q: %v", tool.subject, slug, err),
		), nil
	}

	return mcp.NewToolResultText(tool.format(page, slug, limit) + readCardsNote()), nil
}

func (s *Server) handleGetEDHRECTopCards(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	return s.handleRankingTool(ctx, request, rankingTool{
		name:    "get_edhrec_top_cards",
		section: edhrec.RankingSectionTop,
		subject: "top cards",
		slugFromArgs: func(args map[string]any) (string, error) {
			return exclusiveSelectorSlug(args, paramList, edhrec.TopCardLists(), edhrec.TopCardsPageName)
		},
		format: edhrec.FormatTopCards,
	})
}

func (s *Server) handleGetEDHRECTopCommanders(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	return s.handleRankingTool(ctx, request, rankingTool{
		name:    "get_edhrec_top_commanders",
		section: edhrec.RankingSectionCommanders,
		subject: "top commanders",
		slugFromArgs: func(args map[string]any) (string, error) {
			return exclusiveSelectorSlug(args, paramPeriod, edhrec.CommanderPeriods(), edhrec.CommanderColorPageName)
		},
		format: edhrec.FormatTopCommanders,
	})
}

// registerEDHRECRankingTools registers the format-wide EDHREC ranking tools.
func (s *Server) registerEDHRECRankingTools(mcpServer *server.MCPServer) {
	topCardsTool := mcp.NewTool(
		"get_edhrec_top_cards",
		mcp.WithDescription(
			"Get EDHREC's format-wide Commander rankings: the saltiest cards, the Game Changers, the most "+
				"played cards of the past week/month/two years ('year'), the top cards of a card type, or "+
				"the top cards of exactly one colour identity. Pass either 'list' or 'color', not both.",
		),
		mcp.WithString(paramList,
			mcp.Enum(edhrec.TopCardLists()...),
			mcp.Description("Ranking to show: 'salt', 'game-changers', 'week', 'month', 'year', or a card type"),
		),
		mcp.WithString(paramColor,
			mcp.Description(
				"Colour identity whose own cards to rank (cards of exactly that identity): WUBRG letters in any "+
					"order (e.g. 'wu'), 'c' for colorless, an EDHREC name such as 'azorius' or 'mono-white', "+
					"or 'multicolor' for all multicolour cards",
			),
		),
		mcp.WithNumber("limit",
			mcp.Description("Maximum cards to show per list (default: 10, 0 for all on EDHREC's first page)"),
		),
	)
	mcpServer.AddTool(topCardsTool, s.handleGetEDHRECTopCards)

	topCommandersTool := mcp.NewTool(
		"get_edhrec_top_commanders",
		mcp.WithDescription(
			"Get EDHREC's most played commanders: over the past week, month or two years ('year'), or among "+
				"the commanders of exactly one colour identity. Pass either 'period' or 'color', not both.",
		),
		mcp.WithString(paramPeriod,
			mcp.Enum(edhrec.CommanderPeriods()...),
			mcp.Description("Time window: 'week', 'month', or 'year' (EDHREC's past two years)"),
		),
		mcp.WithString(paramColor,
			mcp.Description(
				"Colour identity of the commanders to rank: WUBRG letters in any order (e.g. 'wu'), 'c' for "+
					"colorless, or an EDHREC name such as 'azorius', 'mono-white', 'five-color'",
			),
		),
		mcp.WithNumber("limit",
			mcp.Description("Maximum commanders to show (default: 10, 0 for all on EDHREC's first page)"),
		),
	)
	mcpServer.AddTool(topCommandersTool, s.handleGetEDHRECTopCommanders)
}
