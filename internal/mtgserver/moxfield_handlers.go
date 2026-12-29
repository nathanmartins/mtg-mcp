package mtgserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/nathanmartins/mtg-mcp/v4/formats"
	"github.com/nathanmartins/mtg-mcp/v4/logging"
	"github.com/nathanmartins/mtg-mcp/v4/moxfield"
)

func (s *Server) handleGetMoxfieldDeck(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	deckID, err := request.RequireString("deck_id")
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "get_moxfield_deck").Msg("Missing deck_id parameter")
		return mcp.NewToolResultError(err.Error()), nil
	}

	publicID := moxfield.ExtractPublicID(deckID)

	logging.Get().Info().
		Str("tool", "get_moxfield_deck").
		Str("deck_id", publicID).
		Msg("Fetching Moxfield deck")

	deck, err := s.moxfield.GetDeck(ctx, publicID)
	if err != nil {
		logging.Get().Error().
			Err(err).
			Str("tool", "get_moxfield_deck").
			Str("deck_id", publicID).
			Msg("Failed to fetch Moxfield deck")
		return mcp.NewToolResultError(fmt.Sprintf("Failed to fetch Moxfield deck: %v", err)), nil
	}

	logging.Get().Info().
		Str("tool", "get_moxfield_deck").
		Str("deck_id", publicID).
		Str("deck_name", deck.Name).
		Str("format", deck.Format).
		Int("mainboard_cards", len(deck.Mainboard)).
		Msg("Successfully fetched Moxfield deck")

	output := moxfield.FormatDeck(deck)
	return mcp.NewToolResultText(output), nil
}

func (s *Server) handleGetMoxfieldUserDecks(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	username, err := request.RequireString("username")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	const defaultPageSize = 20
	pageSize, err := cappedIntArg(request.GetArguments(), "page_size", defaultPageSize, 1, maxPageSize)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	page, err := intArg(request.GetArguments(), "page", 1)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if page < 1 {
		return mcp.NewToolResultError(fmt.Sprintf("invalid page %d (must be 1 or greater)", page)), nil
	}

	decks, err := s.moxfield.GetUserDecksPage(ctx, username, page, pageSize)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to fetch user decks: %v", err)), nil
	}

	var output strings.Builder
	_, _ = fmt.Fprintf(&output, "# Decks by %s\n\n", username)
	_, _ = fmt.Fprintf(&output, "**Total Decks:** %d\n", decks.TotalResults)
	_, _ = fmt.Fprintf(&output, "**Showing:** %d decks (Page %d of %d)\n\n",
		len(decks.Data), decks.PageNumber, decks.TotalPages)

	for i, deck := range decks.Data {
		_, _ = fmt.Fprintf(&output, "%d. **%s** (%s)\n", (page-1)*pageSize+i+1, deck.Name, deck.Format)
		_, _ = fmt.Fprintf(&output, "   - Deck ID: %s\n", deck.PublicID)
		_, _ = fmt.Fprintf(&output, "   - Views: %d | Likes: %d\n", deck.ViewCount, deck.LikeCount)
		_, _ = fmt.Fprintf(&output, "   - URL: %s\n\n", deck.PublicURL)
	}
	if page < decks.TotalPages {
		_, _ = fmt.Fprintf(&output, "More decks: call again with `page` %d and the same `page_size`.\n", page+1)
	}

	return mcp.NewToolResultText(output.String()), nil
}

// moxfieldSearch is a validated deck search. Decks of a format with a commander are searched by
// commander and verified one by one; card then only narrows the search. In a format without a
// commander Moxfield's own card filter is the whole search, so no deck has to be fetched.
type moxfieldSearch struct {
	format    formats.Format
	commander string
	card      string
	// limit is the number of decks wanted; params.PageSize may differ, see handleSearchMoxfieldDecks.
	limit  int
	params moxfield.SearchParams
}

// moxfieldCommanderFormat reports whether Moxfield has the format and its decks have a commander.
func moxfieldCommanderFormat(format formats.Format) bool {
	return formats.OnMoxfield(format) && format.HasCommander
}

