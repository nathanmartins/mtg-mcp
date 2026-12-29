package mtgserver

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/nathanmartins/mtg-mcp/v4/internal/cardlookup"
	"github.com/nathanmartins/mtg-mcp/v4/internal/cardrules"
	"github.com/nathanmartins/mtg-mcp/v4/internal/decklist"
	"github.com/nathanmartins/mtg-mcp/v4/internal/formats"
	"github.com/nathanmartins/mtg-mcp/v4/internal/httpx"
	"github.com/nathanmartins/mtg-mcp/v4/internal/logging"
)

var (
	errCollectorNeedsSet = errors.New("collector_number requires set")
	errNoBackFace        = errors.New("no back face image available for this card")
	errNoBRLRate         = errors.New("exchange rate response has no BRL rate")
	errIncompleteList    = errors.New("scryfall returned an incomplete list")
)

// Deck rules of the formats without a commander (Comprehensive Rules 100.2a, 100.4a).
const (
	minMainDeckSize  = 60
	maxSideboardSize = 15
	maxCopies        = 4
)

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

// imageQuery holds the resolved get_card_image arguments.
type imageQuery struct {
	name            string
	language        string
	size            string
	set             string
	collectorNumber string
	face            string
}

// validate reports the first invalid-argument error, or nil when the query is valid.
func (q imageQuery) validate() error {
	if !isValidImageSize(q.size) {
		return fmt.Errorf(
			"%w size %q; valid sizes: small, normal, large, png, art_crop, border_crop", errInvalid, q.size)
	}
	if q.face != "" && q.face != faceFront && q.face != faceBack {
		return fmt.Errorf("%w face %q; valid faces: front, back", errInvalid, q.face)
	}
	if q.collectorNumber != "" && q.set == "" {
		return errCollectorNeedsSet
	}

	return nil
}

func (s *Server) handleGetCardImage(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	name, err := request.RequireString(paramName)
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "get_card_image").Msg("Missing required name parameter")
		return mcp.NewToolResultError(err.Error()), nil
	}

	q := imageQuery{name: name, language: defaultCardImageLanguage, size: defaultCardImageSize}
	args := request.GetArguments()
	if v, ok := args[paramLanguage].(string); ok && strings.TrimSpace(v) != "" {
		q.language = strings.ToLower(strings.TrimSpace(v))
	}
	if v, ok := args[paramSize].(string); ok && strings.TrimSpace(v) != "" {
		q.size = strings.ToLower(strings.TrimSpace(v))
	}
	if v, ok := args[paramSet].(string); ok {
		q.set = strings.ToLower(strings.TrimSpace(v))
	}
	if v, ok := args[paramCollectorNumber].(string); ok {
		q.collectorNumber = strings.TrimSpace(v)
	}
	if v, ok := args[paramFace].(string); ok && strings.TrimSpace(v) != "" {
		q.face = strings.ToLower(strings.TrimSpace(v))
	}

	if validateErr := q.validate(); validateErr != nil {
		return mcp.NewToolResultError(validateErr.Error()), nil
	}

	logging.Get().Info().
		Str("tool", "get_card_image").
		Str(paramName, q.name).Str(paramLanguage, q.language).Str(paramSize, q.size).
		Str(paramSet, q.set).Str(paramCollectorNumber, q.collectorNumber).Str(paramFace, q.face).
		Msg("Fetching card image")

	card, usedLang, err := s.resolveCardForImage(ctx, q)
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "get_card_image").Str(paramName, q.name).Msg("Card not found")
		return mcp.NewToolResultError(nameErrorText("Card not found", err)), nil
	}

	images, err := cardImagesForFace(card, q.size, q.face)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if len(images) == 0 {
		return mcp.NewToolResultError(fmt.Sprintf("No %s image available for %s", q.size, card.Name)), nil
	}

	return buildCardImageResult(card, usedLang, q.language, q.size, images), nil
}

