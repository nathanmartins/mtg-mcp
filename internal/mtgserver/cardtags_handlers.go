package mtgserver

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/nathanmartins/mtg-mcp/v4/internal/cardlookup"
	"github.com/nathanmartins/mtg-mcp/v4/internal/cardrules"
	"github.com/nathanmartins/mtg-mcp/v4/internal/cardtags"
	"github.com/nathanmartins/mtg-mcp/v4/internal/decklist"
	"github.com/nathanmartins/mtg-mcp/v4/internal/logging"
)

const (
	toolFindCardTags      = "find_card_tags"
	toolSuggestCardsByTag = "suggest_cards_by_tag"

	paramTag = "tag"

	defaultTagLimit        = 15
	defaultSuggestionLimit = 10
	// furtherTagLimit is how many tags beyond the limit are listed by name only, so that a specific
	// tag is not lost behind the broad ones.
	furtherTagLimit = 100
	// similarTagLimit is how many tags the error for an unknown tag offers.
	similarTagLimit = 5

	tagSourceNote = "Tags are made by the Scryfall community (Tagger project) and may be incomplete or debatable."
)

var (
	errThemeOrCard     = errors.New("pass either " + paramTheme + " or " + paramName)
	errUnknownTag      = errors.New("unknown tag")
	errMissingIdentity = errors.New(
		"pass " + paramCommander + ", " + paramDeckURL + " or " + paramColorIdentity + ", so that only playable cards are suggested",
	)
	errTwoIdentities = errors.New(
		paramColorIdentity + " cannot be combined with a commander or a deck, which set the color identity themselves",
	)
)

// registerCardTagTools registers the tools built on Scryfall's community tags.
func (s *Server) registerCardTagTools(mcpServer *server.MCPServer) {
	findTagsTool := mcp.NewTool(
		toolFindCardTags,
		mcp.WithDescription(
			"Find Scryfall community tags, which group cards by what they do (e.g., 'counter-doubler', "+
				"'free-sacrifice-outlet'): either the tags for a theme, or the tags of one card. Use the result with "+
				toolSuggestCardsByTag+", or as 'otag:<tag>' in search_cards.",
		),
		mcp.WithString(paramTheme,
			mcp.Description(
				"One or two English words to look for in tag names and descriptions (e.g., 'counters', 'sacrifice'). "+
					"Pass either theme or name.",
			),
		),
		mcp.WithString(paramName,
			mcp.Description("Card name, to list the tags of this card (e.g., 'Doubling Season')"),
		),
		mcp.WithNumber(
			"limit",
			mcp.Description(
				fmt.Sprintf(
					"Maximum tags to describe; more are listed by name (default: %d, max: %d)",
					defaultTagLimit,
					maxSearchLimit,
				),
			),
		),
	)
	mcpServer.AddTool(findTagsTool, s.handleFindCardTags)

	// The later options replace the descriptions from deckOptions, because here the deck is optional.
	suggestTool := mcp.NewTool(
		toolSuggestCardsByTag,
		append(
			deckOptions(),
			mcp.WithDescription(
				"Suggest cards with a given Scryfall community tag for a Commander deck: legal, within the color "+
					"identity, not yet in the deck, most played first. Find tag names with "+toolFindCardTags+". "+
					"Specific tags such as 'counter-doubler' help more than broad ones such as 'ramp'.",
			),
			mcp.WithString(paramTag,
				mcp.Required(),
				mcp.Description("Tag name (e.g., 'counter-doubler')"),
			),
			mcp.WithString(paramDeckURL,
				mcp.Description(
					"Link to a public deck on moxfield.com or archidekt.com. Its commander(s) set the color identity and "+
						"its cards are left out of the suggestions. Omit decklist then.",
				),
			),
			mcp.WithString(paramCommander,
				mcp.Description(
					"Commander card name, which sets the color identity. Required with decklist. With deck_url, pass it "+
						"only if the linked deck has no commander marked.",
				),
			),
			mcp.WithString(paramDecklist,
				mcp.Description(
					"Cards already in the deck, left out of the suggestions, as JSON array of card names or "+
						"newline-separated card names with quantities (e.g., '1 Sol Ring'). Optional; never with deck_url.",
				),
			),
			mcp.WithString(paramColorIdentity,
				mcp.Description(
					"Color identity as WUBRG letters (e.g., 'WU'; 'C' for colorless), instead of a commander or deck",
				),
			),
			mcp.WithNumber("limit",
				mcp.Description(fmt.Sprintf("Maximum cards to show (default: %d, max: %d)",
					defaultSuggestionLimit, maxSearchLimit)),
			),
		)...,
	)
	mcpServer.AddTool(suggestTool, s.handleSuggestCardsByTag)
}

