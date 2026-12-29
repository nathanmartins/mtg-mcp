package mtgserver

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/BlueMonday/go-scryfall"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/nathanmartins/mtg-mcp/v4/archidekt"
	"github.com/nathanmartins/mtg-mcp/v4/cardlookup"
	"github.com/nathanmartins/mtg-mcp/v4/decklist"
	"github.com/nathanmartins/mtg-mcp/v4/formats"
	"github.com/nathanmartins/mtg-mcp/v4/httpx"
	"github.com/nathanmartins/mtg-mcp/v4/moxfield"
)

// Argument names of the tools that take a whole deck, besides commander and partner. Only
// validate_deck takes a sideboard, for formats without a commander.
const (
	paramDecklist  = "decklist"
	paramDeckURL   = "deck_url"
	paramSideboard = "sideboard"
)

// Names of the supported deck sites, as shown in the output.
const (
	siteMoxfield  = "Moxfield"
	siteArchidekt = "Archidekt"
)

// maxDecklistCards bounds the size of a pasted or linked deck, whose quantities can be any number.
const maxDecklistCards = 1000

var (
	errDeckURLAndDecklist = errors.New("pass either " + paramDeckURL + " or " + paramDecklist + ", not both")
	errMissingDeck        = errors.New("pass " + paramCommander + " and " + paramDecklist + ", or only " + paramDeckURL)
	errDeckNotPublic      = errors.New("deck not found (it may be private or deleted)")
	errDeckRefused        = errors.New("access refused (the deck may be private, or the site may be blocking requests)")
	errDeckRateLimited    = errors.New("too many requests, wait a minute and try again")
	errLinkedDeck         = errors.New("cannot check the linked deck")
	errDecklistTooLong    = fmt.Errorf("the decklist has more than %d cards", maxDecklistCards)
	errNoCommander        = errors.New("the format has no commander")
	errNoSideboard        = errors.New(
		"pass " + paramSideboard + " only for a pasted deck in a format without a commander")
	errSideboardHeading = errors.New("the decklist has a sideboard heading; pass those cards in " + paramSideboard)
)

// sideboardHeadingPattern matches the line that starts the sideboard in exported decklists, such as
// "Sideboard", "SIDEBOARD:" or "Sideboard (15)".
var sideboardHeadingPattern = regexp.MustCompile(`(?i)^sideboard\s*(:|\(\d+\))?$`)

// moxfieldIDPattern matches the public deck IDs in Moxfield links.
var moxfieldIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// deckOptions are the arguments of every tool that takes a whole deck; readDeckArgs reads them.
func deckOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithString(paramDeckURL,
			mcp.Description(
				"Link to a public deck on moxfield.com or archidekt.com (e.g., 'https://moxfield.com/decks/abc123' or "+
					"'https://archidekt.com/decks/12345'). Its commander(s) and main deck are used, so omit decklist, "+
					"commander and partner. Either deck_url, or commander and decklist, must be given.",
			),
		),
		mcp.WithString(paramCommander,
			mcp.Description(
				"Commander card name. Required with decklist. With deck_url, pass it only if the linked deck has no "+
					"commander marked.",
			),
		),
		mcp.WithString(paramPartner,
			mcp.Description(
				"Second commander card name, for decks with two commanders (Partner, Partner with, Friends forever, "+
					"Choose a Background, Doctor's companion); only together with commander. Omit it for a single commander.",
			),
		),
		mcp.WithString(paramDecklist,
			mcp.Description(
				"Decklist without the commander(s), as JSON array of card names or newline-separated card names "+
					"with quantities (e.g., '1 Sol Ring'). Required unless deck_url is given; never pass both.",
			),
		),
	}
}

// deckArgs is the deck a tool was asked to check.
type deckArgs struct {
	// commanders holds one or two names, and main the other cards with a repeated name per copy.
	// A deck in a format without a commander has none, and may have a sideboard.
	commanders []string
	main       []string
	sideboard  []string
	// format is the format the deck is checked by.
	format formats.Format
	// linked describes the deck behind deck_url; it is nil for a pasted decklist.
	linked *linkedDeck
}

// linkedDeck is a deck read from a deck site.
type linkedDeck struct {
	link deckLink
	deck decklist.Deck
	// separated is set when main is known not to contain the commanders: the site lists them apart,
	// or they were taken out of main. A pasted decklist may contain them by mistake.
	separated bool
}

// deckFormatChooser picks the format a deck is checked by, given the deck behind deck_url, or nil for
// a pasted deck. Its error refuses the deck.
type deckFormatChooser func(linked *decklist.Deck) (formats.Format, error)

