package spellbook

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// FormatEstimate renders a deck's bracket estimate as Markdown: the lowest official bracket, what it leaves
// to a judgement call, and the cards and combos behind it. It shows up to limit combos and up to limit
// judgement calls. unknown lists the ignored names.
func FormatEstimate(estimate *Estimate, deck Deck, details DeckDetails, unknown []string, limit int) string {
	lowest := estimate.LowestBracket()
	calls := estimate.JudgementCalls(lowest, details)

	var out strings.Builder
	_, _ = fmt.Fprintf(&out, "# Bracket estimate for the %s deck\n\n", deck.commanderNames())
	estimate.writeBracket(&out, len(calls))
	_, _ = fmt.Fprintf(&out, "**Cards sent:** %d, commanders included; Commander Spellbook skips cards it does "+
		"not know yet, such as brand-new ones\n", deck.size())
	writeUnrecognized(&out, unknown)

	if len(calls) > 0 {
		_, _ = fmt.Fprintf(&out, "\n## Judgement calls in bracket %d\n\n", lowest)
		for _, call := range calls[:min(limit, len(calls))] {
			_, _ = fmt.Fprintf(&out, "- %s\n", call)
		}
		writeRest(&out, len(calls)-limit)
	}
	estimate.writeCards(&out, details)
	estimate.writeCombos(&out, details, limit)

	_, _ = fmt.Fprintf(&out, "\n*This is an estimate by Commander Spellbook, not an official rating. It compares "+
		"cards and combos with the limits Wizards of the Coast announced on %s. Brackets describe the "+
		"game a deck is built for, so its speed and intent can put it elsewhere. Official brackets: "+
		"1 Exhibition, 2 Battlecruiser, 3 Clash, 4 High-Power, 5 Unlimited.*\n", officialRulesDate)
	return out.String()
}

// writeBracket writes the lowest bracket and, if it depends on judgement calls, the lowest without any.
func (e *Estimate) writeBracket(out *strings.Builder, calls int) {
	out.WriteString("**Lowest official bracket:** ")
	lowest := e.LowestBracket()
	if lowest == 0 {
		out.WriteString("none, every bracket rules the deck out\n")
		return
	}
	if e.verdict(bracketUnlimited, everyReason) == VerdictNotAllowed {
		out.WriteString("none, the deck has cards that are not legal in Commander\n**Without these cards:** ")
	}
	out.WriteString(officialBracketName(lowest))
	if calls == 0 {
		out.WriteString("\n")
		return
	}
	noun := "judgement calls"
	if calls == 1 {
		noun = "judgement call"
	}
	_, _ = fmt.Fprintf(out, ", if your table agrees on %d %s\n", calls, noun)
	if allowed := e.lowest(VerdictAllowed); allowed > 0 {
		_, _ = fmt.Fprintf(out, "**Without judgement calls:** %s\n", officialBracketName(allowed))
	}
}

// writeCards lists the cards behind the estimate, and all Game Changers even if no reason does. A reason
// that names neither cards nor combos is listed here too.
func (e *Estimate) writeCards(out *strings.Builder, details DeckDetails) {
	_, _ = fmt.Fprintf(out, "\n## Cards measured against the official limits of %s\n\n", officialRulesDate)
	none := true
	write := func(label string, cards []string, effect string) {
		none = false
		if len(cards) == 0 {
			_, _ = fmt.Fprintf(out, "- **%s**\n  - %s\n", label, effect)
			return
		}
		_, _ = fmt.Fprintf(out, "- **%s (%d):** %s\n  - %s\n", label, len(cards), strings.Join(cards, "; "), effect)
	}
	for i := range e.Reasons {
		if reason := &e.Reasons[i]; !reason.onlyCombos() {
			write(ruleLabel(reason.Rule), reason.Cards, reason.effect())
		}
	}
	if len(details.GameChangers) > 0 && !e.countsGameChangers() {
		write(labelGameChangers, details.GameChangers,
			"none in brackets 1-2, up to 3 in bracket 3, up to 6 in bracket 4")
	}
	if none {
		out.WriteString("None of the cards count towards a limit.\n")
	}
}

func (e *Estimate) writeCombos(out *strings.Builder, details DeckDetails, limit int) {
	findings := e.combos()
	_, _ = fmt.Fprintf(out, "\n## Combos behind the estimate (%d)\n\n", len(findings))
	if len(findings) == 0 {
		out.WriteString("None.\n")
		return
	}
	for i, finding := range findings[:min(limit, len(findings))] {
		_, _ = fmt.Fprintf(out, "%d. **%s**\n", i+1, details.link(finding.id))
		for _, reason := range finding.reasons {
			_, _ = fmt.Fprintf(out, "   - %s: %s\n", ruleLabel(reason.Rule), reason.effect())
		}
		if combo := details.combo(finding.id); combo != nil {
			_, _ = fmt.Fprintf(out, "   - Result: %s\n", combo.Results())
		}
	}
	writeRest(out, len(findings)-limit)
}

func writeRest(out *strings.Builder, rest int) {
	if rest > 0 {
		_, _ = fmt.Fprintf(out, "\n%d more not shown (raise limit, max %d).\n", rest, MaxDeckLimit)
	}
}

// effect says where the reason matters, such as "not in brackets 1, 2; judgement call in brackets 3".
func (r *BracketReason) effect() string {
	var parts []string
	if len(r.NotAllowed) > 0 {
		parts = append(parts, "not in brackets "+joinInts(r.NotAllowed))
	}
	if len(r.JudgementCall) > 0 {
		parts = append(parts, "judgement call in brackets "+joinInts(r.JudgementCall))
	}
	return strings.Join(parts, "; ")
}

func joinInts(numbers []int) string {
	texts := make([]string, len(numbers))
	for i, number := range numbers {
		texts[i] = strconv.Itoa(number)
	}
	return strings.Join(texts, ", ")
}

// size counts the cards of the deck, commanders included.
func (d Deck) size() int {
	total := 0
	for _, card := range slices.Concat(d.Commanders, d.Main) {
		total += card.Quantity
	}
	return total
}
