// Package edhrec is a client for EDHREC's undocumented JSON pages: commander recommendations,
// color-combination combos and set cards, plus the Markdown rendering of each.
package edhrec

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/nathanmartins/mtg-mcp/v4/httpx"
)

// errInvalidColors reports a combo color string that is neither WUBRG letters nor a page name.
var errInvalidColors = errors.New("invalid colors")

// Errors for commander pages that answer 200 without usable data.
var (
	errBadRedirect      = errors.New("unexpected EDHREC redirect")
	errTooManyRedirects = errors.New("too many EDHREC redirects")
	errNoCommanderData  = errors.New("EDHREC has no data for this commander")
)

const (
	// DefaultBaseURL is the live EDHREC JSON pages endpoint.
	DefaultBaseURL       = "https://json.edhrec.com/pages"
	percentageMultiplier = 100.0
	// PriceTierBudget selects EDHREC's budget recommendations.
	PriceTierBudget = "budget"
	// PriceTierExpensive selects EDHREC's expensive recommendations.
	PriceTierExpensive = "expensive"
	maxThemesListed    = 15
	// DefaultLimit is the default number of cards shown per recommendation list or combos page.
	DefaultLimit = 10
	// DefaultSetCardsLimit is the default number of cards shown per set-cards list.
	DefaultSetCardsLimit = 25
	// maxRedirects bounds how many redirects GetCommanderPage follows for one request.
	maxRedirects = 3
)

// Response represents the top-level response structure.
type Response struct {
	Header    string     `json:"header"`
	Container Container  `json:"container"`
	TagCounts []TagCount `json:"tag_counts"`
	// Redirect is the only field of a commander pair's page when the pair is named in the order
	// EDHREC does not use. It is the path of the real page, without the ".json" suffix.
	Redirect string `json:"redirect,omitempty"`
}

// TagCount is one theme EDHREC tracks for a commander, as listed on the commander page.
type TagCount struct {
	Slug  string `json:"slug"`
	Value string `json:"value"`
	Count int    `json:"count"`
}

// Container wraps the JSON dictionary.
type Container struct {
	JSONDict Data `json:"json_dict"`
}

// Data contains the main data structure.
type Data struct {
	Card      CardInfo   `json:"card"`
	CardLists []CardList `json:"cardlists"`
}

// CardInfo represents commander information.
type CardInfo struct {
	Name      string   `json:"name"`
	Sanitized string   `json:"sanitized"`
	ColorID   []string `json:"color_id"`
	NumDecks  int      `json:"num_decks"`
}

// CardList represents a category of cards.
type CardList struct {
	Header    string     `json:"header"`
	Tag       string     `json:"tag"`
	CardViews []CardView `json:"cardviews"`
	// More is the path of the list's next page, empty if EDHREC links none.
	More string `json:"more"`
}

// CardView represents a card with statistics.
type CardView struct {
	Name           string  `json:"name"`
	Sanitized      string  `json:"sanitized"`
	NumDecks       int     `json:"num_decks"`
	PotentialDecks int     `json:"potential_decks"`
	Synergy        float64 `json:"synergy"`
	Salt           float64 `json:"salt"`
}

// ComboResponse represents combo data.
type ComboResponse struct {
	Container ComboContainer `json:"container"`
}

// ComboContainer wraps combo data.
type ComboContainer struct {
	JSONDict ComboData `json:"json_dict"`
}

// ComboData contains combo information.
type ComboData struct {
	CardLists []ComboList `json:"cardlists"`
}

// ComboList represents a combo entry in the new format.
type ComboList struct {
	Header    string     `json:"header"`
	CardViews []CardView `json:"cardviews"`
	Combo     *Combo     `json:"combo,omitempty"`
}

// Combo represents a card combo.
type Combo struct {
	ComboID string   `json:"comboId"`
	Cards   []string `json:"cards"`
	Results []string `json:"results"`
}

// RecFilter narrows a commander recommendation request. An empty field means "no filter".
// EDHREC serves the theme segment before the price tier: commanders/<slug>/<theme>/<tier>.json.
// The reverse order answers 403.
type RecFilter struct {
	Theme     string
	PriceTier string
}

// segments renders the filter as URL path segments in EDHREC's required order.
func (f RecFilter) segments() string {
	var path strings.Builder
	if f.Theme != "" {
		path.WriteString("/")
		path.WriteString(url.PathEscape(f.Theme))
	}
	if f.PriceTier != "" {
		path.WriteString("/")
		path.WriteString(url.PathEscape(f.PriceTier))
	}

	return path.String()
}

// edhrecSlugInvalidChars and edhrecSlugHyphenRuns are compiled once rather than on every
// SanitizeCardName call.
var (
	edhrecSlugInvalidChars = regexp.MustCompile("[^a-z0-9-]+")
	edhrecSlugHyphenRuns   = regexp.MustCompile("-+")
)