const (
	// mimeMCPAppHTML is the MIME type required by the MCP Apps (io.modelcontextprotocol/ui)
	// spec for a ui:// HTML resource; plain text/html is rejected as an unsupported format.
	mimeMCPAppHTML = "text/html;profile=mcp-app"

	// MCP Apps UI extension _meta keys: _meta.ui.resourceUri.
	metaKeyUI          = "ui"
	metaKeyResourceURI = "resourceUri"

	// cardImageWidgetURI is the fixed, statically-registered ui:// resource for the
	// card image widget. get_card_image points _meta.ui.resourceUri here (on the tool
	// AND the result); per-card images are delivered to the widget as structuredContent
	// via the host's ui/notifications/tool-result — MCP Apps does not support resource
	// templates, so the referenced URI must be a concrete, readable resource.
	cardImageWidgetURI = "ui://mtg-card"

	// scryfallImageOrigin serves the pictures of cards.
	scryfallImageOrigin = "https://cards.scryfall.io"

	// cardImageAppScript runs the MCP Apps handshake (defensively) AND renders
	// the card image(s) the host delivers via ui/notifications/tool-result: it reads
	// result.structuredContent.images[].src (image addresses) and injects <img>. The
	// widget resource is fixed, so the per-card data must arrive over this channel.
	cardImageAppScript = `<script>(function(){var n=1,done=false;` +
		`function note(m,p){parent.postMessage({jsonrpc:"2.0",method:m,params:p||{}},"*");}` +
		`function req(m,p){parent.postMessage({jsonrpc:"2.0",id:n++,method:m,params:p||{}},"*");}` +
		`function size(){note("ui/notifications/size-changed",` +
		`{width:document.body.scrollWidth,height:document.body.scrollHeight});}` +
		`function ready(){if(done)return;done=true;note("ui/notifications/initialized",{});size();}` +
		`function failed(){var p=document.createElement("p");` +
		`p.textContent="The image of "+(this.alt||"this card")+" could not be loaded.";this.replaceWith(p);size();}` +
		`function render(res){var sc=res&&res.structuredContent;if(!sc||!sc.images)return;` +
		`var root=document.getElementById("cards"),st=document.getElementById("status");if(!root)return;` +
		`root.innerHTML="";for(var i=0;i<sc.images.length;i++){var im=document.createElement("img");` +
		`im.src=sc.images[i].src;im.alt=sc.images[i].face||"";im.onerror=failed;root.appendChild(im);}` +
		`if(st)st.style.display=sc.images.length?"none":"block";size();}` +
		`addEventListener("message",function(e){var d=e.data||{};` +
		`if(d.method==="ui/notifications/tool-result"){render(d.params||{});}` +
		`if((d.id===1&&d.result)||(typeof d.method==="string"&&d.method.lastIndexOf("ui/",0)===0))ready();});` +
		`req("ui/initialize",{appCapabilities:{},appInfo:{name:"mtg-mcp",version:"1.0.0"},` +
		`protocolVersion:"2026-01-26"});` +
		`setTimeout(ready,400);setTimeout(size,900);addEventListener("load",size);` +
		`if(window.ResizeObserver){new ResizeObserver(size).observe(document.body);}` +
		`})();</script>`

	// cardImageWidgetHTML is the fixed MCP Apps document served for cardImageWidgetURI.
	// It renders no card by itself; cardImageAppScript fills #cards from tool-result data.
	cardImageWidgetHTML = `<!doctype html><html><head><meta charset="utf-8"><style>` +
		`body{margin:0;background:#0d0d0d;color:#e6e6e6;font-family:system-ui,sans-serif}` +
		`#cards{display:flex;flex-wrap:wrap;gap:12px;justify-content:center;padding:12px}` +
		`#cards img{max-width:100%;height:auto;border-radius:14px}` +
		`#status{padding:16px;text-align:center;opacity:.7;font-size:14px}` +
		`</style></head><body><div id="cards"></div>` +
		`<div id="status">Loading card image…</div>` +
		cardImageAppScript + `</body></html>`
)

// cardImageData is the structuredContent payload for get_card_image. The ui://mtg-card
// widget renders images[].src from it. Some clients pass it to the model instead of the
// text content, so it repeats the facts of the text and holds image addresses, never
// image data.
type cardImageData struct {
	Name            string           `json:"name"`
	Language        string           `json:"language"`
	Size            string           `json:"size"`
	Fallback        bool             `json:"fallback"`
	Set             string           `json:"set,omitempty"`
	SetName         string           `json:"set_name,omitempty"`
	CollectorNumber string           `json:"collector_number,omitempty"`
	ScryfallURL     string           `json:"scryfall_url,omitempty"`
	Images          []cardImageDatum `json:"images"`
}

// cardImageDatum is one rendered face: an alt label and the image address.
type cardImageDatum struct {
	Face string `json:"face"`
	Src  string `json:"src"`
}

// buildCardImageResult returns an MCP Apps result: a text summary with a link per face
// (the fallback for non-UI clients), the same facts and image addresses in
// structuredContent (rendered by the ui://mtg-card widget), and _meta.ui.resourceUri
// pointing at that fixed widget.
func buildCardImageResult(
	card scryfall.Card,
	usedLang scryfall.Lang,
	requestedLang, size string,
	images []cardImage,
) *mcp.CallToolResult {
	fallback := usedLang == scryfall.LangEnglish && requestedLang != string(scryfall.LangEnglish)

	var text strings.Builder
	_, _ = fmt.Fprintf(&text, "# %s\n", card.Name)
	if fallback {
		_, _ = fmt.Fprintf(&text, "*No '%s' printing found; showing English.*\n", requestedLang)
	}
	_, _ = fmt.Fprintf(&text, "**Language:** %s\n**Size:** %s\n", usedLang, size)
	if card.Set != "" {
		_, _ = fmt.Fprintf(
			&text,
			"**Set:** %s (%s) #%s\n",
			card.SetName,
			strings.ToUpper(card.Set),
			card.CollectorNumber,
		)
	}
	text.WriteString("\n")

	data := cardImageData{
		Name:            card.Name,
		Language:        string(usedLang),
		Size:            size,
		Fallback:        fallback,
		Set:             card.Set,
		SetName:         card.SetName,
		CollectorNumber: card.CollectorNumber,
		ScryfallURL:     card.ScryfallURI,
		Images:          make([]cardImageDatum, 0, len(images)),
	}
	for _, img := range images {
		data.Images = append(data.Images, cardImageDatum{Face: img.faceName, Src: img.url})
		_, _ = fmt.Fprintf(&text, "[%s — view on Scryfall](%s)\n\n", img.faceName, img.url)
	}

	result := mcp.NewToolResultText(text.String())
	result.StructuredContent = data
	result.Meta = mcp.NewMetaFromMap(map[string]any{
		metaKeyUI: map[string]any{metaKeyResourceURI: cardImageWidgetURI},
	})

	return result
}

