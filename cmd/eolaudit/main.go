// Command eolaudit scans a repository for declared dependencies, checks them
// against deprecation and end-of-life data sources, and (in GitHub Actions)
// keeps a report issue up to date.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/amirparsadd/eolaudit/internal/checks"
	"github.com/amirparsadd/eolaudit/internal/config"
	"github.com/amirparsadd/eolaudit/internal/eol"
	"github.com/amirparsadd/eolaudit/internal/ghissue"
	"github.com/amirparsadd/eolaudit/internal/report"
	"github.com/amirparsadd/eolaudit/internal/scan"
	"github.com/amirparsadd/eolaudit/internal/verdict"
)

const version = "0.1.0"

func main() {
	var (
		dir         = flag.String("dir", ".", "repository directory to scan")
		cfgPath     = flag.String("config", "", "path to .eolaudit.yml (default: look in the scan directory)")
		warnDays    = flag.Int("warn-days", -1, "days before end-of-life to warn (default 90)")
		failOn      = flag.String("fail-on", "", "exit non-zero when findings reach this severity: error, warn or info (default error)")
		format      = flag.String("format", "text", "output format: text or json")
		noIssue     = flag.Bool("no-issue", false, "never create or update the report issue")
		issueTitle  = flag.String("issue-title", "", "report issue title")
		issueLabel  = flag.String("issue-label", "", "report issue label")
		eolAPI      = flag.String("endoflife-api", "", "mirror of the endoflife.date API")
		showVersion = flag.Bool("version", false, "print the version and exit")
	)
	flag.Parse()
	if *showVersion {
		fmt.Println("eolaudit", version)
		return
	}

	explicit := *cfgPath
	if explicit == "" {
		explicit = os.Getenv("EOLAUDIT_CONFIG")
	}
	cfg, cfgFile, err := config.Load(*dir, explicit)
	if err != nil {
		fmt.Fprintln(os.Stderr, "eolaudit:", err)
		os.Exit(2)
	}

	warn := 90
	if cfg.WarnDays != nil {
		warn = *cfg.WarnDays
	}
	if *warnDays >= 0 {
		warn = *warnDays
	}
	failOnVal := *failOn
	if failOnVal == "" {
		failOnVal = cfg.FailOn
	}
	if failOnVal == "" {
		failOnVal = "error"
	}
	title := *issueTitle
	if title == "" {
		title = cfg.Issue.Title
	}
	label := *issueLabel
	if label == "" {
		label = cfg.Issue.Label
	}
	api := *eolAPI
	if api == "" {
		api = cfg.EndoflifeAPI
	}
	noIssueVal := *noIssue || (cfg.NoIssue != nil && *cfg.NoIssue)

	if cfgFile != "" {
		fmt.Fprintf(os.Stderr, "eolaudit: using config %s\n", cfgFile)
	}

	audits, err := config.NormalizeAudits(cfg.Audits)
	if err != nil {
		fmt.Fprintln(os.Stderr, "eolaudit:", err)
		os.Exit(2)
	}

	deps := scan.Scan(*dir)
	fmt.Fprintf(os.Stderr, "eolaudit: found %d dependency declaration(s)\n", len(deps))

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	runner := &checks.Runner{EOL: eol.NewClient(api), WarnDays: warn, Audits: audits}
	findings := runner.Run(ctx, deps)

	ignores := make([]verdict.Ignore, 0, len(cfg.Ignore))
	for _, ig := range cfg.Ignore {
		ignores = append(ignores, verdict.Ignore(ig))
	}
	findings = verdict.Apply(findings, ignores)

	md := report.Markdown(findings, time.Now())
	if *format == "json" {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(findings)
	} else {
		fmt.Println(md)
		if sum := os.Getenv("GITHUB_STEP_SUMMARY"); sum != "" {
			if f, err := os.OpenFile(sum, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
				_, _ = f.WriteString(md)
				_ = f.Close()
			}
		}
	}

	if !noIssueVal {
		client := ghissue.FromEnv()
		if client != nil {
			client.Title = title
			client.Label = label
			client.CloseOnClean = cfg.Issue.CloseOnClean == nil || *cfg.Issue.CloseOnClean
			if err := client.Sync(ctx, md, len(findings)); err != nil {
				fmt.Fprintln(os.Stderr, "eolaudit: issue update failed:", err)
			} else {
				fmt.Fprintln(os.Stderr, "eolaudit: report issue up to date")
			}
		}
	}

	if shouldFail(failOnVal, findings) {
		os.Exit(1)
	}
}

func shouldFail(failOn string, findings []verdict.Finding) bool {
	rank := map[string]int{"error": 0, "warn": 1, "info": 2}
	threshold, ok := rank[strings.ToLower(failOn)]
	if !ok {
		threshold = 0
	}
	for _, f := range findings {
		if rank[string(f.Severity)] <= threshold {
			return true
		}
	}
	return false
}
