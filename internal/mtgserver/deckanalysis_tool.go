package mtgserver

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/nathanmartins/mtg-mcp/v4/internal/brackets"
	"github.com/nathanmartins/mtg-mcp/v4/internal/deckanalysis"
	"github.com/nathanmartins/mtg-mcp/v4/internal/decklist"
	"github.com/nathanmartins/mtg-mcp/v4/internal/edhrec"
	"github.com/nathanmartins/mtg-mcp/v4/internal/formats"
	"github.com/nathanmartins/mtg-mcp/v4/internal/logging"
	"github.com/nathanmartins/mtg-mcp/v4/internal/prices"
)

const (
	toolAnalyzeDeck = "analyze_deck"
	paramTurn       = "turn"
)

const paramProtectedCards = "protected_cards"

// maxBudget is the highest budget accepted, in units of the currency. Anything above is a mistake.
const maxBudget = 1_000_000

var errUnsupportedDeckFormat = errors.New("analyze_deck cannot analyze this deck's format")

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
						"estimate_bracket finds it.", brackets.Min, brackets.Max)),
			),
			mcp.WithNumber(paramTurn,
				mcp.Description(fmt.Sprintf(
					"Turn for the mana screw and flood odds (default: %d, max: %d)",
					deckanalysis.DefaultTurn, deckanalysis.MaxTurn)),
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
	report, err := s.analyzeDeck(ctx, request)
	if err != nil {
		logging.Get().Error().Err(err).Str("tool", toolAnalyzeDeck).Msg("Analyzing the deck failed")
		return mcp.NewToolResultError(nameErrorText("Analyzing the deck failed", err)), nil
	}
	return mcp.NewToolResultText(report), nil
}

// analyzeDeck reads the arguments of analyze_deck, analyzes the deck and returns the report.
func (s *Server) analyzeDeck(ctx context.Context, request mcp.CallToolRequest) (string, error) {
	args := request.GetArguments()
	target, err := intArg(args, paramBracket, 0)
	if err != nil {
		return "", err
	}
	if _, given := args[paramBracket]; given && (target < brackets.Min || target > brackets.Max) {
		return "", fmt.Errorf("%w %s %d (accepted: %d to %d)",
			errInvalid, paramBracket, target, brackets.Min, brackets.Max)
	}
	turn, err := cappedIntArg(args, paramTurn, deckanalysis.DefaultTurn, 1, deckanalysis.MaxTurn)
	if err != nil {
		return "", err
	}
	given, err := analyzeFormatArg(args)
	if err != nil {
		return "", err
	}
	market, err := s.priceMarketArg(args)
	if err != nil {
		return "", err
	}
	budget, err := budgetArg(args, market)
	if err != nil {
		return "", err
	}
	protected, err := protectedArg(args)
	if err != nil {
		return "", err
	}
	deck, err := s.readDeckArgsIn(ctx, request, analyzedFormat(given))
	if err != nil {
		return "", err
	}
	if len(deck.main) == 0 {
		return "", errEmptyDecklist
	}

	input := deckanalysis.Deck{Format: deck.format, Sideboard: deck.sideboard}
	if !deck.format.OrCommander().HasCommander {
		if target > 0 {
			return "", fmt.Errorf("%w %s: brackets are for Commander decks, not %s", errInvalid, paramBracket,
				deck.format.Label)
		}
		switch {
		case deck.linked == nil:
		case given == (formats.Format{}):
			input.FormatSource = deckanalysis.FormatOfLinkedDeck
		default:
			input.FormatSource = deckanalysis.FormatGiven
		}
	}
	for _, name := range deck.commanders {
		card, findErr := s.findCard(ctx, name)
		if findErr != nil {
			return "", findErr
		}
		input.Commanders = append(input.Commanders, card)
	}
	deck.takeOutListed(input.Commanders) // it is no card of the library
	input.Main = deck.main

	analysis, err := s.deckAnalyzer().Analyze(ctx, input, deckanalysis.Options{
		Turn: turn, Bracket: target, Market: market, Budget: budget, Protected: protected,
	})
	if err != nil {
		return "", err
	}
	return deck.describe(analysis.Report()), nil
}

// deckAnalyzer returns an analyzer that uses the server's clients.
func (s *Server) deckAnalyzer() *deckanalysis.Analyzer {
	return &deckanalysis.Analyzer{
		Cards:     s.scryfallClient,
		Tags:      s.cardTags,
		Spellbook: s.spellbook,
		CommanderPage: func(ctx context.Context, commander, partner string) (*edhrec.Response, error) {
			return s.commanderPage(ctx, commander, partner, edhrec.RecFilter{})
		},
	}
}

