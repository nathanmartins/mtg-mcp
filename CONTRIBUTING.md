# Contributing

This is a personal project for Magic: The Gathering deckbuilding help, Commander first.
Contributions, suggestions, and bug reports are welcome!

AI tools are welcome, but every contribution is credited to its human author, with no AI attribution or references.
See the [AI Usage Policy](AI_USAGE.md).

Repository rules for agents and humans are in [AGENTS.md](AGENTS.md).

## Quick Start with Makefile

The project includes a Makefile with common development tasks (compatible with macOS and Linux):

```bash
# View all available commands
make help

# Run all checks (format, lint, unit tests)
make check

# Build the binary for this machine (cross-compile: make build GOOS=linux GOARCH=amd64)
make build

# Run unit tests (fast)
make test-unit

# Run all tests including E2E
make test

# Run tests with coverage report
make test-coverage

# Format and lint code
make fmt lint

# Run CI pipeline locally
make ci
```

**Common Makefile Commands:**

| Command                      | Description                                        |
|------------------------------|----------------------------------------------------|
| `make help`                  | Show all available commands                        |
| `make build`                 | Build the binary for this machine                  |
| `make test-unit`             | Run unit tests only (fast, skips E2E)              |
| `make test-e2e`              | Run E2E tests only                                 |
| `make test`                  | Run all tests (unit + E2E)                         |
| `make test-coverage`         | Generate HTML coverage report                      |
| `make test-coverage-cli`     | Show coverage in terminal                          |
| `make update-coverage-badge` | Update coverage badge in README with proper colors |
| `make bench`                 | Run benchmarks                                     |
| `make fmt`                   | Format Go code                                     |
| `make lint`                  | Run all linters                                    |
| `make check`                 | Run fmt + lint + test-unit                         |
| `make ci`                    | Run full CI pipeline locally                       |
| `make clean`                 | Clean build artifacts                              |
| `make deps`                  | Download dependencies                              |
| `make tidy`                  | Tidy go.mod                                        |
| `make docker-build`          | Build the stdio (distroless) Docker image          |
| `make docker-run`            | Smoke-test the stdio image (`--version`)           |
| `make docker-proxy`          | Run the mcp-proxy HTTP service via Compose         |

## Running Tests

The project includes comprehensive unit tests with good coverage:

```bash
# Run unit tests (E2E tests are excluded unless the e2e build tag is set)
go test -v ./...

# Run tests with coverage
go test -v -coverprofile=coverage.out -covermode=atomic ./...

# View coverage report
go tool cover -html=coverage.out

# Show the server's log output while debugging a test (silenced by default)
MTG_MCP_TEST_LOGS=1 go test -v -run TestHandleValidateDeck ./internal/mtgserver/
```

## End-to-End (E2E) Tests

E2E tests validate the integration with real external APIs (Scryfall, EDHREC, Moxfield, Archidekt,
Commander Spellbook, WotC rules).
They sit behind the `e2e` build tag, so `go test ./...` never calls the real APIs. Run them now and then, not on
every change, to avoid hammering the upstream services. They test:

- Real API connectivity and response formats
- Data structure validation with actual API responses
- Card name sanitization with real EDHREC endpoints
- Moxfield deck fetching and search
- Scryfall card queries and pricing

**Running E2E Tests Locally:**

```bash
# Run all tests including E2E
go test -tags e2e -v -timeout 5m ./...

# Run only E2E tests (same as make test-e2e)
go test -tags e2e -v -run E2E -timeout 5m ./...
```

**Running E2E Tests via GitHub Actions:**

E2E tests can be triggered manually through the GitHub Actions workflow:

1. Go to the "Actions" tab in the repository
2. Select "E2E Tests & Coverage" workflow
3. Click "Run workflow"
4. View test results, coverage, and logs

The workflow:

- Runs unit tests first for quick validation
- Runs all tests including E2E (with `-tags e2e`)
- Generates coverage badge and auto-commits to README
- Has a 15-minute timeout to accommodate API calls
- Uploads test logs as artifacts for debugging
- Only runs when manually triggered (not on push/PR)

**E2E Test Files:**

