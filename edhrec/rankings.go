package edhrec

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

const (
	// RankingSectionTop is the pages/top section: format-wide card rankings.
	RankingSectionTop = "top"
	// RankingSectionCommanders is the pages/commanders section: most played commanders.
	RankingSectionCommanders = "commanders"
	// TopPageMulticolor is EDHREC's top-cards page of all multicolour cards.
	TopPageMulticolor = "multicolor"
	monoPagePrefix    = "mono-"
)

// TopCardLists returns the format-wide rankings get_edhrec_top_cards accepts as "list"; each is the
// slug of pages/top/<slug>.json, as linked from edhrec.com/top.
func TopCardLists() []string {
	return []string{
		"salt", "game-changers", "week", "month", "year",
		"artifacts", "auras", "battles", "color-fixing-lands", "creatures", "enchantments", "equipment",
		"instants", "lands", "mana-artifacts", "planeswalkers", "sorceries", "utility-artifacts",
		"utility-lands",
	}
}

// CommanderPeriods returns the time windows get_edhrec_top_commanders accepts as "period"; each is
// the slug of pages/commanders/<slug>.json. EDHREC's "year" page covers the past two years.
func CommanderPeriods() []string {
	return []string{"week", "month", "year"}
}

// TopCardsPageName resolves a colour identity to its pages/top slug. It accepts what
// ComboPageName accepts plus "multicolor". Mono-colour top pages drop the "mono-" prefix the
// combo and commander pages use: /top/white.json exists, /top/mono-white.json is a 403.
func TopCardsPageName(color string) (string, error) {
	if strings.EqualFold(strings.TrimSpace(color), TopPageMulticolor) {
		return TopPageMulticolor, nil
	}

	name, err := ComboPageName(color)
	if err != nil {
		return "", err
	}

	return strings.TrimPrefix(name, monoPagePrefix), nil
}

// CommanderColorPageName resolves a colour identity to its pages/commanders slug, which is the
// combo page name (/commanders/mono-white.json; /commanders/white.json is a 403).
func CommanderColorPageName(color string) (string, error) {
	return ComboPageName(color)
}

// GetRankingPage fetches the first page of an EDHREC ranking, pages/<section>/<slug>.json. section
// is RankingSectionTop or RankingSectionCommanders; slug must already be resolved from fixed values
// (TopCardLists, CommanderPeriods, or a *PageName resolver), never taken from raw input.
func (c *Client) GetRankingPage(ctx context.Context, section, slug string) (*Response, error) {
	reqURL := fmt.Sprintf("%s/%s/%s.json", c.BaseURL, section, url.PathEscape(slug))

	var page Response
	if err := fetchEDHRECPage(ctx, reqURL, section+" ranking", &page); err != nil {
		return nil, err
	}

	return &page, nil
}

// FormatTopCards formats an EDHREC top-cards page (pages/top) for text display.
func FormatTopCards(page *Response, slug string, limit int) string {
	return formatRankingPage(page, slug, limit, "Top Cards", "cards")
}

// FormatTopCommanders formats an EDHREC top-commanders page (pages/commanders/<period or
// identity>) for text display. Commander pages carry no potential_decks, so deck counts are raw.
func FormatTopCommanders(page *Response, slug string, limit int) string {
	return formatRankingPage(page, slug, limit, "Top Commanders", "commanders")
}

// formatRankingPage renders a ranking page. slug is echoed so the caller sees which page was
// resolved; fallbackTitle replaces a missing header; noun names the entries in counts; limit caps
// each cardlist (limit <= 0 shows all entries of the page). A cardlist with an empty header gets no
// heading. Each entry's deck share is measured against its own potential_decks. Counts are worded as
// what the page lists, not as totals: EDHREC also cuts off some lists without linking a next page.
func formatRankingPage(page *Response, slug string, limit int, fallbackTitle, noun string) string {
	var output strings.Builder

	title := page.Header
	if title == "" {
		title = fallbackTitle
	}
	_, _ = fmt.Fprintf(&output, "# EDHREC %s (%s)\n\n", title, slug)

	for _, cardList := range page.Container.JSONDict.CardLists {
		listed := len(cardList.CardViews)
		if listed == 0 {
			continue
		}

		if cardList.Header != "" {
			_, _ = fmt.Fprintf(&output, "## %s (%d %s on this page)\n\n", cardList.Header, listed, noun)
		}

		count := listed
		if limit > 0 && count > limit {
			count = limit
		}

		for i := range count {
			card := cardList.CardViews[i]
			writeRecommendationCard(&output, i, card, card.PotentialDecks)
		}

		if listed > count {
			_, _ = fmt.Fprintf(&output, "*...and %d more %s on this page*\n\n", listed-count, noun)
		}

		if cardList.More != "" {
			_, _ = fmt.Fprintf(&output, "*This ranking is incomplete: EDHREC ranks further %s after these %d.*\n\n",
				noun, listed)
		}
	}

	return output.String()
}
