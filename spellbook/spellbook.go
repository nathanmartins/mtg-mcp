// Package spellbook is a client for Commander Spellbook's public combo database: searching
// combos by card, finding the combos of a deck and estimating its bracket, plus the Markdown
// rendering of the results.
package spellbook

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/nathanmartins/mtg-mcp/v4/formats"
	"github.com/nathanmartins/mtg-mcp/v4/httpx"
)

const (
	// DefaultBaseURL is the live Commander Spellbook API.
	DefaultBaseURL = "https://backend.commanderspellbook.com"
	// comboPageURL is the human-readable page of a combo; its ID follows.
	comboPageURL = "https://commanderspellbook.com/combo/"
	sourceName   = "Commander Spellbook API"

	// DefaultSearchLimit is the default number of combos one search returns.
	DefaultSearchLimit = 5
	// MaxSearchLimit caps that number: each combo is shown with its steps, which adds up.
	MaxSearchLimit = 20
	// MaxSearchCards bounds the card names one search combines.
	MaxSearchCards = 10

	// maxQueryIDs is how many IDs one search takes: 10 work, with 15 the API answers "Too many search
	// parameters".
	maxQueryIDs = 10
)

// Variant is one combo: a concrete set of cards and the result they produce. Only the fields
// the tools show are decoded; the API also sends six image URLs per card.
type Variant struct {
	ID                   string         `json:"id"`
	Uses                 []CardUse      `json:"uses"`
	Requires             []TemplateUse  `json:"requires"`
	Produces             []FeatureCount `json:"produces"`
	Identity             string         `json:"identity"`
	ManaNeeded           string         `json:"manaNeeded"`
	EasyPrerequisites    string         `json:"easyPrerequisites"`
	NotablePrerequisites string         `json:"notablePrerequisites"`
	Description          string         `json:"description"`
	// Popularity is the number of EDHREC decks running the combo, 0 when unknown.
	Popularity int `json:"popularity"`
	// Bracket is the lowest official bracket that allows the combo or leaves it to a judgement call. The
	// API does not say here which of the two. It is 0 if no bracket allows the combo.
	Bracket    int        `json:"bracket"`
	Legalities Legalities `json:"legalities"`
}

// Legalities tells in which formats a combo is legal.
type Legalities struct {
	Commander bool `json:"commander"`
	// PauperCommander allows one uncommon creature, as the commander; PauperCommanderMain tells whether all
	// cards may be among the other 99.
	PauperCommander     bool `json:"pauperCommander"`
	PauperCommanderMain bool `json:"pauperCommanderMain"`
}

// CardUse is a card a combo needs, with the zones it may start in and the state it must be in.
type CardUse struct {
	Card                 NamedRef `json:"card"`
	Quantity             int      `json:"quantity"`
	ZoneLocations        []string `json:"zoneLocations"`
	MustBeCommander      bool     `json:"mustBeCommander"`
	BattlefieldCardState string   `json:"battlefieldCardState"`
	ExileCardState       string   `json:"exileCardState"`
	LibraryCardState     string   `json:"libraryCardState"`
	GraveyardCardState   string   `json:"graveyardCardState"`
}

// TemplateUse is a slot any card of a kind can fill, such as "Creature with Persist".
type TemplateUse struct {
	Template NamedRef `json:"template"`
	Quantity int      `json:"quantity"`
}

// FeatureCount is one result of a combo.
type FeatureCount struct {
	Feature NamedRef `json:"feature"`
}

// NamedRef is a nested API object of which only the name matters here.
type NamedRef struct {
	Name string `json:"name"`
}

// SearchParams selects combos. Without Cards, every combo that passes the other filters matches.
// Colors holds WUBRG letters, or "C" for colorless; empty means any color identity.
type SearchParams struct {
	Cards  []string
	Colors string
	// Result holds words the results of a combo must contain, such as "infinite mana".
	Result string
	// MaxCards is the most cards a combo may need, open card slots included; 0 means any number.
	MaxCards int
	Limit    int
	// Offset is the number of matches to skip, to continue an earlier search.
	Offset int
	// Format is the format the combos must be legal in; the zero value means Commander.
	Format formats.Format
}

// SearchResult is one page of combos, most popular first, out of Total matches.
type SearchResult struct {
	Total  int
	Combos []Variant
	// PartialNames reports that no combo uses cards with exactly the given names, so Combos
	// holds combos whose card names merely contain them.
	PartialNames bool
	// UnmatchedCards lists the given names that match no card of any combo legal in the
	// format. It is only filled when the search found nothing.
	UnmatchedCards []string
}

