// Package deckfmt renders decklists in the Markdown layout every deck tool shares.
package deckfmt

import (
	"fmt"
	"strings"
)

// CardGroups sorts deck cards into type buckets for display. The Moxfield and Archidekt deck
// formatters both use it, so the two render mainboards identically.
type CardGroups struct {
	Creatures     []string
	Instants      []string
	Sorceries     []string
	Artifacts     []string
	Enchantments  []string
	Planeswalkers []string
	Lands         []string
	Others        []string
	TotalCards    int
}

// Titles of the type groups. GroupTitles lists them in display order.
const (
	TitleCreatures     = "Creatures"
	TitleInstants      = "Instants"
	TitleSorceries     = "Sorceries"
	TitleArtifacts     = "Artifacts"
	TitleEnchantments  = "Enchantments"
	TitlePlaneswalkers = "Planeswalkers"
	TitleLands         = "Lands"
	TitleOther         = "Other"
)

// GroupTitles returns the titles of all type groups, in the fixed order the deck output uses.
func GroupTitles() []string {
	return []string{
		TitleCreatures, TitleInstants, TitleSorceries, TitleArtifacts,
		TitleEnchantments, TitlePlaneswalkers, TitleLands, TitleOther,
	}
}

// GroupTitle returns the title of the first group matching typeLine. The order matters:
// an artifact creature is a creature, and a land creature is a creature too.
func GroupTitle(typeLine string) string {
	typeLine = strings.ToLower(typeLine)
	switch {
	case strings.Contains(typeLine, "creature"):
		return TitleCreatures
	case strings.Contains(typeLine, "instant"):
		return TitleInstants
	case strings.Contains(typeLine, "sorcery"):
		return TitleSorceries
	case strings.Contains(typeLine, "artifact"):
		return TitleArtifacts
	case strings.Contains(typeLine, "enchantment"):
		return TitleEnchantments
	case strings.Contains(typeLine, "planeswalker"):
		return TitlePlaneswalkers
	case strings.Contains(typeLine, "land"):
		return TitleLands
	default:
		return TitleOther
	}
}

// Add files one card entry under its group.
func (g *CardGroups) Add(typeLine, name string, quantity int) {
	cardLine := fmt.Sprintf("%dx %s", quantity, name)
	g.TotalCards += quantity

	group := g.group(GroupTitle(typeLine))
	*group = append(*group, cardLine)
}

// group returns the entries filed under title.
func (g *CardGroups) group(title string) *[]string {
	switch title {
	case TitleCreatures:
		return &g.Creatures
	case TitleInstants:
		return &g.Instants
	case TitleSorceries:
		return &g.Sorceries
	case TitleArtifacts:
		return &g.Artifacts
	case TitleEnchantments:
		return &g.Enchantments
	case TitlePlaneswalkers:
		return &g.Planeswalkers
	case TitleLands:
		return &g.Lands
	default:
		return &g.Others
	}
}

// Render writes every non-empty group in display order.
func (g *CardGroups) Render(output *strings.Builder) {
	for _, title := range GroupTitles() {
		output.WriteString(formatGroup(title, *g.group(title)))
	}
}

// formatGroup formats a category of cards with a title.
func formatGroup(title string, cards []string) string {
	if len(cards) == 0 {
		return ""
	}

	var output strings.Builder
	_, _ = fmt.Fprintf(&output, "**%s (%d):**\n", title, len(cards))
	for _, c := range cards {
		_, _ = fmt.Fprintf(&output, "- %s\n", c)
	}
	output.WriteString("\n")

	return output.String()
}
