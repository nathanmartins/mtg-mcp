package moxfield

import (
	"encoding/json/v2"
	"reflect"
	"testing"

	"github.com/nathanmartins/mtg-mcp/v4/internal/decklist"
)

// TestDecklist reads a deck in the API's shape with every board filled.
func TestDecklist(t *testing.T) {
	t.Parallel()
	const body = `{
		"name": "Test Deck", "format": "commander",
		"commanders": {
			"Krark, the Thumbless": {"quantity": 1, "card": {"name": "Krark, the Thumbless"}},
			"Sakashima of a Thousand Faces": {"quantity": 1, "card": {"name": "Sakashima of a Thousand Faces"}}
		},
		"mainboard": {
			"Island": {"quantity": 12, "card": {"name": "Island"}},
			"Dead // Gone": {"quantity": 1, "card": {"name": "Dead // Gone"}}
		},
		"companions": {"Jegantha, the Wellspring": {"quantity": 1, "card": {"name": "Jegantha, the Wellspring"}}},
		"signatureSpells": {"Crop Rotation": {"quantity": 1, "card": {"name": "Crop Rotation"}}},
		"sideboard": {"Jegantha, the Wellspring": {"quantity": 1, "card": {"name": "Jegantha, the Wellspring"}}},
		"maybeboard": {"Sol Ring": {"quantity": 1, "card": {"name": "Sol Ring"}}},
		"attractions": {"Bounce Chamber": {"quantity": 1, "card": {"name": "Bounce Chamber"}}},
		"stickers": {"Trained Blessed Mind": {"quantity": 1, "card": {"name": "Trained Blessed Mind"}}},
		"tokens": [{"name": "Goblin"}]
	}`
	var deck Deck
	if err := json.Unmarshal([]byte(body), &deck); err != nil {
		t.Fatalf("decoding the fixture: %v", err)
	}

	want := decklist.Deck{
		Name: testDeckName, Format: testFormatCommander, FormatName: testFormatCommander,
		Commanders: []decklist.Card{
			{Name: "Krark, the Thumbless", Quantity: 1}, {Name: "Sakashima of a Thousand Faces", Quantity: 1},
		},
		Main:            []decklist.Card{{Name: "Dead // Gone", Quantity: 1}, {Name: "Island", Quantity: 12}},
		Companions:      []decklist.Card{{Name: "Jegantha, the Wellspring", Quantity: 1}},
		SignatureSpells: []decklist.Card{{Name: "Crop Rotation", Quantity: 1}},
		Sideboard:       []decklist.Card{{Name: "Jegantha, the Wellspring", Quantity: 1}},
	}
	if got := deck.Decklist(); !reflect.DeepEqual(got, want) {
		t.Errorf("Decklist() = %+v\nwant %+v", got, want)
	}
}

const testOathbreaker = "oathbreaker"

func TestDecklistFormat(t *testing.T) {
	t.Parallel()
	for format, want := range map[string][2]string{
		testFormatCommander: {testFormatCommander, testFormatCommander},
		"commanderPrecons":  {testFormatCommander, testFormatCommander},
		testOathbreaker:     {testOathbreaker, testOathbreaker},
		"pauperEdh":         {"pauperEdh", "paupercommander"},
		"custom":            {"custom", ""},
	} {
		deck := Deck{Format: format}
		list := deck.Decklist()
		if got := [2]string{list.Format, list.FormatName}; got != want {
			t.Errorf("format %q is reported as %q, want %q", format, got, want)
		}
	}
}