// readDeckArgs resolves the arguments declared by deckOptions for a Commander deck, fetching the deck
// behind deck_url.
func (s *Server) readDeckArgs(ctx context.Context, request mcp.CallToolRequest) (*deckArgs, error) {
	return s.readDeckArgsIn(ctx, request, func(*decklist.Deck) (formats.Format, error) {
		return formats.Commander(), nil
	})
}

// readDeckArgsIn resolves the deck arguments for the format that choose picks.
func (s *Server) readDeckArgsIn(
	ctx context.Context,
	request mcp.CallToolRequest,
	choose deckFormatChooser,
) (*deckArgs, error) {
	args := request.GetArguments()
	partner, err := optionalStringArg(args, paramPartner)
	if err != nil {
		return nil, err
	}
	deckURL, err := optionalStringArg(args, paramDeckURL)
	if err != nil {
		return nil, err
	}
	sideboard, err := optionalStringArg(args, paramSideboard)
	if err != nil {
		return nil, err
	}
	if deckURL == "" {
		format, chooseErr := choose(nil)
		if chooseErr != nil {
			return nil, chooseErr
		}
		if !format.HasCommander {
			return pastedMainDeck(request, format, sideboard)
		}
		if sideboard != "" {
			return nil, errNoSideboard
		}
		deck, pastedErr := pastedDeck(request, partner)
		if pastedErr != nil {
			return nil, pastedErr
		}
		deck.format = format
		return deck, nil
	}

	commander, err := optionalStringArg(args, paramCommander)
	if err != nil {
		return nil, err
	}
	pasted, err := optionalStringArg(args, paramDecklist)
	if err != nil {
		return nil, err
	}
	if pasted != "" {
		return nil, errDeckURLAndDecklist
	}
	if sideboard != "" {
		return nil, errNoSideboard
	}
	link, err := parseDeckLink(deckURL)
	if err != nil {
		return nil, err
	}
	deck, err := s.fetchLinkedDeck(ctx, link)
	if err != nil {
		return nil, fmt.Errorf("could not read %s from %s: %w", link.url, link.site, err)
	}
	format, err := choose(&deck)
	if err != nil {
		return nil, err
	}
	if !format.HasCommander {
		return newLinkedMainDeckArgs(link, deck, format, commander, partner)
	}
	linked, err := newLinkedDeckArgs(link, deck, commander, partner)
	if err != nil {
		return nil, err
	}
	linked.format = format
	return linked, nil
}

// pastedDeck reads a deck given by commander, partner and decklist.
func pastedDeck(request mcp.CallToolRequest, partner string) (*deckArgs, error) {
	commander, err := request.RequireString(paramCommander)
	if err != nil {
		return nil, fmt.Errorf("%w (%w)", err, errMissingDeck)
	}
	pasted, err := request.RequireString(paramDecklist)
	if err != nil {
		return nil, fmt.Errorf("%w (%w)", err, errMissingDeck)
	}
	main, err := parseDecklistString(pasted)
	if err != nil {
		return nil, err
	}
	deck := &deckArgs{commanders: []string{commander}, main: main}
	if partner != "" {
		deck.commanders = append(deck.commanders, partner)
	}
	return deck, nil
}

// pastedMainDeck reads a deck of a format without a commander, given by decklist and sideboard.
func pastedMainDeck(request mcp.CallToolRequest, format formats.Format, sideboard string) (*deckArgs, error) {
	if err := refuseCommanders(request.GetArguments(), format); err != nil {
		return nil, err
	}
	pasted, err := request.RequireString(paramDecklist)
	if err != nil {
		return nil, fmt.Errorf("%w (a %s deck needs a %s)", err, format.Label, paramDecklist)
	}
	main, err := parseDecklistString(pasted)
	if err != nil {
		return nil, err
	}
	deck := &deckArgs{main: main, format: format}
	if slices.ContainsFunc(deck.main, sideboardHeadingPattern.MatchString) {
		return nil, errSideboardHeading
	}
	if sideboard != "" {
		if deck.sideboard, err = parseDecklistString(sideboard); err != nil {
			return nil, err
		}
	}
	return deck, nil
}

// refuseCommanders rejects commander and partner for a format that has no commander.
func refuseCommanders(args map[string]any, format formats.Format) error {
	for _, name := range []string{paramCommander, paramPartner} {
		value, err := optionalStringArg(args, name)
		if err != nil {
			return err
		}
		if value != "" {
			return fmt.Errorf("%w: %s decks have none, so omit %s and %s and list every card in the deck",
				errNoCommander, format.Label, paramCommander, paramPartner)
		}
	}
	return nil
}

// deckLink identifies a deck on one of the supported sites.
type deckLink struct {
	site string
	// url is rebuilt from the ID, so nothing else of the caller's link is shown or used.
	url string
	// moxfieldID is set for a Moxfield deck, archidektID for an Archidekt deck.
	moxfieldID  string
	archidektID int
}