// SanitizeCardName converts a card name to EDHREC URL format.
func SanitizeCardName(name string) string {
	// Lowercase
	sanitized := strings.ToLower(name)

	// Remove special characters and replace spaces with hyphens
	sanitized = edhrecSlugInvalidChars.ReplaceAllString(strings.ReplaceAll(sanitized, " ", "-"), "")

	// Remove duplicate hyphens
	sanitized = edhrecSlugHyphenRuns.ReplaceAllString(sanitized, "-")

	// Trim hyphens from start and end
	sanitized = strings.Trim(sanitized, "-")

	return sanitized
}

// fetchEDHRECPage GETs an EDHREC JSON page and decodes the body into target. EDHREC is an
// undocumented reverse-engineered API: unknown slugs answer 403 with an XML body, so any
// non-200 status is reported as an error without attempting to decode.
func fetchEDHRECPage(ctx context.Context, reqURL, pageKind string, target any) error {
	return httpx.GetJSON(ctx, httpx.APIClient(), reqURL, "EDHREC "+pageKind, target)
}

// Client talks to EDHREC's JSON pages. The zero value has no base URL and makes no live
// requests; NewClient returns a client for the production site.
type Client struct {
	// BaseURL is the JSON pages root (DefaultBaseURL in production).
	BaseURL string
}

// NewClient returns a client for the production EDHREC JSON pages.
func NewClient() *Client {
	return &Client{BaseURL: DefaultBaseURL}
}

// commanderRedirect matches the redirect targets GetCommanderPage follows: a commander slug with
// up to two filter segments. Anything else, such as a full URL or "..", could leave the
// commander pages.
var commanderRedirect = regexp.MustCompile("^/commanders/[a-z0-9-]+(/[a-z0-9-]+){0,2}$")

// GetCommanderPage fetches a commander page, optionally narrowed by filter. A commander pair is
// both names separated by a space, in either order: EDHREC files each pair under one order and
// answers the other with HTTP 200 and a redirect in the JSON body, which keeps the filter segments.
func (c *Client) GetCommanderPage(ctx context.Context, commanderName string, filter RecFilter) (*Response, error) {
	sanitized := SanitizeCardName(commanderName)
	path := "/commanders/" + url.PathEscape(sanitized) + filter.segments()

	for range maxRedirects + 1 {
		var page Response
		if err := fetchEDHRECPage(ctx, c.BaseURL+path+".json", "commander page", &page); err != nil {
			return nil, err
		}

		if page.Redirect == "" {
			data := page.Container.JSONDict
			if data.Card.Name == "" && len(data.CardLists) == 0 {
				return nil, fmt.Errorf("%w: %q", errNoCommanderData, commanderName)
			}
			return &page, nil
		}

		if !commanderRedirect.MatchString(page.Redirect) {
			return nil, fmt.Errorf("%w: %q", errBadRedirect, page.Redirect)
		}
		path = page.Redirect
	}

	return nil, fmt.Errorf("%w for %q", errTooManyRedirects, commanderName)
}

// wubrgOrder is the canonical color order combo page keys are written in.
const wubrgOrder = "wubrg"

// comboPageNames maps a color identity, as letters in WUBRG order, to the name EDHREC files
// its combo page under. EDHREC has no letter-coded combo pages: /combos/wu.json is a 403.
func comboPageNames() map[string]string {
	return map[string]string{
		"": "colorless", "w": "mono-white", "u": "mono-blue", "b": "mono-black", "r": "mono-red", "g": "mono-green",
		"wu": "azorius", "ub": "dimir", "br": "rakdos", "rg": "gruul", "wg": "selesnya",
		"wb": "orzhov", "ur": "izzet", "bg": "golgari", "wr": "boros", "ug": "simic",
		"wub": "esper", "ubr": "grixis", "brg": "jund", "wrg": "naya", "wug": "bant",
		"wbg": "abzan", "wur": "jeskai", "ubg": "sultai", "wbr": "mardu", "urg": "temur",
		"wubr": "yore-tiller", "ubrg": "glint-eye", "wbrg": "dune-brood", "wurg": "ink-treader", "wubg": "witch-maw",
		"wubrg": "five-color",
	}
}