// analyzable reports whether analyze_deck knows the format: Commander, and the formats of 60-card
// decks that validate_deck checks. The Commander advice rests on brackets, Game Changers and EDHREC
// data, which Pauper Commander and the other formats with a commander lack.
func analyzable(format formats.Format) bool {
	return format.Name == defaultFormat || validatable(format) && !format.HasCommander
}

// analyzeFormatArg reads analyze_deck's format argument. It returns the zero Format when the argument
// is absent, so that a linked deck can be analyzed by its own format.
func analyzeFormatArg(args map[string]any) (formats.Format, error) {
	if _, given := args[paramFormat]; !given {
		return formats.Format{}, nil
	}
	format, err := formatArg(args, formats.OnScryfall)
	if err != nil {
		return formats.Format{}, err
	}
	if !analyzable(format) {
		return formats.Format{}, fmt.Errorf("%w %s %s: %s (accepted: %s)",
			errInvalid, paramFormat, format.Name, notAnalyzableReason(format), formats.Names(analyzable))
	}
	return format, nil
}

// notAnalyzableReason says why analyze_deck refuses a format, and what checks the deck instead.
func notAnalyzableReason(format formats.Format) string {
	reason := fmt.Sprintf("analyze_deck cannot analyze %s decks yet: the Commander advice (brackets, Game "+
		"Changers, EDHREC suggestions, role targets) does not fit them, nor does the advice for 60-card decks",
		format.Label)
	if validatable(format) {
		reason += ". validate_deck checks them"
	}
	return reason
}

// analyzedFormat picks the format a deck is analyzed by: the given one, else the linked deck's own
// format if analyze_deck knows it, else Commander as before there was a format parameter. A linked
// Pauper Commander deck is refused rather than given Commander advice that does not fit it.
func analyzedFormat(given formats.Format) deckFormatChooser {
	return func(linked *decklist.Deck) (formats.Format, error) {
		if given != (formats.Format{}) {
			return given, nil
		}
		if linked == nil {
			return formats.Commander(), nil
		}
		own, known := knownFormat(linked.FormatName)
		switch {
		case !known:
		case analyzable(own):
			return own, nil
		case own.Name == formats.PauperCommander:
			return formats.Format{}, fmt.Errorf("%w: %q is a %s deck, and %s. Pass %s %s to analyze it by the "+
				"Commander advice all the same",
				errUnsupportedDeckFormat, strings.Join(strings.Fields(linked.Name), " "), own.Label,
				notAnalyzableReason(own), paramFormat, defaultFormat)
		}
		return formats.Commander(), nil
	}
}

// knownFormat returns the format with the canonical name, as decklist.Deck.FormatName gives it.
func knownFormat(name string) (formats.Format, bool) {
	for _, format := range formats.All() {
		if name != "" && format.Name == name {
			return format, true
		}
	}
	return formats.Format{}, false
}

// priceMarketArg reads the marketplace of a call. Without one, the server setting decides, and if that
// is not set either, the result is empty: the server does not know the user's region.
func (s *Server) priceMarketArg(args map[string]any) (prices.Market, error) {
	name, err := optionalStringArg(args, paramPriceMarket)
	if err != nil {
		return "", err
	}
	market, err := prices.ParseMarket(name)
	if err != nil {
		return "", fmt.Errorf("%w %s: %w", errInvalid, paramPriceMarket, err)
	}
	return cmp.Or(market, s.priceMarket), nil
}

// budgetArg reads the budget for the whole deck, or 0 if there is none. Its currency is that of the
// marketplace, so it needs one: an assumed currency could be the wrong one.
func budgetArg(args map[string]any, market prices.Market) (prices.Money, error) {
	raw, given := args[paramBudget]
	if !given || raw == nil {
		return 0, nil
	}
	amount, isNumber := raw.(float64)
	if !isNumber {
		return 0, fmt.Errorf("%w %s: expected a number, got %T", errInvalid, paramBudget, raw)
	}
	if amount > maxBudget || prices.NewMoney(amount) <= 0 {
		return 0, fmt.Errorf("%w %s %v (accepted: a positive amount up to %d)",
			errInvalid, paramBudget, amount, maxBudget)
	}
	if market == "" {
		return 0, fmt.Errorf("%w %s: its currency is open; pass %s as well, %s for euros or %s for US dollars",
			errInvalid, paramBudget, paramPriceMarket, prices.Cardmarket, prices.TCGplayer)
	}
	return prices.NewMoney(amount), nil
}

// protectedArg reads the names of the cards to keep, each once.
func protectedArg(args map[string]any) ([]string, error) {
	raw, err := optionalStringArg(args, paramProtectedCards)
	if err != nil {
		return nil, err
	}
	names, err := parseDecklistString(raw)
	if err != nil {
		return nil, fmt.Errorf("%w %s: %w", errInvalid, paramProtectedCards, err)
	}
	return distinctNames(names), nil
}
