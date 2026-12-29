package mtgserver

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/BlueMonday/go-scryfall"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/nathanmartins/mtg-mcp/v4/cardlookup"
	"github.com/nathanmartins/mtg-mcp/v4/cardrules"
	"github.com/nathanmartins/mtg-mcp/v4/decklist"
	"github.com/nathanmartins/mtg-mcp/v4/formats"
	"github.com/nathanmartins/mtg-mcp/v4/logging"
)

// Deck rules of the formats without a commander (Comprehensive Rules 100.2a, 100.4a).
const (
	minMainDeckSize  = 60
	maxSideboardSize = 15
	maxCopies        = 4
)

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