// moxfieldFormat returns the format Moxfield calls name, ignoring case as Moxfield's search does.
func moxfieldFormat(name string) (formats.Format, bool) {
	for _, format := range formats.All() {
		if strings.EqualFold(format.MoxfieldName(), strings.TrimSpace(name)) {
			return format, true
		}
	}
	return formats.Format{}, false
}

// moxfieldFormatArg reads the format argument. A name that only Moxfield uses, such as pauperEdh,
// is rejected with the name the tools accept, so callers of the old free-form argument find it.
func moxfieldFormatArg(args map[string]any) (formats.Format, error) {
	format, err := formatArg(args, formats.OnMoxfield)
	if err != nil {
		name := stringArg(args, paramFormat, "")
		if known, ok := moxfieldFormat(name); ok {
			return format, fmt.Errorf("%w; Moxfield's %q is %q here", err, name, known.Name)
		}
	}
	return format, err
}

// moxfieldSearchTerms reads the commander and card arguments by the rules of the format: in a
// format with a commander, commander is required and card optional; in the others, card is
// required and commander rejected. The wording follows search_archidekt_decks.
func moxfieldSearchTerms(format formats.Format, args map[string]any) (string, string, error) {
	card, err := optionalStringArg(args, paramCard)
	if err != nil {
		return "", "", err
	}
	commander, err := optionalStringArg(args, paramCommander)
	if !format.HasCommander {
		if err != nil || commander != "" {
			return "", "", fmt.Errorf("%w %s: %s decks have no commander, use %s instead",
				errInvalid, paramCommander, format.Label, paramCard)
		}
		if card == "" {
			return "", "", fmt.Errorf("%w %s: %s decks have no commander, so a card name is required",
				errInvalid, paramCard, format.Label)
		}
		return "", card, nil
	}
	if err != nil {
		return "", "", err
	}
	if commander == "" {
		return "", "", fmt.Errorf("%w %s: %s decks are searched by commander, so a commander name is required",
			errInvalid, paramCommander, format.Label)
	}
	return commander, card, nil
}

// moxfieldSearchFromRequest validates MCP arguments into a deck search.
func moxfieldSearchFromRequest(args map[string]any) (moxfieldSearch, error) {
	format, err := moxfieldFormatArg(args)
	if err != nil {
		return moxfieldSearch{}, err
	}
	commander, card, err := moxfieldSearchTerms(format, args)
	if err != nil {
		return moxfieldSearch{}, err
	}
	search := moxfieldSearch{format: format, commander: commander, card: card}
	search.params.Format = format.MoxfieldName()
	search.params.CardName = card
	if format.HasCommander {
		search.params.CardName = commander
	}

	if search.params.PageNumber, err = intArg(args, "page", 1); err != nil {
		return search, err
	}
	if search.limit, err = intArg(args, "limit", moxfield.SearchDefaultLimit); err != nil {
		return search, err
	}

	sortKey, err := enumArg(args, "sort", searchSortDefault)
	if err != nil {
		return search, err
	}
	if search.params.SortType, err = moxfield.ParseSortType(sortKey); err != nil {
		return search, err
	}

	ascending, err := sortAscendingArg(args)
	if err != nil {
		return search, err
	}
	search.params.SortDirection = moxfield.SortDirection(ascending)

	if search.params.PageNumber < 1 {
		return search, fmt.Errorf("%w page %d (must be 1 or greater)", errInvalid, search.params.PageNumber)
	}
	// With a commander the limit is bounded by what verification can deliver, not by Moxfield's
	// page size: at most moxfield.VerifyMaxChecks decks are ever fetched and confirmed, so a
	// larger limit could never be honoured. Without one, a page of search results is the answer.
	maxLimit := moxfield.SearchMaxPageSize
	if format.HasCommander {
		maxLimit = moxfield.VerifyMaxChecks
	}
	if search.limit < 1 || search.limit > maxLimit {
		return search, fmt.Errorf("%w limit %d (accepted: 1-%d)", errInvalid, search.limit, maxLimit)
	}
	search.params.PageSize = search.limit

	return search, nil
}

