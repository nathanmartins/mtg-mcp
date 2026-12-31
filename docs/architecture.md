# Architecture

## Technology Stack

- **Language:** Go 1.27+
- **MCP Framework:** [mark3labs/mcp-go](https://github.com/mark3labs/mcp-go)
- **Card Data API:** [Scryfall API](https://scryfall.com/docs/api)
  via [go-scryfall](https://github.com/BlueMonday/go-scryfall)
- **Currency Conversion:** [Frankfurter API](https://www.frankfurter.app/) (free, no API key)
- **Logging:** [zerolog](https://github.com/rs/zerolog) for structured JSON logging
- **Transport:** stdio (Model Context Protocol)

## Data Sources

1. **Card Data:** Scryfall API
    - Updated daily
    - Complete MTG card database
    - Includes rulings, legalities, and pricing
    - Rate-limited to 2 requests/second, shared by every client in the process
    - Cards looked up by name are kept in memory for up to 24 hours; changes to prices or legalities show up after that

2. **Commander Rules:** Official format rules embedded in server
    - Source: <https://mtgcommander.net>
    - Format managed by Wizards of the Coast

3. **Pricing:**
    - Base prices: Scryfall (USD/EUR)
    - BRL conversion: Real-time exchange rates via Frankfurter API
    - Note: Prices are indicative and may not reflect Brazilian market conditions

4. **Moxfield:** Unofficial API (<https://api.moxfield.com>)
    - Deck data and user profiles
    - Metadata including views, likes, comments
    - Search endpoint lives on a different host (`api2.moxfield.com`) than deck reads
    - Rate limit observed at roughly 11 rapid requests; commander verification is spaced and capped
    - **Note:** No official public API; be respectful of rate limits
    - Contact <support@moxfield.com> for authorized access

5. **Archidekt:** Open public API (<https://archidekt.com/api>)
    - Deck data including full card lists and categories
    - Owner, format, EDH bracket, and view count metadata
    - **Note:** API is open for read access; credit deck creators when publishing data
    - No API key required

6. **EDHREC:** Unofficial JSON endpoints (<https://json.edhrec.com>)
    - Card recommendations and synergies
    - Meta-statistics and popularity data
    - Combo database
    - **Rate limit:** Recommend 1 request/second
    - Cached data (may not be real-time)

7. **Commander Spellbook:** Public API (<https://backend.commanderspellbook.com>)
    - Combo database with steps, prerequisites and brackets
    - No API key required
    - Since version 8 (December 30, 2026) it rates a deck in each bracket: allowed, a judgement call or not allowed
    - Official limits:
      <https://magic.wizards.com/en/news/announcements/commander-brackets-beta-update-december-14-2026>

## Project Structure

- `cmd/mtg-mcp` holds the binary's entrypoint.
- `internal/mtgserver` exposes the packages as MCP tools, resources and prompts.
- The packages at the top level are importable libraries: one client per upstream API, plus the card
  rules, prices and deck analysis behind the tools.
- Each package keeps its tests next to the code: unit tests use `httptest` mocks.
- E2E tests (`e2e_test.go`, `*_e2e_test.go`) call the real APIs and only build with the `e2e` tag.

```text
mtg-mcp/
├── cmd/mtg-mcp/main.go      # Entrypoint: flags, logger, stdio transport
├── internal/mtgserver/      # MCP server: tool, resource and prompt registration and handlers
├── cardlookup/              # Scryfall client: shared rate limit, card cache, batch lookups
├── moxfield/                # Moxfield API client, commander verification, deck formatting
├── archidekt/               # Archidekt API client, deck search, deck formatting
├── edhrec/                  # EDHREC JSON pages client and formatting
├── spellbook/               # Commander Spellbook client and formatting
├── cardtags/                # Scryfall community tags: fetcher, search and cache
├── rules/                   # Comprehensive Rules fetcher, parser and cache
├── deckanalysis/            # Deck analysis: roles, mana base, combos, suggestions, prices, budget
├── cardrules/               # Deck-construction rules for single cards: commanders, partners, copies
├── brackets/                # Commander brackets and their guidance
├── prices/                  # Card prices per marketplace
├── deckstats/               # Draw odds: lands, colors, curve
├── formats/                 # Known formats and what each data source calls them
├── decklist/                # Site-neutral decklist that the deck tools check
├── deckfmt/                 # Decklist grouping shared by the Moxfield and Archidekt formatters
├── httpx/                   # Shared HTTP GET/POST JSON helpers with timeouts and status errors
├── logging/                 # zerolog setup (stderr + log file, never stdout)
├── docker/Dockerfile        # stdio and mcp-proxy images
├── .github/workflows/       # CI, E2E, Release, CD and lint workflows
├── Makefile                 # Build, test, lint and Docker targets
├── docs/                    # Tools reference, setup and this page
├── go.mod / go.sum          # Go module dependencies
├── CONTRIBUTING.md          # Development, tests and adding tools
└── README.md                # Overview and quick start
```

## Limitations

1. **Brazilian Pricing:** Converted from USD using exchange rates. Does not account for:
    - Import taxes and fees
    - Brazilian market supply/demand
    - Local marketplace pricing (LigaMagic, etc.)

2. **Rate Limiting:** Scryfall allows 2 requests per second on the endpoints this server uses (handled by the client)

## Not done yet

- [ ] Direct LigaMagic integration for accurate BRL pricing
- [ ] Price history tracking
