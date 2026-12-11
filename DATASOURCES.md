# eolaudit — datasource & architecture plan

eolaudit is a new, standalone project (not part of imgaudit). It ships as a GitHub
Action that a user drops into a workflow file, runs on a cron schedule, scans the
repository for *declared* dependencies (Docker, npm, go.mod, Cargo, Python/uv) plus
the repo's own CI metadata, checks each one against deprecation / end-of-life data
sources, and opens (or updates) a single GitHub issue with the findings.

Design constraints carried over from what made imgaudit's EoL check well-liked:

- **Zero config to start** — sensible defaults, auto-discovery of manifest files.
- **No API keys, no sign-up** — all public endpoints, `GITHUB_TOKEN` only for the issue.
- **Read-only HTTP GETs only** — the Go binary never needs a language toolchain
  (we resolve Go deprecations over the module proxy, not via `go list`).
- **Deterministic, idempotent issue** — one issue, updated in place, closed when clean.
- **Soft-fail on datasource errors** — a flaky upstream never bricks the run; it degrades
  to a note in the report.

---

## 1. Pipeline

```
discover manifests ──▶ parse ──▶ normalize Dependency ──▶ resolve to (product, cycle)
                                                        │
                                                        ▼
                                        datasources (pluggable, concurrent, cached)
                                                        │
                                                        ▼
                                              verdict engine ──▶ report ──▶ issue
```

### Normalized dependency

```go
type Dependency struct {
    Ecosystem string // docker | npm | go | cargo | python | workflow
    Name      string // image, package, module, crate, or runner label
    Version   string // tag / pinned version / semver range
    Source    string // file path
    Line      int
    Direct    bool   // direct dep vs transitive/lockfile-only
}
```

### Verdict model (severity ladder)

| Verdict        | Default severity | Meaning                                                        |
|----------------|------------------|----------------------------------------------------------------|
| `eol`          | error            | Past end-of-life (release/OS/runtime/support window ended)      |
| `eol-soon`     | warn             | EoL within `warn-days` (default 90)                            |
| `deprecated`   | warn             | Maintainer explicitly marked deprecated (message included)      |
| `unsupported`  | warn             | Yanked, archived, quarantined, image no longer maintained       |
| `unpinned`     | info             | `latest` / floating tag — audit-relevant but not an EoL          |
| `stale`        | info (opt-in)    | Heuristic: no release in N years, low-confidence                |

Config can override any verdict's severity, and ignore entries (by name/path/verdict)
suppress findings. Issue is opened only if there is ≥1 non-`info` finding (or `info`
findings if `report-info: true`).

---

## 2. Datasources

### DS-1 — endoflife.date (backbone, reused concept from imgaudit)

- **Endpoint:** `https://endoflife.date/api/v1/products/{product}.json`
  (v0 `/api/{product}.json` also works; v1 adds `support`, richer labels, `releaseDate`.)
- **Auth:** none. **Rate limit:** none published (Cloudflare-fronted, generous). Cache
  one fetch per product per run; support a mirror override env var
  (`EOLAUDIT_EOL_API`) for air-gapped CI, same trick as imgaudit's `IMGAUDIT_EOL_API`.
- **Fields used:** `cycle`, `eol` (ISO date | `false` | `true`), `support` (bool),
  `releaseDate`, `latest`, `latestReleaseDate`.
- **Confidence:** high.
- **Why the backbone:** one API covers every *runtime and OS lifecycle* we need, so
  ecosystem-specific code only has to do *identity mapping* (tag/name → product+cycle).

Product coverage relevant to the six ecosystems:

| Ecosystem            | endoflife.date products                                                                                       |
|----------------------|---------------------------------------------------------------------------------------------------------------|
| Docker base images   | `alpine`, `debian`, `ubuntu`, `rocky`, `almalinux`, `fedora`, `rhel`, `amazon-linux`, `photon`, `windows` — plus the service images map imgaudit already has: `postgres`, `mysql`, `mariadb`, `redis`, `valkey`, `mongo`, `nginx`, `rabbitmq`, `elasticsearch`, `memcached`, `grafana`, `traefik`, `php`, `ruby`, `node`, `python`, `golang`, `erlang`, `elixir`, … |
| npm                  | `nodejs` (from `engines.node`, `.nvmrc`, lockfile resolution)                                                  |
| go.mod               | `go` (the `go`/`toolchain` directive)                                                                          |
| Cargo                | `rust` (rustc channel from `rust-toolchain.toml`; note: rustc supports essentially the current stable only)     |
| requirements/uv      | `python` (from `.python-version`, `requires-python`, CI matrix)                                                 |
| workflow files       | `github-actions-runner-images` (**new product — this alone catches `ubuntu-20.04`/`macos-13` style retirement cliffs**) |