func (s *Server) handleSearchMoxfieldDecks(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	args := request.GetArguments()
	search, err := moxfieldSearchFromRequest(args)
	if err != nil {
		logging.Get().Error().
			Err(err).
			Str("tool", "search_moxfield_decks").
			Str(paramFormat, stringArg(args, paramFormat, defaultFormat)).
			Str(paramCommander, stringArg(args, paramCommander, "")).
			Str(paramCard, stringArg(args, paramCard, "")).
			Msg("Rejected Moxfield search arguments")
		return mcp.NewToolResultError(err.Error()), nil
	}

	if search.format.HasCommander {
		// The over-fetch is capped by the verification budget: candidates beyond
		// moxfield.VerifyMaxChecks could never be checked. Verification also stops as soon as
		// it has the wanted matches, so any candidate left over on this page is skipped for
		// good — page 2 resumes after the whole requested page. The output discloses how
		// many candidates were left unexamined.
		search.params.PageSize = min(search.limit*moxfield.CandidateFactor, moxfield.VerifyMaxChecks)
	}

	logging.Get().Info().
		Str("tool", "search_moxfield_decks").
		Str(paramFormat, search.format.Name).
		Str(paramCommander, search.commander).
		Str(paramCard, search.card).
		Str("sort", search.params.SortType).
		Int("page", search.params.PageNumber).
		Int("limit", search.limit).
		Msg("Searching Moxfield decks")

	results, err := s.moxfield.SearchDecks(ctx, search.params)
	if err != nil {
		logging.Get().Error().
			Err(err).
			Str("tool", "search_moxfield_decks").
			Str(paramCommander, search.commander).
			Str(paramCard, search.card).
			Msg("Failed to search Moxfield decks")
		return mcp.NewToolResultError(fmt.Sprintf("Failed to search Moxfield decks: %v", err)), nil
	}

	if !search.format.HasCommander {
		logging.Get().Info().
			Str("tool", "search_moxfield_decks").
			Str(paramCard, search.card).
			Int("results_count", len(results.Data)).
			Msg("Successfully searched Moxfield decks")
		return mcp.NewToolResultText(formatMoxfieldCardSearch(search, results)), nil
	}

	verifyCtx, cancel := context.WithTimeout(ctx, moxfield.VerifyBudget)
	defer cancel()
	outcome := s.moxfield.VerifyCommanderDecks(
		verifyCtx, results.Data, search.commander, search.card,
		search.limit, moxfield.VerifyMaxChecks,
	)

	logging.Get().Info().
		Str("tool", "search_moxfield_decks").
		Str(paramCommander, search.commander).
		Str(paramCard, search.card).
		Int("candidates", outcome.Candidates).
		Int("checked", outcome.Checked).
		Int("verified", len(outcome.Decks)).
		Int("unexamined", outcome.Unexamined).
		Bool("incomplete", outcome.Incomplete).
		Msg("Successfully searched Moxfield decks")

	return mcp.NewToolResultText(formatMoxfieldCommanderSearch(search, results, outcome)), nil
}

// writeMoxfieldSearchHeader writes the title, format and sort shared by both kinds of search.
func writeMoxfieldSearchHeader(output *strings.Builder, title string, search moxfieldSearch) {
	_, _ = fmt.Fprintf(output, "# Moxfield Decks %s\n\n", title)
	_, _ = fmt.Fprintf(output, "**Format:** %s\n", search.format.Label)
	_, _ = fmt.Fprintf(output, "**Sort:** %s (%s)\n",
		search.params.SortType, sortDirectionLabel(search.params.SortDirection == moxfield.DirectionAscending))
}

// writeMoxfieldDecks lists decks found by a search.
func writeMoxfieldDecks(output *strings.Builder, decks []moxfield.DeckSummary) {
	for i, deck := range decks {
		_, _ = fmt.Fprintf(output, "## %d. %s\n", i+1, deck.Name)
		_, _ = fmt.Fprintf(output, "- **Format:** %s\n", moxfieldFormatName(deck.Format))
		_, _ = fmt.Fprintf(output, "- **Deck ID:** %s\n", deck.PublicID)
		_, _ = fmt.Fprintf(output, "- **Views:** %d | **Likes:** %d\n", deck.ViewCount, deck.LikeCount)
		_, _ = fmt.Fprintf(output, "- **URL:** %s\n\n", deck.PublicURL)
	}
}

