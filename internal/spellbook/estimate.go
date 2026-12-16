package spellbook

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/nathanmartins/mtg-mcp/internal/httpx"
)

// Estimate is the API's classification of a deck. Cards lists every card of the deck the API
// recognized, commanders included.
type Estimate struct {
	BracketTag BracketTag        `json:"bracketTag"`
	Cards      []ClassifiedCard  `json:"cards"`
	Combos     []ClassifiedCombo `json:"combos"`
}

// ClassifiedCard is a deck card the API recognized, under its full name.
type ClassifiedCard struct {
	Card           NamedRef `json:"card"`
	Quantity       int      `json:"quantity"`
	Banned         bool     `json:"banned"`
	GameChanger    bool     `json:"gameChanger"`
	MassLandDenial bool     `json:"massLandDenial"`
	ExtraTurn      bool     `json:"extraTurn"`
}

// ClassifiedCombo is a combo the deck contains, with the traits the estimate is based on.
type ClassifiedCombo struct {
	Combo Variant `json:"combo"`
	// Relevant means the combo ends the game; BorderlineRelevant also covers strong results
	// that do not end it by themselves.
	Relevant           bool `json:"relevant"`
	BorderlineRelevant bool `json:"borderlineRelevant"`
	// DefinitelyTwoCard and ArguablyTwoCard count cards besides the commanders.
	DefinitelyTwoCard bool `json:"definitelyTwoCard"`
	ArguablyTwoCard   bool `json:"arguablyTwoCard"`
	// Speed grows as the mana needed shrinks: 4 and up is at most four mana.
	Speed                int  `json:"speed"`
	MassLandDenial       bool `json:"massLandDenial"`
	ExtraTurn            bool `json:"extraTurn"`
	Lock                 bool `json:"lock"`
	SkipTurns            bool `json:"skipTurns"`
	ControlAllOpponents  bool `json:"controlAllOpponents"`
	ControlSomeOpponents bool `json:"controlSomeOpponents"`
}

// The Speed values that Commander Spellbook's rules distinguish.
const (
	speedFast   = 4
	speedMedium = 3
	speedSlow   = 2
)

// pushesTo returns the tag this combo alone gives the deck. The API sends only the traits and
// the overall tag, so this repeats the combo rules of estimate_bracket in
// backend/spellbook/models/variant.py of github.com/SpaceCowMedia/commander-spellbook-backend.
// It explains the estimate; the estimate itself always comes from the API.
func (c *ClassifiedCombo) pushesTo() BracketTag {
	endsGameWithTwo := c.Relevant && c.DefinitelyTwoCard
	switch {
	case c.ExtraTurn, c.MassLandDenial, c.ControlAllOpponents, c.Speed >= speedFast && endsGameWithTwo:
		return TagRuthless
	case c.Lock, c.SkipTurns, c.ControlSomeOpponents,
		c.Speed >= speedFast && (c.Relevant && c.ArguablyTwoCard || c.BorderlineRelevant && c.DefinitelyTwoCard):
		return TagSpicy
	case c.Speed >= speedMedium && endsGameWithTwo:
		return TagPowerful
	case c.Speed >= speedMedium && c.BorderlineRelevant && c.ArguablyTwoCard:
		return TagOddball
	case c.Speed >= speedSlow && endsGameWithTwo:
		return TagCore
	default:
		return TagExhibition
	}
}