func (s *Server) handleFindCardTags(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	output, err := s.findCardTags(ctx, request.GetArguments())
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", toolFindCardTags).Msg("Finding tags failed")
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText(output), nil
}

func (s *Server) findCardTags(ctx context.Context, args map[string]any) (string, error) {
	theme, err := optionalStringArg(args, paramTheme)
	if err != nil {
		return "", err
	}
	cardName, err := optionalStringArg(args, paramName)
	if err != nil {
		return "", err
	}
	if (theme == "") == (cardName == "") {
		return "", errThemeOrCard
	}
	limit, err := cappedIntArg(args, "limit", defaultTagLimit, 1, maxSearchLimit)
	if err != nil {
		return "", err
	}
	tags, err := s.cardTags.Get(ctx)
	if err != nil {
		return "", fmt.Errorf("failed to load the tags: %w", err)
	}

	if theme != "" {
		return formatTags(fmt.Sprintf("Card tags for %q", theme), tags.Search(theme), limit,
			"No tag matches. Try a single word, or look up the tags of a card that fits the theme."), nil
	}
	card, err := s.scryfallClient.GetCardByName(ctx, cardName, false, scryfall.GetCardByNameOptions{})
	if err != nil {
		return "", fmt.Errorf("card %q not found: %w", cardName, err)
	}
	return formatTags("Tags of "+card.Name+" (most specific first)", tags.OfCard(card.OracleID), limit,
		"Nobody has tagged this card yet."), nil
}

func formatTags(title string, tags []cardtags.Tag, limit int, empty string) string {
	var output strings.Builder
	_, _ = fmt.Fprintf(&output, "# %s\n\n", title)
	if len(tags) == 0 {
		output.WriteString(empty + "\n")
	} else {
		shown := tags[:min(limit, len(tags))]
		_, _ = fmt.Fprintf(&output, "Found %d tags (showing first %d):\n\n", len(tags), len(shown))
		for _, tag := range shown {
			_, _ = fmt.Fprintf(&output, "- %s\n", describeTag(tag))
		}
		if further := tags[len(shown):]; len(further) > 0 {
			further = further[:min(furtherTagLimit, len(further))]
			_, _ = fmt.Fprintf(&output, "\n**Next %d tags (number of cards):** ", len(further))
			for i, tag := range further {
				if i > 0 {
					output.WriteString(", ")
				}
				_, _ = fmt.Fprintf(&output, "%s (%d)", tag.Slug, tag.Cards)
			}
			output.WriteString("\n")
		}
		_, _ = fmt.Fprintf(
			&output,
			"\n**Scryfall search for the first tag:** %s\n",
			scryfallSearchURL("otag:"+tags[0].Slug),
		)
	}
	_, _ = fmt.Fprintf(&output, "\n*%s*\n", tagSourceNote)
	return output.String()
}

// scryfallSearchURL links to the website's results for query, most played cards first.
func scryfallSearchURL(query string) string {
	return "https://scryfall.com/search?" +
		url.Values{"q": {query}, "order": {string(scryfall.OrderEDHREC)}}.Encode()
}

// describeTag renders a tag with its size, which tells a broad tag from a specific one.
func describeTag(tag cardtags.Tag) string {
	text := fmt.Sprintf("**%s** (%d cards)", tag.Slug, tag.Cards)
	if tag.Description != "" {
		text += ": " + tag.Description
	}
	return text
}