// parseDeckLink accepts links to a deck page on moxfield.com or archidekt.com and nothing else. The
// host is compared as a whole, so lookalikes such as moxfield.com.example.org are rejected.
func parseDeckLink(raw string) (deckLink, error) {
	invalid := fmt.Errorf("%w %s %q (accepted: a deck link such as https://moxfield.com/decks/abc123 "+
		"or https://archidekt.com/decks/12345)", errInvalid, paramDeckURL, raw)

	address := raw
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	parsed, err := url.Parse(address)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil ||
		!strings.HasPrefix(parsed.Path, "/decks/") {
		return deckLink{}, invalid
	}

	switch strings.ToLower(parsed.Host) {
	case "moxfield.com", "www.moxfield.com":
		if id := moxfield.ExtractPublicID(parsed.Path); moxfieldIDPattern.MatchString(id) {
			return deckLink{site: siteMoxfield, url: "https://moxfield.com/decks/" + id, moxfieldID: id}, nil
		}
	case "archidekt.com", "www.archidekt.com":
		if id, idErr := archidekt.ExtractDeckID(parsed.Path); idErr == nil && id > 0 {
			link := fmt.Sprintf("https://archidekt.com/decks/%d", id)
			return deckLink{site: siteArchidekt, url: link, archidektID: id}, nil
		}
	}
	return deckLink{}, invalid
}

// fetchLinkedDeck reads the deck through the site's API client and words the usual failures.
func (s *Server) fetchLinkedDeck(ctx context.Context, link deckLink) (decklist.Deck, error) {
	var deck interface{ Decklist() decklist.Deck }
	var err error
	if link.moxfieldID != "" {
		deck, err = s.moxfield.GetDeck(ctx, link.moxfieldID)
	} else {
		deck, err = s.archidekt.GetDeck(ctx, link.archidektID)
	}
	switch {
	case err == nil:
		return deck.Decklist(), nil
	case httpx.HasStatus(err, http.StatusNotFound):
		return decklist.Deck{}, errDeckNotPublic
	case httpx.HasStatus(err, http.StatusUnauthorized), httpx.HasStatus(err, http.StatusForbidden):
		return decklist.Deck{}, errDeckRefused
	case httpx.HasStatus(err, http.StatusTooManyRequests):
		return decklist.Deck{}, errDeckRateLimited
	default:
		return decklist.Deck{}, err
	}
}

// newLinkedDeckArgs takes the commanders from the deck. The commander and partner arguments stand in
// when the deck marks none; naming other commanders than the marked ones is an error, because it is
// unclear which deck is meant.
func newLinkedDeckArgs(link deckLink, deck decklist.Deck, commander, partner string) (*deckArgs, error) {
	args := &deckArgs{linked: &linkedDeck{link: link, deck: deck}}
	var err error
	if args.main, err = expandCards(deck.Main); err != nil {
		return nil, err
	}
	if len(args.main) == 0 {
		return nil, fmt.Errorf("%w: %s has no cards in its main deck", errLinkedDeck, link.url)
	}
	marked, err := expandCards(deck.Commanders)
	if err != nil {
		return nil, err
	}
	args.commanders = distinctNames(marked)

	var given []string
	for _, name := range []string{commander, partner} {
		if name != "" {
			given = append(given, name)
		}
	}
	if len(args.commanders) == 0 {
		if commander == "" {
			return nil, fmt.Errorf(
				"%w: %s has no commander marked (its format is %s); pass %s, and %s for a second one",
				errLinkedDeck,
				link.url,
				formatLabel(deck),
				paramCommander,
				paramPartner,
			)
		}
		args.takeOutCommanders(given)
		return args, nil
	}

	if len(args.commanders) > commanderPairSize {
		return nil, fmt.Errorf("%w: %s marks %d cards as commanders, the maximum is %d: %s",
			errLinkedDeck, link.url, len(args.commanders), commanderPairSize, strings.Join(args.commanders, "; "))
	}
	for _, name := range given {
		if !slices.ContainsFunc(args.commanders, func(own string) bool { return cardlookup.SameName(own, name) }) {
			return nil, fmt.Errorf("%w: %s already marks its commanders (%s), which do not include %q; omit %s and %s",
				errLinkedDeck, link.url, strings.Join(args.commanders, "; "), name, paramCommander, paramPartner)
		}
	}
	// Further copies of a commander are surplus cards, so they count towards the deck size.
	for _, name := range args.commanders {
		position := slices.Index(marked, name)
		marked = slices.Delete(marked, position, position+1)
	}
	args.main = append(args.main, marked...)
	args.linked.separated = true
	return args, nil
}