// traits describes in words what the combo was classified by.
func (c *ClassifiedCombo) traits() string {
	var traits []string
	add := func(applies bool, trait string) {
		if applies {
			traits = append(traits, trait)
		}
	}
	add(c.Speed >= speedFast, "fast")
	add(c.Speed == speedMedium, "medium speed")
	add(c.Speed < speedMedium, "slow")
	add(c.DefinitelyTwoCard, "two cards besides any commander")
	add(c.ArguablyTwoCard && !c.DefinitelyTwoCard, "arguably two cards besides any commander")
	add(c.Relevant, "ends the game")
	add(c.BorderlineRelevant && !c.Relevant, "strong result")
	add(c.ExtraTurn, "extra turns")
	add(c.MassLandDenial, "mass land denial")
	add(c.Lock, "locks opponents out")
	add(c.SkipTurns, "skips turns")
	add(c.ControlAllOpponents, "controls all opponents")
	add(c.ControlSomeOpponents && !c.ControlAllOpponents, "controls some opponents")
	return strings.Join(traits, ", ")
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

// FormatEstimate renders a deck's bracket estimate as Markdown: the lowest official bracket whose
// limits the deck meets, the cards and combos behind it, and Commander Spellbook's own tag. It
// shows up to limit combos. unknown lists the decklist names the API did not recognize.
func FormatEstimate(estimate *Estimate, deck Deck, unknown []string, limit int) string {
	isBanned := func(card ClassifiedCard) bool { return card.Banned }
	isGameChanger := func(card ClassifiedCard) bool { return card.GameChanger }
	isLandDenial := func(card ClassifiedCard) bool { return card.MassLandDenial }
	isExtraTurn := func(card ClassifiedCard) bool { return card.ExtraTurn }

	gameChangers := estimate.count(isGameChanger)
	gameChangersAllow := gameChangerBracket(gameChangers)
	landDenialAllows := massLandDenialBracket(estimate.count(isLandDenial))
	extraTurnsAllow := extraTurnBracket(estimate.count(isExtraTurn))
	lowest := max(gameChangersAllow, landDenialAllows, extraTurnsAllow)
	for i := range estimate.Combos {
		bracket, _ := estimate.Combos[i].officialBracket()
		lowest = max(lowest, bracket)
	}

	var out strings.Builder
	_, _ = fmt.Fprintf(&out, "# Bracket estimate for the %s deck\n\n", deck.commanderNames())
	if estimate.count(isBanned) > 0 {
		out.WriteString("**Official brackets:** none, the deck has cards that are not legal in Commander\n")
	} else {
		_, _ = fmt.Fprintf(&out, "**Lowest official bracket by the limits checked here:** %s\n",
			officialBracketName(lowest))
	}
	_, _ = fmt.Fprintf(&out, "**Commander Spellbook's own tag:** %s (an older scale, not an official bracket)\n",
		estimate.BracketTag.Label())
	_, _ = fmt.Fprintf(&out, "**Cards rated:** %d, commanders included\n",
		estimate.count(func(ClassifiedCard) bool { return true }))
	writeUnrecognized(&out, unknown)
	// Fast mana could only raise the result to 4, or to 5 with more than three Game Changers.
	if gameChangers > 0 && lowest < bracketHighPower ||
		gameChangers > maxGameChangersClash && lowest < bracketUnlimited {
		out.WriteString("\n⚠️ **Not checked:** permanent fast mana among the Game Changers. Bracket 3 allows none " +
			"and bracket 4 at most three, so the deck may belong higher.\n")
	}

	_, _ = fmt.Fprintf(&out, "\n## Cards measured against the official limits of %s\n\n", officialRulesDate)
	if !slices.ContainsFunc(estimate.Cards, func(card ClassifiedCard) bool {
		return card.Banned || card.GameChanger || card.MassLandDenial || card.ExtraTurn
	}) {
		out.WriteString("None of the cards count towards a limit.\n")
	}
	estimate.writeCards(&out, "Banned or not legal in Commander", "no bracket allows them", isBanned)
	estimate.writeCards(&out, "Game Changers", fmt.Sprintf(
		"lowest bracket %d; none in 1-2, up to 3 in bracket 3, up to 6 in bracket 4", gameChangersAllow), isGameChanger)
	estimate.writeCards(&out, "Mass land denial", "only bracket 5 allows it", isLandDenial)
	estimate.writeCards(&out, "Extra turns", fmt.Sprintf(
		"lowest bracket %d; brackets 1-3 expect no plan to take more than one, as a rule of thumb one card",
		extraTurnsAllow), isExtraTurn)

	estimate.writeCombos(&out, limit)

	_, _ = fmt.Fprintf(&out, "\n*This is an estimate, not an official rating. It compares cards and combos known to "+
		"Commander Spellbook with the limits Wizards of the Coast announced on %s. Brackets describe the "+
		"game a deck is built for, so its speed and intent can put it elsewhere. Official brackets: "+
		"1 Exhibition, 2 Battlecruiser, 3 Clash, 4 High-Power, 5 Unlimited.*\n", officialRulesDate)
	return out.String()
}

// count adds up the copies of the cards with a trait.
func (e *Estimate) count(has func(ClassifiedCard) bool) int {
	total := 0
	for _, card := range e.Cards {
		if has(card) {
			total += card.Quantity
		}
	}
	return total
}

// writeCards lists the cards with a trait, if there are any.
func (e *Estimate) writeCards(out *strings.Builder, trait, rule string, has func(ClassifiedCard) bool) {
	var names []string
	for _, card := range e.Cards {
		if has(card) {
			names = append(names, withQuantity(card.Card.Name, card.Quantity))
		}
	}
	if len(names) == 0 {
		return
	}
	slices.Sort(names)
	_, _ = fmt.Fprintf(out, "- **%s (%d):** %s\n  - %s\n", trait, e.count(has), strings.Join(names, "; "), rule)
}

// writeCombos lists the combos that an official limit or Commander Spellbook's tag depends on,
// those that demand the highest official bracket first.
func (e *Estimate) writeCombos(out *strings.Builder, limit int) {
	var relevant []ClassifiedCombo
	for i := range e.Combos {
		if bracket, _ := e.Combos[i].officialBracket(); bracket > bracketExhibition ||
			e.Combos[i].pushesTo() != TagExhibition {
			relevant = append(relevant, e.Combos[i])
		}
	}
	strongestFirst := []BracketTag{TagRuthless, TagSpicy, TagPowerful, TagOddball, TagCore, TagExhibition}
	slices.SortStableFunc(relevant, func(a, b ClassifiedCombo) int {
		bracketA, _ := a.officialBracket()
		bracketB, _ := b.officialBracket()
		return cmp.Or(
			cmp.Compare(bracketB, bracketA),
			cmp.Compare(slices.Index(strongestFirst, a.pushesTo()), slices.Index(strongestFirst, b.pushesTo())),
			cmp.Compare(b.Combo.Popularity, a.Combo.Popularity),
		)
	})

	_, _ = fmt.Fprintf(out, "\n## Combos that matter (%d of %d in the deck)\n\n", len(relevant), len(e.Combos))
	if len(relevant) == 0 {
		out.WriteString("None.\n")
		return
	}
	out.WriteString("Brackets 1-3 rule out intended two-card combos; brackets 4 and 5 allow them.\n\n")
	for i := range relevant[:min(limit, len(relevant))] {
		combo := &relevant[i]
		official := "no limit checked here applies"
		if bracket, reason := combo.officialBracket(); bracket > bracketExhibition {
			official = fmt.Sprintf("lowest bracket %d, %s", bracket, reason)
		}
		_, _ = fmt.Fprintf(out, "%d. **%s**\n   - Official: %s\n   - Spellbook: %s (%s)\n   - Result: %s\n   - %s\n",
			i+1, combo.Combo.cardNames(), official, combo.pushesTo().Label(), combo.traits(),
			combo.Combo.results(), combo.Combo.link())
	}
	if rest := len(relevant) - limit; rest > 0 {
		_, _ = fmt.Fprintf(out, "\n%d more not shown (raise limit, max %d).\n", rest, MaxDeckLimit)
	}
}
