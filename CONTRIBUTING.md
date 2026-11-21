# Contributing to Compa

Thanks for helping. Open an issue to discuss a larger change before you start
on it; report security problems as [SECURITY.md](SECURITY.md) describes.

## Tools

- Go 1.26.9, the version in `go.mod`.
- Node.js 20.19+, 22.13+ or 24+, and pnpm, the version `packageManager` pins in
  `web/frontend/package.json`.
- For the checks: [golangci-lint](https://golangci-lint.run) v2.14.0,
  [govulncheck](https://go.dev/doc/security/vuln/), shellcheck and
  PSScriptAnalyzer; PowerShell 7 runs the Windows installer's
  tests.

## Build

Build the web UI first, as [Run from source](docs/install.md#run-from-source)
shows: `compa` embeds `web/backend/dist` when it links, and a stale or missing
UI there isn't reported. `make product` builds both programs into `build/`;
`make help` lists the other targets.

## Run without building the programs

`go run` starts both programs from the source. Give them a data folder of their
own with `COMPA_HOME`, so they leave the `~/.compa` of an installed Compa alone,
and start the kernel first: run this way, `compa` has no `compa-kernel` beside it
and uses the one already running for that home. The web UI is the one in
`web/backend/dist`; build it once with `pnpm run build:backend` in
`web/frontend`.

```sh
export COMPA_HOME=/tmp/compa-dev           # PowerShell: $env:COMPA_HOME = "$env:TEMP\compa-dev"
go run ./cmd/compa-kernel onboard
go run ./cmd/compa-kernel gateway -E       # in one terminal
go run ./web/backend -console -no-browser  # in another
```

Open the setup link `compa` prints, at http://localhost:18800. Stop both with
Ctrl+C.

## Test

```sh
go test -p 1 ./...
```

Run the Go tests one package at a time (`-p 1`), and with `-race`
(`CGO_ENABLED=1`) before a release. CI doesn't run them: it only checks
formatting, `go.mod` and the doc links, so run the tests yourself.
The tests don't use your Compa data: without `COMPA_HOME` they get a
temporary folder instead of `~/.compa`, but a `COMPA_HOME` you set is used as
it is.

The web UI, in `web/frontend`:

```sh
pnpm test
pnpm run build
pnpm exec playwright install chromium   # once
pnpm run test:e2e                       # uses the build above
```

Before a release, check the container image with `COMPA_TEST_IMAGE=1 go test ./docker/`:
it builds the image from programs built here, starts it as an unattended install
does and checks that it answers behind its password. It needs Docker, and the
web UI built first; `DOCKER_CONTEXT` picks the engine.

The installers have their own tests: `bash scripts/install/test-install.sh` on
Linux and `pwsh scripts/install/test-install.ps1` on Windows, where
`-Shell powershell` runs them under Windows PowerShell 5.1.

## Check

`make check` runs, without changing any file: `go mod tidy -diff`, formatting,
`go vet`, golangci-lint with `.golangci.yml`, the doc links, `govulncheck ./...`, and the Go and
web UI tests (run `pnpm install --frozen-lockfile` in `web/frontend` first).
Install govulncheck with `go install golang.org/x/vuln/cmd/govulncheck@latest`;
`GOVULNCHECK=/path/to/govulncheck make check` selects an installed copy.
Before a release also run, in `web/frontend`, `pnpm exec tsc -b`,
`pnpm run lint` and `pnpm run format`, which checks the formatting with
Prettier; `node brand/check.mjs` for the brand assets; and PSScriptAnalyzer on
`install.ps1`. `make fmt` formats the Go code, and `pnpm run format:write` in
`web/frontend` the web UI's.

The release writes the `THIRD_PARTY_NOTICES` it ships with `scripts/notices.sh`
(see `cmd/notices`). It fails when a Go module compiled into `compa` or
`compa-kernel` has no license file, so check that a new dependency has one.

Releases start by hand: run the `release` workflow on main with the version,
for example `gh workflow run release.yml -f version=v1.2.3`. It builds,
checks that the kernel starts, publishes the release and the image, and runs
no tests.

## Release verification

Use a temporary `COMPA_HOME` and isolated workspace for every check. The local
feature checks are not the release gate. Before shipping, maintainers run:

1. `make check`, then `CGO_ENABLED=1 go test -race -p 1 ./...` with a C compiler.
2. In `web/frontend`: frozen-lockfile install, `pnpm test`, type/lint/format
   checks, production build, `pnpm run test:e2e` and `pnpm run test:uat`.
3. Container and installer smoke tests, including
   `COMPA_TEST_IMAGE=1 go test ./docker/`, plus actual release-image/platform
   checks appropriate to the change. Use a non-root Linux test user for file
   permission tests.

The Playwright container must match the lockfile (currently **1.63.0**). For a
Linux host with Go 1.26.9 installed, this runs UAT in its pinned browser image;
Go is mounted read-only and npm/pnpm caches stay in the disposable container:

```sh
docker run --rm --init --ipc=host --user "$(id -u):$(id -g)" \
  -e HOME=/tmp/compa-check-home -e GOCACHE=/tmp/go-build -e GOMODCACHE=/tmp/go-mod \
  -e PATH=/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin \
  --mount "type=bind,src=$(go env GOROOT),dst=/usr/local/go,readonly" \
  --mount "type=bind,src=$PWD,dst=/src" -w /src/web/frontend \
  mcr.microsoft.com/playwright:v1.63.0-noble \
  bash -lc 'export PATH=/usr/local/go/bin:$PATH; npx --yes pnpm@10.33.0 install --frozen-lockfile && npx --yes pnpm@10.33.0 run test:uat'
```

The default UAT command runs separate harness processes for desktop and mobile,
each with its own temporary home/workspace and service set. It builds test programs/UI and
uses local fake model/audio/call providers, including the repository-owned
[extension fixture](web/frontend/tests/uat/fake-extension/README.md). Extension
coverage runs without a private checkout; an explicitly selected
`COMPA_UAT_EXTENSION_KIT` remains an option and a broken supplied kit fails the run.
`COMPA_UAT_PROJECT=desktop-chromium` selects one device; `COMPA_UAT_GREP` filters
journeys by title for focused checks. Three consecutive full container runs are
still required before release. Opt-in live-provider tests require explicit
credentials/authorization and are separate from keyless UAT. CI remains lint-only.

The public harness binds port 0 and discovers the launcher's actual URL and the
gateway's PID-file address. It does not release a reserved port before starting
either program. An older private kit that only takes fixed ports still uses its
legacy reservation path. `pnpm run test:uat:fixtures` runs the small Node
address-discovery/runner/Gemini checks without building or starting Compa; the
normal UAT command runs these first. Its WebSocket flag also supports Node 20.

Dependabot checks Go modules, pnpm/npm and Actions weekly, grouping minor/patch
version updates per ecosystem. Security updates are not part of those groups;
repository maintainers enable alerts/security updates in GitHub settings. Run
the relevant gate before merging dependency updates, including bot PRs.

## Translations

Locale JSON lives in `web/frontend/src/i18n/locales`. Use `en.json` as the key
and interpolation reference. [REVIEW.md](web/frontend/src/i18n/REVIEW.md) lists
machine-written/draft locales that need native-language review.

- Keep keys, `{{placeholders}}`, plural forms and product/model IDs intact.
- Review action labels, permission/error recovery and screen-reader text in
  context, including narrow layouts and both themes. Avoid a literal translation
  that obscures what a control does.
- Run the i18n tests, TypeScript and Prettier in `web/frontend`. Note which
  locale/namespaces you reviewed in the PR so REVIEW.md can record actual native
  review rather than imply it from a passing key-parity test.

## Pull requests

- Keep a change to one concern, with a test for each behavior it changes.
- Title the pull request like the existing commits, `fix: what changed`, with
  `feat`, `fix`, `docs` or `chore` first: it becomes the title of the squashed
  commit.
- Name the issue it fixes, as `Fixes #12`, so merging closes the issue.
- Add a line under **Unreleased** in [CHANGELOG.md](CHANGELOG.md) for a change
  users notice.
- Update the docs in `docs/` when you change what they describe.
