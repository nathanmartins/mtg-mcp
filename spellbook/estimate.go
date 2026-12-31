package spellbook

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/nathanmartins/mtg-mcp/v4/httpx"
)

// ErrUnexpectedFormat reports a response that lacks the documented fields. Without this check, a changed
// API would look like a deck with nothing against it.
var ErrUnexpectedFormat = errors.New("unexpected response format from the Commander Spellbook API")

// Verdict is what the official rules say about a deck in one bracket.
type Verdict string

// The verdicts, from best to worst.
const (
	VerdictAllowed       Verdict = "allowed"
	VerdictJudgementCall Verdict = "judgement_call"
	VerdictNotAllowed    Verdict = "not_allowed"
)

// The rules that need more than a label. The API has others, and new ones may come.
const (
	ruleBannedCards         = "banned_cards"
	ruleGameChangers        = "game_changers"
	ruleManyGameChangers    = "many_game_changers"
	ruleTooManyGameChangers = "too_many_game_changers"
	ruleFastMana            = "fast_mana_game_changers"
	ruleTooMuchFastMana     = "too_many_fast_mana_game_changers"
	ruleExtraTurnCards      = "extra_turn_cards"

	labelGameChangers = "Game Changers"
)

// Estimate is the API's verdict on a deck in each bracket, with the reasons.
type Estimate struct {
	// Bracket is the lowest bracket that is allowed or a judgement call, banned cards included, or 0.
	Bracket  int              `json:"bracket"`
	Verdicts []BracketVerdict `json:"verdicts"`
	Reasons  []BracketReason  `json:"reasons"`
}

// BracketVerdict is the verdict on one bracket.
type BracketVerdict struct {
	Bracket int     `json:"bracket"`
	Verdict Verdict `json:"verdict"`
}

// BracketReason is a rule that a deck triggers, with the brackets it rules out and those it leaves to a
// judgement call. It names cards, combos by their IDs, or both; a rule might be about neither.
type BracketReason struct {
	Rule          string   `json:"rule"`
	NotAllowed    []int    `json:"notAllowed"`
	JudgementCall []int    `json:"judgementCall"`
	Cards         []string `json:"cards"`
	Variants      []string `json:"variants"`
}

// DeckDetails is what the reasons leave out: the combos behind the IDs, and all Game Changers of the deck.
// With fast mana among up to three Game Changers, the API names only the fast mana.
type DeckDetails struct {
	Combos       []Variant
	GameChangers []string
}

// EstimateBracket asks for the verdict on a deck. The API silently drops names it does not know, so check
// them first, and name double-faced cards in full.
func (c *Client) EstimateBracket(ctx context.Context, deck Deck) (*Estimate, error) {
	var estimate Estimate
	err := httpx.PostJSON(ctx, httpx.APIClient(), c.BaseURL+"/estimate-bracket", sourceName, deck, &estimate)
	if err != nil {
		return nil, err
	}
	if err = estimate.check(); err != nil {
		return nil, err
	}
	return &estimate, nil
}

// check makes sure that there is one verdict per bracket and that the reasons explain it.
func (e *Estimate) check() error {
	if len(e.Verdicts) != bracketUnlimited {
		return fmt.Errorf("%w: %d bracket verdicts instead of %d",
			ErrUnexpectedFormat, len(e.Verdicts), bracketUnlimited)
	}
	for bracket := bracketExhibition; bracket <= bracketUnlimited; bracket++ {
		index := slices.IndexFunc(e.Verdicts, func(v BracketVerdict) bool { return v.Bracket == bracket })
		if index < 0 {
			return fmt.Errorf("%w: no verdict on bracket %d", ErrUnexpectedFormat, bracket)
		}
		if given, want := e.Verdicts[index].Verdict, e.verdict(bracket, everyReason); given != want {
			return fmt.Errorf("%w: verdict %q on bracket %d, but its reasons mean %q",
				ErrUnexpectedFormat, given, bracket, want)
		}
	}
	return nil
}

func everyReason(*BracketReason) bool { return true }

func exceptBanned(reason *BracketReason) bool { return reason.Rule != ruleBannedCards }

// verdict is the worst verdict on a bracket among the reasons that count.
func (e *Estimate) verdict(bracket int, counts func(*BracketReason) bool) Verdict {
	worst := VerdictAllowed
	for i := range e.Reasons {
		reason := &e.Reasons[i]
		switch {
		case !counts(reason):
		case slices.Contains(reason.NotAllowed, bracket):
			return VerdictNotAllowed
		case slices.Contains(reason.JudgementCall, bracket):
			worst = VerdictJudgementCall
		}
	}
	return worst
}

// lowest returns the lowest bracket with one of the given verdicts, banned cards aside, or 0.
func (e *Estimate) lowest(accepted ...Verdict) int {
	for bracket := bracketExhibition; bracket <= bracketUnlimited; bracket++ {
		if slices.Contains(accepted, e.verdict(bracket, exceptBanned)) {
			return bracket
		}
	}
	return 0
}