// handleCardImageUIResource serves the fixed MCP Apps widget for cardImageWidgetURI.
// The document renders no card by itself; the host delivers the per-card images to it
// as structuredContent via ui/notifications/tool-result (see cardImageAppScript).
// Hosts block remote images by default; the metadata allows Scryfall's image host and
// nothing else.
func (s *Server) handleCardImageUIResource(
	_ context.Context,
	request mcp.ReadResourceRequest,
) ([]mcp.ResourceContents, error) {
	return []mcp.ResourceContents{
		&mcp.TextResourceContents{
			URI:      request.Params.URI,
			MIMEType: mimeMCPAppHTML,
			Text:     cardImageWidgetHTML,
			Meta: map[string]any{
				metaKeyUI: map[string]any{
					"csp": map[string]any{"resourceDomains": []string{scryfallImageOrigin}},
				},
			},
		},
	}, nil
}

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

func (s *Server) handleGetPrice(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	name, err := request.RequireString(paramName)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	setCode := ""
	args := request.GetArguments()
	if setVal, hasSet := args[paramSet]; hasSet {
		if set, ok := setVal.(string); ok {
			setCode = set
		}
	}

	var card scryfall.Card
	if setCode != "" {
		searchQuery := fmt.Sprintf(`!"%s" set:%s`, name, setCode)
		result, searchErr := s.scryfallClient.SearchCards(ctx, searchQuery, scryfall.SearchCardsOptions{})
		if searchErr != nil {
			return nil, fmt.Errorf("failed to search for card: %w", searchErr)
		}
		if len(result.Cards) == 0 {
			return mcp.NewToolResultError(fmt.Sprintf("Card not found in set %s", setCode)), nil
		}
		card = result.Cards[0]
	} else {
		c, getErr := s.findCard(ctx, name)
		if getErr != nil {
			return mcp.NewToolResultError(nameErrorText("Card not found", getErr)), nil
		}
		card = c
	}

	var output strings.Builder
	_, _ = fmt.Fprintf(&output, "# Pricing for %s\n", card.Name)
	_, _ = fmt.Fprintf(&output, "Set: %s (%s) #%s\n\n", card.SetName, strings.ToUpper(card.Set), card.CollectorNumber)

	usdToBRL, err := s.fetchExchangeRate(ctx)
	conversionNote := "converted"
	if err != nil {
		logging.Get().Warn().Err(err).Msg("Failed to get exchange rate, using fallback")
		usdToBRL = fallbackUSDToBRL
		conversionNote = fmt.Sprintf(
			"converted at a fallback rate of %.2f; the live rate was unavailable",
			fallbackUSDToBRL,
		)
	}

	hasPricing := false

	if card.Prices.USD != "" {
		_, _ = fmt.Fprintf(&output, "**USD:** $%s\n", card.Prices.USD)
		if brl, ok := convertToBRL(card.Prices.USD, usdToBRL); ok {
			_, _ = fmt.Fprintf(&output, "**BRL:** R$ %.2f (%s)\n", brl, conversionNote)
		}
		hasPricing = true
	}

	if card.Prices.USDFoil != "" {
		_, _ = fmt.Fprintf(&output, "**USD (Foil):** $%s\n", card.Prices.USDFoil)
		if brl, ok := convertToBRL(card.Prices.USDFoil, usdToBRL); ok {
			_, _ = fmt.Fprintf(&output, "**BRL (Foil):** R$ %.2f (%s)\n", brl, conversionNote)
		}
		hasPricing = true
	}

	if card.Prices.EUR != "" {
		_, _ = fmt.Fprintf(&output, "**EUR:** €%s\n", card.Prices.EUR)
		hasPricing = true
	}

	if card.Prices.EURFoil != "" {
		_, _ = fmt.Fprintf(&output, "**EUR (Foil):** €%s\n", card.Prices.EURFoil)
		hasPricing = true
	}

	if card.Prices.Tix != "" {
		_, _ = fmt.Fprintf(&output, "**MTGO Tix:** %s\n", card.Prices.Tix)
		hasPricing = true
	}

	if !hasPricing {
		output.WriteString("No pricing data available for this card.\n")
	} else {
		_, _ = fmt.Fprintf(&output, "\n*Exchange rate: 1 USD = %.4f BRL*\n", usdToBRL)
		output.WriteString(
			"*Note: BRL prices are converted from USD and may not reflect Brazilian market conditions*\n",
		)
	}

	return mcp.NewToolResultText(output.String()), nil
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

func (s *Server) handleValidateDeck(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	if _, err := enumArg(request.GetArguments(), paramPartner, ""); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	given, err := validateFormatArg(request.GetArguments())
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	deck, err := s.readDeckArgsIn(ctx, request, func(linked *decklist.Deck) (formats.Format, error) {
		if given != (formats.Format{}) {
			return given, nil
		}
		if linked != nil {
			if own, findErr := formats.Find(linked.FormatName, validatable); findErr == nil {
				return own, nil
			}
		}
		return formats.Commander(), nil
	})
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", "validate_deck").Msg("Reading the deck failed")
		return mcp.NewToolResultError(err.Error()), nil
	}
	if !deck.format.HasCommander {
		return s.validateMainDeck(ctx, deck, given == (formats.Format{})), nil
	}

	commander, err := s.findCard(ctx, deck.commanders[0])
	if err != nil {
		return mcp.NewToolResultError(nameErrorText("Commander card not found", err)), nil
	}

	report := &deckReport{}
	report.printf("# %s Deck Validation\n\n", deck.format.Label)
	var identity []scryfall.Color
	commanders := []scryfall.Card{commander}
	if len(deck.commanders) == 1 {
		identity = report.singleCommander(commander, deck.format)
	} else {
		partner, partnerErr := s.findCard(ctx, deck.commanders[1])
		if partnerErr != nil {
			return mcp.NewToolResultError(nameErrorText("Second commander card not found", partnerErr)), nil
		}
		commanders = append(commanders, partner)
		identity = report.commanderPair(commander, partner, deck.format)
	}
	if deck.format.Name == formats.PauperCommander {
		s.uncommonCommanders(ctx, report, commanders...)
	}
	if deck.takeOutListed(commanders) {
		report.printf("ℹ️ Commanders listed in the decklist are counted separately.\n")
	}
	if len(commanders) == 1 {
		report.deckSize(len(deck.main))
	} else {
		report.pairDeckSize(len(deck.main))
	}

	cards, unknown, lookupErr := s.scryfallClient.Lookup(ctx, deck.main)
	// A commander that is still in the main deck is a second copy.
	names := slices.Clone(deck.main)
	for _, card := range commanders {
		names = append(names, card.Name)
	}
	report.singleton(names, cards)
	if lookupErr != nil {
		logging.Get().Warn().Err(lookupErr).Str("tool", "validate_deck").Msg("Card lookup failed")
		report.problem(fmt.Sprintf("\n⚠️ **Could not check color identity or card legality:** %v\n", lookupErr))
	} else {
		report.cardChecks(deck.main, cards, unknown, identity, deck.format)
	}

	report.verdict()
	if report.problems == 0 && deck.linked == nil {
		report.printf("\n%s\n", showDeckHint())
	}
	return mcp.NewToolResultText(deck.describe(report.String())), nil
}

