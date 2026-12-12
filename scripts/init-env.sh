#!/bin/sh
# Run once in the project root, before starting a fresh installation.
# Usage: ./scripts/init-env.sh [sqlite|mysql|external]   (default: sqlite)
#   sqlite    app + bundled Redis, data in ./data (docker-compose.yml)
#   mysql     app + bundled MySQL and Redis (docker-compose.full.yml)
#   external  app only, using your own Redis and optionally your own MySQL (docker-compose.external.yml)
set -eu
umask 077
cd "$(dirname "$0")/.."
mode=${1:-sqlite}
case "$mode" in
    sqlite) keys="SPRING_DATA_REDIS_PASSWORD HUB_CONFIG_KEY" ;;
    mysql) keys="MYSQL_ROOT_PASSWORD SPRING_DATASOURCE_PASSWORD SPRING_DATA_REDIS_PASSWORD HUB_CONFIG_KEY" ;;
    external) keys="HUB_CONFIG_KEY" ;;
    *) echo "Usage: $0 [sqlite|mysql|external]" >&2; exit 2 ;;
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
    if [ "$mode" = external ]; then
        printf 'COMPOSE_FILE=docker-compose.external.yml\n' >> "$tmp"
    fi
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
if [ "$mode" = external ]; then
    cat >> "$tmp" <<'TEMPLATE'
# Fill in your own services, then run docker compose up -d.
# Services running on this host are reachable as host.docker.internal.
SPRING_DATA_REDIS_HOST=
SPRING_DATA_REDIS_PORT=6379
SPRING_DATA_REDIS_DATABASE=1
SPRING_DATA_REDIS_USERNAME=
SPRING_DATA_REDIS_PASSWORD=
# Leave SPRING_DATASOURCE_URL empty to keep the data in SQLite under ./data. For MySQL, for example:
# SPRING_DATASOURCE_URL=jdbc:mysql://host.docker.internal:3306/mars_printer_hub?useSSL=false&allowPublicKeyRetrieval=true
SPRING_DATASOURCE_URL=
SPRING_DATASOURCE_USERNAME=
SPRING_DATASOURCE_PASSWORD=
TEMPLATE
fi
ln "$tmp" .env
if [ "$mode" = external ]; then
    echo "Created .env for external services. Fill in the Redis (and MySQL) settings, then start."
else
    echo "Created .env for $mode. Back it up securely with your database."
fi