// variantPage is one page of the /variants/ endpoint.
type variantPage struct {
	Count   int       `json:"count"`
	Results []Variant `json:"results"`
}

// Client fetches combos from a Commander Spellbook backend.
type Client struct {
	BaseURL string
}

// NewClient returns a client for the live Commander Spellbook API.
func NewClient() *Client {
	return &Client{BaseURL: DefaultBaseURL}
}

// SearchCombos finds the combos legal in the format that use every given card, if any. Names are
// matched exactly first, a double-faced card also by one of its faces; if that finds nothing, any
// card whose name contains the given text matches.
func (c *Client) SearchCombos(ctx context.Context, params SearchParams) (*SearchResult, error) {
	page, err := c.variants(ctx, searchQuery(params, exactCardTerm), params.Limit, params.Offset)
	if err != nil {
		return nil, err
	}
	if page.Count > 0 || len(params.Cards) == 0 {
		return &SearchResult{Total: page.Count, Combos: page.Results}, nil
	}

	page, err = c.variants(ctx, searchQuery(params, partialCardTerm), params.Limit, params.Offset)
	if err != nil {
		return nil, err
	}
	if page.Count > 0 {
		return &SearchResult{Total: page.Count, Combos: page.Results, PartialNames: true}, nil
	}

	result := &SearchResult{}
	for _, card := range params.Cards {
		single := SearchParams{Cards: []string{card}, Format: params.Format}
		page, err = c.variants(ctx, searchQuery(single, partialCardTerm), 1, 0)
		if err != nil {
			return nil, err
		}
		if page.Count == 0 {
			result.UnmatchedCards = append(result.UnmatchedCards, card)
		}
	}
	return result, nil
}

// CombosByID fetches combos by their IDs, in no particular order. IDs the API does not know are missing
// from the result.
func (c *Client) CombosByID(ctx context.Context, ids []string) ([]Variant, error) {
	combos := make([]Variant, 0, len(ids))
	for batch := range slices.Chunk(ids, maxQueryIDs) {
		page, err := c.variants(ctx, "sid:"+strings.Join(batch, " or sid:"), len(batch), 0)
		if err != nil {
			return nil, err
		}
		combos = append(combos, page.Results...)
	}
	return combos, nil
}

// variants fetches up to limit combos matching a Commander Spellbook search query, after skipping
// offset of them. The API's default order is by descending popularity.
func (c *Client) variants(ctx context.Context, query string, limit, offset int) (*variantPage, error) {
	values := url.Values{
		"q":     {query},
		"limit": {strconv.Itoa(limit)},
		"count": {"true"}, // otherwise the API leaves the total out
	}
	if offset > 0 {
		values.Set("offset", strconv.Itoa(offset))
	}
	var page variantPage
	err := httpx.GetJSON(ctx, httpx.APIClient(), c.BaseURL+"/variants/?"+values.Encode(), sourceName, &page)
	if err != nil {
		return nil, err
	}
	return &page, nil
}

// searchQuery renders params in Commander Spellbook's search syntax.
func searchQuery(params SearchParams, cardTerm func(name string) string) string {
	var terms []string
	for _, card := range params.Cards {
		terms = append(terms, cardTerm(card))
	}
	// One term per word: the phrase "infinite mana" would miss "Infinite green mana".
	for word := range strings.FieldsSeq(params.Result) {
		terms = append(terms, "result:"+quoteTerm(word))
	}
	if params.MaxCards > 0 {
		terms = append(terms, "cards<="+strconv.Itoa(params.MaxCards))
	}
	if params.Colors != "" {
		terms = append(terms, "ci<="+params.Colors)
	}
	return strings.Join(append(terms, "legal:"+params.Format.OrCommander().Spellbook), " ")
}

// exactCardTerm matches a full card name, or one face of a "Front // Back" name, because
// players name double-faced cards by a single face.
func exactCardTerm(name string) string {
	return fmt.Sprintf("(card=%s or card:%s or card:%s)",
		quoteTerm(name), quoteTerm(name+" // "), quoteTerm(" // "+name))
}

// partialCardTerm matches every card whose name contains name.
func partialCardTerm(name string) string {
	return "card:" + quoteTerm(name)
}

// quoteTerm quotes a search value. The query grammar only knows the escape \", so any other
// backslash would make the query invalid.
func quoteTerm(value string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(value, `\`, ""), `"`, `\"`) + `"`
}