// validateMainDeck checks a deck of a format without a commander, by the rules for constructed decks in
// Comprehensive Rules 100.2a and 100.4a and Magic Tournament Rules 6.1 and 6.2: at least 60 cards, a
// sideboard of at most 15, at most four copies of a card in both together, one of a restricted card,
// and every card legal in the format. ownFormat tells that the format was not given but taken from
// the linked deck.
func (s *Server) validateMainDeck(ctx context.Context, deck *deckArgs, ownFormat bool) *mcp.CallToolResult {
	format := deck.format
	report := &deckReport{}
	report.printf("# %s Deck Validation\n\n", format.Label)
	switch {
	case deck.linked == nil:
		report.printf("**Format:** %s\n", format.Label)
	case ownFormat:
		report.printf("**Format:** %s, the linked deck's format\n", format.Label)
	default:
		report.printf("**Format:** %s, as given\n", format.Label)
	}

	report.printf("**Main Deck:** %d cards ", len(deck.main))
	if len(deck.main) >= minMainDeckSize {
		report.out.WriteString("✅\n")
	} else {
		report.problem(fmt.Sprintf("❌ (should be at least %d)\n", minMainDeckSize))
	}
	report.printf("**Sideboard:** %d cards ", len(deck.sideboard))
	if len(deck.sideboard) <= maxSideboardSize {
		report.out.WriteString("✅\n")
	} else {
		report.problem(fmt.Sprintf("❌ (should be at most %d)\n", maxSideboardSize))
	}

	// The copy limit counts the deck and the sideboard together (rule 100.4a).
	names := slices.Concat(deck.main, deck.sideboard)
	cards, unknown, lookupErr := s.scryfallClient.Lookup(ctx, names)
	limit := func(card scryfall.Card) int {
		if legalitiesByFormat(card.Legalities)[format.Name] == scryfall.LegalityRestricted {
			return 1
		}
		return cardrules.AllowedCopies(card, maxCopies)
	}
	var tooMany []string
	for _, excess := range excessCopies(names, cards, limit, maxCopies) {
		tooMany = append(tooMany, fmt.Sprintf("%s (x%d, at most %d)", excess.name, excess.count, excess.limit))
	}
	report.list("Copy Limit", fmt.Sprintf("No card has more than %d copies, or one if restricted", maxCopies), tooMany)

	if lookupErr != nil {
		logging.Get().Warn().Err(lookupErr).Str("tool", "validate_deck").Msg("Card lookup failed")
		report.problem(fmt.Sprintf("\n⚠️ **Could not check card legality:** %v\n", lookupErr))
	} else {
		report.list("Banned List", "No banned or illegal cards", illegalCards(names, cards, format))
		report.list("Card Names", "Every card was found on Scryfall", unknown)
	}
	report.verdict()
	return mcp.NewToolResultText(deck.describe(report.String()))
}