// ComboPageName resolves colors to EDHREC's combo page name. It accepts WUBRG letters in any
// order and case ("UW", "c" for colorless) or a page name EDHREC already uses ("azorius").
func ComboPageName(colors string) (string, error) {
	colors = strings.ToLower(strings.TrimSpace(colors))
	names := comboPageNames()
	for _, name := range names {
		if colors == name {
			return name, nil
		}
	}

	if colors == "c" {
		return names[""], nil
	}
	var key strings.Builder
	for _, color := range wubrgOrder {
		if strings.ContainsRune(colors, color) {
			key.WriteRune(color)
		}
	}
	if colors == "" || strings.Trim(colors, wubrgOrder) != "" {
		return "", fmt.Errorf("%w %q: use WUBRG letters (e.g. 'wu') or an EDHREC name (e.g. 'azorius')",
			errInvalidColors, colors)
	}
	return names[key.String()], nil
}

// GetCombosForColors fetches the popular combos for a color combination (see ComboPageName).
func (c *Client) GetCombosForColors(ctx context.Context, colors string) (*ComboData, error) {
	pageName, err := ComboPageName(colors)
	if err != nil {
		return nil, err
	}
	reqURL := fmt.Sprintf("%s/combos/%s.json", c.BaseURL, url.PathEscape(pageName))

	var comboResp ComboResponse
	if err = fetchEDHRECPage(ctx, reqURL, "combos", &comboResp); err != nil {
		return nil, err
	}

	return &comboResp.Container.JSONDict, nil
}

// GetSetCards fetches the EDHREC page for a Magic set. EDHREC keys set pages by the lowercase
// short set code ("rna", "c21"); any other casing answers 403.
func (c *Client) GetSetCards(ctx context.Context, setCode string) (*Response, error) {
	code := strings.ToLower(strings.TrimSpace(setCode))
	reqURL := fmt.Sprintf("%s/sets/%s.json", c.BaseURL, url.PathEscape(code))

	var page Response
	if err := fetchEDHRECPage(ctx, reqURL, "set page", &page); err != nil {
		return nil, err
	}

	return &page, nil
}

// topThemes returns the highest-count themes, capped at maxThemesListed, plus the number
// omitted. tag_counts arrives sorted by count descending.
func topThemes(tags []TagCount) ([]TagCount, int) {
	count := min(len(tags), maxThemesListed)

	return tags[:count], len(tags) - count
}

// CommanderThemeHint returns a caller-facing message naming the themes EDHREC lists for a
// commander. It returns "" when the unfiltered page is unreachable, lists no themes, or already
// contains the requested slug — in those cases the failure is not the theme and the caller must
// surface the underlying EDHREC error instead.
func (c *Client) CommanderThemeHint(ctx context.Context, commanderName, theme string) string {
	page, err := c.GetCommanderPage(ctx, commanderName, RecFilter{})
	if err != nil || len(page.TagCounts) == 0 {
		return ""
	}

	suggestion := ""

	for _, tag := range page.TagCounts {
		if strings.EqualFold(tag.Slug, theme) {
			return ""
		}

		if suggestion == "" && strings.EqualFold(tag.Value, theme) {
			suggestion = fmt.Sprintf("Did you mean %q? ", tag.Slug)
		}
	}

	shown, omitted := topThemes(page.TagCounts)

	entries := make([]string, len(shown))
	for i, tag := range shown {
		entries[i] = fmt.Sprintf("%s (%d decks)", tag.Slug, tag.Count)
	}

	joined := strings.Join(entries, ", ")
	if omitted > 0 {
		joined += fmt.Sprintf(", and %d more", omitted)
	}

	return suggestion + fmt.Sprintf(
		"theme %q is not available for %s. Available themes include: %s. %d themes total.",
		theme, commanderName, joined, len(page.TagCounts),
	)
}

// writeCardDeckStats writes one card's deck line. denominator is the deck universe the card
// competes in: the commander's own deck count on recommendation pages, or the card's
// potential_decks on set pages. A non-positive denominator prints the raw count only.
func writeCardDeckStats(output *strings.Builder, numDecks, denominator int) {
	if denominator <= 0 {
		_, _ = fmt.Fprintf(output, "   - Decks: %d\n", numDecks)

		return
	}

	percentage := float64(numDecks) / float64(denominator) * percentageMultiplier
	_, _ = fmt.Fprintf(output, "   - Decks: %d of %d (%.1f%%)\n", numDecks, denominator, percentage)
}

// writeRecommendationCard writes one recommendation card's body, including its deck stats and
// the optional synergy/salt lines.
func writeRecommendationCard(output *strings.Builder, index int, card CardView, denominator int) {
	_, _ = fmt.Fprintf(output, "%d. **%s**\n", index+1, card.Name)
	writeCardDeckStats(output, card.NumDecks, denominator)

	if card.Synergy != 0 {
		_, _ = fmt.Fprintf(output, "   - Synergy: %.2f\n", card.Synergy)
	}

	if card.Salt > 0 {
		_, _ = fmt.Fprintf(output, "   - Salt Score: %.2f/4.0\n", card.Salt)
	}

	output.WriteString("\n")
}

