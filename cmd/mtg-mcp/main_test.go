package main

import (
	"errors"
	"flag"
	"io"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/nathanmartins/mtg-mcp/v4/logging"
	"github.com/nathanmartins/mtg-mcp/v4/prices"
)

func noEnv(string) string { return "" }

// envOf is an environment with one variable.
func envOf(name, value string) func(string) string {
	return func(key string) string {
		if key == name {
			return value
		}
		return ""
	}
}

func TestParseOptions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		args    []string
		getenv  func(string) string
		want    options
		wantErr bool
	}{
		{name: "defaults", args: nil, getenv: noEnv, want: options{logFile: logging.DefaultFilePath()}},
		{
			name: "double-dash version", args: []string{"--version"}, getenv: noEnv,
			want: options{showVersion: true, logFile: logging.DefaultFilePath()},
		},
		{
			name: "single-dash version", args: []string{"-version"}, getenv: noEnv,
			want: options{showVersion: true, logFile: logging.DefaultFilePath()},
		},
		{
			name: "flags combine in any order", args: []string{"--debug", "--version"}, getenv: noEnv,
			want: options{showVersion: true, debug: true, logFile: logging.DefaultFilePath()},
		},
		{
			name:   "env sets the log file",
			args:   nil,
			getenv: envOf(logFileEnv, testEnvLogFile),
			want:   options{logFile: testEnvLogFile},
		},
		{
			name:   "flag beats env",
			args:   []string{"--log-file", "/tmp/flag.log"},
			getenv: envOf(logFileEnv, testEnvLogFile),
			want:   options{logFile: "/tmp/flag.log"},
		},
		{
			name: "env sets the price market", getenv: envOf(priceMarketEnv, "Cardmarket"),
			want: options{logFile: logging.DefaultFilePath(), priceMarket: prices.Cardmarket},
		},
		{
			name: "price market flag beats env", args: []string{"--price-market", "tcgplayer"},
			getenv: envOf(priceMarketEnv, "cardmarket"),
			want:   options{logFile: logging.DefaultFilePath(), priceMarket: prices.TCGplayer},
		},
		{name: "unknown flag", args: []string{"--bogus"}, getenv: noEnv, wantErr: true},
		{name: "stray argument", args: []string{"serve"}, getenv: noEnv, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseOptions(tt.args, tt.getenv, io.Discard)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseOptions() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("parseOptions() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParseOptionsHelp(t *testing.T) {
	t.Parallel()
	if _, err := parseOptions([]string{"--help"}, noEnv, io.Discard); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("parseOptions(--help) error = %v, want flag.ErrHelp", err)
	}
}

func TestParseOptionsUnknownPriceMarket(t *testing.T) {
	t.Parallel()
	var output strings.Builder
	if _, err := parseOptions(nil, envOf(priceMarketEnv, "ebay"), &output); err == nil {
		t.Fatal("parseOptions() must reject an unknown price market")
	}
	for _, want := range []string{priceMarketEnv, `"ebay"`, "cardmarket or tcgplayer"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("message = %q, want it to name %s", output.String(), want)
		}
	}
}

func TestBuildWithBuildInfo(t *testing.T) {
	t.Parallel()
	const release = "4.3.0"
	vcs := []debug.BuildSetting{
		{Key: "vcs.revision", Value: "abc123"},
		{Key: "vcs.time", Value: "2026-12-29T22:14:25Z"},
	}
	defaults := build{version: "dev", commit: "none", date: "unknown"}
	tests := map[string]struct {
		start build
		info  debug.BuildInfo
		want  build
	}{
		"go install": {
			start: defaults,
			info:  debug.BuildInfo{Main: debug.Module{Version: "v4.3.0"}},
			want:  build{version: release, commit: "none", date: "unknown"},
		},
		"local build": {
			start: defaults,
			info:  debug.BuildInfo{Main: debug.Module{Version: "(devel)"}, Settings: vcs},
			want:  build{version: "dev", commit: "abc123", date: "2026-12-29T22:14:25Z"},
		},
		"ldflags win": {
			start: build{version: release, commit: "5ce0586", date: "2026-12-29"},
			info:  debug.BuildInfo{Main: debug.Module{Version: "v9.9.9"}, Settings: vcs},
			want:  build{version: release, commit: "5ce0586", date: "2026-12-29"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := tt.start.withBuildInfo(&tt.info); got != tt.want {
				t.Errorf("withBuildInfo() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