// validateFormatArg reads validate_deck's format argument. It returns the zero Format when the argument
// is absent, so that a linked deck can be checked by its own format.
func validateFormatArg(args map[string]any) (formats.Format, error) {
	if _, given := args[paramFormat]; !given {
		return formats.Format{}, nil
	}
	format, err := formatArg(args, formats.OnScryfall)
	if err != nil {
		return formats.Format{}, err
	}
	if !validatable(format) {
		return formats.Format{}, fmt.Errorf("%w %s %s: validate_deck cannot check %s decks yet, whose rules differ "+
			"from Commander and from the formats with 60-card decks (accepted: %s)",
			errInvalid, paramFormat, format.Name, format.Label, formats.Names(validatable))
	}
	return format, nil
}

// validatable reports whether validate_deck knows the deck rules of format: those of Commander and
// Pauper Commander, or those of constructed decks of at least 60 cards.
func validatable(format formats.Format) bool {
	return format.Name == defaultFormat || format.Name == formats.PauperCommander || formats.HasSixtyCardDecks(format)
}

// deckReport accumulates validate_deck output and counts the problems it reports.
type deckReport struct {
	out      strings.Builder
	problems int
}

func (r *deckReport) String() string {
	return r.out.String()
}

func (r *deckReport) printf(format string, args ...any) {
	_, _ = fmt.Fprintf(&r.out, format, args...)
}

// problem writes text that describes a rule violation (or an unverifiable check).
func (r *deckReport) problem(text string) {
	r.problems++
	r.out.WriteString(text)
}

// list writes a heading and its sorted entries, counting a problem when there are entries.
func (r *deckReport) list(heading, okText string, entries []string) {
	if len(entries) == 0 {
		r.printf("\n**%s:** ✅ %s\n", heading, okText)
		return
	}
	slices.Sort(entries)
	r.problems++
	r.printf("\n**%s:** ❌\n", heading)
	for _, entry := range entries {
		r.printf("  - %s\n", entry)
	}
}

// singleCommander reports on a deck's only commander in format and returns its color identity.
func (r *deckReport) singleCommander(commander scryfall.Card, format formats.Format) []scryfall.Color {
	r.printf("**Commander:** %s\n", commander.Name)
	r.printf("**Color Identity:** %s\n\n", cardrules.FormatColorIdentity(commander.ColorIdentity))

	r.commanderLegality(commander, format)
	if eligible, requirement := cardrules.CommanderRule(format); !eligible(commander) {
		r.problem("❌ **ERROR:** This card cannot be a commander: " + requirement + "\n\n")
	}
	return commander.ColorIdentity
}

// commanderLegality reports a commander that is banned or not legal in format. Pauper Commander has
// its own rule: Scryfall's status covers only the other 99 cards there, and uncommonCommanders checks
// the commander.
func (r *deckReport) commanderLegality(card scryfall.Card, format formats.Format) {
	switch legalitiesByFormat(card.Legalities)[format.Name] {
	case scryfall.LegalityBanned:
		r.problem(fmt.Sprintf("❌ **ERROR:** Your commander %s is banned in %s format!\n\n", card.Name, format.Label))
	case scryfall.LegalityNotLegal:
		if format.Name != formats.PauperCommander {
			r.problem(fmt.Sprintf("❌ **ERROR:** Your commander %s is not legal in %s format!\n\n",
				card.Name, format.Label))
		}
	case scryfall.LegalityLegal, scryfall.LegalityRestricted:
	}
}

// deckSize checks the number of cards besides the commander.
func (r *deckReport) deckSize(total int) {
	r.printf("**Deck Size:** %d cards ", total)
	if total == deckValidationBasicCardCount {
		r.out.WriteString("✅\n")
	} else {
		r.problem("❌ (should be 99 cards plus commander)\n")
	}
}

// pairDeckSize is deckSize for a deck with two commanders (rule 702.124b).
func (r *deckReport) pairDeckSize(total int) {
	r.printf("**Deck Size:** %d cards ", total)
	if total == deckValidationCommanderCount-commanderPairSize {
		r.out.WriteString("✅\n")
	} else {
		r.problem("❌ (should be 98 cards plus two commanders)\n")
	}
}

// singleton flags cards present more often than allowed. With card data it honours the Basic
// supertype and cards whose text permits more copies; otherwise it falls back to basic names.
func (r *deckReport) singleton(names []string, cards map[string]scryfall.Card) {
	limit := func(card scryfall.Card) int { return cardrules.AllowedCopies(card, 1) }
	var duplicates []string
	for _, excess := range excessCopies(names, cards, limit, 1) {
		duplicates = append(duplicates, fmt.Sprintf("%s (x%d)", excess.name, excess.count))
	}
	r.list("Singleton Rule", "No duplicates", duplicates)
}

