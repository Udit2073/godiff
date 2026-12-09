<p align="center"><img src="internal/server/assets/og-image.png" alt="GoDiff Studio" width="720"></p>

# GoDiff
A dependency-free Go CLI and local web application for comparing text, JSON, CSV and directory contents.

## Quick start (Go 1.22+)
```sh
go run ./cmd/godiff compare -color testdata/old.txt testdata/new.txt
go build -o godiff.exe ./cmd/godiff
```
On Windows use `.\godiff.exe`; on Linux/macOS build with `-o godiff` and use `./godiff`.

## Commands
```sh
go run ./cmd/godiff compare -ignore-space -format json testdata/old.txt testdata/new.txt
go run ./cmd/godiff compare -format html testdata/old.txt testdata/new.txt > report.html
go run ./cmd/godiff dir old-directory new-directory
go run ./cmd/godiff hash testdata/old.txt
go run ./cmd/godiff snapshot testdata > baseline.json
go run ./cmd/godiff verify baseline.json testdata
go run ./cmd/godiff serve
```
Options precede paths. Directory and verify output JSON by default. Keep baseline outside monitored directory. On Windows PowerShell use UTF-8 without BOM for baseline files (PowerShell 7 recommended).
Open http://127.0.0.1:8080 for the dashboard. POST `/api/compare` accepts JSON with `old` and `new` text fields. No authentication; the demo runs only built-in in-process handlers and never fetches URLs.

## Architecture
`cmd/godiff` routes CLI commands; `internal/diff` parses text/JSON/CSV and computes LCS; `internal/tree` hashes files with four workers; `internal/report` serializes results; `internal/server` serves a local dashboard and API.

## Tests
```sh
go test ./...
go test -race ./...
go test -bench=. ./internal/diff
go vet ./...
```
Docker: `docker build -t godiff .` then `docker run --rm -p 127.0.0.1:8080:8080 godiff`.

## Design and limits
LCS takes O(n*m) time and memory; comparisons exceeding 10 million DP cells are rejected. Text comparison ignores line-ending style and final newline differences. JSON is normalized by key order; CSV is compared by parsed row order. Directory comparison uses relative paths and SHA-256, skips symlinks and empty directories. Snapshot verification is on demand, not continuous monitoring. Changes are reported as insertions/deletions rather than guessed replacements. Exit status 1 means execution error, not differences. The dashboard accepts pasted text, not file uploads. HTML reports contain escaped JSON. No external dependencies.

## Studio v2
Run `go run ./cmd/godiff serve` and open http://localhost:8080. Select API comparison and Run demo comparison. The demo executes two built-in HTTP handlers in-process and compares status, headers, body, size and handler duration. It does not fetch arbitrary URLs or measure network latency. For other APIs, paste your authorized response bodies in JSON mode. JSON comparison is normalized line-based, not schema validation. The CLI commands remain available. UI animations respect reduced-motion settings.

## Deployment (Render)

Listen address resolution for `serve`: explicit `-addr` > `PORT` env var (binds `0.0.0.0:$PORT`) > `127.0.0.1:8080` for local use.

- Runtime: Go · Build: `go build -o godiff ./cmd/godiff` · Start: `./godiff serve`
- Health check path: `/health` (a `render.yaml` blueprint is included)
- Environment variables: none required; Render supplies `PORT` automatically.
- Locally: `PORT=9000 go run ./cmd/godiff serve` (PowerShell: `$env:PORT=9000; go run ./cmd/godiff serve`).

## Brand assets
Original SVG logos live in `internal/server/assets/` and are embedded into the binary (served at `/assets/`). The symbol is a pair of code brackets around an added (green) and a removed (red) line.

| File | Use |
| --- | --- |
| `logo-horizontal-dark.svg` / `logo-horizontal-light.svg` | Horizontal logo for dark / light backgrounds |
| `logo-white.svg` / `logo-black.svg` | Monochrome horizontal logos |
| `icon-dark.svg` / `icon-light.svg` / `icon-white.svg` / `icon-black.svg` | Standalone symbol |
| `favicon.svg`, `favicon-32.png`, `apple-touch-icon.png` | Browser and device icons |
| `og-image.svg` / `og-image.png` | Social sharing and GitHub banner (1200×630) |

The wordmark is drawn as paths, so no fonts are required. The sidebar logo follows the dark/light theme, collapses to the symbol, and animations respect `prefers-reduced-motion`.

## API Regression Monitor
Open **Regression monitor** in the sidebar. Paste a single cURL command, capture its response as the baseline, then compare every later response against it.

1. **Parse**: the cURL command is tokenized in-process and never run through a shell; commands with `;`, `|`, `&`, backticks or `$(...)` are rejected. Authorization headers, cookies, `-u` credentials, token-like query/body fields are redacted before anything is shown or stored.
2. **Baseline / latest**: *Capture Baseline* and *Fetch Latest & Compare* work for the approved built-in demo endpoints (`/api/demo/v1`, `/api/demo/v2`, `/api/demo/live`), which run in-process. The server makes no outbound requests, so there is no SSRF surface, and only GET/HEAD are ever fetched. For any other API, run the request in your own authorized environment and use **Import response** (as baseline or latest).
3. **Compare**: semantic JSON comparison (key order, whitespace and `1` vs `1.0` are ignored) reporting added, removed, modified fields and type changes, status/header changes, size and time deltas and a similarity percentage. Ignore dynamic fields by name (`timestamp`) or path (`$.items[*].id`). Views: side-by-side/unified diff, expandable JSON tree, fields table, headers.
4. **Snapshots**: named sessions with version history, restore/replace/reset baseline, compare any two snapshots, export/import a session as JSON, and download JSON or Markdown reports.
5. **Monitoring** (off by default, demo endpoints only): start/pause/stop with a 5 s – 1 h interval; stops itself after 200 checks; at most 5 monitors run at once.

Persistence and limits: sessions are stored in `$GODIFF_DATA_DIR/regress.json` (default `./data/`, git-ignored). On Render's free plan the disk is ephemeral, so data resets on redeploy or restart. Sessions are scoped to the browser by a random HttpOnly cookie. Limits: 256 KB per response snapshot, 30 snapshots and 20 sessions per owner, 1 MB request bodies. Run `go test ./...` for the unit and API tests.
