package spellbook

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/nathanmartins/mtg-mcp/internal/httpx"
)

const (
	// DefaultDeckLimit is the default number of combos shown per group of a deck's combos.
	DefaultDeckLimit = 10
	// MaxDeckLimit caps that number.
	MaxDeckLimit = 50

	// maxDeckCards is how many entries the API accepts in a deck's main list.
	maxDeckCards = 600
	// findPageSize keeps one response around 2 MB; combo-heavy decks match thousands of combos.
	findPageSize = 500
	// maxFindPages bounds the requests for one deck. A deck beyond it is reported as incomplete.
	maxFindPages = 10
	colorless    = "C"
)

// ErrDeckTooLarge reports a decklist with more different cards than the API accepts.
var ErrDeckTooLarge = errors.New("decklist is too large")

// DeckCard is one decklist entry in the API's request shape.
type DeckCard struct {
	Card     string `json:"card"`
	Quantity int    `json:"quantity"`
}

// Deck is a decklist in the API's request shape.
type Deck struct {
	Commanders []DeckCard `json:"commanders"`
	Main       []DeckCard `json:"main"`
}

// NewDeck builds a deck from card names, where a repeated name means more copies. A commander
// that the main list repeats counts once, or it would look like two copies to the API.
func NewDeck(commanders, main []string) (Deck, error) {
	deck := Deck{Commanders: []DeckCard{}, Main: []DeckCard{}}
	seen := make(map[string]int)
	for _, name := range commanders {
		if key := foldName(name); key != "" && seen[key] == 0 {
			seen[key] = -1
			deck.Commanders = append(deck.Commanders, DeckCard{Card: strings.TrimSpace(name), Quantity: 1})
		}
	}
	for _, name := range main {
		key := foldName(name)
		switch position := seen[key]; {
		case key == "" || position < 0:
		case position > 0:
			deck.Main[position-1].Quantity++
		default:
			deck.Main = append(deck.Main, DeckCard{Card: strings.TrimSpace(name), Quantity: 1})
			seen[key] = len(deck.Main)
		}
	}
	if len(deck.Main) > maxDeckCards {
		return Deck{}, fmt.Errorf("%w: %d different cards, the maximum is %d",
			ErrDeckTooLarge, len(deck.Main), maxDeckCards)
	}
	return deck, nil
}

// foldName normalizes a card name the way the API matches it: ignoring case and accents, with
// ligatures spelled out.
func foldName(name string) string {
	return strings.NewReplacer(
		"à", "a", "á", "a", "â", "a", "ã", "a", "ä", "a", "å", "a", "æ", "ae",
		"ç", "c", "è", "e", "é", "e", "ê", "e", "ë", "e", "ì", "i", "í", "i", "î", "i", "ï", "i",
		"ñ", "n", "ò", "o", "ó", "o", "ô", "o", "õ", "o", "ö", "o", "ø", "o", "œ", "oe",
		"ù", "u", "ú", "u", "û", "u", "ü", "u", "ý", "y", "ÿ", "y", "’", "'",
	).Replace(strings.ToLower(strings.TrimSpace(name)))
}

// Estimate is the API's classification of a deck. Cards lists every card of the deck the API
// recognized, commanders included.
type Estimate struct {
	Cards []ClassifiedCard `json:"cards"`
}

// ClassifiedCard is a deck card the API recognized, under its full name.
type ClassifiedCard struct {
	Card     NamedRef `json:"card"`
	Quantity int      `json:"quantity"`
}

// EstimateBracket classifies a deck. The API silently drops names it does not know, so check
// Unrecognized before relying on the result.
func (c *Client) EstimateBracket(ctx context.Context, deck Deck) (*Estimate, error) {
	var estimate Estimate
	err := httpx.PostJSON(ctx, httpx.APIClient(), c.BaseURL+"/estimate-bracket", sourceName, deck, &estimate)
	if err != nil {
		return nil, err
	}
	return &estimate, nil
}

// Unrecognized returns the names in deck that the API dropped from the estimate.
func (e *Estimate) Unrecognized(deck Deck) []string {
	known := make(map[string]bool, len(e.Cards))
	for _, card := range e.Cards {
		known[foldName(card.Card.Name)] = true
	}
	var unknown []string
	for _, card := range slices.Concat(deck.Commanders, deck.Main) {
		if !known[foldName(card.Card)] {
			unknown = append(unknown, card.Card)
		}
	}
	return unknown
}

// DeckCombo is a combo and, unless the deck contains it fully, what the deck lacks for it.
type DeckCombo struct {
	Variant

	Missing string
}

// DeckCombos sorts the combos a deck contains, or is one card short of, into groups. Each
// group is ordered by descending popularity.
type DeckCombos struct {
	// Identity is the commanders' combined color identity.
	Identity string
	Included []DeckCombo
	// MissingOne lists the combos one card away within the commanders' color identity, and
	// MissingOneOffColor those that need colors the commanders lack. Both leave out combos that
	// are not legal in Commander, counted by IllegalSkipped.
	MissingOne         []DeckCombo
	MissingOneOffColor []DeckCombo
	IllegalSkipped     int
	// OtherCommander counts combos that only work with a different commander.
	OtherCommander int
	// Fetched of Total matching combos were read; fewer than Total makes every group incomplete.
	Fetched int
	Total   int
}

