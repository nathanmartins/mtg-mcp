package mtgserver

import (
	"regexp"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/server"
)

// TestInstructions checks that the instructions stay short enough to arrive whole, and that every name
// in backticks is a registered tool or a parameter of show_cards.
func TestInstructions(t *testing.T) {
	t.Parallel()
	const maxLength = 2048 // some clients cut instructions after 4096 characters; stay well below
	text := Instructions()
	if len(text) > maxLength {
		t.Errorf("instructions have %d bytes, want at most %d", len(text), maxLength)
	}
	assertContainsAll(t, text,
		"Bracket 1 (Exhibition): theme before power;", "Bracket 2 (Battlecruiser): ", "Bracket 3 (Clash): ",
		"Bracket 4 (High-Power): ", "Bracket 5 (Unlimited): the strongest deck you can build, cEDH included. ",
		"unless they already named one", "Then call `analyze_deck`")

	s, err := New()
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	mcpServer := server.NewMCPServer("test", "0.0.0")
	s.Register(mcpServer)
	params := mcpServer.GetTool("show_cards").Tool.InputSchema.Properties
	for _, match := range regexp.MustCompile("`([^`]+)`").FindAllStringSubmatch(text, -1) {
		if _, isParam := params[match[1]]; !isParam && mcpServer.GetTool(match[1]) == nil {
			t.Errorf("`%s` is neither a registered tool nor a parameter of show_cards", match[1])
		}
	}

	// Clients that drop the instructions still see the tool descriptions.
	description := mcpServer.GetTool("get_edhrec_recommendations").Tool.Description
	if !strings.Contains(description, bracketQuestion()) {
		t.Errorf("get_edhrec_recommendations does not mention the bracket question:\n%s", description)
	}
}