// excess is a card that a deck holds more copies of than allowed.
type excess struct {
	name         string
	count, limit int
}

// excessCopies counts the copies of each card in names and returns those over the limit that limitOf
// sets. A name without card data gets fallback as its limit, or no limit if it is a basic land's.
func excessCopies(
	names []string,
	cards map[string]scryfall.Card,
	limitOf func(scryfall.Card) int,
	fallback int,
) []excess {
	counts := make(map[string]int)
	display := make(map[string]string)
	limits := make(map[string]int)
	for _, name := range names {
		key := cardlookup.Key(name)
		limit := fallback
		if card, ok := cards[key]; ok {
			key, limit = cardlookup.Key(card.Name), limitOf(card)
			display[key] = card.Name
		} else if slices.Contains(cardrules.BasicLandNames(), key) {
			limit = cardrules.UnlimitedCopies
		}
		if _, ok := display[key]; !ok {
			display[key] = strings.TrimSpace(name)
		}
		counts[key]++
		limits[key] = limit
	}

	var over []excess
	for key, count := range counts {
		if limit := limits[key]; limit != cardrules.UnlimitedCopies && count > limit {
			over = append(over, excess{name: display[key], count: count, limit: limit})
		}
	}
	return over
}

// cardChecks reports unknown names, cards outside the commander's color identity, and cards
// that are banned or not legal in format.
func (r *deckReport) cardChecks(
	names []string,
	cards map[string]scryfall.Card,
	unknown []string,
	identity []scryfall.Color,
	format formats.Format,
) {
	var offColor []string
	checked := make(map[string]bool)
	for _, name := range names {
		card, ok := cards[cardlookup.Key(name)]
		if !ok || checked[card.Name] {
			continue
		}
		checked[card.Name] = true
		if !cardrules.ColorIdentityWithin(card, identity) {
			offColor = append(
				offColor,
				fmt.Sprintf("%s (%s)", card.Name, cardrules.FormatColorIdentity(card.ColorIdentity)),
			)
		}
	}

	r.list("Color Identity", "Every card is within the commander's color identity", offColor)
	r.list("Banned List", "No banned or illegal cards", illegalCards(names, cards, format))
	r.list("Card Names", "Every card was found on Scryfall", unknown)
}

// illegalCards lists the cards in names that are banned or not legal in format, once each. A
// restricted card is legal; its copies are counted apart.
func illegalCards(names []string, cards map[string]scryfall.Card, format formats.Format) []string {
	var illegal []string
	checked := make(map[string]bool)
	for _, name := range names {
		card, ok := cards[cardlookup.Key(name)]
		if !ok || checked[card.Name] {
			continue
		}
		checked[card.Name] = true
		switch legalitiesByFormat(card.Legalities)[format.Name] {
		case scryfall.LegalityBanned:
			illegal = append(illegal, card.Name+" (banned)")
		case scryfall.LegalityNotLegal:
			illegal = append(illegal, fmt.Sprintf("%s (not legal in %s)", card.Name, format.Label))
		case scryfall.LegalityLegal, scryfall.LegalityRestricted:
		}
	}
	return illegal
}

// verdict ends the report with a one-line summary.
func (r *deckReport) verdict() {
	if r.problems == 0 {
		r.out.WriteString("\n**Result:** ✅ The deck passes every check.\n")
		return
	}
	r.printf("\n**Result:** ❌ Found %d problem area(s); see above.\n", r.problems)
}

// parseDecklistString converts a decklist from JSON or text format to card names.
func parseDecklistString(decklistStr string) ([]string, error) {
	var cardNames []string

	if unmarshalErr := json.Unmarshal([]byte(decklistStr), &cardNames); unmarshalErr != nil {
		return parseTextDecklist(decklistStr)
	}

	return cardNames, nil
}

// parseTextDecklist parses a text-format decklist into card names.
// Supports grouped quantities (e.g., "9 Plains" produces 9 entries), up to maxDecklistCards in total.
func parseTextDecklist(decklistStr string) ([]string, error) {
	var cardNames []string
	lines := strings.SplitSeq(decklistStr, "\n")

	for line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		name, qty := parseCardLine(line)
		if qty > maxDecklistCards-len(cardNames) {
			return nil, errDecklistTooLong
		}
		for range qty {
			cardNames = append(cardNames, name)
		}
	}

	return cardNames, nil
}

// parseCardLine extracts card name and quantity from a line (e.g., "4 Lightning Bolt" -> ("Lightning Bolt", 4)).
func parseCardLine(line string) (string, int) {
	parts := strings.SplitN(line, " ", defaultSplitLimit)
	if len(parts) != defaultSplitLimit {
		return line, 1
	}

	var qty int
	if _, scanErr := fmt.Sscanf(parts[0], "%d", &qty); scanErr == nil && qty > 0 {
		return strings.TrimSpace(parts[1]), qty
	}

	return line, 1
}

