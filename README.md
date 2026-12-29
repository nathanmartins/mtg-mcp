# MTG MCP Server

<!-- markdownlint-disable-next-line MD013 -->
[![CI](https://github.com/nathanmartins/mtg-mcp/actions/workflows/ci.yaml/badge.svg)](https://github.com/nathanmartins/mtg-mcp/actions/workflows/ci.yaml) [![Release](https://github.com/nathanmartins/mtg-mcp/actions/workflows/release.yml/badge.svg)](https://github.com/nathanmartins/mtg-mcp/actions/workflows/release.yml) [![Lint](https://github.com/nathanmartins/mtg-mcp/actions/workflows/lint.yaml/badge.svg)](https://github.com/nathanmartins/mtg-mcp/actions/workflows/lint.yaml) ![Coverage](https://img.shields.io/badge/Coverage-92.8%25-green)

A Model Context Protocol (MCP) server for Magic: The Gathering: card data, rulings, prices, deck importing,
validation and analysis.
It is built around Commander and Pauper Commander, and also covers 60-card formats such as Pauper and Modern.

<!-- markdownlint-disable-next-line MD013 -->
[![Go Reference](https://pkg.go.dev/badge/github.com/nathanmartins/mtg-mcp/v4.svg)](https://pkg.go.dev/github.com/nathanmartins/mtg-mcp/v4) [![License](https://img.shields.io/github/license/nathanmartins/mtg-mcp)](https://github.com/nathanmartins/mtg-mcp/blob/main/LICENSE) [![Release](https://img.shields.io/github/v/release/nathanmartins/mtg-mcp)](https://github.com/nathanmartins/mtg-mcp/releases/latest) [![Go Version](https://img.shields.io/github/go-mod/go-version/nathanmartins/mtg-mcp)](https://github.com/nathanmartins/mtg-mcp/blob/main/go.mod)

## Features

- **Card data** from Scryfall: search, details, rulings, legality in every format, prices and images.
- **Decks** from Moxfield and Archidekt, or pasted: fetch, search, validate against the format's rules.
- **Deck analysis:** card roles against bracket targets, mana base odds, combos one card away, EDHREC
  suggestions, prices and a budget.
- **Meta data** from EDHREC, **combos** from Commander Spellbook, **community tags** and the
  **Comprehensive Rules**.
- **Prompts** that walk through building a Commander deck.

See [Tools, resources and prompts](docs/tools.md) for the full reference and example queries.

## Quick start

```bash
go install github.com/nathanmartins/mtg-mcp/v4/cmd/mtg-mcp@latest
claude mcp add --transport stdio mtg-mcp "$(go env GOPATH)/bin/mtg-mcp" --scope user
```

Prebuilt binaries for Linux, macOS and Windows are on the [releases page](https://github.com/nathanmartins/mtg-mcp/releases/latest).
[Setup](docs/setup.md) covers Claude Desktop, flags, logs and Docker.

## Using the packages

The packages at the module root can be imported by other Go programs, for example
`github.com/nathanmartins/mtg-mcp/v4/deckanalysis` or `github.com/nathanmartins/mtg-mcp/v4/moxfield`.
See the [Go reference](https://pkg.go.dev/github.com/nathanmartins/mtg-mcp/v4) and [Architecture](docs/architecture.md).

## Documentation

- [Tools, resources and prompts](docs/tools.md)
- [Setup](docs/setup.md)
- [Architecture](docs/architecture.md)
- [Contributing](CONTRIBUTING.md)

## License

This project is provided as-is for personal use.

**Note:** This project uses data from Scryfall, which is provided under Wizards of the Coast's Fan Content Policy.
Card data, imagery and the mana symbols in `internal/mtgserver/symbols` are property of Wizards of the Coast.
The MIT License does not cover them.

## Acknowledgments

- [Scryfall](https://scryfall.com) for comprehensive MTG card data
- [Wizards of the Coast](https://magic.wizards.com) for Magic: The Gathering
- [Anthropic](https://anthropic.com) for the Model Context Protocol
- The Commander Rules Committee and Commander Format Panel

## Support

For issues or questions:

- Check Scryfall API status: <https://scryfall.com/docs/api>
- Verify MCP server is running: Check Claude Desktop logs
- Review configuration: Ensure a correct binary path (`mtg-mcp`) in `claude_desktop_config.json`