// moxfieldFormatName renders a deck's Moxfield format by the name the tools accept, so it can be
// passed back as the format argument. Formats the table lacks keep Moxfield's name.
func moxfieldFormatName(name string) string {
	if format, ok := moxfieldFormat(name); ok {
		return format.Name
	}
	return name
}

// formatMoxfieldCardSearch renders decks of a format without a commander. Moxfield filters these
// by the card itself, so every deck listed holds it and none had to be fetched.
func formatMoxfieldCardSearch(search moxfieldSearch, results *moxfield.SearchResponse) string {
	var output strings.Builder
	writeMoxfieldSearchHeader(&output, "with "+search.card, search)
	_, _ = fmt.Fprintf(&output, "**Decks containing the card:** %d (page %d, %s)\n\n",
		len(results.Data), results.PageNumber, formatMoxfieldTotal(results))
	output.WriteString("> Moxfield finds the card in the main deck or sideboard, not in the maybeboard.\n\n")

	if len(results.Data) == 0 {
		_, _ = fmt.Fprintf(&output, "No %s decks with this card were found on this page.\n", search.format.Label)
		return output.String()
	}
	writeMoxfieldDecks(&output, results.Data)
	return output.String()
}

// formatMoxfieldCommanderSearch renders verified commander decks. Moxfield's search API
// cannot filter by commander, so the output states exactly how many candidates were
// checked, how many were never looked at, and whether verification was cut short.
func formatMoxfieldCommanderSearch(
	search moxfieldSearch,
	results *moxfield.SearchResponse,
	outcome moxfield.CommanderSearch,
) string {
	var output strings.Builder
	title, verified := "for "+search.commander, "Verified as commander"
	if search.card != "" {
		title += " with " + search.card
		verified = "Verified as commander, with the card"
	}
	writeMoxfieldSearchHeader(&output, title, search)
	_, _ = fmt.Fprintf(&output, "**Candidates containing the commander:** %d (page %d, %s)\n",
		outcome.Candidates, results.PageNumber, formatMoxfieldTotal(results))
	_, _ = fmt.Fprintf(&output, "**%s:** %d of %d checked%s\n",
		verified, len(outcome.Decks), outcome.Checked, unfetchableSuffix(outcome.Failed))
	if outcome.Unexamined > 0 {
		// Page N+1 resumes after this whole candidate page, so these candidates are not
		// merely deferred — nothing will ever look at them.
		_, _ = fmt.Fprintf(&output,
			"**Not examined on this page:** %d candidate(s) (match limit reached; paging skips them)\n",
			outcome.Unexamined)
	}
	output.WriteString("\n")

	if outcome.Incomplete {
		_, _ = fmt.Fprintf(&output,
			"> ⚠️ Verification incomplete — %s. More matching decks may exist on this page.\n\n",
			outcome.Reason)
	}

	if len(outcome.Decks) == 0 {
		output.WriteString("No decks with this commander were found among the checked candidates.\n")
		return output.String()
	}
	writeMoxfieldDecks(&output, outcome.Decks)
	return output.String()
}

// unfetchableSuffix names the candidates whose deck could not be read. Without it the
// checked count would read as a verdict on every candidate, when an unreadable deck is
// neither a match nor a non-match.
func unfetchableSuffix(failed int) string {
	if failed == 0 {
		return ""
	}

	return fmt.Sprintf(", %d could not be fetched", failed)
}

// formatMoxfieldTotal renders Moxfield's search total without presenting a saturated
// value as a real count. Moxfield answers moxfield.TotalCap for any broad card-name
// search and derives totalPages from it, so both numbers would otherwise advertise a
// result depth that does not exist.
func formatMoxfieldTotal(results *moxfield.SearchResponse) string {
	if results.TotalResults >= moxfield.TotalCap {
		return fmt.Sprintf("%d+ card-name matches — upstream cap, real total unknown", moxfield.TotalCap)
	}

	return fmt.Sprintf("%d card-name matches over %d page(s)", results.TotalResults, results.TotalPages)
}
