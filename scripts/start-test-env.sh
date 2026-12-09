#!/bin/bash
set -e

# Set POCKET_ID_IMAGE to test against another version, e.g. a release tag
POCKET_ID_IMAGE="${POCKET_ID_IMAGE:-ghcr.io/pocket-id/pocket-id:next}"

# The static API key acts as an admin that holds every scope, so the tests need no seeded user or key
STATIC_API_KEY="test-terraform-provider-token-123456789"

echo "Starting Pocket ID from $POCKET_ID_IMAGE"
docker rm -f pocket-id-test >/dev/null 2>&1 || true
docker run -d --name pocket-id-test \
    -e APP_URL=http://localhost:1411 \
    -e ENCRYPTION_KEY=test-terraform-provider-encryption-key \
    -e STATIC_API_KEY="$STATIC_API_KEY" \
    -p 1411:1411 \
    "$POCKET_ID_IMAGE"

# Pocket ID only starts serving /healthz after every migration has run
echo "Waiting for Pocket ID..."
MAX_RETRIES=30
RETRY_COUNT=0
until curl -fsS -o /dev/null http://localhost:1411/healthz 2>/dev/null; do
    RETRY_COUNT=$((RETRY_COUNT + 1))
    if [ $RETRY_COUNT -eq $MAX_RETRIES ]; then
        echo "Error: Timeout waiting for Pocket ID."
        docker logs pocket-id-test || true
        exit 1
    fi
    echo "Waiting for Pocket ID... (attempt $RETRY_COUNT/$MAX_RETRIES)"
    sleep 2
done

echo "Pocket ID test environment ready!"
echo "  POCKETID_API_TOKEN=$STATIC_API_KEY"
