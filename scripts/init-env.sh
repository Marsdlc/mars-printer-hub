#!/bin/sh
# Run once in the project root, before starting a fresh installation.
# Usage: ./scripts/init-env.sh [sqlite|mysql]   (default: sqlite)
set -eu
umask 077
cd "$(dirname "$0")/.."
mode=${1:-sqlite}
case "$mode" in
    sqlite) keys="SPRING_DATA_REDIS_PASSWORD HUB_CONFIG_KEY" ;;
    mysql) keys="MYSQL_ROOT_PASSWORD SPRING_DATASOURCE_PASSWORD SPRING_DATA_REDIS_PASSWORD HUB_CONFIG_KEY" ;;
    *) echo "Usage: $0 [sqlite|mysql]" >&2; exit 2 ;;
esac
command -v openssl >/dev/null || { echo "OpenSSL is required." >&2; exit 1; }
if [ -e .env ] || [ -L .env ]; then
    echo "Keeping existing .env. Never regenerate keys for an existing database." >&2
    exit 1
fi
tmp=$(mktemp .env.tmp.XXXXXX)
trap 'rm -f "$tmp"' EXIT
printf '# Created by scripts/init-env.sh for %s. Keep it with your database backups.\n' "$mode" >> "$tmp"
if [ "$mode" = mysql ]; then
    printf 'COMPOSE_FILE=docker-compose.full.yml\n' >> "$tmp"
else
    # The app writes the SQLite file in ./data, so it runs as the owner of that directory.
    mkdir -p data
    uid=$(id -u)
    gid=$(id -g)
    if [ "$uid" = 0 ]; then
        uid=10001
        gid=10001
        chown "$uid:$gid" data
    fi
    printf 'HUB_UID=%s\nHUB_GID=%s\n' "$uid" "$gid" >> "$tmp"
fi
for key in $keys; do
    value=$(openssl rand -hex 32)
    printf '%s=%s\n' "$key" "$value" >> "$tmp"
done
ln "$tmp" .env
echo "Created .env for $mode. Back it up securely with your database."
