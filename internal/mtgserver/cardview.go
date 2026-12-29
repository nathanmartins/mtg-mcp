package mtgserver

import (
	"cmp"
	"context"
	"embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/BlueMonday/go-scryfall"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/nathanmartins/mtg-mcp/v4/cardlookup"
	"github.com/nathanmartins/mtg-mcp/v4/cardrules"
	"github.com/nathanmartins/mtg-mcp/v4/deckfmt"
	"github.com/nathanmartins/mtg-mcp/v4/logging"
	"github.com/nathanmartins/mtg-mcp/v4/prices"
)

const (
	paramCards       = "cards"
	paramGroupByType = "group_by_type"
	paramPriceMarket = "price_market"

	// cardViewURI is the MCP Apps view linked from show_cards.
	cardViewURI = "ui://mtg-cards"
	// symbolsPlaceholder is where the view takes the mana symbols from.
	symbolsPlaceholder = `<script id="symbols" type="application/json">{}</script>`
	// maxCardViewCards is enough for a Commander deck.
	maxCardViewCards = 100
	// groupCommander is the title of the group above the type groups.
	groupCommander = "Commander"
)

// cardViewHTML draws the cards of a show_cards result. It is static: the cards reach it as data
// from the host, and it writes them as text only.
//
//go:embed cardview.html
var cardViewHTML string

// manaSymbols holds the symbols of mana costs as Scryfall draws them, named after their notation
// without slashes.
//
//go:embed symbols/*.svg
var manaSymbols embed.FS

// cardViewData is the structured result of show_cards. Some clients pass it to the model as text,
// so it holds image addresses instead of image data, and only what the view needs at once.
type cardViewData struct {
	Cards []cardViewCard `json:"cards"`
	// Groups lists the groups of the cards in display order. The view can group the cards at any
	// time; Grouped says whether it starts that way.
	Groups   []string `json:"groups"`
	Grouped  bool     `json:"grouped"`
	NotFound []string `json:"not_found,omitempty"`
	// PriceMarket is the marketplace asked for in this call or set for the server. If it is empty,
	// the view goes by the region of the user.
	PriceMarket prices.Market `json:"price_market,omitempty"`
}

// cardViewCard is one card. The view uses its oracle ID to load the other printings.
type cardViewCard struct {
	Name            string          `json:"name"`
	Quantity        int             `json:"quantity"`
	Group           string          `json:"group"`
	ManaCost        string          `json:"mana_cost,omitempty"`
	ManaValue       float64         `json:"mana_value"`
	Set             string          `json:"set"`
	CollectorNumber string          `json:"collector_number"`
	URL             string          `json:"scryfall_url"`
	OracleID        string          `json:"oracle_id,omitempty"`
	Prices          prices.Printing `json:"prices,omitzero"`
	Images          []cardViewImage `json:"images"`
}

// cardPrinting is one printing of a card with the pictures of its printed sides.
type cardPrinting struct {
	Set             string            `json:"set"`
	SetName         string            `json:"set_name"`
	CollectorNumber string            `json:"collector_number"`
	Released        string            `json:"released"`
	Artist          string            `json:"artist,omitempty"`
	Finishes        []scryfall.Finish `json:"finishes,omitempty"`
	Prices          prices.Printing   `json:"prices,omitzero"`
	URL             string            `json:"scryfall_url"`
	Images          []cardViewImage   `json:"images"`
}

// cardViewImage is the picture of a whole card, or of one side of a double-faced card.
type cardViewImage struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// registerCardView registers show_cards and the view it links to.
func (s *Server) registerCardView(mcpServer *server.MCPServer) {
	tool := mcp.NewTool(
		"show_cards",
		mcp.WithDescription(
			"Show the user pictures of one or more cards, such as the cards of a combo, a list of suggestions "+
				"or a whole deck. Call it whenever your answer lists several cards, except for drafts of a deck. "+
				"Always call it before you ask the user to choose between cards, even if you know them: the user may not. "+
				"Apps with interactive views draw one view where hovering or tapping a name shows the card, "+
				"its price and its other printings and artworks; "+
				"other clients get links to the pictures and the prices. "+
				"Prices are per copy of the shown printing: usd from TCGplayer, eur from Cardmarket. "+
				"Do not repeat the links in the reply unless the user asks for them or cannot see the view. "+
				"For a certain language, edition or size, use get_card_image.",
		),
		mcp.WithString(paramCards,
			mcp.Required(),
			mcp.Description(fmt.Sprintf(
				"Exact card names as a JSON array, or one per line with an optional quantity such as '9 Island' "+
					"(max: %d different cards)", maxCardViewCards,
			)),
		),
		mcp.WithString(paramCommander,
			mcp.Description("Commander of a deck, listed above the other cards; two commanders go on two lines"),
		),
		mcp.WithBoolean(
			paramGroupByType,
			mcp.Description(
				"If true, group the cards by type and sort them by mana value. Use it for decks (default: false)",
			),
		),
		mcp.WithString(paramPriceMarket,
			mcp.Description(
				"Marketplace to show prices from. Set it only if the user asks for one; "+
					"otherwise the server setting or the region of the user decides",
			),
			mcp.Enum(string(prices.Cardmarket), string(prices.TCGplayer)),
		),
	)
	tool.Meta = mcp.NewMetaFromMap(map[string]any{
		metaKeyUI: map[string]any{metaKeyResourceURI: cardViewURI},
	})
	mcpServer.AddTool(tool, s.handleShowCards)
	s.registerCardPrintings(mcpServer)

	mcpServer.AddResource(
		mcp.NewResource(
			cardViewURI,
			"MTG Cards",
			mcp.WithResourceDescription("View with card names and pictures, used by show_cards"),
			mcp.WithMIMEType(mimeMCPAppHTML),
		),
		handleCardViewResource,
	)
}