// findPage is one page of /find-my-combos. The page limit applies to all groups together.
type findPage struct {
	Count   int         `json:"count"`
	Next    string      `json:"next"`
	Results findResults `json:"results"`
}

type findResults struct {
	Identity               string    `json:"identity"`
	Included               []Variant `json:"included"`
	IncludedOther          []Variant `json:"includedByChangingCommanders"`
	AlmostIncluded         []Variant `json:"almostIncluded"`
	AlmostOffColor         []Variant `json:"almostIncludedByAddingColors"`
	AlmostOther            []Variant `json:"almostIncludedByChangingCommanders"`
	AlmostOffColorAndOther []Variant `json:"almostIncludedByAddingColorsAndChangingCommanders"`
}

func (r *findResults) size() int {
	return len(r.Included) + len(r.AlmostIncluded) + len(r.AlmostOffColor) + r.otherCommander()
}

func (r *findResults) otherCommander() int {
	return len(r.IncludedOther) + len(r.AlmostOther) + len(r.AlmostOffColorAndOther)
}

// FindDeckCombos finds the combos in deck and those one card short. owned is the deck as the
// API recognized it (Estimate.Cards), from which the missing card is worked out.
//
// The API groups by the colors of the whole decklist, so a single off-color card would make
// off-color combos look playable. The groups are therefore rebuilt from the commanders' own
// identity, which takes one extra request.
func (c *Client) FindDeckCombos(ctx context.Context, deck Deck, owned []ClassifiedCard) (*DeckCombos, error) {
	commandersOnly := Deck{Commanders: deck.Commanders, Main: []DeckCard{}}
	first, err := c.findPage(ctx, commandersOnly, 0, 1)
	if err != nil {
		return nil, err
	}

	have := make(map[string]int, len(owned))
	for _, card := range owned {
		have[card.Card.Name] += card.Quantity
	}

	combos := &DeckCombos{Identity: first.Results.Identity}
	for range maxFindPages {
		page, pageErr := c.findPage(ctx, deck, combos.Fetched, findPageSize)
		if pageErr != nil {
			return nil, pageErr
		}
		combos.Total = page.Count
		combos.Fetched += page.Results.size()
		combos.add(&page.Results, have)
		if page.Next == "" || page.Results.size() == 0 {
			break
		}
	}

	for _, group := range [][]DeckCombo{combos.Included, combos.MissingOne, combos.MissingOneOffColor} {
		slices.SortStableFunc(group, func(a, b DeckCombo) int { return cmp.Compare(b.Popularity, a.Popularity) })
	}
	return combos, nil
}

func (c *Client) findPage(ctx context.Context, deck Deck, offset, limit int) (*findPage, error) {
	values := url.Values{
		"limit":  {strconv.Itoa(limit)},
		"offset": {strconv.Itoa(offset)},
		"count":  {"true"},
	}
	var page findPage
	reqURL := c.BaseURL + "/find-my-combos?" + values.Encode()
	if err := httpx.PostJSON(ctx, httpx.APIClient(), reqURL, sourceName, deck, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

// add sorts one page of results into the groups.
func (d *DeckCombos) add(results *findResults, have map[string]int) {
	for _, combo := range results.Included {
		d.Included = append(d.Included, DeckCombo{Variant: combo})
	}
	for _, combo := range slices.Concat(results.AlmostIncluded, results.AlmostOffColor) {
		switch missing := (DeckCombo{Variant: combo, Missing: combo.missingFrom(have)}); {
		case !combo.Legalities.Commander:
			d.IllegalSkipped++
		case identityWithin(combo.Identity, d.Identity):
			d.MissingOne = append(d.MissingOne, missing)
		default:
			d.MissingOneOffColor = append(d.MissingOneOffColor, missing)
		}
	}
	d.OtherCommander += results.otherCommander()
}

// missingFrom names the one thing a deck lacks for the combo. When it has every named card,
// what is missing is a card of one of the required kinds; with several kinds the API does not
// say which one.
func (v *Variant) missingFrom(have map[string]int) string {
	for i := range v.Uses {
		use := &v.Uses[i]
		if owned := have[use.Card.Name]; owned < use.Quantity {
			return withQuantity(use.Card.Name, use.Quantity-owned)
		}
	}
	kinds := make([]string, len(v.Requires))
	for i, template := range v.Requires {
		kinds[i] = template.Template.Name
	}
	if len(kinds) == 0 {
		return "unknown"
	}
	return "any card of this kind: " + strings.Join(kinds, "; or: ")
}

// identityWithin reports whether a color identity fits inside allowed.
func identityWithin(identity, allowed string) bool {
	return strings.Trim(identity, allowed+colorless) == ""
}
