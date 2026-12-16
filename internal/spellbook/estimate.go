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
	add(c.DefinitelyTwoCard, "two cards")
	add(c.ArguablyTwoCard && !c.DefinitelyTwoCard, "arguably two cards")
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

// FormatEstimate renders a bracket estimate and its reasons as Markdown, showing up to limit
// combos. unknown lists the decklist names the API did not recognize.
func FormatEstimate(estimate *Estimate, deck Deck, unknown []string, limit int) string {
	var out strings.Builder
	_, _ = fmt.Fprintf(&out, "# Bracket estimate for the %s deck\n\n", deck.commanderNames())
	_, _ = fmt.Fprintf(&out, "**Estimate:** %s\n", estimate.BracketTag.Label())
	total := 0
	for _, card := range estimate.Cards {
		total += card.Quantity
	}
	_, _ = fmt.Fprintf(&out, "**Cards rated:** %d, commanders included\n", total)
	writeUnrecognized(&out, unknown)

	out.WriteString("\n## Cards that raise the bracket\n\n")
	found := estimate.writeCards(&out, "Banned or not legal in Commander", "no bracket allows them",
		func(card ClassifiedCard) bool { return card.Banned })
	found = estimate.writeCards(&out, "Game Changers", "1 to 3 mean bracket 3+, more mean 4+",
		func(card ClassifiedCard) bool { return card.GameChanger }) || found
	found = estimate.writeCards(&out, "Mass land denial", "any means bracket 4+",
		func(card ClassifiedCard) bool { return card.MassLandDenial }) || found
	found = estimate.writeCards(&out, "Extra turns", "one means bracket 2+, more mean 4+",
		func(card ClassifiedCard) bool { return card.ExtraTurn }) || found
	if !found {
		out.WriteString("None.\n")
	}

	estimate.writeCombos(&out, limit)

	out.WriteString("\n*This is Commander Spellbook's automatic estimate, not an official rating. It looks only at " +
		"these cards and combos, not at how the deck plays or what it is meant for, and it cannot tell " +
		"bracket 4 (Optimized) from 5 (cEDH). Brackets: 1 Exhibition, 2 Core, 3 Upgraded, 4 Optimized, 5 cEDH.*\n")
	return out.String()
}

// writeCards lists the cards with a trait and reports whether there are any.
func (e *Estimate) writeCards(out *strings.Builder, trait, rule string, has func(ClassifiedCard) bool) bool {
	var names []string
	count := 0
	for _, card := range e.Cards {
		if has(card) {
			names = append(names, withQuantity(card.Card.Name, card.Quantity))
			count += card.Quantity
		}
	}
	if len(names) == 0 {
		return false
	}
	slices.Sort(names)
	_, _ = fmt.Fprintf(out, "- **%s (%d; %s):** %s\n", trait, count, rule, strings.Join(names, "; "))
	return true
}

// writeCombos lists the combos that raise the bracket, those with the most weight first.
func (e *Estimate) writeCombos(out *strings.Builder, limit int) {
	var relevant []ClassifiedCombo
	for i := range e.Combos {
		if e.Combos[i].pushesTo() != TagExhibition {
			relevant = append(relevant, e.Combos[i])
		}
	}
	strongestFirst := []BracketTag{TagRuthless, TagSpicy, TagPowerful, TagOddball, TagCore}
	slices.SortStableFunc(relevant, func(a, b ClassifiedCombo) int {
		return cmp.Or(
			cmp.Compare(slices.Index(strongestFirst, a.pushesTo()), slices.Index(strongestFirst, b.pushesTo())),
			cmp.Compare(b.Combo.Popularity, a.Combo.Popularity),
		)
	})

	_, _ = fmt.Fprintf(out, "\n## Combos that raise the bracket (%d of %d in the deck)\n\n",
		len(relevant), len(e.Combos))
	if len(relevant) == 0 {
		out.WriteString("None.\n")
		return
	}
	for i := range relevant[:min(limit, len(relevant))] {
		combo := &relevant[i]
		_, _ = fmt.Fprintf(
			out,
			"%d. **%s** → %s\n   - Why: %s\n   - Result: %s\n   - %s\n",
			i+1,
			combo.Combo.cardNames(),
			combo.pushesTo().Label(),
			combo.traits(),
			combo.Combo.results(),
			combo.Combo.link(),
		)
	}
	if rest := len(relevant) - limit; rest > 0 {
		_, _ = fmt.Fprintf(out, "\n%d more not shown (raise limit, max %d).\n", rest, MaxDeckLimit)
	}
}
