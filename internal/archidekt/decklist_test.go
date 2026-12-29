package archidekt

import (
	"slices"
	"strings"
	"testing"

	"github.com/nathanmartins/mtg-mcp/v4/internal/decklist"
)

// Each case puts one card into a deck whose categories are flagged the way live decks have them.
func TestDecklistPlacesCardsByPrimaryCategory(t *testing.T) {
	t.Parallel()
	const (
		commanders = "commanders"
		mainDeck   = "main"
		companions = "companions"
		sideboard  = "sideboard"
		leftOut    = "left out"
	)
	categories := []Category{
		{Name: archidektCommanderCategory, IsPremier: true, IncludedInDeck: true},
		{Name: archidektSideboardZone, IncludedInDeck: true},
		{Name: archidektMaybeboardZone, IsPremier: true},
		{Name: "Tokens & Extras"},
		{Name: "Stax"},
		{Name: testCreature, IncludedInDeck: true},
	}
	for name, tt := range map[string]struct {
		categories []string
		companion  bool
		want       string
	}{
		"plain card":                      {[]string{testCreature}, false, mainDeck},
		"no category":                     {nil, false, mainDeck},
		"category the deck does not list": {[]string{"Ramp"}, false, mainDeck},
		"second category not included":    {[]string{testCreature, "Stax"}, false, mainDeck},
		"second category is sideboard":    {[]string{testCreature, archidektSideboardZone}, false, mainDeck},
		"commander":                       {[]string{archidektCommanderCategory}, false, commanders},
		"commander with more categories":  {[]string{archidektCommanderCategory, testCreature}, false, commanders},
		"commander candidate":             {[]string{archidektMaybeboardZone, archidektCommanderCategory}, false, leftOut},
		"commander as second category":    {[]string{testCreature, archidektCommanderCategory}, false, mainDeck},
		"sideboard marked as included":    {[]string{archidektSideboardZone, testCreature}, false, sideboard},
		"maybeboard marked as premier":    {[]string{archidektMaybeboardZone, testCreature}, false, leftOut},
		"token":                           {[]string{"Tokens & Extras"}, false, leftOut},
		"companion in the sideboard":      {[]string{archidektSideboardZone, testCreature}, true, companions + sideboard},
		"companion beside the commander":  {[]string{archidektCommanderCategory}, true, companions},
		"companion in the maybeboard":     {[]string{archidektMaybeboardZone}, true, leftOut},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			deck := Deck{Name: "Test", DeckFormat: 3, Categories: categories, Cards: []CardEntry{{
				Quantity: 2, Categories: tt.categories, Companion: tt.companion,
				Card: Card{OracleCard: OracleCard{Name: testSolRing}},
			}}}
			list := deck.Decklist()
			if list.Name != "Test" || list.Format != archidektCommanderCategory || list.FormatName != "commander" {
				t.Errorf("name %q and format %q (%q), want Test and Commander", list.Name, list.Format, list.FormatName)
			}
			want := []decklist.Card{{Name: testSolRing, Quantity: 2}}
			for zone, cards := range map[string][]decklist.Card{
				commanders: list.Commanders, mainDeck: list.Main, companions: list.Companions, sideboard: list.Sideboard,
			} {
				// A companion in the sideboard is in both zones, so want names them together.
				wanted := strings.Contains(tt.want, zone)
				if wanted && !slices.Equal(cards, want) || !wanted && len(cards) > 0 {
					t.Errorf("%s = %v, want the card in %s", zone, cards, tt.want)
				}
			}
		})
	}
}
