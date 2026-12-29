// Package decklist holds a deck in a site-neutral shape, so tools that check a deck do not care
// which deck site it came from.
package decklist

// Card is a decklist entry.
type Card struct {
	Name     string
	Quantity int
}

// Deck is a published deck, split into the parts that deck checks tell apart. Cards that are not
// part of the deck, such as a maybeboard or tokens, are left out.
type Deck struct {
	Name string
	// Format is the deck site's name for the format, such as "commander" or "Modern".
	Format string
	// FormatName is the format's name in package formats, or "" if the site's format is not one of them.
	FormatName string
	Commanders []Card
	// Main is the main deck without the commanders.
	Main []Card
	// Companions and SignatureSpells are played from outside the main deck. Not every site tells
	// them apart from other cards.
	Companions      []Card
	SignatureSpells []Card
	// Sideboard holds the cards a player may swap in between games. A companion is in it as well.
	Sideboard []Card
}
