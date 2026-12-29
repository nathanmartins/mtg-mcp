package mtgserver

import (
	"context"
	"fmt"
	"regexp"

	"github.com/BlueMonday/go-scryfall"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/nathanmartins/mtg-mcp/v4/internal/logging"
)

const (
	paramOracleID = "oracle_id"

	// cardPrintingsTool is called by the show_cards view, not by the model.
	cardPrintingsTool = "get_card_printings"
	// newestFirst is a Scryfall sort order that the client library has no constant for.
	newestFirst scryfall.Order = "released"
)

// oracleIDPattern keeps anything but an ID out of the Scryfall query.
var oracleIDPattern = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)

// cardPrintingsData is the structured result of get_card_printings.
type cardPrintingsData struct {
	// Total counts all printings; Printings holds the newest, which are all of them for every
	// card but the basic lands.
	Total     int              `json:"total"`
	Printings []listedPrinting `json:"printings"`
	// Lowest covers the listed printings that are legal in tournaments.
	Lowest lowestPrices `json:"lowest,omitzero"`
}

// listedPrinting is a printing with a small picture to choose it by.
type listedPrinting struct {
	cardPrinting

	Thumb string `json:"thumb"`
}

// registerCardPrintings registers the tool the view loads printings with. A card can have more
// than a hundred, so the view asks for one card at a time instead of show_cards returning all.
func (s *Server) registerCardPrintings(mcpServer *server.MCPServer) {
	tool := mcp.NewTool(
		cardPrintingsTool,
		mcp.WithDescription("List the printings of one card, for the show_cards view."),
		mcp.WithString(paramOracleID, mcp.Required(), mcp.Description("Scryfall oracle ID of the card")),
	)
	tool.Meta = mcp.NewMetaFromMap(map[string]any{
		metaKeyUI: map[string]any{"visibility": []string{"app"}},
	})
	mcpServer.AddTool(tool, s.handleCardPrintings)
}

func (s *Server) handleCardPrintings(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	oracleID, err := request.RequireString(paramOracleID)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if !oracleIDPattern.MatchString(oracleID) {
		return mcp.NewToolResultError(fmt.Sprintf("invalid %s: %q", paramOracleID, oracleID)), nil
	}

	result, err := s.scryfallClient.SearchCards(ctx, "oracleid:"+oracleID, scryfall.SearchCardsOptions{
		Unique: scryfall.UniqueModePrints,
		Order:  newestFirst,
		// World Championship decks and the like count as extras.
		IncludeExtras: true,
	})
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", cardPrintingsTool).
			Str(paramOracleID, oracleID).Msg("Printing search failed")
		return mcp.NewToolResultError(fmt.Sprintf("Failed to look up the printings: %v", err)), nil
	}

	data := cardPrintingsData{Total: result.TotalCards, Printings: make([]listedPrinting, 0, len(result.Cards))}
	for _, card := range groupByIllustration(result.Cards) {
		printing := listedPrinting{cardPrinting: newCardPrinting(card), Thumb: cardThumb(card)}
		if len(printing.Images) > 0 {
			data.Printings = append(data.Printings, printing)
			data.Lowest.add(card)
		}
	}
	return mcp.NewToolResultStructured(data, fmt.Sprintf("Printings found: %d", data.Total)), nil
}

// groupByIllustration puts printings with the same artwork next to each other. The groups follow
// the order of their first printing.
func groupByIllustration(cards []scryfall.Card) []scryfall.Card {
	var order []string
	groups := make(map[string][]scryfall.Card)
	for _, card := range cards {
		id := illustrationID(card)
		if _, seen := groups[id]; !seen {
			order = append(order, id)
		}
		groups[id] = append(groups[id], card)
	}
	grouped := make([]scryfall.Card, 0, len(cards))
	for _, id := range order {
		grouped = append(grouped, groups[id]...)
	}
	return grouped
}

// oracleID returns the ID shared by all printings of a card. Reversible cards carry it on their
// faces only.
func oracleID(card scryfall.Card) string {
	if card.OracleID == "" && len(card.CardFaces) > 0 && card.CardFaces[0].OracleID != nil {
		return *card.CardFaces[0].OracleID
	}
	return card.OracleID
}

// illustrationID identifies the artwork of a card, or of the front of a double-faced card.
func illustrationID(card scryfall.Card) string {
	if card.IllustrationID != nil {
		return *card.IllustrationID
	}
	if len(card.CardFaces) > 0 && card.CardFaces[0].IllustrationID != nil {
		return *card.CardFaces[0].IllustrationID
	}
	return ""
}

// cardThumb returns the small picture of a card, or of the front of a double-faced card.
func cardThumb(card scryfall.Card) string {
	if card.ImageURIs != nil {
		return card.ImageURIs.Thumb
	}
	if len(card.CardFaces) > 0 {
		return card.CardFaces[0].ImageURIs.Thumb
	}
	return ""
}
