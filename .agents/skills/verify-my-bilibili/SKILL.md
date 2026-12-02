---
name: verify-my-bilibili
description: Run my-bilibili verification suites (dev check --race, e2e tests, 4-target cross-compile, and macOS native preview-smoke) and report platform coverage honestly. Use when verifying code changes or preparing a PR.
---

# Verify my-bilibili changes

See [testing](../../../docs/testing.md) for prerequisites and full command
reference.

## 1. Standard Go checks (always run for code changes)

```sh
export GOTOOLCHAIN=local GOWORK=off
go run ./cmd/dev check --race
```

This runs all 7 repository gates: spec contracts, workflow/skill/link integrity,
`gofmt`, `go mod tidy -diff`, `go vet ./...`, `go test -count=1 -race ./...`,
and `go build ./...`.

## 2. Tagged offline e2e tests (for desktop/UI/playback changes)

```sh
go test -count=1 -race -tags e2e ./...
```

## 3. Cross-compilation check (for platform/adapter/desktop changes)

Matches `.github/workflows/check.yml`:

```sh
for target in darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
  GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=0 go vet ./...
  GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=0 go build ./...
  GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=0 go vet -tags e2e ./...
  GOOS=${target%/*} GOARCH=${target#*/} CGO_ENABLED=0 go build -tags e2e ./...
done
```

## 4. macOS native `preview-smoke` (when touching native playback, danmaku, or macOS UI)

Requires an unlocked Mac with development `libmpv` installed:

```sh
fixture_dir=$(mktemp -d)
go run ./cmd/package-preview -e2e -output "$fixture_dir/my-bilibili-e2e.app"
go build -o "$fixture_dir/preview-smoke" ./cmd/preview-smoke
```

Run `preview-smoke` against the built bundle's `Contents/MacOS/my-bilibili` for
the relevant `-stage` (`full`, `fullscreen`, `source`, `danmaku`, or `client`).
For manual live-account checks, build and open the normal developer bundle with
`go run ./cmd/package-preview -output "$PWD/my-bilibili.app"`.

## Honest reporting rules

- Never claim a playback, macOS native, Windows runtime, packaging, or CI check
  that was not actually executed.
- Cross-compilation proves build/vet compatibility only; it does not prove
  Windows runtime behavior or macOS native rendering/audio.
- Never weaken an existing test or check to make a change pass.