func (s *Server) handleSuggestCardsByTag(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	output, err := s.suggestCardsByTag(ctx, request)
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", toolSuggestCardsByTag).Msg("Suggesting cards failed")
		return mcp.NewToolResultError(err.Error()), nil
	}
	return mcp.NewToolResultText(output), nil
}

func (s *Server) suggestCardsByTag(ctx context.Context, request mcp.CallToolRequest) (string, error) {
	name, err := request.RequireString(paramTag)
	if err != nil {
		return "", fmt.Errorf("read the arguments: %w", err)
	}
	limit, err := cappedIntArg(request.GetArguments(), "limit", defaultSuggestionLimit, 1, maxSearchLimit)
	if err != nil {
		return "", err
	}
	tag, err := s.findTag(ctx, name)
	if err != nil {
		return "", err
	}
	target, err := s.readSuggestionTarget(ctx, request)
	if err != nil {
		return "", err
	}

	// Scryfall also answers an unknown tag with "no cards", but findTag has ruled that out.
	query := fmt.Sprintf("otag:%s f:%s id<=%s", tag.Slug, defaultFormat, target.colors)
	result, err := s.scryfallClient.SearchCards(ctx, query, scryfall.SearchCardsOptions{
		Unique: scryfall.UniqueModeCards,
		Order:  scryfall.OrderEDHREC,
	})
	if err != nil && !isNoMatch(err) {
		return "", fmt.Errorf("search for cards failed: %w", err)
	}
	return target.deck.describe(formatSuggestions(tag, target, query, result, limit)), nil
}

// findTag resolves a tag name. Its error offers similar tags, because the names are hard to guess.
func (s *Server) findTag(ctx context.Context, name string) (cardtags.Tag, error) {
	tags, err := s.cardTags.Get(ctx)
	if err != nil {
		return cardtags.Tag{}, fmt.Errorf("failed to load the tags: %w", err)
	}
	if tag, ok := tags.Find(name); ok {
		return tag, nil
	}
	similar := tags.Search(name)
	if len(similar) == 0 {
		return cardtags.Tag{}, fmt.Errorf("%w %q; look it up with %s", errUnknownTag, name, toolFindCardTags)
	}
	var slugs []string
	for _, tag := range similar[:min(similarTagLimit, len(similar))] {
		slugs = append(slugs, tag.Slug)
	}
	return cardtags.Tag{}, fmt.Errorf("%w %q; similar tags: %s", errUnknownTag, name, strings.Join(slugs, ", "))
}

// suggestionTarget is the deck that cards are suggested for.
type suggestionTarget struct {
	// colors is the color identity as Scryfall's id<= takes it: WUBRG letters, or "c" for colorless.
	colors string
	deck   *deckArgs
}

// readSuggestionTarget reads the color identity, given as such, by the commanders or by a whole deck.
func (s *Server) readSuggestionTarget(ctx context.Context, request mcp.CallToolRequest) (*suggestionTarget, error) {
	args := request.GetArguments()
	colors, err := colorIdentityArg(args, paramColorIdentity)
	if err != nil {
		return nil, err
	}
	given := make(map[string]string)
	for _, key := range []string{paramCommander, paramPartner, paramDecklist, paramDeckURL} {
		if given[key], err = optionalStringArg(args, key); err != nil {
			return nil, err
		}
		if given[key] != "" && colors != "" {
			return nil, errTwoIdentities
		}
	}

	var deck *deckArgs
	switch {
	case colors != "":
		return &suggestionTarget{colors: colors, deck: &deckArgs{}}, nil
	case given[paramDecklist] != "" || given[paramDeckURL] != "":
		if deck, err = s.readDeckArgs(ctx, request); err != nil {
			return nil, err
		}
	case given[paramCommander] != "":
		deck = &deckArgs{commanders: distinctNames([]string{given[paramCommander], given[paramPartner]})}
	default:
		return nil, errMissingIdentity
	}

	cards := make([]scryfall.Card, len(deck.commanders))
	for i, name := range deck.commanders {
		cards[i], err = s.scryfallClient.GetCardByName(ctx, name, false, scryfall.GetCardByNameOptions{})
		if err != nil {
			return nil, fmt.Errorf("commander %q not found: %w", name, err)
		}
		deck.commanders[i] = cards[i].Name
	}
	var letters strings.Builder
	for _, color := range cardrules.CombinedColorIdentity(cards[0], cards[len(cards)-1]) {
		letters.WriteString(strings.ToLower(string(color)))
	}
	return &suggestionTarget{colors: cmp.Or(letters.String(), "c"), deck: deck}, nil
}

