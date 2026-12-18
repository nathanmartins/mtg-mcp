//go:build e2e

package mtgserver

import (
	"strings"
	"testing"
)

// TestSearchMoxfieldDecksByCardE2E searches a format without a commander whose Moxfield name differs
// from Scryfall's, so the live search has to accept the mapped name and the output has to map it back.
func TestSearchMoxfieldDecksByCardE2E(t *testing.T) {
	text := callTool(t, registeredE2EServer(t), "search_moxfield_decks",
		map[string]any{paramFormat: "penny", paramCard: testIsland, argLimit: 1.0})
	for _, want := range []string{"**Format:** Penny Dreadful", "**Decks containing the card:** 1", "- **Format:** penny\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("output lacks %q:\n%s", want, text)
		}
	}
}