func (s *Server) handleShowCards(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	raw, err := request.RequireString(paramCards)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	market, err := prices.ParseMarket(request.GetString(paramPriceMarket, ""))
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("invalid %s: %v", paramPriceMarket, err)), nil
	}
	commanders, err := parseDecklistString(request.GetString(paramCommander, ""))
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	cards, err := parseDecklistString(raw)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	names := slices.Concat(commanders, cards)
	if count := countCards(names); count == 0 || count > maxCardViewCards {
		return mcp.NewToolResultError(fmt.Sprintf("invalid %s: expected 1 to %d different card names, got %d",
			paramCards, maxCardViewCards, count)), nil
	}

	found, notFound, err := s.scryfallClient.Lookup(ctx, names)
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "show_cards").Strs(paramCards, names).Msg("Card lookup failed")
		return mcp.NewToolResultError(fmt.Sprintf("Failed to look up the cards: %v", err)), nil
	}
	if len(found) == 0 {
		return mcp.NewToolResultError("Cards not found: " + strings.Join(notFound, ", ")), nil
	}

	data := newCardViewData(names, len(commanders), found)
	data.Grouped = request.GetBool(paramGroupByType, false)
	data.NotFound = notFound
	data.PriceMarket = cmp.Or(market, s.priceMarket)
	return mcp.NewToolResultStructured(data, data.text()), nil
}

// countCards counts the different cards in names. A double-faced card counts once, whether it is
// given by its full name or by its front face.
func countCards(names []string) int {
	fronts := make([]string, len(names))
	for i, name := range names {
		fronts[i] = cardlookup.FrontName(name)
	}
	return len(distinctNames(fronts))
}

// newCardViewData lists the found cards in the order of names and counts repeated names. The first
// commanders names are commanders; the decklist may repeat them without adding a copy.
func newCardViewData(names []string, commanders int, found map[string]scryfall.Card) cardViewData {
	data := cardViewData{
		Cards:  make([]cardViewCard, 0, len(found)),
		Groups: []string{},
	}
	listed := make(map[string]int, len(found))
	for i, name := range names {
		card, ok := found[cardlookup.Key(name)]
		if !ok {
			continue
		}
		if at, repeated := listed[card.Name]; repeated {
			if data.Cards[at].Group != groupCommander {
				data.Cards[at].Quantity++
			}
			continue
		}
		listed[card.Name] = len(data.Cards)
		entry := newCardViewCard(card)
		if i < commanders {
			entry.Group = groupCommander
		}
		data.Cards = append(data.Cards, entry)
	}

	for _, title := range slices.Concat([]string{groupCommander}, deckfmt.GroupTitles()) {
		if slices.ContainsFunc(data.Cards, func(card cardViewCard) bool { return card.Group == title }) {
			data.Groups = append(data.Groups, title)
		}
	}
	return data
}

func newCardViewCard(card scryfall.Card) cardViewCard {
	manaCost := card.ManaCost
	if manaCost == "" && len(card.CardFaces) > 0 {
		manaCost = card.CardFaces[0].ManaCost
	}
	return cardViewCard{
		Name:            card.Name,
		Quantity:        1,
		Group:           deckfmt.GroupTitle(cardrules.FrontFace(card).TypeLine),
		ManaCost:        manaCost,
		ManaValue:       card.CMC,
		Set:             card.Set,
		CollectorNumber: card.CollectorNumber,
		URL:             card.ScryfallURI,
		OracleID:        oracleID(card),
		Prices:          prices.NewPrinting(card.Prices),
		Images:          cardViewImages(card),
	}
}

// inGroup returns the cards of one group by mana value, then name.
func (d cardViewData) inGroup(title string) []cardViewCard {
	var cards []cardViewCard
	for _, card := range d.Cards {
		if card.Group == title {
			cards = append(cards, card)
		}
	}
	slices.SortStableFunc(cards, func(a, b cardViewCard) int {
		return cmp.Or(cmp.Compare(a.ManaValue, b.ManaValue), cmp.Compare(a.Name, b.Name))
	})
	return cards
}

