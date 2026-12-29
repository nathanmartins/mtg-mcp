package mtgserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/nathanmartins/mtg-mcp/v4/logging"
)

var errIncompleteList = errors.New("scryfall returned an incomplete list")

func (s *Server) handleSearchCards(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	query, err := request.RequireString("query")
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "search_cards").Msg("Missing required query parameter")
		return mcp.NewToolResultError(err.Error()), nil
	}

	const defaultLimit = 10
	limit, err := cappedIntArg(request.GetArguments(), "limit", defaultLimit, 1, maxSearchLimit)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	logging.Get().Info().
		Str("tool", "search_cards").
		Str("query", query).
		Int("limit", limit).
		Msg("Searching for cards")

	searchOpts := scryfall.SearchCardsOptions{
		Unique: "cards",
		Order:  cardSortOrderName,
	}

	result, err := s.scryfallClient.SearchCards(ctx, query, searchOpts)
	if err != nil {
		logging.Get().Error().
			Err(err).
			Str("tool", "search_cards").
			Str("query", query).
			Msg("Scryfall search failed")
		return mcp.NewToolResultError(fmt.Sprintf("Search failed: %v", err)), nil
	}

	if len(result.Cards) == 0 {
		logging.Get().Info().
			Str("tool", "search_cards").
			Str("query", query).
			Msg("No cards found")
		return mcp.NewToolResultText("No cards found matching your query."), nil
	}

	logging.Get().Info().
		Str("tool", "search_cards").
		Str("query", query).
		Int("results_found", result.TotalCards).
		Int("results_returned", len(result.Cards)).
		Msg("Search completed successfully")

	if len(result.Cards) > limit {
		result.Cards = result.Cards[:limit]
	}

	var output strings.Builder
	_, _ = fmt.Fprintf(&output, "Found %d cards (showing first %d):\n\n", result.TotalCards, len(result.Cards))

	for i, card := range result.Cards {
		_, _ = fmt.Fprintf(&output, "%d. **%s** %s\n", i+1, card.Name, card.ManaCost)
		_, _ = fmt.Fprintf(&output, "   Type: %s\n", card.TypeLine)
		if card.OracleText != "" {
			_, _ = fmt.Fprintf(&output, "   Text: %s\n", card.OracleText)
		}
		writeFacesCompact(&output, card)
		_, _ = fmt.Fprintf(&output, "   Set: %s (%s)\n", card.SetName, strings.ToUpper(card.Set))
		_, _ = fmt.Fprintf(&output, "   Commander Legal: %s\n\n", card.Legalities.Commander)
	}

	return mcp.NewToolResultText(output.String()), nil
}

func (s *Server) handleGetCardDetails(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	name, err := request.RequireString(paramName)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	card, err := s.findCard(ctx, name)
	if err != nil {
		return mcp.NewToolResultError(nameErrorText("Card not found", err)), nil
	}

	var output strings.Builder
	_, _ = fmt.Fprintf(&output, "# %s %s\n\n", card.Name, card.ManaCost)
	_, _ = fmt.Fprintf(&output, "**Type:** %s\n", card.TypeLine)
	_, _ = fmt.Fprintf(&output, "**Set:** %s (%s) #%s\n", card.SetName, strings.ToUpper(card.Set), card.CollectorNumber)
	_, _ = fmt.Fprintf(&output, "**Rarity:** %s\n\n", card.Rarity)

	if card.OracleText != "" {
		_, _ = fmt.Fprintf(&output, "**Oracle Text:**\n%s\n\n", card.OracleText)
	}

	if card.Power != nil && card.Toughness != nil {
		_, _ = fmt.Fprintf(&output, "**Power/Toughness:** %s/%s\n", *card.Power, *card.Toughness)
	}

	if card.Loyalty != nil {
		_, _ = fmt.Fprintf(&output, "**Loyalty:** %s\n", *card.Loyalty)
	}

	writeFacesDetailed(&output, card)

	if len(card.ColorIdentity) > 0 {
		colors := make([]string, len(card.ColorIdentity))
		for i, c := range card.ColorIdentity {
			colors[i] = string(c)
		}
		_, _ = fmt.Fprintf(&output, "**Color Identity:** %s\n", strings.Join(colors, ", "))
	}

	output.WriteString(gameChangerLine(card.GameChanger))

	output.WriteString("\n**Format Legalities:**\n")
	_, _ = fmt.Fprintf(&output, "- Commander: %s\n", card.Legalities.Commander)
	_, _ = fmt.Fprintf(&output, "- Legacy: %s\n", card.Legalities.Legacy)
	_, _ = fmt.Fprintf(&output, "- Vintage: %s\n", card.Legalities.Vintage)
	_, _ = fmt.Fprintf(&output, "- Modern: %s\n", card.Legalities.Modern)
	_, _ = fmt.Fprintf(&output, "- Standard: %s\n", card.Legalities.Standard)

	if card.Artist != nil {
		_, _ = fmt.Fprintf(&output, "\n**Artist:** %s\n", *card.Artist)
	}

	_, _ = fmt.Fprintf(&output, "\n**Scryfall Link:** %s\n", card.ScryfallURI)
	output.WriteString(s.otherCardsNote(ctx, card))

	return mcp.NewToolResultText(output.String()), nil
}

