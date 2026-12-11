// Package eol looks up end-of-life dates for images, runtimes and GitHub
// Actions runner labels using the endoflife.date API.
package eol

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// DefaultAPI is the public endoflife.date API.
const DefaultAPI = "https://endoflife.date/api"

// products maps a docker image name (last path segment) to its
// endoflife.date product.
var products = map[string]string{
	"postgres": "postgresql", "mysql": "mysql", "mariadb": "mariadb",
	"redis": "redis", "valkey": "valkey", "mongo": "mongodb", "node": "nodejs",
	"nginx": "nginx", "python": "python", "php": "php", "ruby": "ruby",
	"golang": "go", "go": "go", "ubuntu": "ubuntu", "debian": "debian",
	"alpine": "alpine", "rockylinux": "rocky", "rocky": "rocky",
	"almalinux": "almalinux", "fedora": "fedora", "rabbitmq": "rabbitmq",
	"elasticsearch": "elasticsearch", "traefik": "traefik", "grafana": "grafana",
	"memcached": "memcached", "erlang": "erlang", "elixir": "elixir",
	"dart": "dart", "clickhouse": "clickhouse", "solr": "solr",
	"couchdb": "couchdb", "influxdb": "influxdb",
	"zookeeper": "zookeeper", "kafka": "kafka", "nats": "nats",
	"prometheus": "prometheus", "consul": "consul", "vault": "vault",
	"openjdk": "openjdk", "swift": "swift", "perl": "perl", "r-base": "r",
	"dotnet": "dotnet", "julia": "julia", "dart-lang": "dart",
}

// runtimeProducts maps a runtime pin kind (dep.Kind as string) to a product.
var runtimeProducts = map[string]string{
	"go": "go", "rust": "rust", "python": "python", "node": "nodejs",
}

var debianCodenames = map[string]string{
	"buster": "10", "bullseye": "11", "bookworm": "12", "trixie": "13",
}

var ubuntuCodenames = map[string]string{
	"bionic": "18.04", "focal": "20.04", "jammy": "22.04", "mantic": "23.10",
	"noble": "24.04",
}

var versionRe = regexp.MustCompile(`^v?(\d+(?:\.\d+){0,3})`)

// Life describes the support status of one release cycle.
type Life struct {
	Product string
	Cycle   string
	EOL     time.Time // zero when the cycle has no end-of-life date
}

type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*f = flexString(s)
		return nil
	}
	*f = flexString(strings.Trim(string(b), `"`))
	return nil
}

type cycle struct {
	Cycle flexString      `json:"cycle"`
	EOL   json.RawMessage `json:"eol"`
}

// Client queries the endoflife.date API and caches results per product.
type Client struct {
	api   string
	http  *http.Client
	mu    sync.Mutex
	cache map[string][]cycle
}

// NewClient returns a Client. An empty api falls back to $EOLAUDIT_EOL_API,
// then to DefaultAPI.
func NewClient(api string) *Client {
	if api == "" {
		api = os.Getenv("EOLAUDIT_EOL_API")
	}
	if api == "" {
		api = DefaultAPI
	}
	return &Client{api: strings.TrimSuffix(api, "/"), http: &http.Client{Timeout: 15 * time.Second}, cache: map[string][]cycle{}}
}

func (c *Client) cycles(ctx context.Context, product string) []cycle {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v, ok := c.cache[product]; ok {
		return v
	}
	var out []cycle
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.api+"/"+product+".json", nil)
	if err == nil {
		if res, doErr := c.http.Do(req); doErr == nil {
			if res.StatusCode == http.StatusOK {
				_ = json.NewDecoder(res.Body).Decode(&out)
			}
			_ = res.Body.Close()
		}
	}
	c.cache[product] = out
	return out
}

// match finds the longest cycle equal to a leading prefix of want.
func (c *Client) match(ctx context.Context, product, want string) *Life {
	if want == "" {
		return nil
	}
	cycles := c.cycles(ctx, product)
	if len(cycles) == 0 {
		return nil
	}
	parts := strings.Split(want, ".")
	for n := len(parts); n >= 1; n-- {
		cand := strings.Join(parts[:n], ".")
		for _, cy := range cycles {
			if string(cy.Cycle) == cand {
				return &Life{Product: product, Cycle: cand, EOL: parseEOL(cy.EOL)}
			}
		}
	}
	return nil
}

// LookupImage returns the support status of repo:tag, or nil when the image
// or tag is not covered.
func (c *Client) LookupImage(ctx context.Context, repo, tag string) *Life {
	name := repo[strings.LastIndex(repo, "/")+1:]
	product, ok := products[name]
	if !ok || tag == "" {
		return nil
	}
	if product == "debian" || product == "ubuntu" {
		codename := strings.SplitN(tag, "-", 2)[0]
		m := debianCodenames
		if product == "ubuntu" {
			m = ubuntuCodenames
		}
		if v, found := m[codename]; found {
			tag = v
		}
	}
	if pv := versionRe.FindStringSubmatch(tag); pv != nil {
		return c.match(ctx, product, pv[1])
	}
	return nil
}

// LookupRuntime returns the support status of a language runtime version
// ("python", "3.11"), or nil when not covered.
func (c *Client) LookupRuntime(ctx context.Context, product, version string) *Life {
	if version == "" {
		return nil
	}
	if v := versionRe.FindStringSubmatch(version); v != nil {
		return c.match(ctx, product, v[1])
	}
	return nil
}

// LookupRunner returns the support status of a GitHub Actions runner label,
// or nil when the label cannot be matched.
func (c *Client) LookupRunner(ctx context.Context, label string) *Life {
	l := strings.ToLower(label)
	for _, sfx := range []string{"-xlarge", "-large", "-arm64", "-arm", "-xl"} {
		l = strings.TrimSuffix(l, sfx)
	}
	var osKey string
	for _, o := range []string{"ubuntu", "macos", "windows"} {
		if strings.HasPrefix(l, o) {
			osKey = o
			break
		}
	}
	if osKey == "" {
		return nil
	}
	m := runnerVersionRe.FindStringSubmatch(l)
	if m == nil {
		return nil
	}
	want := m[1]
	for _, cy := range c.cycles(ctx, "github-actions-runner-images") {
		norm := normalize(string(cy.Cycle))
		if strings.Contains(norm, osKey) && strings.Contains(norm, want) {
			return &Life{Product: "github-actions-runner-images", Cycle: string(cy.Cycle), EOL: parseEOL(cy.EOL)}
		}
	}
	return nil
}

// runnerVersionRe finds the version digits anywhere in a runner label.
var runnerVersionRe = regexp.MustCompile(`(\d+(?:\.\d+)*)`)

func normalize(s string) string {
	s = strings.ToLower(s)
	s = strings.NewReplacer(" ", "", "-", "", "_", "").Replace(s)
	return s
}

func parseEOL(raw json.RawMessage) time.Time {
	s := strings.TrimSpace(string(raw))
	switch s {
	case "", "null", "false":
		return time.Time{}
	case "true":
		return time.Unix(0, 0).UTC()
	}
	var d string
	if err := json.Unmarshal(raw, &d); err != nil {
		return time.Time{}
	}
	t, err := time.Parse("2006-01-02", d)
	if err != nil {
		return time.Time{}
	}
	return t
}