### DS-2 — registry deprecation metadata (per-ecosystem registries)

These are the *authoritative, maintainer-written* deprecation signals. One packument
fetch per dependency.

#### npm — `registry.npmjs.org`

- **Endpoint:** `GET https://registry.npmjs.org/{pkg}` with
  `Accept: application/vnd.npm.install-v1+json` (abbreviated packument — small, and it
  *does* include `deprecated` per version).
- **Fields used:** `versions.{v}.deprecated` (string message or null — checked against
  the **exact pinned version from the lockfile**, and the `latest` for range specs),
  `versions.{v}.engines.node` (cross-check against the project's node target).
- **Lockfiles to parse:** `package-lock.json`, `npm-shrinkwrap.json`, `yarn.lock`,
  `pnpm-lock.yaml`, `bun.lock(b)` — lockfile version is the source of truth.
- **Auth:** none. **Limits:** no hard published limit; keep ≤ ~10 rps, gzip, cache 24 h.
- **Confidence:** high (explicit maintainer action).

#### Go — Go module proxy (HTTP-only, no toolchain)

- **Endpoint:** `GET https://proxy.golang.org/{module}/@latest` → `{Version, Time}`;
  then `GET https://proxy.golang.org/{module}/@v/{Version}.mod` → parse the
  `// Deprecated: ...` paragraph (case-sensitive, per [go.dev/ref/mod](https://go.dev/ref/mod)).
  This mirrors exactly what `go list -m -u` does, without requiring Go installed.
- **Fields used:** deprecation message; also `go`/`toolchain` directives of *the user's*
  go.mod → DS-1 `go` product; `retract` blocks → `unsupported` verdict for pinned versions.
- **Limits:** fine at 1 rps; cache per module 24 h.
- **Confidence:** high (this is the official deprecation mechanism since Go 1.17).
- Caveats to encode: deprecation applies to the whole module path; `/v2+` majors are
  separate modules; replaced modules resolve to the replacement.

#### Cargo — crates.io API v1

- **Endpoint:** `GET https://crates.io/api/v1/crates/{name}` (+ `/versions` or the
  sparse index `static.crates.io/index/{prefix}/{crate}` when we need per-version flags).
- **Fields used:** `versions[].yanked` (+ `yank_message`) — a *pinned* (Cargo.lock)
  version being yanked is an `unsupported` finding; `rust_version` (MSRV) cross-checked
  against the toolchain in `rust-toolchain.toml`; `updated_at` for the stale heuristic.
- **Note:** crates.io has **no official deprecation field** (unlike npm). Explicit
  "Deprecated" text in `description` is a low-confidence signal only.
- **Limits:** hard etiquette: **1 req/s + identifying User-Agent** (crates.io data-access
  policy). Throttle and cache accordingly.
- **Confidence:** high for yanked; medium for MSRV mismatch.

#### Python — PyPI (PEP 792 status markers + legacy signals)

- **Primary (new):** `GET https://pypi.org/simple/{project}/` with
  `Accept: application/vnd.pypi.simple.v1+json` → top-level
  `"project-status": { "status": ..., "reason": ... }`. Statuses live **project-wide**
  (fixes the trove-classifier staleness problem): `active` (default), `archived`,
  `quarantined`; the `deprecated` status is specified and rolling out.
- **Legacy/secondary:** `GET https://pypi.org/pypi/{project}/json` →
  `info.classifiers` (`Development Status :: 7 - Inactive`), `info.requires_python`
  (cross-check against detected Python version), `releases` dates → last-release
  heuristic, per-file `yanked`.
- **Limits:** none published; be polite, cache 24 h.
- **Confidence:** high for PEP 792 statuses; medium for classifiers/staleness.

#### Docker — Docker Hub / registry

- **Endpoints:** Hub API `https://hub.docker.com/v2/repositories/{repo}/tags/{tag}`
  (or registry v2 manifest HEAD) → `last_updated`, tag existence.
- **Checks:**
  1. **Base-image OS lifecycle** (the imgaudit-style core): resolve `FROM` image+tag →
     DS-1 product+cycle → `eol` / `eol-soon`. Codename tags (`bookworm`, `jammy`) map to
     numeric cycles; `bitnami/*`, `mirror/*` etc. map by last path segment, exactly like
     imgaudit.
  2. **Service-image EoL** for the well-known products map (reuse + expand imgaudit's table).
  3. **Tag staleness:** a moving tag (`latest`, `3`) whose `last_updated` is >2 years old
     → the upstream image is likely unmaintained → `stale` (info/warn, opt-in).
  4. **`unpinned`:** `FROM x:latest` or bare `FROM x` → info finding (promote to warn via config).
- **Limits:** Hub API ~300 req/5 min anonymous; use the built-in `GITHUB_TOKEN`? no —
  anonymous token flow, cache aggressively, batch by image.
- **Confidence:** high for OS cycle EoL; medium for staleness.
- Edge cases: `scratch` and `distroless` (skip OS check; distroless tags carry Debian
  codenames we can still map), multi-stage builds (every `FROM`), `ARG BASE` indirection
  (resolve with build args from compose/Makefile when trivially available, else skip),
  heredoc Dockerfiles, `docker-compose.yml`/`compose.yaml` `image:` and `build:`.

### DS-3 — GitHub-native metadata (free because we run *in* Actions)

- **Runner labels:** parse `.github/workflows/*.yml` (`runs-on:`) →
  DS-1 product `github-actions-runner-images`. Catches retired labels
  (`ubuntu-20.04`, `macos-13`, `windows-2019`) *before* the brownouts eat the cron job.
- **Pinned action freshness (phase 2):** for `uses: org/repo@vN`, query
  `GET /repos/{org}/{repo}/releases/latest` / tags with `GITHUB_TOKEN` (1000 req/h) and
  flag actions ≥2 majors behind, plus a small curated list of officially deprecated
  actions (e.g. `actions/create-release`) shipped as a versioned data file in the repo.
- **Confidence:** high for runner labels; medium for the curated action list.

### DS-4 — heuristics (low confidence, opt-in via config)

- **Abandoned package:** last release older than `stale-years` (default 2):
  npm `time.modified`, PyPI last release date, crates.io `updated_at`.
- **Stale image:** Docker Hub `last_updated` > 2 years on any requested tag.
- Never produced as `error`; reported as `stale` info (or warn if promoted).

### Datasource contract

Every datasource implements:

```go
type Datasource interface {
    // returns findings with Verdict, Evidence (date/message), Source URL, Confidence
    Check(ctx context.Context, deps []Dependency) ([]Finding, error)
}
```

Rules: read-only GETs; per-datasource rate limiting & caching; upstream failure →
soft-fail (finding "could not check N of M deps" note, never run failure); every finding
carries a citation URL so the issue links to the evidence.

---

## 3. Ecosystem → resolution matrix (summary)

| Manifest                        | Extracted                            | DS used            | Example finding                                                    |
|---------------------------------|--------------------------------------|--------------------|---------------------------------------------------------------------|
| `Dockerfile`, `compose*.yml`    | base image + tag                     | DS-1, DS-2(docker) | `postgres:12` → PostgreSQL 12 EOL 2024-11-14 → **eol**              |
| `package.json` + lockfile       | pinned versions                      | DS-2(npm), DS-1    | `request@2.88.2` → deprecated message → **deprecated**              |
| `.nvmrc` / `engines.node` / CI  | node version                         | DS-1               | node 18 EOL → **eol**                                               |
| `go.mod`                        | `go` directive, requires             | DS-2(go), DS-1     | module deprecated "use foo/v2" → **deprecated**; go 1.20 → **eol**  |
| `Cargo.toml` + `Cargo.lock`     | pinned crates, `rust-toolchain.toml` | DS-2(cargo), DS-1  | yanked pinned crate → **unsupported**; MSRV > toolchain → **warn**  |
| `requirements*.txt`, `pyproject.toml`, `uv.lock`, `.python-version` | pinned/locked versions, python | DS-2(pypi), DS-1 | `nose` → archived (PEP 792) → **unsupported**; python 3.9 EOL → **eol** |
| `.github/workflows/*.yml`       | `runs-on`, `uses`                    | DS-3, DS-1         | `macos-13` retired → **eol**; `ubuntu-22.04` deprecation → **eol-soon** |

---

## 4. Configuration & action UX

`.eolaudit.yml` (all optional):

```yaml
ecosystems: [docker, npm, go, cargo, python, workflows]   # default: auto-detect present manifests
warn-days: 90
fail: true            # fail the job on error-severity findings
report-info: false
datasources:
  endoflife-api: https://endoflife.date/api    # mirror override for air-gapped CI
  heuristics: {enabled: false, stale-years: 2}
ignore:
  - {name: lodash}
  - {path: "examples/**"}
issue:
  title: "eolaudit: EOL & deprecation report"
  label: eolaudit          # created if missing
  close-on-clean: true
```

Usage — one step, no installation:

```yaml
name: eolaudit
on:
  schedule: [{cron: "0 9 * * 1"}]
  workflow_dispatch:
permissions: {issues: write, contents: read}
jobs:
  eol:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: eolaudit/eolaudit-action@v1     # docker action: single Go binary
```

Issue management (idempotent):

- Find the existing report issue by the hidden marker `<!-- eolaudit:report -->` in its
  body (search API, filtered by label) — never by title alone.
- Findings change → edit body & comment a dated diff (new/resolved).
- Clean run → close with a one-line comment (reopens next dirty run).
- Output also rendered to `$GITHUB_STEP_SUMMARY` (table) and `outputs.findings` JSON;
  SARIF upload is a phase-2 extra.

### Caching

- Single shared HTTP cache (per-URL, 24 h TTL) persisted via `actions/cache` keyed on
  run date; keeps a week-one run with ~500 deps inside every provider's limits.

---

## 5. Risks & mitigations

| Risk                                          | Mitigation                                                                 |
|-----------------------------------------------|----------------------------------------------------------------------------|
| endoflife.date downtime / rate limiting        | Mirror override env var; 24 h cache; soft-fail with note                   |
| crates.io 1 rps cap on large monorepos         | Throttle + cache; check only pinned/lockfile crates + direct deps first    |
| npm packuments can be 10 MB (full doc)         | Always send abbreviated `Accept` header                                    |
| PyPI `deprecated` status not fully rolled out  | Fall back to PEP 792 `archived` + classifier + staleness, lower confidence |
| Go proxy round-trips for big module graphs     | Only check direct requires + lockfile entries, not the full build list     |
| False-positive "abandoned" heuristics          | Opt-in, info-level, always labeled "heuristic" in the report               |
| `latest` base-image tags can't be EoL-matched  | Resolve current `latest` via registry, then match; also emit `unpinned`    |

---

## 6. The pattern for adding any new language

Every ecosystem decomposes into the same two checks plus two optional ones — this is
what makes the datasource set extensible:

1. **Package deprecation** — does the registry have an *official* signal?
   (npm `deprecated`, NuGet `deprecation`, Packagist `abandoned`, Hex `retirements`,
   PyPI PEP 792 …) If yes → high-confidence `deprecated` verdict.
2. **Runtime/language EoL** — endoflife.date product for the language, matched against
   whatever pins the version (lockfile, `engines`, `requires-python`, toolchain file,
   `.tool-versions`, CI matrix). → `eol` / `eol-soon` verdicts.
3. *(optional)* **Integrity signal** — yanked/unlisted/archived releases (crates.io,
   PyPI, Hex, NuGet) → `unsupported` verdict.
4. *(optional)* **Heuristics** — last-release age, archived GitHub repo → `stale`.

## 7. Other languages — datasource catalog (phase 3+)

### Tier A — registries with an *official* deprecation signal (high confidence)

| Language | Registry signal | Endpoint | Manifests |
|----------|-----------------|----------|-----------|
| **.NET** | NuGet **`deprecation`** object: `reasons` (`Legacy`, `CriticalBugs`, `Other`), `message`, **`alternatePackage`** (id + range). Also `listed: false` for unlisted. | V3 registration: `https://api.nuget.org/v3-registration-gz-semver2/{id}/index.json` → leaf `catalogEntry.deprecation`. The Catalog API can even recover the *date* it was deprecated. | `*.csproj`, `packages.lock.json`, `global.json` |
| **PHP** | Packagist **`abandoned`**: `true` or a **string naming the replacement package**. | `https://repo.packagist.org/p2/{vendor}/{pkg}.json` (metadata-minified format); the `abandoned` flag is Packagist-level, so fall back to `https://packagist.org/packages/list.json?fields[]=abandoned` when p2 omits it (known historical gap, packagist#1032). | `composer.json`, `composer.lock`, PHP from CI matrix / `.php-version` |
| **Erlang/Elixir/Gleam** | Hex **`retirements`** per release, reason enum `other / invalid / security / deprecated / renamed` + message. | `https://hex.pm/api/packages/{name}` (or registry-v2 protobuf `retired` field — no auth needed for repo endpoints). | `mix.exs`, `mix.lock`, `gleam.toml`; OTP/Elixir from `.tool-versions` / CI |
| **Dart/Flutter** | pub.dev **`discontinued`** + **`replacedBy`** (+ `unlisted`). | `https://pub.dev/api/packages/{name}`. | `pubspec.yaml`, `pubspec.lock`; Dart/Flutter pins in `.fvmrc`, CI |

Runtime EoL for Tier A, all via DS-1: `dotnet` (+ `global.json` SDK pin),
`php` (+ `composer.json` `php` constraint), `erlang-otp`/`elixir`, `dart`, `flutter`.

### Tier B — registries without a deprecation field (runtime EoL + heuristics)

| Language | Package source | Runtime EoL (DS-1) | Fallback signals |
|----------|----------------|--------------------|-------------------|
| **Ruby** | RubyGems API `https://rubygems.org/api/v1/gems/{name}.json` (`Gemfile.lock` pins); *no* deprecation flag exists | `ruby` (`.ruby-version`, Gemfile `ruby` directive, CI) | last-release age; GitHub repo archived |
| **Java/Kotlin/Scala** | Maven Central has *no* deprecation; via search API or POM metadata | JDK **per distribution**: `openjdk` + `eclipse-temurin`, `amazon-corretto`, `liberica`, `ibm-semeru`… matched to the pinned distribution (`foojay` mapping); version pins from `.java-version`, `.sdkmanrc`, Gradle/Maven toolchains | `gradle` product (wrapper properties pin); Maven EoL not tracked — heuristic only |
| **Swift** | Swift Package Index / GitHub — no registry deprecation | `swift` | repo-archived heuristic |
| **Perl** | MetaCPAN release data (has an optional `deprecated` flag — medium confidence) | `perl` | last-release age |
| **R** | CRAN *archives* broken packages (they vanish from the index but stay under `Archive/`) → a dep that's no longer on CRAN is effectively EoL | — | CRANDB/CRAN checks (low priority) |
| **Haskell** | Hackage has a deprecation flag (HTML/API, medium confidence) | `ghc` | last-release age |

### Tier C — cross-cutting version pin files (cheap, high leverage, language-agnostic)

One parser, one resolver — map tool name → endoflife.date product:

- **`.tool-versions` / `mise.toml`** (asdf/rtx): `nodejs 18.0.0`, `python 3.9.1`,
  `ruby 2.7`, `golang 1.20`, `erlang 24`, `terraform 1.3` … → direct DS-1 lookup.
- **`.devcontainer.json` / GitHub Codespaces** → Docker path (base-image EoL).
- **GitHub Actions runner labels** — already in DS-3.

### Tier D — adjacent infra that has EoL but isn't a language

| What | Source | Verdict examples |
|------|--------|------------------|
| Kubernetes manifests | `endoflife.date/kubernetes` matched against `apiVersion`/tool pins; images inside manifests go through the Docker path | k8s 1.24 cluster API pin → **eol** |
| Terraform/OpenTofu | `endoflife.date/terraform`, `endoflife.date/opentofu`; `.terraform.lock.hcl` + `required_providers` versions; provider deprecations via registry API (medium confidence) | Terraform 1.3 pin → **eol** |
| GitLab CI (`.gitlab-ci.yml`) | `image:` → Docker path; `endoflife.date/gitlab` for pinned GitLab versions | old runner image → **eol** |
| Helm charts | `Chart.yaml` appVersion/image tags → Docker path; chart-level deprecation is registry-dependent (phase 4) | deprecated chart dep → **unsupported** |

### Explicitly out of scope

- Vulnerability scanning (OSV/advisories) — overlapping-but-separate tool; eolaudit
  cites EoL evidence only. (Optional later bridge: OSV has EoL-ish "last affected version".)
- Cloud SaaS lifecycle (AWS/Azure/GCP service deprecations) — no unified API, noisy.
- Browsers/OS desktop support matrices — different audience.

## 8. Phasing

1. **P1 — backbone:** endoflife.date client (port/extend imgaudit `internal/eol`),
   Dockerfile/compose scanning, workflow runner labels, issue engine, docker action skeleton.
2. **P2 — registries:** npm, PyPI (PEP 792 + JSON API), Go proxy deprecations, crates.io.
3. **P3 — official signals for other languages (§7 Tier A):** NuGet, Packagist, Hex,
   pub.dev + their runtime EoL; cross-cutting pin files (`.tool-versions`/`mise`).
4. **P4 — polish:** Tier B languages & heuristics, action-pin freshness, SARIF output,
   private-registry mirrors (env-configurable registry + proxy endpoints),
   Tier D infra (k8s/terraform/gitlab), `config list` UX in the issue.
