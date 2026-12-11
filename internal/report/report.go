// Package report renders findings as Markdown.
package report

import (
	"fmt"
	"strings"
	"time"

	"github.com/amirparsadd/eolaudit/internal/verdict"
)

var severityEmoji = map[verdict.Severity]string{
	verdict.SevError: "🔴",
	verdict.SevWarn:  "🟡",
	verdict.SevInfo:  "⚪️",
}

// Markdown renders the findings table plus a header. It is used for the
// GitHub issue body, the step summary and stdout.
func Markdown(findings []verdict.Finding, now time.Time) string {
	var b strings.Builder
	b.WriteString("## eolaudit report\n\n")
	b.WriteString(fmt.Sprintf("_%d finding(s), generated %s_\n\n",
		len(findings), now.UTC().Format("2006-01-02 15:04 UTC")))
	if len(findings) == 0 {
		b.WriteString("Everything checked is supported and actively maintained. 🎉\n")
		return b.String()
	}
	b.WriteString("| | Verdict | Dependency | Location | Details |\n")
	b.WriteString("|---|---------|------------|----------|---------|\n")
	for _, f := range findings {
		loc := f.File
		if f.Line > 0 {
			loc = fmt.Sprintf("%s:%d", f.File, f.Line)
		}
		what := f.String()
		details := f.Message
		if f.Evidence != "" && !strings.Contains(details, f.Evidence) {
			if details == "" {
				details = f.Evidence
			} else {
				details += " — " + f.Evidence
			}
		}
		fmt.Fprintf(&b, "| %s | %s | `%s` | `%s` | %s |\n",
			severityEmoji[f.Severity], f.Verdict, what, loc, details)
	}
	return b.String()
}

// SummaryLine renders the one-line totals used for the issue comment.
func SummaryLine(findings []verdict.Finding) string {
	var errN, warnN, infoN int
	for _, f := range findings {
		switch f.Severity {
		case verdict.SevError:
			errN++
		case verdict.SevWarn:
			warnN++
		default:
			infoN++
		}
	}
	return fmt.Sprintf("%d error(s), %d warning(s), %d info", errN, warnN, infoN)
}

// HasError reports whether any finding is error-severity.
func HasError(findings []verdict.Finding) bool {
	for _, f := range findings {
		if f.Severity == verdict.SevError {
			return true
		}
	}
	return false
}
