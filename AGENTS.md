# AGENTS.md

Instructions for AI coding agents working in this repository.
Humans should start with [README.md](README.md); everything here also applies to them.

## Attribution

Follow the [AI Usage Policy](AI_USAGE.md).
Work is credited to the human contributor only.
Never add AI co-author trailers, "Generated with" footers, or mentions of an AI tool to commits, PRs, code or docs.
Do not use tool-named branches.
Do not commit personal agent files (`CLAUDE.md`, `.claude/`, `.cursor/` and similar).
Change this file only when a PR is about agent guidance.

## Project

- Go MCP server for Magic: The Gathering, Commander first, plus 60-card formats; Go version and module path are in `go.mod`.
- `cmd/mtg-mcp` is the entrypoint.
- The module root has importable packages: one client per upstream API (`cardlookup` for Scryfall, `moxfield`,
  `archidekt`, `edhrec`, `spellbook`), plus card rules, prices and deck analysis.
  Their exported API is public: changing it breaks other programs and needs a major version.
- `internal/mtgserver` exposes them as MCP tools and resources.
- To add a tool or resource, follow "Adding New Tools" in [CONTRIBUTING.md](CONTRIBUTING.md).
- Every new tool name goes in the expected list in `internal/mtgserver/server_test.go`.

## Checks

Run these before finishing; CI runs the same ones.

- `make check`: gofmt, golangci-lint (`.golangci.yml`) and unit tests.
- `markdownlint -c .markdownlint.json <files>` for Markdown; lines are at most 120 characters.
- `yamllint .` for YAML.
- Also lint with `--build-tags e2e`, so the E2E test files are checked.

## Rules

- No cgo: keep `CGO_ENABLED=0` for builds, Docker, GoReleaser and CI, and don't add `-race` to CI.
  Linux needs cgo for `-race`; on macOS run `CGO_ENABLED=0 go test -race ./...` locally instead.
- Unit tests use `httptest` servers and never call real APIs.
- E2E tests call real APIs and build only with the `e2e` tag (`make test-e2e`); don't run them routinely.
  Run the whole suite once after adding or changing E2E tests, not only the new ones.
  Keep E2E cases few: Scryfall rate-limits bursts at about 2 requests per second.
- Keep to the `golangci-lint` and markdownlint configs; fix findings instead of adding `nolint` or loosening a rule.
  For Markdown over 120 characters, restructure into shorter sentences, one per line.
- Keep commits small, one concern each, and make sure each one builds, tests and lints cleanly.
- Logs go to stderr and the log file, never stdout: stdout is the MCP stdio transport.
- After changing `go.mod` or `go.sum`, the Nix `vendorHash` in `flake.nix` must change too.
  CI updates it on main after the merge, so a PR can leave it stale.
- Commit messages and PR titles are one-line Conventional Commits, such as `fix(mtgserver): handle empty decklist`.
