// Package deckanalysis analyzes a Magic: The Gathering deck and suggests upgrades. For a Commander deck
// it counts card roles against targets for the bracket, checks the mana base, finds combos one card
// away and suggests popular cards it lacks; for a Pauper Commander deck it does so without brackets and
// popular cards; for a deck of a format without a commander, such as
// Pauper or Modern, it checks the mana base for the real deck size. Both get the price and, with a
// budget, what to replace. The report is written for an assistant that serves the mtg-mcp tools, and
// names them where they help further.
package deckanalysis

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/nathanmartins/mtg-mcp/v4/cardlookup"
	"github.com/nathanmartins/mtg-mcp/v4/cardrules"
	"github.com/nathanmartins/mtg-mcp/v4/cardtags"
	"github.com/nathanmartins/mtg-mcp/v4/edhrec"
	"github.com/nathanmartins/mtg-mcp/v4/formats"
	"github.com/nathanmartins/mtg-mcp/v4/prices"
	"github.com/nathanmartins/mtg-mcp/v4/spellbook"
)

const (
	// DefaultTurn is the turn the land odds are given for when Options leaves it out: by turn 4 a
	// deck should be casting its main spells.
	DefaultTurn = 4
	// MaxTurn is the latest turn the odds can be given for.
	MaxTurn = 10
	// candidateLimit is how many popular cards missing from the deck are looked up for
	// suggestions: one batch of /cards/collection.
	candidateLimit = cardlookup.CollectionBatchSize
)

var errNoCommander = errors.New("a deck of a format with a commander needs one")

// Analyzer collects what an analysis needs from Scryfall, EDHREC and Commander Spellbook.
type Analyzer struct {
	Cards     *cardlookup.Client
	Tags      *cardtags.Cache
	Spellbook *spellbook.Client
	// CommanderPage fetches the EDHREC page of a commander, or of a commander and its partner, by
	// the names of their front faces. If it is nil, the analysis suggests no popular cards.
	CommanderPage func(ctx context.Context, commander, partner string) (*edhrec.Response, error)
}

// Deck is the deck to analyze.
type Deck struct {
	// Format is the format the deck is analyzed by; the zero value means Commander. Formats with a
	// commander other than Commander and Pauper Commander get the Commander advice.
	Format formats.Format
	// FormatSource says where the format came from, for the report of a deck without a commander.
	FormatSource FormatSource
	// Commanders holds one or two cards in a format with a commander, and none otherwise.
	Commanders []scryfall.Card
	// CommanderNames holds the commanders as the decklist or the caller names them. A popular card
	// that matches one of these names or a card of Main counts as in the deck already.
	CommanderNames []string
	// Main holds the other cards, one name per copy, without the commanders. Sideboard is analyzed
	// only for a deck without a commander, and priced but left out of the odds.
	Main      []string
	Sideboard []string
}

// FormatSource says where the format of a deck came from.
type FormatSource int

const (
	// FormatUnstated is a format the report names without saying where it came from.
	FormatUnstated FormatSource = iota
	// FormatOfLinkedDeck is the format a deck site lists for the deck.
	FormatOfLinkedDeck
	// FormatGiven is a format the caller chose for a deck from a deck site.
	FormatGiven
)

// Options tune an analysis. The zero value is valid.
type Options struct {
	// Turn is the turn for the mana screw and flood odds, from 1 to MaxTurn; 0 means DefaultTurn.
	Turn int
	// Bracket is the Commander bracket the tips aim at, from 1 to 5; 0 means the lowest bracket the
	// deck fits now, as Commander Spellbook estimates it. Pauper Commander has no brackets and ignores it.
	Bracket int
	// Market is the marketplace of the prices; the zero value shows both.
	Market prices.Market
	// Budget is what the whole deck may cost on Market, commanders and sideboard included; 0 means no
	// budget.
	Budget prices.Money
	// Protected names the cards that are never suggested as cuts or replacements.
	Protected []string
}

// deckCard is one distinct card of the main deck.
type deckCard struct {
	card   scryfall.Card
	copies int
	land   bool
	roles  []string
}

// popularCard is a card on the commander's EDHREC page.
type popularCard struct {
	name string
	// inclusion is the share of the commander's decks that play the card, from 0 to 1.
	inclusion float64
	// card is set for the cards that were looked up as candidates to add.
	card *scryfall.Card
}