const (
	exchangeRateURL = "https://api.frankfurter.app/latest?from=USD&to=BRL"
	// exchangeRateBackupURL serves the same ECB table in Frankfurter's response shape; it is
	// only asked when exchangeRateURL fails.
	exchangeRateBackupURL = "https://allratestoday.com/api/compat/frankfurter/latest?from=USD&to=BRL"
	// fallbackUSDToBRL is used when the live rate cannot be fetched; the output says so.
	fallbackUSDToBRL = 5.40
)

// httpGetter performs an HTTP GET; httpx.Get satisfies it in production, and a stub satisfies it in tests.
type httpGetter func(ctx context.Context, rawURL string) (*http.Response, error)

// getUSDToBRLRate fetches the current USD to BRL exchange rate.
func getUSDToBRLRate(ctx context.Context) (float64, error) {
	return getFirstExchangeRate(ctx, []string{exchangeRateURL, exchangeRateBackupURL}, httpx.Get)
}

// getFirstExchangeRate returns the first usable rate from urls, tried in order, so one feed
// being down does not send the caller to the hardcoded fallback rate.
func getFirstExchangeRate(ctx context.Context, urls []string, get httpGetter) (float64, error) {
	var errs []error
	for _, rawURL := range urls {
		rate, err := getExchangeRate(ctx, rawURL, get)
		if err == nil && rate > 0 {
			return rate, nil
		}
		if err == nil {
			err = errNoBRLRate
		}
		errs = append(errs, err)
	}
	return 0, errors.Join(errs...)
}

// getExchangeRate fetches and decodes the USD to BRL rate from the given URL using the provided getter.
func getExchangeRate(ctx context.Context, rawURL string, get httpGetter) (float64, error) {
	resp, err := get(ctx, rawURL)
	if err != nil {
		return 0, err
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return 0, &httpx.StatusError{Source: "exchange rate API", StatusCode: resp.StatusCode}
	}

	var result struct {
		Rates struct {
			BRL float64 `json:"BRL"`
		} `json:"rates"`
	}

	if decodeErr := json.UnmarshalRead(resp.Body, &result); decodeErr != nil {
		return 0, fmt.Errorf("decode exchange rate: %w", decodeErr)
	}

	return result.Rates.BRL, nil
}

// convertToBRL converts a USD price string to BRL using the given exchange rate. It reports
// false when the price is not a number, so the caller can omit the conversion rather than
// show a misleading R$ 0.00.
func convertToBRL(priceStr string, rate float64) (float64, bool) {
	price, err := strconv.ParseFloat(strings.TrimSpace(priceStr), 64)
	if err != nil {
		return 0, false
	}
	return price * rate, true
}

const (
	imageSizeSmall      = "small"
	imageSizeNormal     = "normal"
	imageSizeLarge      = "large"
	imageSizePNG        = "png"
	imageSizeArtCrop    = "art_crop"
	imageSizeBorderCrop = "border_crop"
)

// cardImage is the image address of a single card face.
type cardImage struct {
	faceName string
	url      string
}

// isValidImageSize reports whether size is a recognized Scryfall image_uris key.
func isValidImageSize(size string) bool {
	_, ok := imageURLForSize(scryfall.ImageURIs{}, size)

	return ok
}

// imageURLForSize returns the URL for the requested size and whether size is a
// recognized size. Scryfall drops the old small, large, art_crop and border_crop
// JPEGs after 2027-01-01, so each size maps to its WebP replacement and "normal"
// to the "jpeg" key, which is the same image.
func imageURLForSize(iu scryfall.ImageURIs, size string) (string, bool) {
	switch size {
	case imageSizeSmall:
		return iu.Thumb, true
	case imageSizeNormal:
		return iu.JPEG, true
	case imageSizeLarge:
		return iu.Display, true
	case imageSizePNG:
		return iu.PNG, true
	case imageSizeArtCrop:
		return iu.Art, true
	case imageSizeBorderCrop:
		return iu.Crop, true
	default:
		return "", false
	}
}

// cardImages returns the images for a card at the requested size.
// Single-faced cards yield one image; multi-faced cards (nil top-level ImageURIs)
// yield one per face. Faces without a URL at that size are skipped.
func cardImages(card scryfall.Card, size string) []cardImage {
	images, _ := cardImagesForFace(card, size, "")

	return images
}

// cardImagesForFace returns a card's images at the requested size,
// narrowed to the requested face ("" = all, "front"/"back" = that face). Face
// selection keys on the card's face order (front, then back) BEFORE filtering by
// image availability, so a face that lacks an image at this size never shifts the
// selection. Requesting a back face a card does not have is an error.
func cardImagesForFace(card scryfall.Card, size, face string) ([]cardImage, error) {
	if card.ImageURIs != nil {
		if face == faceBack {
			return nil, errNoBackFace
		}
		if url, ok := imageURLForSize(*card.ImageURIs, size); ok && url != "" {
			return []cardImage{{faceName: card.Name, url: url}}, nil
		}

		return nil, nil
	}

	faces := card.CardFaces
	switch face {
	case faceFront:
		if len(faces) > 0 {
			faces = faces[:1]
		}
	case faceBack:
		const backFaceIndex = 1
		if len(faces) <= backFaceIndex {
			return nil, errNoBackFace
		}
		faces = faces[backFaceIndex : backFaceIndex+1]
	}

	var images []cardImage
	for _, f := range faces {
		if url, ok := imageURLForSize(f.ImageURIs, size); ok && url != "" {
			images = append(images, cardImage{faceName: f.Name, url: url})
		}
	}

	return images, nil
}

