package mtgserver

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/nathanmartins/mtg-mcp/v4/formats"
	"github.com/nathanmartins/mtg-mcp/v4/logging"
)

func (s *Server) handleCheckLegality(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	name, err := request.RequireString(paramName)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	format, err := formatArg(request.GetArguments(), formats.OnScryfall)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	card, err := s.findCard(ctx, name)
	if err != nil {
		return mcp.NewToolResultError(nameErrorText("Card not found", err)), nil
	}

	var output strings.Builder
	_, _ = fmt.Fprintf(&output, "# Legality Check: %s\n\n", card.Name)
	legalities := legalitiesByFormat(card.Legalities)
	output.WriteString(legalityVerdict(format, legalities[format.Name]))
	if format.Name == formats.PauperCommander && legalities[format.Name] != scryfall.LegalityBanned {
		output.WriteString(s.pauperCommanderVerdict(ctx, card))
	}

	output.WriteString("**All Format Legalities:**\n")
	for _, listed := range formats.All() {
		_, _ = fmt.Fprintf(&output, "- %s: %s\n", listed.Label, legalities[listed.Name])
	}

	return mcp.NewToolResultText(output.String()), nil
}

// legalityVerdict renders a card's legality in one format, with what it means for a deck.
func legalityVerdict(format formats.Format, legality scryfall.Legality) string {
	status := cmp.Or(string(legality), "unknown")
	var output strings.Builder
	_, _ = fmt.Fprintf(&output, "**%s Format:** %s\n\n", format.Label, strings.ToUpper(status[:1])+status[1:])

	switch legality {
	case scryfall.LegalityBanned:
		_, _ = fmt.Fprintf(&output, "⚠️ This card is **BANNED** in %s format.\n\n", format.Label)
	case scryfall.LegalityLegal:
		_, _ = fmt.Fprintf(&output, "✅ This card is **LEGAL** in %s format.\n\n", format.Label)
	case scryfall.LegalityRestricted:
		_, _ = fmt.Fprintf(&output, "⚠️ This card is **RESTRICTED** in %s format: %s.\n\n",
			format.Label, restrictionMeaning(format))
	case scryfall.LegalityNotLegal:
		_, _ = fmt.Fprintf(&output, "❌ This card is **NOT LEGAL** in %s format.\n\n", format.Label)
		if format.Name == formats.PauperCommander {
			output.WriteString("This status covers the 99 cards besides the commander.\n\n")
		}
	}
	return output.String()
}

// restrictionMeaning explains what a restricted card is in format; see formats.Format.HasRestricted.
func restrictionMeaning(format formats.Format) string {
	if format.HasCommander {
		return "allowed in the deck, but not as the commander"
	}
	return "at most one copy per deck"
}

// legalitiesByFormat keys a card's legalities by the canonical format name.
func legalitiesByFormat(legalities scryfall.Legalities) map[string]scryfall.Legality {
	return map[string]scryfall.Legality{
		"standard":              legalities.Standard,
		"pioneer":               legalities.Pioneer,
		"modern":                legalities.Modern,
		"legacy":                legalities.Legacy,
		"vintage":               legalities.Vintage,
		"pauper":                legalities.Pauper,
		defaultFormat:           legalities.Commander,
		formats.PauperCommander: legalities.PauperCommander,
		"duel":                  legalities.Duel,
		"predh":                 legalities.PreDH,
		"oathbreaker":           legalities.Oathbreaker,
		"tlr":                   legalities.TinyLeadersReborn,
		"brawl":                 legalities.Brawl,
		"standardbrawl":         legalities.StandardBrawl,
		"historic":              legalities.Historic,
		"timeless":              legalities.Timeless,
		"alchemy":               legalities.Alchemy,
		"gladiator":             legalities.Gladiator,
		"premodern":             legalities.PreModern,
		"oldschool":             legalities.OldSchool,
		"penny":                 legalities.Penny,
		"future":                legalities.Future,
	}
}

func (s *Server) handleGetBannedList(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	format, err := formatArg(request.GetArguments(), formats.OnScryfall)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	banned, err := s.searchAllCards(ctx, "banned:"+format.Name)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to fetch banned list: %v", err)), nil
	}

	var output strings.Builder
	_, _ = fmt.Fprintf(&output, "# %s Format Banned List\n\n", format.Label)
	_, _ = fmt.Fprintf(&output, "Total banned cards: %d\n\n", len(banned))
	writeNumberedNames(&output, banned)

	if format.HasRestricted {
		restricted, restrictedErr := s.searchAllCards(ctx, "restricted:"+format.Name)
		if restrictedErr != nil {
			return mcp.NewToolResultError(fmt.Sprintf("Failed to fetch restricted list: %v", restrictedErr)), nil
		}
		_, _ = fmt.Fprintf(&output, "\n## Restricted Cards\n\nTotal restricted cards: %d (%s)\n\n",
			len(restricted), restrictionMeaning(format))
		writeNumberedNames(&output, restricted)
	}

	output.WriteString("\n*Source: Scryfall (powered by Wizards of the Coast official data)*\n")
	output.WriteString("*Last updated: This query fetches real-time data*\n")

	return mcp.NewToolResultText(output.String()), nil
}

func writeNumberedNames(output *strings.Builder, cards []scryfall.Card) {
	for i, card := range cards {
		_, _ = fmt.Fprintf(output, "%d. %s\n", i+1, card.Name)
	}
}

// gameChangerLine renders a card's Game Changer flag for get_card_details. Scryfall omits the
// flag when it is unknown, and then nothing is printed.
func gameChangerLine(gameChanger *bool) string {
	switch {
	case gameChanger == nil:
		return ""
	case *gameChanger:
		return "**Game Changer:** Yes\n"
	default:
		return "**Game Changer:** No\n"
	}
}

func (s *Server) handleGetGameChangers(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	colors, err := colorIdentityArg(request.GetArguments(), paramColorIdentity)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	query := "is:gamechanger"
	if colors != "" {
		query += " id<=" + colors
	}

	cards, err := s.searchAllCards(ctx, query)
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "get_game_changers").Str("query", query).
			Msg("Failed to fetch Game Changers")
		return mcp.NewToolResultError(fmt.Sprintf("Failed to fetch Game Changers: %v", err)), nil
	}

	var output strings.Builder
	output.WriteString("# Commander Game Changers\n\n")
	if colors != "" {
		_, _ = fmt.Fprintf(&output, "Playable within color identity: %s\n", strings.ToUpper(colors))
	}
	_, _ = fmt.Fprintf(&output, "Total Game Changers: %d\n\n", len(cards))
	writeNumberedNames(&output, cards)

	output.WriteString("\n*Source: Scryfall, fetched live*\n")

	return mcp.NewToolResultText(output.String()), nil
}