- `archidekt/e2e_test.go` - Archidekt API integration tests
- `edhrec/e2e_test.go` - EDHREC API integration tests
- `moxfield/e2e_test.go` - Moxfield API integration tests
- `rules/e2e_test.go` - Comprehensive Rules fetch integration tests
- `spellbook/e2e_test.go` - Commander Spellbook API integration tests
- `httpx/json_v2_e2e_test.go` - checks `encoding/json/v2` decodes real responses like v1
- `internal/mtgserver/scryfall_e2e_test.go` and `scryfall_image_e2e_test.go` - Scryfall API integration tests
- `internal/mtgserver/tools_e2e_test.go` - calls every MCP tool and reads every resource against the live APIs
  (a test fails when a registered tool has no e2e case)

**Note:** E2E tests make real API calls and are subject to:

- API rate limits
- Network latency
- External API availability
- Potential API changes

## Linting

The project uses golangci-lint for code quality checks:

```bash
# Run linter
golangci-lint run

# Run linter with auto-fix
golangci-lint run --fix
```

## Adding New Tools

1. For a new upstream API, add a client package at the top level (`edhrec` is a small example).
   Give it a `Client` with a `BaseURL` field and a `NewClient()` for production, and hold it on `Server`.
   Fetch through `httpx.GetJSON`, which adds a request timeout, typed status errors and `encoding/json/v2` decoding.
   Unit tests point a `&Client{BaseURL: server.URL}` at an `httptest` server, so they never call the real API.
2. Define the tool with `mcp.NewTool()` in `internal/mtgserver/server.go`.
   Use `registerTools()` or the matching per-source `register*Tools()` helper.
3. Create a handler in the matching file of `internal/mtgserver`, reading arguments with the helpers in `toolargs.go`:

   ```go
   func (s *Server) handleToolName(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error)
   ```

4. Register it with `mcpServer.AddTool()` and add its name to the expected list in `server_test.go`.
5. Write unit tests next to the code: client tests in the client package, handler tests in `internal/mtgserver`.

## Adding New Resources

1. Define the resource in `registerResources()` in `internal/mtgserver/server.go` using `mcp.NewResource()`
2. Create a handler function with a signature:

   ```go
   func (s *Server) handleResourceName(ctx context.Context, request mcp.ReadResourceRequest) ([]mcp.ResourceContents, error)
   ```

3. Register with `mcpServer.AddResource()`
4. Write unit tests for the resource handler

## Continuous Integration

The project uses GitHub Actions with two main workflows:

**CI Workflow** (runs on push/PR):

- **Build**: Compiles the project for Linux/amd64
- **Test**: Runs unit tests (E2E tests are excluded by the `e2e` build tag)
- **Lint**: Runs golangci-lint for code quality checks
- Fast feedback loop for development (skips E2E tests)

**E2E Tests & Coverage Workflow** (manual trigger only):

- **Unit Tests**: Runs all unit tests first
- **E2E Tests**: Runs full test suite including real API calls to Scryfall, EDHREC, and Moxfield
- **Coverage**: Generates a coverage report from the full test suite
- **Badge Generation**: Updates README with current coverage percentage
- **Auto-commit**: Commits badge changes automatically
- **Artifacts**: Uploads test logs for debugging (7-day retention)
- **Timeout**: 15 minutes to accommodate external API calls
- Uses [tj-actions/coverage-badge-go](https://github.com/tj-actions/coverage-badge-go)
- Thresholds: Green ≥80%, Yellow ≥60%, Red <60%
- Triggered via GitHub Actions UI → "E2E Tests & Coverage" → "Run workflow"

**Release Workflow** (manual trigger only):

- Refreshes the Nix `vendorHash` and runs CI, then tags the next version and publishes it with GoReleaser.
- The release has archives for Linux, macOS and Windows, an SBOM per archive and a provenance attestation.
  It also pushes the stdio and proxy images to `ghcr.io/nathanmartins/mtg-mcp`, with their own SBOM and provenance.
- The version comes from the commit types since the last tag: `type!:` bumps the major, `feat` the minor,
  `fix` or `perf` the patch; other types alone cut no release.
- Give a version, such as `v4.3.0`, to tag that instead.
- Triggered via GitHub Actions UI → "Release" → "Run workflow".
  Don't push tags by hand: a tag pushed before the Nix job lands can fail `nix build`.
