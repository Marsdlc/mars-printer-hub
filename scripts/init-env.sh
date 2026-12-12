#!/bin/sh
# Run once in the project root, before starting a fresh installation.
set -eu
umask 077
cd "$(dirname "$0")/.."
command -v openssl >/dev/null || { echo "OpenSSL is required." >&2; exit 1; }
if [ -e .env ] || [ -L .env ]; then
    echo "Keeping existing .env. Never regenerate keys for an existing database." >&2
    exit 1
fi
tmp=$(mktemp .env.tmp.XXXXXX)
trap 'rm -f "$tmp"' EXIT
for key in MYSQL_ROOT_PASSWORD SPRING_DATASOURCE_PASSWORD SPRING_DATA_REDIS_PASSWORD HUB_CONFIG_KEY; do
    value=$(openssl rand -hex 32)
    printf '%s=%s\n' "$key" "$value" >> "$tmp"
done
ln "$tmp" .env
echo "Created .env. Back it up securely with your database."