// newLinkedMainDeckArgs reads a linked deck for a format without a commander. Cards the site marks
// as commanders are part of the main deck then.
func newLinkedMainDeckArgs(
	link deckLink,
	deck decklist.Deck,
	format formats.Format,
	commander, partner string,
) (*deckArgs, error) {
	if commander != "" || partner != "" {
		return nil, fmt.Errorf("%w: %s decks have none, so omit %s and %s",
			errNoCommander, format.Label, paramCommander, paramPartner)
	}
	args := &deckArgs{format: format, linked: &linkedDeck{link: link, deck: deck, separated: true}}
	var err error
	if args.main, err = expandCards(slices.Concat(deck.Commanders, deck.Main)); err != nil {
		return nil, err
	}
	if len(args.main) == 0 {
		return nil, fmt.Errorf("%w: %s has no cards in its main deck", errLinkedDeck, link.url)
	}
	if args.sideboard, err = expandCards(deck.Sideboard); err != nil {
		return nil, err
	}
	return args, nil
}

// takeOutCommanders makes the named cards the commanders and removes one copy of each from main,
// where they are listed when the deck does not mark them.
func (d *deckArgs) takeOutCommanders(names []string) {
	d.linked.separated = true
	for _, name := range names {
		position := slices.IndexFunc(d.main, func(card string) bool { return cardlookup.SameName(card, name) })
		if position < 0 {
			d.commanders = append(d.commanders, name)
			d.linked.separated = false
			continue
		}
		d.commanders = append(d.commanders, d.main[position])
		d.main = slices.Delete(d.main, position, position+1)
	}
}

// takeOutListed removes one copy of each commander from main if the decklist may include them, and
// reports whether it found any. It takes the cards as looked up, since the caller may have given only
// a part of a commander's name.
func (d *deckArgs) takeOutListed(commanders []scryfall.Card) bool {
	if d.linked != nil && d.linked.separated {
		return false
	}
	found := false
	for _, commander := range commanders {
		position := slices.IndexFunc(
			d.main,
			func(name string) bool { return cardlookup.SameName(name, commander.Name) },
		)
		if position >= 0 {
			d.main = slices.Delete(d.main, position, position+1)
			found = true
		}
	}
	return found
}

// expandCards lists every card once per copy, the form parseDecklistString returns.
func expandCards(cards []decklist.Card) ([]string, error) {
	var names []string
	for _, card := range cards {
		name := strings.TrimSpace(card.Name)
		if name == "" {
			continue
		}
		if card.Quantity > maxDecklistCards-len(names) {
			return nil, fmt.Errorf("%w: it has more than %d cards", errLinkedDeck, maxDecklistCards)
		}
		for range card.Quantity {
			names = append(names, name)
		}
	}
	return names, nil
}

func formatLabel(deck decklist.Deck) string {
	return cmp.Or(deck.Format, "not given")
}

// describe adds to a tool's output, below its title, which linked deck was checked and what to know
// about it. The output for a pasted decklist stays as it is.
func (d *deckArgs) describe(output string) string {
	if d.linked == nil {
		return output
	}
	deck := d.linked.deck
	var about strings.Builder
	// Fields drops line breaks, so a deck name cannot pose as another part of the output.
	_, _ = fmt.Fprintf(&about, "**Deck:** %s — %s, %s\n",
		strings.Join(strings.Fields(deck.Name), " "), d.linked.link.site, d.linked.link.url)
	checked := d.format.OrCommander()
	if deck.FormatName != checked.Name {
		_, _ = fmt.Fprintf(&about, "⚠️ **Not a %s deck:** its format on %s is %s. "+
			"It is checked by the %s rules all the same.\n", checked.Label, d.linked.link.site, formatLabel(deck),
			checked.Label)
	}
	for _, zone := range []struct {
		title string
		cards []decklist.Card
	}{{"Companion", deck.Companions}, {"Signature spell", deck.SignatureSpells}} {
		if !checked.HasCommander { // the companion is checked as a card of the sideboard
			break
		}
		for _, card := range zone.cards {
			_, _ = fmt.Fprintf(&about, "ℹ️ **%s:** %s (outside the main deck, not checked)\n", zone.title, card.Name)
		}
	}

	title, rest, _ := strings.Cut(output, "\n\n")
	return title + "\n\n" + about.String() + "\n" + rest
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
// Any white space separates them: rows copied from a spreadsheet have a tab.
func parseCardLine(line string) (string, int) {
	end := strings.IndexFunc(line, unicode.IsSpace)
	if end < 0 {
		return line, 1
	}

	var qty int
	if _, scanErr := fmt.Sscanf(line[:end], "%d", &qty); scanErr == nil && qty > 0 {
		return strings.TrimSpace(line[end:]), qty
	}

	return line, 1
}