// Analysis is what Analyze found out about a deck.
type Analysis struct {
	deck       Deck
	commanders []scryfall.Card
	// sideboard holds the sideboard of a deck without a commander.
	sideboard []deckCard
	identity  []scryfall.Color
	cards     []deckCard
	unknown   []string
	turn      int
	// target is the bracket the tips aim at; targetGiven tells whether the caller chose it.
	target      int
	targetGiven bool
	// market is the marketplace of the prices, or empty for both, and budget what the whole deck may
	// cost there, or 0 for no budget.
	market prices.Market
	budget prices.Money
	// protected holds the names of the cards the caller wants to keep.
	protected []string
	// The sources below may be missing; notes says why.
	tags     *cardtags.Tags
	estimate *spellbook.Estimate
	combos   *spellbook.DeckCombos
	// bracketDetails holds what the reasons of the estimate leave out.
	bracketDetails spellbook.DeckDetails
	popular        []popularCard
	edhrecSet      bool
	notes          []string
}

// bracketClash is the default target when the deck's bracket cannot be estimated or no bracket allows it.
const bracketClash = 3

// Analyze collects the cards of deck and what the analysis needs to know about them. A source other
// than Scryfall that does not answer leaves its part out, and the report says so; only a failed
// card lookup is an error.
func (az *Analyzer) Analyze(ctx context.Context, deck Deck, options Options) (*Analysis, error) {
	a := &Analysis{
		deck: deck, turn: cmp.Or(options.Turn, DefaultTurn), target: options.Bracket,
		targetGiven: options.Bracket > 0, market: options.Market, budget: options.Budget,
		protected: options.Protected,
	}
	if a.withoutCommander() {
		return a, az.analyzeMainDeck(ctx, a)
	}
	if len(deck.Commanders) == 0 {
		return nil, errNoCommander
	}
	a.commanders = deck.Commanders
	a.identity = cardrules.CombinedColorIdentity(a.commanders[0], a.commanders[len(a.commanders)-1])

	if az.CommanderPage != nil && !a.inPauperCommander() {
		az.loadPopularCards(ctx, a)
	}
	candidates := a.candidateNames()
	found, unknown, err := az.Cards.Lookup(ctx, slices.Concat(deck.Main, candidates))
	if err != nil {
		return nil, err
	}
	a.collect(found, unknown, candidates)

	if a.tags, err = az.Tags.Get(ctx); err != nil {
		a.notef("Card roles were not counted: the Scryfall tag data could not be loaded (%v).", err)
	}
	az.loadCombos(ctx, a)
	if !a.targetGiven && !a.inPauperCommander() {
		a.target = bracketClash
		if a.estimate != nil {
			a.target = cmp.Or(a.estimate.LowestBracket(), bracketClash)
		}
	}
	a.countRoles()
	return a, nil
}

// Report renders the analysis in Markdown: stats first, then up to 10 tips, the most important first.
func (a *Analysis) Report() string {
	if a.withoutCommander() {
		return a.formatMainDeck()
	}
	return a.format()
}

func (a *Analysis) notef(format string, args ...any) {
	a.notes = append(a.notes, fmt.Sprintf(format, args...))
}

// loadPopularCards reads the commander's EDHREC page. Without it, the tips lack suggestions.
func (az *Analyzer) loadPopularCards(ctx context.Context, a *Analysis) {
	partner := ""
	if len(a.commanders) > 1 {
		partner = cardlookup.FrontName(a.commanders[1].Name)
	}
	page, err := az.CommanderPage(ctx, cardlookup.FrontName(a.commanders[0].Name), partner)
	if err != nil {
		a.notef("No EDHREC data for this commander, so no popular cards are suggested (%v).", err)
		return
	}
	a.edhrecSet = true
	total := page.Container.JSONDict.Card.NumDecks
	best := map[string]int{}
	for _, list := range page.Container.JSONDict.CardLists {
		for _, view := range list.CardViews {
			decks := cmp.Or(view.PotentialDecks, total)
			if decks <= 0 || view.Name == "" {
				continue
			}
			inclusion := float64(view.NumDecks) / float64(decks)
			if index, seen := best[cardlookup.Key(cardlookup.FrontName(view.Name))]; seen {
				a.popular[index].inclusion = max(a.popular[index].inclusion, inclusion)
				continue
			}
			best[cardlookup.Key(cardlookup.FrontName(view.Name))] = len(a.popular)
			a.popular = append(a.popular, popularCard{name: view.Name, inclusion: inclusion})
		}
	}
	slices.SortStableFunc(a.popular, func(x, y popularCard) int { return cmp.Compare(y.inclusion, x.inclusion) })
}