// resolveCardForImage resolves the card to render. It first fetches the canonical
// English printing (also the fallback), then—if a non-English language is
// requested—looks up a localized printing that has an image, falling back to
// English when none exists. Returns the chosen card and the language actually used;
// the error is non-nil only when the English lookup itself fails.
func (s *Server) resolveCardForImage(
	ctx context.Context,
	q imageQuery,
) (scryfall.Card, scryfall.Lang, error) {
	// Prefer an explicit printing (set [+ collector number]); fall back to default.
	if q.set != "" && q.collectorNumber != "" {
		if card, ok := s.pinnedPrinting(ctx, q); ok {
			return card, card.Lang, nil
		}
	}
	if q.set != "" {
		if card, ok := s.setPrinting(ctx, q); ok {
			return card, card.Lang, nil
		}
	}

	englishCard, err := s.findCard(ctx, q.name)
	if err != nil {
		return scryfall.Card{}, "", err
	}

	if q.language == "" || q.language == string(scryfall.LangEnglish) {
		return englishCard, scryfall.LangEnglish, nil
	}

	if localized, ok := s.findLocalizedCard(ctx, englishCard.Name, q.language, q.size, ""); ok {
		return localized, scryfall.Lang(q.language), nil
	}

	return englishCard, scryfall.LangEnglish, nil
}

// pinnedPrinting fetches the exact printing for set + collector number (in the
// requested language when non-English), reporting false to trigger a fallback.
func (s *Server) pinnedPrinting(ctx context.Context, q imageQuery) (scryfall.Card, bool) {
	var (
		card scryfall.Card
		err  error
	)
	if q.language != "" && q.language != string(scryfall.LangEnglish) {
		card, err = s.scryfallClient.GetCardBySetCodeAndCollectorNumberInLang(
			ctx, q.set, q.collectorNumber, scryfall.Lang(q.language))
	} else {
		card, err = s.scryfallClient.GetCardBySetCodeAndCollectorNumber(ctx, q.set, q.collectorNumber)
	}
	if err != nil {
		logging.Get().Warn().Err(err).Str("tool", "get_card_image").
			Str(paramSet, q.set).Str(paramCollectorNumber, q.collectorNumber).
			Msg("Exact printing not found; falling back to default")
		return scryfall.Card{}, false
	}

	// A set+collector-number lookup is name-independent, so guard against pinning a
	// different card than the one requested (e.g. a wrong collector number).
	if !cardMatchesName(card, q.name) {
		logging.Get().Warn().Str("tool", "get_card_image").
			Str(paramName, q.name).Str("printing", card.Name).
			Msg("Pinned printing does not match the requested name; falling back to default")
		return scryfall.Card{}, false
	}

	return card, len(cardImages(card, q.size)) > 0
}

// cardMatchesName reports whether card is (loosely) the card the user named. The
// requested name may be fuzzy, so it matches when the printing's full name contains
// it (case-insensitive) — which also covers "front // back" double-faced names.
func cardMatchesName(card scryfall.Card, name string) bool {
	return strings.Contains(strings.ToLower(card.Name), strings.ToLower(strings.TrimSpace(name)))
}

// setPrinting fetches the named card's printing within a set, preferring the
// requested language, reporting false to trigger a fallback to the default printing.
func (s *Server) setPrinting(ctx context.Context, q imageQuery) (scryfall.Card, bool) {
	base, err := s.scryfallClient.GetCardByName(ctx, q.name, false, scryfall.GetCardByNameOptions{Set: q.set})
	if err != nil {
		logging.Get().Warn().Err(err).Str("tool", "get_card_image").
			Str(paramSet, q.set).Msg("Set printing not found; falling back to default")
		return scryfall.Card{}, false
	}

	if q.language != "" && q.language != string(scryfall.LangEnglish) {
		if localized, ok := s.findLocalizedCard(ctx, base.Name, q.language, q.size, q.set); ok {
			return localized, true
		}
	}

	return base, len(cardImages(base, q.size)) > 0
}

// findLocalizedCard searches for a printing of the named card in the requested
// language that has an image at the requested size.
func (s *Server) findLocalizedCard(
	ctx context.Context,
	canonicalName, language, size, set string,
) (scryfall.Card, bool) {
	query := fmt.Sprintf(`!"%s" lang:%s`, canonicalName, language)
	if set != "" {
		query += " set:" + set
	}

	result, err := s.scryfallClient.SearchCards(ctx, query, scryfall.SearchCardsOptions{
		IncludeMultilingual: true,
	})
	if err != nil {
		return scryfall.Card{}, false
	}

	for _, card := range result.Cards {
		if len(cardImages(card, size)) > 0 {
			return card, true
		}
	}

	return scryfall.Card{}, false
}
