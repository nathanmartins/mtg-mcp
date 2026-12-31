package spellbook

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/nathanmartins/mtg-mcp/v4/formats"
)

// FormatSearchResult renders a combo search as Markdown, each combo with its steps.
func FormatSearchResult(result *SearchResult, params SearchParams) string {
	format := params.Format.OrCommander()
	var out strings.Builder
	if len(params.Cards) > 0 {
		_, _ = fmt.Fprintf(&out, "# Combos with %s\n\n", strings.Join(params.Cards, " + "))
	} else {
		_, _ = fmt.Fprintf(&out, "# %s combos\n\n", format.Label)
	}
	if params.Result != "" {
		_, _ = fmt.Fprintf(&out, "**Result contains:** %s\n\n", params.Result)
	}
	if params.MaxCards > 0 {
		_, _ = fmt.Fprintf(&out, "**Cards needed:** at most %d\n\n", params.MaxCards)
	}
	if params.Colors != "" {
		_, _ = fmt.Fprintf(&out, "**Within color identity:** %s\n\n", params.Colors)
	}

	if len(result.Combos) == 0 && result.Total > 0 {
		_, _ = fmt.Fprintf(&out, "No combos left at offset %d: the search matches %d.\n", params.Offset, result.Total)
		return out.String()
	}
	if len(result.Combos) == 0 {
		_, _ = fmt.Fprintf(&out, "No %s-legal combo found.\n", format.Label)
		scope, reason := "known", "no combos yet"
		if format != formats.Commander() {
			// The card may well have combos that are legal in other formats.
			scope, reason = format.Label+"-legal", "no combo legal in this format"
		}
		for _, card := range result.UnmatchedCards {
			_, _ = fmt.Fprintf(&out, "- %q matches no card in any %s combo: "+
				"check the spelling, or the card has %s.\n", card, scope, reason)
		}
		return out.String()
	}

	if result.PartialNames {
		out.WriteString("⚠️ No combo uses cards with exactly these names. " +
			"These combos use cards whose names contain the given text.\n\n")
	}
	shown, last := strconv.Itoa(len(result.Combos)), params.Offset+len(result.Combos)
	if params.Offset > 0 {
		shown = fmt.Sprintf("%d to %d", params.Offset+1, last)
	}
	_, _ = fmt.Fprintf(&out, "Showing %s of %d %s-legal combos, most popular first.\n",
		shown, result.Total, format.Label)
	writeFormatNotes(&out, result.Combos, format)

	for i := range result.Combos {
		writeComboDetails(&out, i+1, &result.Combos[i])
	}
	if last < result.Total {
		_, _ = fmt.Fprintf(&out, "\n%d more combos match: repeat the search with offset %d.\n", result.Total-last, last)
	}
	out.WriteString("\n*Source: Commander Spellbook. " + lowestBracketNote() + "*\n")
	return out.String()
}

// lowestBracketNote explains the bracket that facts shows.
func lowestBracketNote() string {
	return "The lowest bracket of a combo can depend on a judgement call: the combo's page and " +
		"`estimate_bracket` tell."
}

// writeFormatNotes says what the legality of the combos covers and where their popularity comes from.
// Commander Spellbook derives a combo's legality from its named cards and ignores its open card slots.
func writeFormatNotes(out *strings.Builder, combos []Variant, format formats.Format) {
	_, _ = fmt.Fprintf(
		out,
		"Every named card is legal in %s, so there is no need to check them one by one.\n",
		format.Label,
	)
	if slices.ContainsFunc(combos, func(combo Variant) bool { return len(combo.Requires) > 0 }) {
		_, _ = fmt.Fprintf(out, "Entries marked \"any card of this kind\" are open slots. "+
			"Their legality is not checked: make sure the card you pick is legal in %s.\n", format.Label)
	}
	if format != formats.Commander() {
		_, _ = fmt.Fprintf(
			out,
			"Popularity counts Commander decks on EDHREC and says nothing about %s.\n",
			format.Label,
		)
	}
}

