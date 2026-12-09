#!/bin/bash
set -e

# Get the directory where this script is located
SCRIPT_DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" && pwd )"
PROJECT_ROOT="$(dirname "$SCRIPT_DIR")"

TEST_DATA_DIR="$PROJECT_ROOT/test-data"
POCKET_ID_BINARY="$TEST_DATA_DIR/pocket-id"

# pocket-id can run either from a downloaded binary (default) or from a
# container image. Set POCKET_ID_IMAGE (e.g. ghcr.io/pocket-id/pocket-id:next)
# to use container mode; otherwise the binary is downloaded and run directly.
POCKET_ID_IMAGE="${POCKET_ID_IMAGE:-}"

# pocket-id v2 requires APP_URL and an ENCRYPTION_KEY of at least 16 bytes.
export APP_URL="${APP_URL:-http://localhost:1411}"
export ENCRYPTION_KEY="${ENCRYPTION_KEY:-test-terraform-provider-encryption-key}"
export TRUST_PROXY="${TRUST_PROXY:-false}"
export MAXMIND_LICENSE_KEY="${MAXMIND_LICENSE_KEY:-}"

# The static API key acts as an admin that holds every scope, so the tests need no seeded user or key
export STATIC_API_KEY="test-terraform-provider-token-123456789"

mkdir -p "$TEST_DATA_DIR/data"

if [ -n "$POCKET_ID_IMAGE" ]; then
    echo "Starting pocket-id container from image: $POCKET_ID_IMAGE"
    docker rm -f pocket-id-test >/dev/null 2>&1 || true
    docker run -d --name pocket-id-test \
        -e APP_URL \
        -e ENCRYPTION_KEY \
        -e TRUST_PROXY \
        -e MAXMIND_LICENSE_KEY \
        -e STATIC_API_KEY \
        -e PUID="$(id -u)" \
        -e PGID="$(id -g)" \
        -p 1411:1411 \
        -v "$TEST_DATA_DIR/data:/app/data" \
        "$POCKET_ID_IMAGE"
    echo "Pocket ID container started."
else
    # Binary mode: download pocket-id binary if not present.
    if [ ! -f "$POCKET_ID_BINARY" ]; then
        echo "Downloading pocket-id binary..."
        # Detect OS and architecture
        OS=$(uname -s | tr '[:upper:]' '[:lower:]')
        ARCH=$(uname -m)

        # Map architecture names
        case "$ARCH" in
            x86_64) ARCH="amd64" ;;
            aarch64|arm64) ARCH="arm64" ;;
        esac

        # Default to the latest stable pocket-id release so CI tests what most
        # users run. Override with POCKET_ID_VERSION (e.g. for a reproducible
        # local run); fall back to a known-good version if the release API is
        # unavailable (e.g. rate limited).
        if [ -z "$POCKET_ID_VERSION" ]; then
            GH_AUTH=()
            TOKEN="${GH_TOKEN:-${GITHUB_TOKEN:-}}"
            [ -n "$TOKEN" ] && GH_AUTH=(-H "Authorization: Bearer $TOKEN")
            POCKET_ID_VERSION=$(curl -fsSL "${GH_AUTH[@]}" \
                https://api.github.com/repos/pocket-id/pocket-id/releases/latest 2>/dev/null \
                | grep '"tag_name":' | head -1 | sed -E 's/.*"([^"]+)".*/\1/')
            if [ -z "$POCKET_ID_VERSION" ]; then
                echo "Could not resolve latest pocket-id release; falling back to v2.16.0"
                POCKET_ID_VERSION="v2.16.0"
            fi
        fi
        echo "Using pocket-id version: $POCKET_ID_VERSION"

        # Release assets are named pocket-id_<os>_<arch> since v2.10.0.
        DOWNLOAD_URL="https://github.com/pocket-id/pocket-id/releases/download/${POCKET_ID_VERSION}/pocket-id_${OS}_${ARCH}"
        echo "Downloading from: $DOWNLOAD_URL"

        # -f so an asset rename fails here instead of writing the error page to
        # the binary, which only surfaces later as a confusing startup error.
        if ! curl -fL --retry 3 -o "$POCKET_ID_BINARY" "$DOWNLOAD_URL"; then
            echo "ERROR: Failed to download pocket-id from $DOWNLOAD_URL" >&2
            echo "The release asset naming may have changed upstream." >&2
            exit 1
        fi
        chmod +x "$POCKET_ID_BINARY"
    fi

    # Start pocket-id in background
    echo "Starting pocket-id..."
    cd "$TEST_DATA_DIR" && ./pocket-id > pocket-id.log 2>&1 &
    POCKET_ID_PID=$!
    cd "$PROJECT_ROOT"

    echo "Pocket ID started with PID: $POCKET_ID_PID"
fi

# pocket-id only starts serving /healthz after every migration has run
echo "Waiting for Pocket ID..."
MAX_RETRIES=30
RETRY_COUNT=0
until curl -fsS -o /dev/null http://localhost:1411/healthz 2>/dev/null; do
    RETRY_COUNT=$((RETRY_COUNT + 1))
    if [ $RETRY_COUNT -eq $MAX_RETRIES ]; then
        echo "Error: Timeout waiting for Pocket ID."
        if [ -n "$POCKET_ID_IMAGE" ]; then
            docker logs pocket-id-test || true
        else
            cat "$TEST_DATA_DIR/pocket-id.log" || true
        fi
        exit 1
    fi
    echo "Waiting for Pocket ID... (attempt $RETRY_COUNT/$MAX_RETRIES)"
    sleep 2
done

echo "Pocket ID test environment ready!"
echo "  POCKETID_API_TOKEN=$STATIC_API_KEY"
if [ -n "$POCKET_ID_IMAGE" ]; then
    echo "Container: pocket-id-test"
else
    echo "PID: $POCKET_ID_PID"
fi
