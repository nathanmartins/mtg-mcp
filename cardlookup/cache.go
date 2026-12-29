package cardlookup

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/BlueMonday/go-scryfall"
)

const (
	// cardCacheTTL follows Scryfall's advice to keep card data for at least a day: prices change
	// once per day, card texts and legalities far less often.
	cardCacheTTL = 24 * time.Hour
	// cardCacheMaxEntries bounds memory use to about 10 MB, at roughly 5 KB per card.
	cardCacheMaxEntries = 2000
)

// Client is a Scryfall client that keeps cards looked up by name in memory. It sits above the
// client's rate limiter, so a remembered card costs neither a request nor the wait for one.
// Searches, rulings and lookups of a certain printing always go to Scryfall.
type Client struct {
	*scryfall.Client

	mu    sync.Mutex
	cards map[string]cachedCard
}

// cachedCard is a card and the time it was fetched.
type cachedCard struct {
	card    scryfall.Card
	fetched time.Time
}

// Wrap returns a Client that keeps the cards client looks up by name in memory.
func Wrap(client *scryfall.Client) *Client {
	return &Client{Client: client, cards: make(map[string]cachedCard)}
}

// GetCardByName answers from memory unless a certain set is requested.
func (c *Client) GetCardByName(
	ctx context.Context,
	name string,
	exact bool,
	opts scryfall.GetCardByNameOptions,
) (scryfall.Card, error) {
	cacheable := opts == (scryfall.GetCardByNameOptions{})
	if cacheable {
		if card, ok := c.recall(name); ok {
			return card, nil
		}
	}

	card, err := c.Client.GetCardByName(ctx, name, exact, opts)
	if err != nil {
		return scryfall.Card{}, fmt.Errorf("get card by name: %w", err)
	}
	if cacheable {
		c.remember(name, card)
		c.remember(card.Name, card)
	}
	return card, nil
}

// GetCardsByIdentifiers requests only the names that are not in memory.
func (c *Client) GetCardsByIdentifiers(
	ctx context.Context,
	identifiers []scryfall.CardIdentifier,
) (scryfall.GetCardsByIdentifiersResponse, error) {
	var known []scryfall.Card
	var missing []scryfall.CardIdentifier
	for _, identifier := range identifiers {
		if card, ok := c.recall(identifier.Name); ok {
			known = append(known, card)
		} else {
			missing = append(missing, identifier)
		}
	}
	if len(missing) == 0 {
		return scryfall.GetCardsByIdentifiersResponse{Data: known}, nil
	}

	resp, err := c.Client.GetCardsByIdentifiers(ctx, missing)
	if err != nil {
		return scryfall.GetCardsByIdentifiersResponse{}, fmt.Errorf("get cards by identifiers: %w", err)
	}
	for _, identifier := range missing {
		if card, ok := cardNamed(resp.Data, identifier.Name); ok {
			c.remember(identifier.Name, card)
		}
	}
	resp.Data = append(resp.Data, known...)
	return resp, nil
}

// cardNamed finds the card with the given full name or, failing that, face name. The full name
// goes first because a face can share its name with another card: Smelt is also a face of
// Smelt // Herd // Saw.
func cardNamed(cards []scryfall.Card, name string) (scryfall.Card, bool) {
	key := Key(name)
	for _, card := range cards {
		if Key(card.Name) == key {
			return card, true
		}
	}
	for _, card := range cards {
		for _, side := range card.CardFaces {
			if Key(side.Name) == key {
				return card, true
			}
		}
	}
	return scryfall.Card{}, false
}

// recall returns the card remembered under name, unless it is too old.
func (c *Client) recall(name string) (scryfall.Card, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.cards[Key(name)]
	if !ok || time.Since(entry.fetched) >= cardCacheTTL {
		return scryfall.Card{}, false
	}
	return entry.card, true
}

// remember stores card under name. A full cache starts over, which needs no bookkeeping and costs
// at most a few repeated lookups.
func (c *Client) remember(name string, card scryfall.Card) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.cards) >= cardCacheMaxEntries {
		clear(c.cards)
	}
	// Round(0) drops the monotonic clock, which stands still while the computer sleeps.
	c.cards[Key(name)] = cachedCard{card: card, fetched: time.Now().Round(0)}
}