// writeComboDetails writes everything needed to play a combo.
func writeComboDetails(out *strings.Builder, number int, combo *Variant) {
	_, _ = fmt.Fprintf(out, "\n## %d. %s\n\n", number, combo.LinkedName())
	_, _ = fmt.Fprintf(out, "**Result:** %s\n", combo.Results())

	out.WriteString("**Needs:**\n")
	for i := range combo.Uses {
		_, _ = fmt.Fprintf(out, "- %s\n", combo.Uses[i].describe())
	}
	for _, template := range combo.Requires {
		_, _ = fmt.Fprintf(out, "- %s (any card of this kind)\n",
			withQuantity(template.Template.Name, template.Quantity))
	}
	if combo.ManaNeeded != "" {
		_, _ = fmt.Fprintf(out, "- Mana: %s\n", combo.ManaNeeded)
	}
	for _, prerequisites := range []string{combo.EasyPrerequisites, combo.NotablePrerequisites} {
		for _, line := range nonEmptyLines(prerequisites) {
			_, _ = fmt.Fprintf(out, "- %s\n", line)
		}
	}

	out.WriteString("\n**Steps:**\n")
	for i, step := range nonEmptyLines(combo.Description) {
		_, _ = fmt.Fprintf(out, "%d. %s\n", i+1, step)
	}
	_, _ = fmt.Fprintf(out, "\n%s\n", combo.facts())
}

// cardNames joins the names of the combo's cards and card slots.
func (v *Variant) cardNames() string {
	names := make([]string, 0, len(v.Uses)+len(v.Requires))
	for i := range v.Uses {
		names = append(names, withQuantity(v.Uses[i].Card.Name, v.Uses[i].Quantity))
	}
	for _, template := range v.Requires {
		names = append(names, "["+withQuantity(template.Template.Name, template.Quantity)+"]")
	}
	return strings.Join(names, " + ")
}

// Results joins the names of what the combo produces.
func (v *Variant) Results() string {
	names := make([]string, len(v.Produces))
	for i, produced := range v.Produces {
		names[i] = produced.Feature.Name
	}
	return strings.Join(names, ", ")
}

// LinkedName renders the card names as a Markdown link to the combo's page.
func (v *Variant) LinkedName() string {
	return fmt.Sprintf("[%s](%s%s/)", v.cardNames(), comboPageURL, v.ID)
}

// facts renders the combo's metadata on one line.
func (v *Variant) facts() string {
	facts := []string{"Color identity: " + v.Identity}
	if v.Popularity > 0 {
		facts = append(facts, fmt.Sprintf("In %d EDHREC decks", v.Popularity))
	}
	if v.Bracket >= bracketExhibition && v.Bracket <= bracketUnlimited {
		facts = append(facts, "Lowest bracket: "+officialBracketName(v.Bracket))
	}
	return strings.Join(facts, " · ")
}

// describe renders a card with its starting zones and required state, such as
// "Isochron Scepter (battlefield)".
func (u *CardUse) describe() string {
	var details []string
	switch len(u.ZoneLocations) {
	case 0:
	case len(zoneNames()):
		details = append(details, "any zone")
	default:
		zones := make([]string, len(u.ZoneLocations))
		for i, code := range u.ZoneLocations {
			zones[i] = zoneName(code)
		}
		details = append(details, strings.Join(zones, " or "))
	}
	if u.MustBeCommander {
		details = append(details, "must be your commander")
	}
	for _, state := range []string{
		u.BattlefieldCardState, u.ExileCardState, u.LibraryCardState, u.GraveyardCardState,
	} {
		if state != "" {
			details = append(details, state)
		}
	}

	name := withQuantity(u.Card.Name, u.Quantity)
	if len(details) == 0 {
		return name
	}
	return name + " (" + strings.Join(details, ", ") + ")"
}

func zoneNames() map[string]string {
	return map[string]string{
		"H": "hand", "B": "battlefield", "C": "command zone", "E": "exile", "G": "graveyard", "L": "library",
	}
}

func zoneName(code string) string {
	if name, ok := zoneNames()[code]; ok {
		return name
	}
	return code
}

func withQuantity(name string, quantity int) string {
	if quantity > 1 {
		return fmt.Sprintf("%dx %s", quantity, name)
	}
	return name
}

func nonEmptyLines(text string) []string {
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
