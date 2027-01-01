# TopoViewer - Agent Guide

## Agent configuration source

This repository owns `CLAUDE.md`; `AGENTS.md` links to it. Shared skills and scripts live in the canonical skills checkout
(`lz-networks/netpilot-skills`): edit them there through a worktree, never copy them here.

NetPilot's fork of TopoViewer (Go backend in `go_*/`, Cytoscape.js frontend in `html-static/` and `html-template/clab/`):
the lab graph, SSH terminals and packet capture on the user's VM. PRs target `development`; run the checks in
`.github/workflows/ci.yml` (gofmt, `go build/vet/test ./...`, `node --check` on the JS, `node --test tests/js/`) before pushing.
On a Mac, Go build, vet and test run in a Linux container (containerlab's capture package, gopacket `afpacket`, builds
only there), from the worktree root:
```bash
docker run --rm -v "$PWD":/src -w /src -v topoviewer-go:/go -e GOCACHE=/go/cache golang:1.26 \
  sh -c 'go build ./... && go vet ./... && go test ./...'   # first run about 2 min, then seconds: the volume keeps the caches
```
The first-draw layout lives in `html-static/js/tieredLayout.js` so `tests/js` can run it on a headless Cytoscape; a styled
one (`styleEnabled: true`, needed for styles and box bounds) keeps the test process alive until `cy.destroy()`.

## How a change ships

Merging ships nothing: VMs get the viewer from containerlab-mcp's `packaging/onprem/build-topoviewer.sh`, pinned to a
commit by `TOPOVIEWER_REF`, built into the cloud and on-prem packages. Bump that pin in a containerlab-mcp PR and release
per `golden-image`. Never swap back to upstream asadarafat/topoViewer: it lacks the fork's changes.

## Traps

- Browsers and Cloudflare cache the JS hard: a JS/CSS change bumps every version parameter of the cache chain
  `dev.html.tmpl` → `dev.js` → `cloudshell/index.html` → `terminal.js` to one new `YYYYMMDD[a-z]` value:
  ```bash
  VERSION=<YYYYMMDD><letter>   # newer than the current: grep -o 'dev.js?ver=[0-9a-z]*' html-template/clab/dev.html.tmpl
  perl -pi -e "s/terminal.js\?v=[0-9a-z]*/terminal.js?v=${VERSION}/g" html-static/js/cloudshell/index.html   # perl: same on macOS and Linux
  perl -pi -e "s/index.html\?v=[0-9a-z]*/index.html?v=${VERSION}/g" html-static/js/dev.js
  perl -pi -e "s/dev.js\?ver=[0-9a-z]*/dev.js?ver=${VERSION}/g" html-template/clab/*.tmpl
  ```
- A WebSocket that fails through a proxy or tunnel needs the hostname in `--allowed-hostnames` (check in `go_xtermjs/utils.go`).
- Terminal auto-login is one `consoleLogins` branch per device kind in `go_cloudshellwrapper/console.go`; a new kind
  adds its branch there (credentials per containerlab's kind docs, https://containerlab.dev/manual/kinds/).
