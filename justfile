# Run `just` with no recipe to list them. Every recipe runs from the repository root.

frontend := "pnpm --dir app/frontend"
oxfmt := "app/frontend/node_modules/vite-plus/node_modules/.bin/oxfmt -c app/frontend/node_modules/@antoine-bouteiller/devkit/dist/fmt.json"
# Files outside app/frontend, which `vp` does not format.
root_fmt := "'**/*.{md,yml,yaml,json5}' '!app/frontend/**' '!vendor/**'"

[private]
default:
    @just --list

# Install the client dependencies
install:
    {{ frontend }} install --frozen-lockfile

# Run the Go server on port 3000 against the development database, and the Vite dev server, which proxies /api to it
dev:
    #!/usr/bin/env bash
    set -euo pipefail
    : "${POSTGRES_HOST:?export the development database settings first, see README.md}"
    bin=$(mktemp -d)
    go build -o "$bin/armadarr" ./app/backend/cmd/armadarr
    # A fixed key, so credentials sealed in the development database survive restarts. It is not secret.
    ARMADARR_DEV_LISTEN=127.0.0.1:3000 ARMADARR_ENCRYPTION_KEY=armadarr-development-key-not-a-secret ARMADARR_ENCRYPTION_KEY_FILE= \
        "$bin/armadarr" &
    server=$!
    trap 'kill "$server" 2>/dev/null; wait "$server" 2>/dev/null; rm -rf "$bin"' EXIT
    {{ frontend }} dev

# Browse the client components in Storybook on port 6006
storybook:
    {{ frontend }} storybook

# Lint the API contract and regenerate the Go and TypeScript code
generate:
    buf lint
    buf generate

# Build the client, then the server binary that embeds it
build:
    {{ frontend }} build
    CGO_ENABLED=0 go build -ldflags="-s -w" -o armadarr ./app/backend/cmd/armadarr

# Run the server and client tests
test:
    go test ./...
    {{ frontend }} test

# Measure the server's memory in three fresh processes and fail over budget
memory:
    ARMADARR_MEMORY=1 go test -count=1 -run '^TestMemoryBudget$' -v ./app/backend/cmd/armadarr

# Check formatting, lint and types without changing files
check:
    golangci-lint fmt --diff ./...
    golangci-lint run ./...
    go mod tidy -diff
    {{ frontend }} exec vp check
    {{ frontend }} run check:svelte
    {{ oxfmt }} --check {{ root_fmt }}

# Fail when the generated code is out of date with proto/
check-generated: generate
    git diff --exit-code -- app/backend/internal/gen app/frontend/src/gen

# Report unused files, exports and dependencies in the client
knip:
    {{ frontend }} knip
    {{ frontend }} knip:production

# Apply formatting and the lint fixes that are safe
fix:
    golangci-lint fmt ./...
    golangci-lint run --fix ./...
    go mod tidy
    go mod vendor
    {{ frontend }} exec vp check --fix
    {{ oxfmt }} {{ root_fmt }}
