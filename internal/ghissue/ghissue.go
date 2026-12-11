// Package ghissue keeps the eolaudit report issue in sync with the latest
// findings: one issue per repository, updated in place, closed when clean.
package ghissue

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// marker identifies "the" report issue even if the title was edited.
const marker = "<!-- eolaudit:report -->"

// DefaultLabel is applied to the report issue so users can filter it.
const DefaultLabel = "eolaudit"

// DefaultTitle is used when the config does not set one.
const DefaultTitle = "eolaudit: end-of-life & deprecation report"

// Client talks to the GitHub REST API.
type Client struct {
	API          string // https://api.github.com
	Repo         string // owner/name
	Token        string
	Label        string
	Title        string
	CloseOnClean bool
}

// FromEnv builds a Client from GitHub Actions environment variables. It
// returns nil when issue creation is not possible (no repo or no token).
func FromEnv() *Client {
	repo := os.Getenv("GITHUB_REPOSITORY")
	if repo == "" {
		return nil
	}
	token := firstEnv("EOLAUDIT_TOKEN", "INPUT_TOKEN", "GITHUB_TOKEN")
	if token == "" {
		return nil
	}
	api := os.Getenv("GITHUB_API_URL")
	if api == "" {
		api = "https://api.github.com"
	}
	return &Client{API: strings.TrimSuffix(api, "/"), Repo: repo, Token: token}
}

func firstEnv(names ...string) string {
	for _, n := range names {
		if v := os.Getenv(n); v != "" {
			return v
		}
	}
	return ""
}

type ghIssue struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	Title  string `json:"title"`
	Body   string `json:"body"`
}

func (c *Client) do(ctx context.Context, method, path string, payload any, out any) error {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.API+"/repos/"+c.Repo+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("github %s %s: %s %s", method, path, res.Status, strings.TrimSpace(string(data)))
	}
	if out != nil {
		return json.NewDecoder(res.Body).Decode(out)
	}
	return nil
}

// find returns the existing report issue, or nil.
func (c *Client) find(ctx context.Context) *ghIssue {
	var issues []ghIssue
	err := c.do(ctx, http.MethodGet,
		"/issues?state=all&per_page=30&labels="+c.label(), nil, &issues)
	if err != nil {
		return nil
	}
	for i := range issues {
		if strings.Contains(issues[i].Body, marker) {
			return &issues[i]
		}
	}
	return nil
}

func (c *Client) label() string {
	if c.Label != "" {
		return c.Label
	}
	return DefaultLabel
}

func (c *Client) title() string {
	if c.Title != "" {
		return c.Title
	}
	return DefaultTitle
}

// Sync creates or updates the report issue. When findings is empty and
// CloseOnClean is set, an open report issue is closed instead.
func (c *Client) Sync(ctx context.Context, body string, findings int) error {
	full := marker + "\n\n" + body
	existing := c.find(ctx)
	if existing == nil {
		if findings == 0 {
			return nil // nothing found, nothing to say
		}
		var created ghIssue
		payload := map[string]any{
			"title":  c.title(),
			"body":   full,
			"labels": []string{c.label()},
		}
		return c.do(ctx, http.MethodPost, "/issues", payload, &created)
	}

	if findings == 0 {
		if !c.CloseOnClean || existing.State != "open" {
			return nil
		}
		if err := c.do(ctx, http.MethodPatch, fmt.Sprintf("/issues/%d", existing.Number),
			map[string]any{"state": "closed"}, nil); err != nil {
			return err
		}
		comment := fmt.Sprintf("All clear on the latest run (%s) — closing until something needs attention again.",
			time.Now().UTC().Format("2006-01-02 15:04 UTC"))
		return c.do(ctx, http.MethodPost, fmt.Sprintf("/issues/%d/comments", existing.Number),
			map[string]any{"body": comment}, nil)
	}

	if err := c.do(ctx, http.MethodPatch, fmt.Sprintf("/issues/%d", existing.Number),
		map[string]any{
			"body":  full,
			"title": c.title(),
			"state": "open",
		}, nil); err != nil {
		return err
	}
	rows := strings.Count(full, "\n| ")
	comment := fmt.Sprintf("Report refreshed at %s — %d finding(s) in the table above.",
		time.Now().UTC().Format("2006-01-02 15:04 UTC"), rows)
	return c.do(ctx, http.MethodPost, fmt.Sprintf("/issues/%d/comments", existing.Number),
		map[string]any{"body": comment}, nil)
}
