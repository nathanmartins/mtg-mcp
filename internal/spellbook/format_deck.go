package spellbook

import (
	"fmt"
	"strings"
)

// FormatDeckCombos renders a deck's combos as Markdown, showing up to limit per group. unknown
// lists the decklist names the API did not recognize.
func FormatDeckCombos(combos *DeckCombos, deck Deck, unknown []string, limit int) string {
	var out strings.Builder
	_, _ = fmt.Fprintf(&out, "# Combos in the %s deck\n\n", deck.commanderNames())
	_, _ = fmt.Fprintf(&out, "**Commander color identity:** %s\n", combos.Identity)
	writeUnrecognized(&out, unknown)
	if combos.Fetched < combos.Total {
		_, _ = fmt.Fprintf(&out, "\n⚠️ **Incomplete:** only %d of %d matching combos were read, "+
			"so every count below is a minimum.\n", combos.Fetched, combos.Total)
	}

	combos.writeGroup(&out, "Complete in this deck", combos.Included, limit)
	combos.writeGroup(&out, "Missing one card, within the color identity", combos.MissingOne, limit)
	combos.writeGroup(&out, "Missing one card, but needs more colors than the commander allows",
		combos.MissingOneOffColor, limit)

	if combos.IllegalSkipped > 0 {
		_, _ = fmt.Fprintf(&out, "\nLeft out: %d combos missing one card that are not legal in Commander.\n",
			combos.IllegalSkipped)
	}
	if combos.OtherCommander > 0 {
		_, _ = fmt.Fprintf(&out, "\nLeft out: %d combos that need a different commander.\n", combos.OtherCommander)
	}
	out.WriteString("\n*Source: Commander Spellbook, most popular first. Spellbook tags are its own power scale, " +
		"not official Commander brackets.*\n")
	return out.String()
}

func (d *DeckCombos) writeGroup(out *strings.Builder, title string, group []DeckCombo, limit int) {
	_, _ = fmt.Fprintf(out, "\n## %s (%d)\n\n", title, len(group))
	if len(group) == 0 {
		out.WriteString("None.\n")
		return
	}
	for i := range group[:min(limit, len(group))] {
		combo := &group[i]
		_, _ = fmt.Fprintf(out, "%d. **%s**\n", i+1, combo.cardNames())
		if combo.Missing != "" {
			_, _ = fmt.Fprintf(out, "   - Missing: **%s**\n", combo.Missing)
		}
		_, _ = fmt.Fprintf(out, "   - Result: %s\n", combo.results())
		// Only complete combos can break these rules: the other groups are filtered by them.
		if combo.Missing == "" && !combo.Legalities.Commander {
			out.WriteString("   - ⚠️ Not legal in Commander\n")
		}
		if combo.Missing == "" && !identityWithin(combo.Identity, d.Identity) {
			out.WriteString("   - ⚠️ Uses cards outside the commander's color identity\n")
		}
		_, _ = fmt.Fprintf(out, "   - %s · %s\n", combo.facts(), combo.link())
	}
	if rest := len(group) - limit; rest > 0 {
		_, _ = fmt.Fprintf(out, "\n%d more not shown (raise limit, max %d per group).\n", rest, MaxDeckLimit)
	}
}

// writeUnrecognized warns about decklist entries that had no influence on the result.
func writeUnrecognized(out *strings.Builder, unknown []string) {
	if len(unknown) == 0 {
		return
	}
	out.WriteString("\n⚠️ **Ignored, because Commander Spellbook does not recognize these names:**\n")
	for _, name := range unknown {
		_, _ = fmt.Fprintf(out, "- %s\n", name)
	}
}

func (d Deck) commanderNames() string {
	names := make([]string, len(d.Commanders))
	for i, commander := range d.Commanders {
		names[i] = commander.Card
	}
	return strings.Join(names, " + ")
}
