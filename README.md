# eolaudit

Keep an eye on your project's dependencies before they rot.

eolaudit is a GitHub Action that periodically (e.g. every Monday morning)
looks through your repository for things that have been **deprecated** or have
reached **end-of-life** — old database versions, abandoned npm packages,
retired programming-language versions, base images nobody maintains anymore,
even GitHub Actions runner images that GitHub itself is retiring.

When it finds something, it opens (or updates) a single issue with a readable
table. When everything is fine again, it closes the issue and waits.

## Quick start

Add this file to your repository at `.github/workflows/eolaudit.yml`:

```yaml
name: eolaudit
on:
  schedule:
    - cron: "0 9 * * 1"   # every Monday at 09:00 UTC
  workflow_dispatch:       # …and a manual button
permissions:
  issues: write
  contents: read
jobs:
  eol:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: amirparsadd/eolaudit@v1
```

That's it. No API keys, no sign-up, nothing to install.

## What it checks

| Where eolaudit looks            | How it decides something is old or abandoned                                                                                              |
|---------------------------------|-------------------------------------------------------------------------------------------------------------------------------------------|
| Dockerfiles & docker-compose    | End-of-life dates of base and service images (PostgreSQL, MySQL, Redis, Ubuntu, Debian, Alpine, Node, Python, …)                            |
| `package.json` (+ lockfiles)    | Deprecation notices from the npm registry, plus Node.js version end-of-life from `.nvmrc`                                                 |
| `go.mod`                        | "Deprecated" notices published by Go modules, plus Go toolchain end-of-life                                                               |
| `Cargo.lock`, `rust-toolchain`  | Versions that were pulled (yanked) from crates.io, plus Rust toolchain end-of-life                                                         |
| `requirements.txt`, `pyproject.toml`, `uv.lock` | Archived/deprecated flags and inactive-project markers from PyPI, plus Python version end-of-life                           |
| `.github/workflows`             | Runner images GitHub has deprecated or retired (`ubuntu-20.04`, `macos-13`, …) so your own scheduled job doesn't silently start failing     |

The end-of-life information comes from [endoflife.date](https://endoflife.date),
a public, community-maintained lifecycle tracker. Deprecation notices come
straight from the package registries themselves (npm, PyPI, crates.io, the Go
module proxy) — in other words, from the maintainers of the packages you use.

## The report issue

- One issue per repository, labeled `eolaudit`.
- Updated in place as things change; a comment is added on each refresh.
- Closed automatically after a clean run, reopened when something needs
  attention again.
- Each finding links to the file and line where the dependency is declared.

You'll see findings like:

> 🔴 **eol** — `postgres@12-alpine` in `Dockerfile:1` — PostgreSQL 12 reached end-of-life on 2024-11-14
> 🟡 **deprecated** — `request@2.88.2` in `package.json` — npm reports this version as deprecated

## Configuration (optional)

Create a `.eolaudit.yml` file to change any defaults:

```yaml
warn-days: 90            # warn this many days before something hits EoL
fail-on: error           # also mark the job as failed on: error | warn | info
audits:                  # optional: limit the checks to a subset
  - docker
  - npm
  - go
  - cargo
  - python
  - runners
ignore:                  # silence specific findings
  - name: lodash
  - path: examples/*
  - verdict: unpinned
issue:
  title: "eolaudit: end-of-life & deprecation report"
  label: eolaudit
  close-on-clean: true
endoflife-api: ""        # mirror of the endoflife.date API for air-gapped CI
```

Leave `audits` out entirely to run every check (the default). Not every
project needs everything: a pure Go service can set `audits: [go]`, a Python
library `audits: [python, runners]`.

## CLI

The action is powered by a small command-line tool, which you can also run
locally to preview the report:

```
go run github.com/amirparsadd/eolaudit/cmd/eolaudit@latest --dir . --no-issue
```

## Privacy & limits

- eolaudit only makes read-only requests to public APIs. Your code never
  leaves the repository.
- Requests are rate-limited and cached, so even large repositories stay
  well within every provider's limits.

## License

[MIT](LICENSE)
