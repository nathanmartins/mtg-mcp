// Command mtg-mcp serves Magic: The Gathering Commander tools over the MCP stdio transport.
package main

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"github.com/mark3labs/mcp-go/server"
	"github.com/nathanmartins/mtg-mcp/v4/internal/mtgserver"
	"github.com/nathanmartins/mtg-mcp/v4/logging"
	"github.com/nathanmartins/mtg-mcp/v4/prices"
)

// errUnexpectedArgs reports positional arguments; the command takes flags only.
var errUnexpectedArgs = errors.New("unexpected arguments")

// Build-time variables injected via -ldflags.
var (
	version   = "dev"
	commit    = "none"
	buildDate = "unknown"
)

// build describes the binary for --version, the log and MCP clients.
type build struct {
	version, commit, date string
}

// withBuildInfo fills in what -ldflags left at its default from the build info Go records, so a
// binary built by go install still names its release. A local build reports its module version as
// "(devel)", which is kept out.
func (b build) withBuildInfo(info *debug.BuildInfo) build {
	if b.version == "dev" {
		if v, ok := strings.CutPrefix(info.Main.Version, "v"); ok {
			b.version = v
		}
	}
	for _, setting := range info.Settings {
		switch {
		case setting.Key == "vcs.revision" && b.commit == "none":
			b.commit = setting.Value
		case setting.Key == "vcs.time" && b.date == "unknown":
			b.date = setting.Value
		}
	}
	return b
}

// logFileEnv overrides the default log file path, for setups such as Docker where passing a
// flag is awkward. The --log-file flag wins over it.
const logFileEnv = "MTG_MCP_LOG_FILE"

// priceMarketEnv sets the marketplace of the prices, like the --price-market flag.
const priceMarketEnv = "MTG_MCP_PRICE_MARKET"

// exitUsage is the conventional exit status for invalid command-line usage, as the flag
// package itself uses.
const exitUsage = 2

// options are the command-line settings.
type options struct {
	showVersion bool
	debug       bool
	logFile     string
	priceMarket prices.Market
}

// parseOptions parses the command-line arguments (without the program name). Errors and
// usage are written to output, so the caller only has to pick the exit code.
func parseOptions(args []string, getenv func(string) string, output io.Writer) (options, error) {
	var opts options
	fs := flag.NewFlagSet("mtg-mcp", flag.ContinueOnError)
	fs.SetOutput(output)
	fs.BoolVar(&opts.showVersion, "version", false, "print the version and exit")
	fs.BoolVar(&opts.debug, "debug", false, "enable debug logging")
	fs.StringVar(&opts.logFile, "log-file", cmp.Or(getenv(logFileEnv), logging.DefaultFilePath()),
		"path of the log file (env "+logFileEnv+")")
	priceMarket := fs.String("price-market", getenv(priceMarketEnv), fmt.Sprintf(
		"marketplace of the prices in the card view and analyze_deck, %s or %s; "+
			"if empty, the view goes by region and analyze_deck shows both (env %s)",
		prices.Cardmarket, prices.TCGplayer, priceMarketEnv))
	if err := fs.Parse(args); err != nil {
		return opts, fmt.Errorf("parse flags: %w", err)
	}
	if fs.NArg() > 0 {
		err := fmt.Errorf("%w: %v", errUnexpectedArgs, fs.Args())
		_, _ = fmt.Fprintln(output, err)
		fs.Usage()
		return opts, err
	}
	market, err := prices.ParseMarket(*priceMarket)
	if err != nil {
		err = fmt.Errorf("--price-market or %s: %w", priceMarketEnv, err)
		_, _ = fmt.Fprintln(output, err)
		return opts, err
	}
	opts.priceMarket = market
	return opts, nil
}

func main() {
	opts, err := parseOptions(os.Args[1:], os.Getenv, os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		os.Exit(0)
	}
	if err != nil {
		os.Exit(exitUsage)
	}

	about := build{version: version, commit: commit, date: buildDate}
	if info, ok := debug.ReadBuildInfo(); ok {
		about = about.withBuildInfo(info)
	}

	// Handled before logger init so --version prints cleanly to stdout.
	if opts.showVersion {
		_, _ = fmt.Fprintf(os.Stdout, "mtg-mcp version %s (commit: %s, built: %s)\n", about.version, about.commit,
			about.date)
		return
	}

	// A missing log file must not stop the server: Init falls back to stderr-only logging.
	logErr := logging.Init(opts.logFile)
	log := logging.Get()
	if logErr != nil {
		log.Warn().Err(logErr).Str("log_file", opts.logFile).Msg("Logging to stderr only")
	}
	if opts.debug {
		logging.SetLevel(logging.LevelDebug)
		log.Debug().Msg("Debug logging enabled")
	}

	log.Info().
		Str("version", about.version).
		Str("commit", about.commit).
		Str("build_date", about.date).
		Msg("Initializing MTG Commander MCP Server")

	mtgServer, err := mtgserver.New(mtgserver.WithPriceMarket(opts.priceMarket))
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to create MTG Commander server")
	}

	mcpServer := server.NewMCPServer(
		"MTG Commander Assistant",
		about.version,         // the build version, so clients and bug reports see the real release
		server.WithRecovery(), // Add panic recovery middleware
		server.WithInstructions(mtgserver.Instructions()),
	)
	mtgServer.Register(mcpServer)

	log.Info().
		Str("transport", "stdio").
		Str("log_file", opts.logFile).
		Msg("Starting MTG Commander MCP Server")

	if serveErr := server.ServeStdio(mcpServer); serveErr != nil {
		log.Fatal().Err(serveErr).Msg("Server error")
	}
}
