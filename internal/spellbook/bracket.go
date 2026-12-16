package spellbook

// BracketTag is Commander Spellbook's one-letter bracket classification of a combo or deck.
type BracketTag string

// The tags the API returns, strongest first; TagBanned lies outside the bracket system.
const (
	TagRuthless   BracketTag = "R"
	TagSpicy      BracketTag = "S"
	TagPowerful   BracketTag = "P"
	TagOddball    BracketTag = "O"
	TagCore       BracketTag = "C"
	TagExhibition BracketTag = "E"
	TagBanned     BracketTag = "B"
)

// Label renders a tag with the official Commander brackets it stands for. The numbers are
// Commander Spellbook's own mapping, BRACKET_RANGE_MAP in src/lib/bracket/brackets.ts of
// github.com/SpaceCowMedia/commander-spellbook-site; the API itself only sends the letter.
func (t BracketTag) Label() string {
	switch t {
	case TagRuthless:
		return "Ruthless (bracket 4+)"
	case TagSpicy:
		return "Spicy (bracket 3 or 4+)"
	case TagPowerful:
		return "Powerful (bracket 3+)"
	case TagOddball:
		return "Oddball (bracket 2 or 3+)"
	case TagCore:
		return "Core (bracket 2+)"
	case TagExhibition:
		return "Exhibition (bracket 1+)"
	case TagBanned:
		return "Banned (not legal in any bracket)"
	default:
		return "unknown tag " + string(t)
	}
}
