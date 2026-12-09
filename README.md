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
