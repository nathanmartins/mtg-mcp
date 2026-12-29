# Setup

## Installation

### Prerequisites

- Go 1.27.5 or later
- Internet connection (for Scryfall API and currency conversion)

### Installing with Go

```bash
go install github.com/nathanmartins/mtg-mcp/v4/cmd/mtg-mcp@latest
```

This puts `mtg-mcp` in `$(go env GOPATH)/bin`.
Prebuilt binaries for Linux, macOS and Windows are on the [releases page](https://github.com/nathanmartins/mtg-mcp/releases/latest).

### Building from Source

```bash
# Clone or navigate to the project directory
cd mtg-mcp

# Install dependencies
go mod tidy

# Build the MCP server
go build -o mtg-mcp ./cmd/mtg-mcp
```

The compiled binary `mtg-mcp` is an MCP server for use with Claude Desktop or other MCP clients.

## Usage

### Running as an MCP Server

The server uses stdio transport for communication with MCP clients like Claude Desktop:

```bash
./mtg-mcp
```

Command-line flags:

| Flag | Description |
| ---- | ----------- |
| `--version` | Print the version and exit |
| `--debug` | Enable debug logging |
| `--log-file PATH` | Write the log file to `PATH` (also settable with the `MTG_MCP_LOG_FILE` env var) |
| `--price-market NAME` | Show `cardmarket` or `tcgplayer` prices (also settable with `MTG_MCP_PRICE_MARKET`) |

Logs go to stderr and to a log file; stdout is reserved for the MCP protocol.
By default the log file is `mtg-mcp/mtg-commander-server.log` in the user cache directory.
That is `~/Library/Caches` on macOS, `~/.cache` on Linux and `%LocalAppData%` on Windows.
If the file cannot be opened, the server logs to stderr only and keeps running.

The price market applies to the `show_cards` tool.
Without it, the view goes by the region of the user.
An unknown name stops the server with a message on stderr.

#### Connecting to Claude Desktop

To use this server with Claude Desktop, add the following configuration to your `claude_desktop_config.json`:

**Location:**

- macOS: `~/Library/Application Support/Claude/claude_desktop_config.json`
- Windows: `%APPDATA%\Claude\claude_desktop_config.json`
- Linux: `~/.config/Claude/claude_desktop_config.json`

**Configuration:**

```json
{
  "mcpServers": {
    "mtg-commander": {
      "command": "/absolute/path/to/mtg-mcp/mtg-mcp"
    }
  }
}
```

Replace `/absolute/path/to/mtg-mcp/` with the actual path to the binary.

After adding the configuration, restart Claude Desktop.

#### Connecting to Claude Code (Global Configuration)

To make this server available globally in Claude Code across all projects:

#### Option 1: Using the CLI (Recommended)

```bash
claude mcp add --transport stdio mtg-commander /absolute/path/to/mtg-mcp/mtg-mcp --scope user
```

#### Option 2: Manual Configuration

Edit the global MCP configuration file:

**File location:**

- macOS: `~/.claude/servers.json`
- Windows: `%APPDATA%\ClaudeCode\servers.json`
- Linux: `~/.config/ClaudeCode/servers.json`

**Configuration:**

```json
{
  "mcpServers": {
    "mtg-commander": {
      "command": "/absolute/path/to/mtg-mcp/mtg-mcp",
      "args": [],
      "transport": "stdio"
    }
  }
}
```

**Verify installation:**

```bash
claude mcp list
```

You should see `mtg-commander` in the list of available servers.

### Running with Docker (optional)

Docker is **entirely optional** — everything above (build from source, run
`./mtg-mcp`) keeps working unchanged. The container just saves you from
recompiling the binary on each machine.

Each release publishes the images for amd64 and arm64:

- `ghcr.io/nathanmartins/mtg-mcp:latest` (or `:<version>`): the stdio server.
- `ghcr.io/nathanmartins/mtg-mcp:proxy` (or `:<version>-proxy`): the server behind `mcp-proxy`, over HTTP.

The examples below use a local build, `mtg-mcp:latest`; put the `ghcr.io` name in its place to skip building.
To build it (no local Go toolchain required):

```bash
make docker-build          # builds mtg-mcp:latest (tiny distroless, stdio)
```

Register the image with an MCP client instead of a local binary path:

```json
{
  "mcpServers": {
    "mtg-commander": {
      "command": "docker",
      "args": ["run", "-i", "--rm", "mtg-mcp:latest"],
      "transport": "stdio"
    }
  }
}
```

Or via the CLI:

```bash
claude mcp add --transport stdio mtg-commander -- docker run -i --rm mtg-mcp:latest
```

**Remote connector over HTTP.** To expose the server as a Streamable HTTP
endpoint (e.g. for the claude.ai remote connector), run the `mcp-proxy` service
with Compose:

```bash
make docker-proxy          # or: docker compose up --build
```

This publishes the endpoint on `http://localhost:8080/mcp` (override the port
with `MTG_MCP_PORT`). The proxy runs in stateful mode, which multi-step tool
flows require.