// multiFaceCard reports whether the card's rules text lives on its faces
// (modal double-faced, transform, adventure, split cards and the like).
// Scryfall leaves the top-level oracle_text empty for those cards.
func multiFaceCard(card scryfall.Card) bool {
	return card.OracleText == "" && len(card.CardFaces) > 0
}

// writeFacesCompact appends each face's name, cost, type and text in the
// indented one-line-per-field style used by search results.
func writeFacesCompact(output *strings.Builder, card scryfall.Card) {
	if !multiFaceCard(card) {
		return
	}

	for _, f := range card.CardFaces {
		_, _ = fmt.Fprintf(output, "   Face: %s %s (%s)\n", f.Name, f.ManaCost, f.TypeLine)
		if f.OracleText != nil && *f.OracleText != "" {
			_, _ = fmt.Fprintf(output, "     Text: %s\n", *f.OracleText)
		}
	}
}

// writeFacesDetailed appends a section per face with cost, type, rules text
// and stats, for the card details view.
func writeFacesDetailed(output *strings.Builder, card scryfall.Card) {
	if !multiFaceCard(card) {
		return
	}

	output.WriteString("\n**Faces:**\n")
	for _, f := range card.CardFaces {
		_, _ = fmt.Fprintf(output, "\n### %s %s\n", f.Name, f.ManaCost)
		_, _ = fmt.Fprintf(output, "**Type:** %s\n", f.TypeLine)
		if f.OracleText != nil && *f.OracleText != "" {
			_, _ = fmt.Fprintf(output, "**Oracle Text:**\n%s\n", *f.OracleText)
		}
		if f.Power != nil && f.Toughness != nil {
			_, _ = fmt.Fprintf(output, "**Power/Toughness:** %s/%s\n", *f.Power, *f.Toughness)
		}
		if f.Loyalty != nil {
			_, _ = fmt.Fprintf(output, "**Loyalty:** %s\n", *f.Loyalty)
		}
	}
	output.WriteString("\n")
}

func (s *Server) handleGetRulings(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	name, err := request.RequireString(paramName)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	card, err := s.findCard(ctx, name)
	if err != nil {
		return mcp.NewToolResultError(nameErrorText("Card not found", err)), nil
	}

	rulings, err := s.scryfallClient.GetRulings(ctx, card.ID)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to get rulings: %v", err)), nil
	}

	var output strings.Builder
	_, _ = fmt.Fprintf(&output, "# Rulings for %s\n\n", card.Name)

	if len(rulings) == 0 {
		output.WriteString("No official rulings found for this card.\n")
	} else {
		_, _ = fmt.Fprintf(&output, "Found %d ruling(s):\n\n", len(rulings))
		for i, ruling := range rulings {
			_, _ = fmt.Fprintf(&output, "%d. **%s** (%s)\n", i+1, ruling.PublishedAt, ruling.Source)
			_, _ = fmt.Fprintf(&output, "   %s\n\n", ruling.Comment)
		}
	}

	return mcp.NewToolResultText(output.String()), nil
}

// isNoMatch reports whether err is Scryfall's answer to a search without matches, a 404.
func isNoMatch(err error) bool {
	scryfallErr, ok := errors.AsType[*scryfall.Error](err)
	return ok && scryfallErr.Status == http.StatusNotFound
}

// searchAllCards returns every card matching query, following Scryfall's pagination. It fails
// rather than return fewer cards than Scryfall reports. No match yields an empty list, although
// Scryfall answers it with a 404.
func (s *Server) searchAllCards(ctx context.Context, query string) ([]scryfall.Card, error) {
	var cards []scryfall.Card
	for page := 1; ; page++ {
		result, err := s.scryfallClient.SearchCards(ctx, query, scryfall.SearchCardsOptions{
			Order: cardSortOrderName,
			Page:  page,
		})
		if err != nil {
			if page == 1 && isNoMatch(err) {
				return nil, nil
			}
			return nil, fmt.Errorf("search page %d: %w", page, err)
		}

		cards = append(cards, result.Cards...)
		// An empty page cannot make progress, so stop even if it claims there is more.
		if result.HasMore && len(result.Cards) > 0 {
			continue
		}
		if result.HasMore || len(cards) < result.TotalCards {
			return nil, fmt.Errorf("%w: got %d of %d cards", errIncompleteList, len(cards), result.TotalCards)
		}
		return cards, nil
	}
}
