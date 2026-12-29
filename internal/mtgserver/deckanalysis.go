package mtgserver

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/nathanmartins/mtg-mcp/v4/internal/cardlookup"
	"github.com/nathanmartins/mtg-mcp/v4/internal/cardrules"
	"github.com/nathanmartins/mtg-mcp/v4/internal/cardtags"
	"github.com/nathanmartins/mtg-mcp/v4/internal/edhrec"
	"github.com/nathanmartins/mtg-mcp/v4/internal/formats"
	"github.com/nathanmartins/mtg-mcp/v4/internal/logging"
	"github.com/nathanmartins/mtg-mcp/v4/internal/prices"
	"github.com/nathanmartins/mtg-mcp/v4/internal/spellbook"
)

const (
	toolAnalyzeDeck = "analyze_deck"
	paramTurn       = "turn"

	// defaultAnalysisTurn is the turn the land odds are given for: by turn 4 a deck should be
	// casting its main spells.
	defaultAnalysisTurn = 4
	maxAnalysisTurn     = 10
	// candidateLimit is how many popular cards missing from the deck are looked up for
	// suggestions: one batch of /cards/collection.
	candidateLimit = cardlookup.CollectionBatchSize
)

// registerDeckAnalysisTool registers analyze_deck.
func (s *Server) registerDeckAnalysisTool(mcpServer *server.MCPServer) {
	tool := mcp.NewTool(
		toolAnalyzeDeck,
		append(
			deckOptions(),
			mcp.WithDescription(
				"Analyze a deck (a decklist, or a Moxfield or Archidekt link) and suggest upgrades. Commander: card "+
					"roles (ramp, draw, removal, board wipes, counterspells, tutors, protection) against rough targets "+
					"for the bracket, land count, colored sources, the odds of casting each card on curve, mana "+
					"screw and flood, mana curve, combos one card away, popular EDHREC cards it lacks, cards to cut "+
					"and what keeps it out of the target bracket. Formats without a commander, such as Pauper or "+
					"Modern: the same mana base figures for the real deck size, curve and card role counts, with tips "+
					"on the mana base only. Both: the price, and with a budget what to replace if the deck is over "+
					"it. Returns stats and up to 10 tips. Use it after the deck passes validate_deck; show suggested "+
					"cards with show_cards.",
			),
			formatOption(analyzable,
				"Without it, a linked deck is analyzed by its own format if listed here, otherwise as a Commander "+
					"deck, and a pasted one as a Commander deck. Formats without a commander take no commander or "+
					"partner. Pauper Commander is not supported."),
			mcp.WithString(paramSideboard,
				mcp.Description(
					"Sideboard of a pasted deck in a format without a commander, in the form of decklist. "+
						"A linked deck brings its own. It is priced, but left out of the mana odds.",
				),
			),
			mcp.WithNumber(paramBracket,
				mcp.Description(fmt.Sprintf(
					"Target Commander bracket, %d-%d. Default: the lowest bracket the deck fits now, as "+
						"estimate_bracket finds it.", minBracket, maxBracket)),
			),
			mcp.WithNumber(paramTurn,
				mcp.Description(fmt.Sprintf(
					"Turn for the mana screw and flood odds (default: %d, max: %d)",
					defaultAnalysisTurn, maxAnalysisTurn)),
			),
			mcp.WithString(paramPriceMarket,
				mcp.Description(
					"Marketplace of the prices: cardmarket in euros, for users in Europe, or tcgplayer in US dollars. "+
						"Default: the server setting, or else both, each in its own currency.",
				),
				mcp.Enum(string(prices.Cardmarket), string(prices.TCGplayer)),
			),
			mcp.WithNumber(paramBudget,
				mcp.Description(
					"What the whole deck may cost, commanders and sideboard included, in the currency of price_market. "+
						"Needs price_market, unless the server sets one. Suggested cards then fit the money left together.",
				),
			),
			mcp.WithString(paramProtectedCards,
				mcp.Description(
					"Cards the user wants to keep, one name per line or a JSON array of names. They are never named as "+
						"cards to cut or to replace; if one breaks the target bracket, the tip says so and marks it.",
				),
			),
		)...,
	)
	mcpServer.AddTool(tool, s.handleAnalyzeDeck)
}

func (s *Server) handleAnalyzeDeck(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	analysis, err := s.analyzeDeck(ctx, request)
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", toolAnalyzeDeck).Msg("Analyzing the deck failed")
		return mcp.NewToolResultError(nameErrorText("Analyzing the deck failed", err)), nil
	}
	return mcp.NewToolResultText(analysis.deck.describe(analysis.format())), nil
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

// deckAnalysis holds what analyze_deck collected about a deck.
type deckAnalysis struct {
	deck       *deckArgs
	commanders []scryfall.Card
	// sideboard holds the sideboard of a deck without a commander, and ownFormat tells that its
	// format was taken from the linked deck.
	sideboard []deckCard
	ownFormat bool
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
	tags      *cardtags.Tags
	estimate  *spellbook.Estimate
	combos    *spellbook.DeckCombos
	popular   []popularCard
	edhrecSet bool
	notes     []string
}