// has reports whether the deck already contains the card.
func (t *suggestionTarget) has(card scryfall.Card) bool {
	same := func(name string) bool { return cardlookup.SameName(name, card.Name) }
	if slices.ContainsFunc(t.deck.commanders, same) || slices.ContainsFunc(t.deck.main, same) {
		return true
	}
	return t.deck.linked != nil && slices.ContainsFunc(t.deck.linked.deck.Companions,
		func(companion decklist.Card) bool { return same(companion.Name) })
}

func formatSuggestions(
	tag cardtags.Tag,
	target *suggestionTarget,
	query string,
	result scryfall.CardListResponse,
	limit int,
) string {
	var owned []string
	var suggested []scryfall.Card
	for _, card := range result.Cards {
		if target.has(card) {
			owned = append(owned, card.Name)
		} else {
			suggested = append(suggested, card)
		}
	}

	var output strings.Builder
	_, _ = fmt.Fprintf(&output, "# Cards tagged %s\n\n", tag.Slug)
	if len(target.deck.commanders) > 0 {
		_, _ = fmt.Fprintf(&output, "**Commander:** %s\n", strings.Join(target.deck.commanders, " and "))
	}
	_, _ = fmt.Fprintf(&output, "**Tag:** %s\n", describeTag(tag))
	_, _ = fmt.Fprintf(&output, "**Color identity:** %s\n", strings.ToUpper(target.colors))
	_, _ = fmt.Fprintf(&output, "**Legal in Commander within these colors:** %d\n", result.TotalCards)
	if len(owned) > 0 {
		_, _ = fmt.Fprintf(&output, "**Already in the deck (%d):** %s\n", len(owned), strings.Join(owned, "; "))
	}
	if result.HasMore {
		// One page holds 175 cards, enough for the highest limit even if the whole deck has the tag.
		_, _ = fmt.Fprintf(&output, "ℹ️ This tag is broad: only its %d most played cards were considered. "+
			"A more specific tag gives better suggestions.\n", len(result.Cards))
	}

	if len(suggested) == 0 {
		output.WriteString("\nNo further cards to suggest for this tag.\n")
	} else {
		shown := suggested[:min(limit, len(suggested))]
		_, _ = fmt.Fprintf(&output, "\n## Suggestions (%d, most played first)\n\n", len(shown))
		for i, card := range shown {
			writeSuggestion(&output, i+1, card)
		}
		output.WriteString("The order is the EDHREC rank over all Commander decks, not the fit with this deck.\n")
	}
	_, _ = fmt.Fprintf(&output, "\n*%s*\n**Scryfall search:** %s\n", tagSourceNote, scryfallSearchURL(query))
	return output.String()
}

func writeSuggestion(output *strings.Builder, number int, card scryfall.Card) {
	_, _ = fmt.Fprintf(output, "%d. **%s** %s\n   Type: %s\n", number, card.Name, card.ManaCost, card.TypeLine)
	if card.OracleText != "" {
		_, _ = fmt.Fprintf(output, "   Text: %s\n", strings.ReplaceAll(card.OracleText, "\n", " / "))
	}
	writeFacesCompact(output, card)
	if card.EDHRECRank != nil {
		_, _ = fmt.Fprintf(output, "   EDHREC rank: %d\n", *card.EDHRECRank)
	}
	output.WriteString("\n")
}