// has reports whether the deck holds the card, as a commander or in the main deck.
func (a *Analysis) has(name string) bool {
	same := func(other string) bool { return cardlookup.SameName(other, name) }
	return slices.ContainsFunc(a.deck.CommanderNames, same) || slices.ContainsFunc(a.deck.Main, same)
}

// candidateNames returns the most played EDHREC cards that the deck lacks.
func (a *Analysis) candidateNames() []string {
	var names []string
	for _, card := range a.popular {
		if len(names) == candidateLimit {
			break
		}
		if !a.has(card.name) {
			names = append(names, card.name)
		}
	}
	return names
}

// collect sorts the looked-up cards into the main deck and the candidates.
func (a *Analysis) collect(found map[string]scryfall.Card, unknown, candidates []string) {
	a.cards = groupCards(a.deck.Main, found)
	for _, name := range unknown {
		if !slices.Contains(candidates, name) {
			a.unknown = append(a.unknown, name)
		}
	}
	for i := range a.popular {
		if card, ok := found[cardlookup.Key(a.popular[i].name)]; ok && !a.has(a.popular[i].name) {
			a.popular[i].card = &card
		}
	}
}

// groupCards counts the copies of each found card among names, in the order they first appear.
func groupCards(names []string, found map[string]scryfall.Card) []deckCard {
	var cards []deckCard
	position := map[string]int{}
	for _, name := range names {
		card, ok := found[cardlookup.Key(name)]
		if !ok {
			continue
		}
		if index, seen := position[card.ID]; seen {
			cards[index].copies++
			continue
		}
		position[card.ID] = len(cards)
		cards = append(cards, deckCard{
			card: card, copies: 1, land: strings.Contains(cardrules.FrontFace(card).TypeLine, "Land"),
		})
	}
	return cards
}

// loadCombos asks Commander Spellbook for the bracket estimate, unless the format has no brackets, and
// for the combos. It sends Scryfall's full names, which Spellbook knows double-faced cards by.
func (az *Analyzer) loadCombos(ctx context.Context, a *Analysis) {
	commanders := make([]string, len(a.commanders))
	for i, card := range a.commanders {
		commanders[i] = card.Name
	}
	var main []string
	for _, card := range a.cards {
		for range card.copies {
			main = append(main, card.card.Name)
		}
	}
	deck, err := spellbook.NewDeck(commanders, main)
	if err != nil {
		a.notef("No bracket estimate or combos: %v.", err)
		return
	}
	if !a.inPauperCommander() {
		if a.estimate, err = az.Spellbook.EstimateBracket(ctx, deck); err != nil {
			a.notef("No bracket estimate: Commander Spellbook gave no usable answer (%v).", err)
		}
		a.bracketDetails.GameChangers = a.gameChangers()
	}
	identity := "C"
	if len(a.identity) > 0 {
		identity = formatColorLetters(a.identity)
	}
	if a.combos, err = az.Spellbook.FindDeckCombosWithin(ctx, deck, identity); err != nil {
		a.notef("No combos: Commander Spellbook did not answer (%v).", err)
		return
	}
	for i := range a.combos.Included {
		a.bracketDetails.Combos = append(a.bracketDetails.Combos, a.combos.Included[i].Variant)
	}
	if a.inPauperCommander() {
		a.combos.MissingOne = slices.DeleteFunc(a.combos.MissingOne, func(combo spellbook.DeckCombo) bool {
			return !a.legalInPauperCommander(&combo)
		})
	}
}

// gameChangers lists the Game Changers of the deck, commanders included.
func (a *Analysis) gameChangers() []string {
	var names []string
	for _, card := range a.withCommanders() {
		if cardrules.IsGameChanger(card.card) {
			names = append(names, card.card.Name)
		}
	}
	return names
}

// formatColorLetters renders an identity as "WUB".
func formatColorLetters(identity []scryfall.Color) string {
	var letters strings.Builder
	for _, color := range identity {
		letters.WriteString(string(color))
	}
	return letters.String()
}