func (s *Server) analyzeDeck(ctx context.Context, request mcp.CallToolRequest) (*deckAnalysis, error) {
	args := request.GetArguments()
	target, err := intArg(args, paramBracket, 0)
	if err != nil {
		return nil, err
	}
	if _, given := args[paramBracket]; given && (target < minBracket || target > maxBracket) {
		return nil, fmt.Errorf("%w %s %d (accepted: %d to %d)",
			errInvalid, paramBracket, target, minBracket, maxBracket)
	}
	turn, err := cappedIntArg(args, paramTurn, defaultAnalysisTurn, 1, maxAnalysisTurn)
	if err != nil {
		return nil, err
	}
	given, err := analyzeFormatArg(args)
	if err != nil {
		return nil, err
	}
	market, err := s.priceMarketArg(args)
	if err != nil {
		return nil, err
	}
	budget, err := budgetArg(args, market)
	if err != nil {
		return nil, err
	}
	protected, err := protectedArg(args)
	if err != nil {
		return nil, err
	}
	deck, err := s.readDeckArgsIn(ctx, request, analyzedFormat(given))
	if err != nil {
		return nil, err
	}
	if len(deck.main) == 0 {
		return nil, errEmptyDecklist
	}

	analysis := &deckAnalysis{
		deck: deck, turn: turn, target: target, targetGiven: target > 0, market: market, budget: budget,
		protected: protected,
	}
	if analysis.withoutCommander() {
		if analysis.targetGiven {
			return nil, fmt.Errorf("%w %s: brackets are for Commander decks, not %s", errInvalid, paramBracket,
				deck.format.Label)
		}
		analysis.ownFormat = given == (formats.Format{})
		return analysis, s.analyzeMainDeck(ctx, analysis)
	}
	for _, name := range deck.commanders {
		card, findErr := s.findCard(ctx, name)
		if findErr != nil {
			return nil, findErr
		}
		analysis.commanders = append(analysis.commanders, card)
	}
	deck.takeOutListed(analysis.commanders) // it is no card of the library
	analysis.identity = cardrules.CombinedColorIdentity(
		analysis.commanders[0],
		analysis.commanders[len(analysis.commanders)-1],
	)

	s.loadPopularCards(ctx, analysis)
	candidates := analysis.candidateNames()
	found, unknown, err := s.scryfallClient.Lookup(ctx, slices.Concat(deck.main, candidates))
	if err != nil {
		return nil, err
	}
	analysis.collect(found, unknown, candidates)

	if analysis.tags, err = s.cardTags.Get(ctx); err != nil {
		analysis.notef("Card roles were not counted: the Scryfall tag data could not be loaded (%v).", err)
	}
	s.loadCombos(ctx, analysis)
	if !analysis.targetGiven {
		analysis.target = bracketClash
		if analysis.estimate != nil {
			analysis.target = analysis.estimate.LowestBracket()
		}
	}
	analysis.countRoles()
	return analysis, nil
}

// bracketClash is the default target when the deck's bracket cannot be estimated.
const bracketClash = 3

func (a *deckAnalysis) notef(format string, args ...any) {
	a.notes = append(a.notes, fmt.Sprintf(format, args...))
}

// loadPopularCards reads the commander's EDHREC page. Without it, the tips lack suggestions.
func (s *Server) loadPopularCards(ctx context.Context, a *deckAnalysis) {
	partner := ""
	if len(a.commanders) > 1 {
		partner = cardlookup.FrontName(a.commanders[1].Name)
	}
	page, err := s.commanderPage(ctx, cardlookup.FrontName(a.commanders[0].Name), partner, edhrec.RecFilter{})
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
func (a *deckAnalysis) has(name string) bool {
	same := func(other string) bool { return sameCard(other, name) }
	return slices.ContainsFunc(a.deck.commanders, same) || slices.ContainsFunc(a.deck.main, same)
}

// candidateNames returns the most played EDHREC cards that the deck lacks.
func (a *deckAnalysis) candidateNames() []string {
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
func (a *deckAnalysis) collect(found map[string]scryfall.Card, unknown, candidates []string) {
	a.cards = groupCards(a.deck.main, found)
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

// loadCombos asks Commander Spellbook for the bracket estimate and the combos one card away. It
// sends Scryfall's full names, which Spellbook knows double-faced cards by.
func (s *Server) loadCombos(ctx context.Context, a *deckAnalysis) {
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
	if err == nil {
		a.estimate, err = s.spellbook.EstimateBracket(ctx, deck)
	}
	if err != nil {
		a.notef("No bracket estimate or combos: Commander Spellbook did not answer (%v).", err)
		return
	}
	identity := "C"
	if len(a.identity) > 0 {
		identity = formatColorLetters(a.identity)
	}
	if a.combos, err = s.spellbook.FindDeckCombosWithin(ctx, deck, a.estimate.Cards, identity); err != nil {
		a.notef("No combos one card away: Commander Spellbook did not answer (%v).", err)
	}
}

// formatColorLetters renders an identity as "WUB".
func formatColorLetters(identity []scryfall.Color) string {
	var letters strings.Builder
	for _, color := range identity {
		letters.WriteString(string(color))
	}
	return letters.String()
}
