package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/RobertCXC/FaCai/src/internal/screener"
)

type stubMarketProvider struct {
	ashareErr error
	usErr     error
}

func (s *stubMarketProvider) FetchAShareSnapshots(_ context.Context, _ float64, _ bool) ([]screener.AShareCandidate, string, error) {
	if s.ashareErr != nil {
		return nil, "", s.ashareErr
	}
	return []screener.AShareCandidate{}, "stub_ashare", nil
}

func (s *stubMarketProvider) FetchAShareDaily(_ context.Context, _ string, _ int, _ bool) ([]screener.Bar, string, error) {
	return []screener.Bar{}, "stub_daily", nil
}

func (s *stubMarketProvider) FetchUSSnapshots(_ context.Context, _ string, _ int) ([]screener.USCandidate, string, error) {
	if s.usErr != nil {
		return nil, "", s.usErr
	}
	return []screener.USCandidate{}, "stub_us", nil
}

func (s *stubMarketProvider) FetchUSDailyBatch(_ context.Context, _ []string, _ string, _ int) (map[string][]screener.Bar, string, error) {
	return map[string][]screener.Bar{}, "stub_yf", nil
}

func TestParseCLIMode(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		want      string
		wantErr   bool
		wantIsErr error
	}{
		{name: "no flags starts server", args: nil, want: ""},
		{name: "ashare flag", args: []string{"-a"}, want: screener.MarketAShare},
		{name: "us flag", args: []string{"-u"}, want: screener.MarketUS},
		{name: "both flags rejected", args: []string{"-a", "-u"}, wantErr: true},
		{name: "extra positional arg rejected with -a", args: []string{"-a", "extra"}, wantErr: true},
		{name: "extra positional arg rejected with -u", args: []string{"-u", "extra"}, wantErr: true},
		{name: "unknown flag rejected", args: []string{"-z"}, wantErr: true},
		{name: "help flag returns ErrHelp", args: []string{"-h"}, wantErr: true, wantIsErr: flag.ErrHelp},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			got, err := parseCLIMode(tc.args, &stderr)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil (mode=%q)", got)
				}
				if tc.wantIsErr != nil && !errors.Is(err, tc.wantIsErr) {
					t.Fatalf("expected error %v, got %v", tc.wantIsErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got mode %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRunCLIOutputsBatchJSONAndIsStateless(t *testing.T) {
	for _, mkt := range []string{screener.MarketAShare, screener.MarketUS} {
		t.Run(mkt, func(t *testing.T) {
			tmpDir := t.TempDir()
			origWD, err := os.Getwd()
			if err != nil {
				t.Fatalf("getwd: %v", err)
			}
			if err := os.Chdir(tmpDir); err != nil {
				t.Fatalf("chdir: %v", err)
			}
			defer func() { _ = os.Chdir(origWD) }()

			var stdout, stderr bytes.Buffer
			if err := runCLI(context.Background(), mkt, &stubMarketProvider{}, &stdout, &stderr); err != nil {
				t.Fatalf("runCLI(%s) error: %v", mkt, err)
			}

			var out screener.BatchOutput
			if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
				t.Fatalf("stdout is not valid BatchOutput JSON: %v\nstdout=%s", err, stdout.String())
			}

			if out.Market != mkt {
				t.Fatalf("out.Market=%q, want %q", out.Market, mkt)
			}
			infos := screener.ListStrategies(mkt)
			wantStrats := make([]string, 0, len(infos))
			for _, info := range infos {
				wantStrats = append(wantStrats, info.ID)
			}
			if !slices.Equal(out.Strategies, wantStrats) {
				t.Fatalf("out.Strategies=%v, want %v", out.Strategies, wantStrats)
			}
			if len(out.Runs) != len(wantStrats) {
				t.Fatalf("len(out.Runs)=%d, want %d", len(out.Runs), len(wantStrats))
			}
			if strings.TrimSpace(stderr.String()) == "" {
				t.Fatalf("expected progress logs on stderr, got empty")
			}

			// Verify stateless execution: no data/ directory or database created.
			if _, err := os.Stat(filepath.Join(tmpDir, "data")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("expected no data directory to be created, stat err=%v", err)
			}
		})
	}
}

func TestRunCLIErrorLeavesStdoutEmpty(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := runCLI(context.Background(), screener.MarketAShare, &stubMarketProvider{
		ashareErr: errors.New("upstream down"),
	}, &stdout, &stderr)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if stdout.Len() != 0 {
		t.Fatalf("expected empty stdout on error, got %q", stdout.String())
	}
}