func newCardPrinting(card scryfall.Card) cardPrinting {
	printing := cardPrinting{
		Set:             card.Set,
		SetName:         card.SetName,
		CollectorNumber: card.CollectorNumber,
		Released:        card.ReleasedAt.Format(time.DateOnly),
		Finishes:        card.Finishes,
		Prices:          prices.NewPrinting(card.Prices),
		URL:             card.ScryfallURI,
		Images:          cardViewImages(card),
	}
	if card.Artist != nil {
		printing.Artist = *card.Artist
	}
	return printing
}

// cardViewImages returns the complete card picture, or one per side for double-faced cards.
func cardViewImages(card scryfall.Card) []cardViewImage {
	images := []cardViewImage{}
	if card.ImageURIs != nil {
		if card.ImageURIs.Grid != "" {
			images = append(images, cardViewImage{Name: card.Name, URL: card.ImageURIs.Grid})
		}
		return images
	}
	for _, side := range card.CardFaces {
		if side.ImageURIs.Grid != "" {
			images = append(images, cardViewImage{Name: side.Name, URL: side.ImageURIs.Grid})
		}
	}
	return images
}

// text renders the cards as Markdown links, for clients that do not draw the view. The region of
// the user is unknown here, so it gives the prices in both currencies unless a marketplace is set.
func (d cardViewData) text() string {
	var out strings.Builder
	out.WriteString("# Cards\n\n")
	if d.Grouped {
		for _, title := range d.Groups {
			cards := d.inGroup(title)
			count := 0
			for _, card := range cards {
				count += card.Quantity
			}
			_, _ = fmt.Fprintf(&out, "**%s (%d):**\n", title, count)
			writeCardLinks(&out, cards, d.PriceMarket)
			out.WriteString("\n")
		}
	} else {
		writeCardLinks(&out, d.Cards, d.PriceMarket)
	}
	if len(d.NotFound) > 0 {
		_, _ = fmt.Fprintf(&out, "\nNot found: %s\n", strings.Join(d.NotFound, ", "))
	}
	return out.String()
}

func writeCardLinks(out *strings.Builder, cards []cardViewCard, market prices.Market) {
	for _, card := range cards {
		out.WriteString("- ")
		if card.Quantity > 1 {
			_, _ = fmt.Fprintf(out, "%dx ", card.Quantity)
		}
		_, _ = fmt.Fprintf(out, "[%s](%s)", card.Name, card.URL)
		if card.ManaCost != "" {
			out.WriteString(" " + card.ManaCost)
		}
		if prices := card.Prices.Text(market); prices != "" {
			out.WriteString(" | " + prices)
		}
		if len(card.Images) == 0 {
			out.WriteString(" (no picture available)")
		}
		for _, image := range card.Images {
			_, _ = fmt.Fprintf(out, " | [picture of %s](%s)", image.Name, image.URL)
		}
		out.WriteString("\n")
	}
}

// cardViewDocument returns the view with the mana symbols built in.
func cardViewDocument() (string, error) {
	files, err := manaSymbols.ReadDir("symbols")
	if err != nil {
		return "", fmt.Errorf("list mana symbols: %w", err)
	}
	symbols := make(map[string]string, len(files))
	for _, file := range files {
		svg, readErr := manaSymbols.ReadFile("symbols/" + file.Name())
		if readErr != nil {
			return "", fmt.Errorf("read mana symbol: %w", readErr)
		}
		symbols[strings.TrimSuffix(file.Name(), ".svg")] = string(svg)
	}
	data, err := json.Marshal(symbols, jsontext.EscapeForHTML(true), json.Deterministic(true))
	if err != nil {
		return "", fmt.Errorf("encode mana symbols: %w", err)
	}
	return strings.Replace(cardViewHTML, symbolsPlaceholder,
		strings.Replace(symbolsPlaceholder, "{}", string(data), 1), 1), nil
}

// handleCardViewResource serves the view. Its metadata lets the host load pictures from
// Scryfall's image host and nothing from anywhere else, and write a card name to the clipboard.
func handleCardViewResource(
	_ context.Context,
	request mcp.ReadResourceRequest,
) ([]mcp.ResourceContents, error) {
	document, err := cardViewDocument()
	if err != nil {
		return nil, err
	}
	return []mcp.ResourceContents{
		&mcp.TextResourceContents{
			URI:      request.Params.URI,
			MIMEType: mimeMCPAppHTML,
			Text:     document,
			Meta: map[string]any{
				metaKeyUI: map[string]any{
					"csp": map[string]any{
						"resourceDomains": []string{scryfallImageOrigin},
					},
					"permissions":   map[string]any{"clipboardWrite": map[string]any{}},
					"prefersBorder": false,
				},
			},
		},
	}, nil
}