// LowestBracket returns the lowest official bracket that allows the deck or leaves it to a judgement call
// (see JudgementCalls), or 0 if every bracket rules the deck out. Banned cards are left out; see Excess.
func (e *Estimate) LowestBracket() int {
	return e.lowest(VerdictAllowed, VerdictJudgementCall)
}

// JudgementCalls describes what the official rules leave to the players in a bracket.
func (e *Estimate) JudgementCalls(bracket int, details DeckDetails) []string {
	var calls []string
	for i := range e.Reasons {
		reason := &e.Reasons[i]
		if !reason.judges(bracket) || reason.onlyCombos() {
			continue
		}
		call := ruleLabel(reason.Rule)
		if len(reason.Cards) > 0 {
			call += ": " + strings.Join(reason.Cards, ", ")
		}
		calls = append(calls, call)
	}
	for _, finding := range e.judgedCombos(bracket) {
		calls = append(calls, finding.labels()+": "+details.link(finding.id))
	}
	return calls
}

func (r *BracketReason) judges(bracket int) bool { return slices.Contains(r.JudgementCall, bracket) }

func (r *BracketReason) rulesOut(bracket int) bool { return slices.Contains(r.NotAllowed, bracket) }

// onlyCombos reports whether listing the combos of the reason says it all.
func (r *BracketReason) onlyCombos() bool { return len(r.Cards) == 0 && len(r.Variants) > 0 }

// ruleLabel names a rule in words. A rule that is new in the API shows under its own name.
func ruleLabel(rule string) string {
	labels := map[string]string{
		ruleBannedCards:                      "not legal in Commander",
		ruleGameChangers:                     labelGameChangers,
		ruleManyGameChangers:                 labelGameChangers,
		ruleTooManyGameChangers:              labelGameChangers,
		ruleFastMana:                         "permanent fast mana Game Changers",
		ruleTooMuchFastMana:                  "permanent fast mana Game Changers",
		ruleExtraTurnCards:                   "extra-turn cards",
		"contextual_two_card_combo":          "contextual two-card combo",
		"three_card_combo_with_commander":    "three-card combo with the commander",
		"three_card_combo_with_library_card": "three-card combo with a card in the library",
		"two_card_combo":                     "two-card combo",
	}
	if label, ok := labels[rule]; ok {
		return label
	}
	return strings.ReplaceAll(rule, "_", " ")
}

// comboFinding is a combo with the reasons that name it.
type comboFinding struct {
	id      string
	reasons []*BracketReason
}

func (f *comboFinding) labels() string {
	labels := make([]string, len(f.reasons))
	for i, reason := range f.reasons {
		labels[i] = ruleLabel(reason.Rule)
	}
	return strings.Join(labels, ", ")
}

// highestRuledOut returns the highest bracket the combo rules out, or 0.
func (f *comboFinding) highestRuledOut() int {
	highest := 0
	for _, reason := range f.reasons {
		for _, bracket := range reason.NotAllowed {
			highest = max(highest, bracket)
		}
	}
	return highest
}

// combosWith groups the reasons that apply by the combos they name, in the API's order.
func (e *Estimate) combosWith(applies func(*BracketReason) bool) []comboFinding {
	position := map[string]int{}
	var findings []comboFinding
	for i := range e.Reasons {
		reason := &e.Reasons[i]
		if !applies(reason) {
			continue
		}
		for _, id := range reason.Variants {
			index, seen := position[id]
			if !seen {
				index = len(findings)
				position[id] = index
				findings = append(findings, comboFinding{id: id})
			}
			findings[index].reasons = append(findings[index].reasons, reason)
		}
	}
	return findings
}

func (e *Estimate) judgedCombos(bracket int) []comboFinding {
	return e.combosWith(func(reason *BracketReason) bool { return reason.judges(bracket) })
}

// combos lists every combo the reasons name, those that rule out the highest brackets first.
func (e *Estimate) combos() []comboFinding {
	findings := e.combosWith(everyReason)
	slices.SortStableFunc(findings, func(a, b comboFinding) int {
		return cmp.Compare(b.highestRuledOut(), a.highestRuledOut())
	})
	return findings
}

// ComboIDs returns the IDs of the combos that FormatEstimate shows with the same limit, which applies to
// the judgement calls and to the list of combos separately.
func (e *Estimate) ComboIDs(limit int) []string {
	var ids []string
	for _, findings := range [][]comboFinding{e.combos(), e.judgedCombos(e.LowestBracket())} {
		for _, finding := range findings[:min(limit, len(findings))] {
			if !slices.Contains(ids, finding.id) {
				ids = append(ids, finding.id)
			}
		}
	}
	return ids
}

func (d *DeckDetails) combo(id string) *Variant {
	for i := range d.Combos {
		if d.Combos[i].ID == id {
			return &d.Combos[i]
		}
	}
	return nil
}

// link renders a combo as a link to its page, under its ID if the details lack it.
func (d *DeckDetails) link(id string) string {
	if combo := d.combo(id); combo != nil {
		return combo.LinkedName()
	}
	return fmt.Sprintf("[combo %s](%s%s/)", id, comboPageURL, id)
}
