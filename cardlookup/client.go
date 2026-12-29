// Package cardlookup finds Scryfall cards by name: it shares one rate limit across the process,
// keeps looked-up cards in memory and resolves whole decklists in batches.
package cardlookup

import (
	"fmt"
	"time"

	"github.com/BlueMonday/go-scryfall"
	"go.uber.org/ratelimit"
)

const (
	// scryfallRequestsPerSecond follows Scryfall's published limits: the search, named,
	// random and collection endpoints this server mostly uses allow two requests per second
	// (other endpoints allow ten). Exceeding them earns HTTP 429 and, if repeated, a network
	// block, so the stricter rate applies to every request.
	scryfallRequestsPerSecond = 2
	// scryfallUserAgent identifies this application, as Scryfall asks API clients to do.
	scryfallUserAgent = "MTG-Commander-MCP-Server/1.0"
)

// scryfallLimiter is shared by every Scryfall client in the process: Scryfall limits by client
// IP, so separate per-client limiters would each allow the full rate and together exceed it.
// WithoutSlack stops idle time from banking a burst of back-to-back requests.
var scryfallLimiter = newScryfallLimiter() //nolint:gochecknoglobals // one limiter per process, see above

// newScryfallLimiter builds the limiter configuration scryfallLimiter uses.
func newScryfallLimiter() ratelimit.Limiter {
	return ratelimit.New(scryfallRequestsPerSecond, ratelimit.Per(time.Second), ratelimit.WithoutSlack)
}

// New returns a caching Scryfall client that respects the shared rate limit.
func New() (*Client, error) {
	client, err := scryfall.NewClient(scryfall.WithLimiter(scryfallLimiter), scryfall.WithUserAgent(scryfallUserAgent))
	if err != nil {
		return nil, fmt.Errorf("create Scryfall client: %w", err)
	}
	return Wrap(client), nil
}