// FormatCommanderRecs formats EDHREC recommendations for text display. filter is used
// only to decide whether to advertise the commander's other themes.
func FormatCommanderRecs(page *Response, filter RecFilter, limit int) string {
	data := &page.Container.JSONDict

	var output strings.Builder

	title := page.Header
	if title == "" {
		title = data.Card.Name
	}

	_, _ = fmt.Fprintf(&output, "# EDHREC Recommendations for %s\n\n", title)
	_, _ = fmt.Fprintf(&output, "**Total Decks:** %d\n", data.Card.NumDecks)

	if len(data.Card.ColorID) > 0 {
		_, _ = fmt.Fprintf(&output, "**Color Identity:** %s\n\n", strings.Join(data.Card.ColorID, ", "))
	}

	if filter.Theme == "" && filter.PriceTier == "" && len(page.TagCounts) > 0 {
		shown, omitted := topThemes(page.TagCounts)

		output.WriteString("\n## Available Themes\n\n")
		for _, tag := range shown {
			_, _ = fmt.Fprintf(&output, "- %s (%d decks)\n", tag.Slug, tag.Count)
		}

		if omitted > 0 {
			_, _ = fmt.Fprintf(&output, "\n*...and %d more themes*\n", omitted)
		}
	}

	// Show each card list category
	for _, cardList := range data.CardLists {
		if len(cardList.CardViews) == 0 {
			continue
		}

		_, _ = fmt.Fprintf(&output, "\n## %s\n\n", cardList.Header)

		// Limit number of cards shown per category
		count := len(cardList.CardViews)
		if limit > 0 && count > limit {
			count = limit
		}

		for i := range count {
			writeRecommendationCard(&output, i, cardList.CardViews[i], data.Card.NumDecks)
		}

		if len(cardList.CardViews) > count {
			_, _ = fmt.Fprintf(&output, "*...and %d more cards*\n", len(cardList.CardViews)-count)
		}
	}

	return output.String()
}

// FormatCombos formats combo data for text display.
func FormatCombos(data *ComboData, limit int) string {
	var output strings.Builder

	output.WriteString("# Popular Combos\n\n")
	_, _ = fmt.Fprintf(&output, "**Total Combos:** %d\n\n", len(data.CardLists))

	count := len(data.CardLists)
	if limit > 0 && count > limit {
		count = limit
	}

	for i := range count {
		comboList := data.CardLists[i]

		_, _ = fmt.Fprintf(&output, "%d. **%s**\n", i+1, comboList.Header)

		if len(comboList.CardViews) > 0 {
			cardNames := make([]string, len(comboList.CardViews))
			for j, card := range comboList.CardViews {
				cardNames[j] = card.Name
			}
			_, _ = fmt.Fprintf(&output, "   **Cards:** %s\n", strings.Join(cardNames, " + "))
		}

		if comboList.Combo != nil && len(comboList.Combo.Results) > 0 {
			_, _ = fmt.Fprintf(&output, "   **Results:** %s\n", strings.Join(comboList.Combo.Results, ", "))
		}

		output.WriteString("\n")
	}

	if len(data.CardLists) > count {
		_, _ = fmt.Fprintf(&output, "*...and %d more combos*\n", len(data.CardLists)-count)
	}

	return output.String()
}

// FormatSetCards formats an EDHREC set page for text display. setCode is echoed so the
// caller can see which code was resolved. limit caps each cardlist; limit <= 0 shows everything.
func FormatSetCards(page *Response, setCode string, limit int) string {
	var output strings.Builder

	title := page.Header
	if title == "" {
		_, _ = fmt.Fprintf(&output, "# EDHREC Set Overview: %s\n\n", setCode)
	} else {
		_, _ = fmt.Fprintf(&output, "# EDHREC Set Overview: %s (%s)\n\n", title, setCode)
	}

	for _, cardList := range page.Container.JSONDict.CardLists {
		if len(cardList.CardViews) == 0 {
			continue
		}

		_, _ = fmt.Fprintf(&output, "## %s (%d cards)\n\n", cardList.Header, len(cardList.CardViews))

		count := len(cardList.CardViews)
		if limit > 0 && count > limit {
			count = limit
		}

		for i := range count {
			card := cardList.CardViews[i]
			_, _ = fmt.Fprintf(&output, "%d. **%s**\n", i+1, card.Name)
			writeCardDeckStats(&output, card.NumDecks, card.PotentialDecks)
			output.WriteString("\n")
		}

		if len(cardList.CardViews) > count {
			_, _ = fmt.Fprintf(&output, "*...and %d more cards*\n\n", len(cardList.CardViews)-count)
		}
	}

	return output.String()
}
