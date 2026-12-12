#!/bin/sh
# Start as root only long enough to pick the user that owns the data directory:
# - a directory Docker just created for a bind mount belongs to root and is handed to the built-in user 10001;
# - a directory that already belongs to someone (for example ./data on the host) keeps its owner,
#   and the app runs as that user so the host can still read and back up the files.
# When the container is started with an explicit --user, the app runs as that user unchanged.
set -eu
if [ "$(id -u)" = 0 ]; then
    owner=$(stat -c '%u:%g' /data)
    if [ "${owner%%:*}" = 0 ]; then
        chown 10001:10001 /data
        owner=10001:10001
    fi
    export HOME=/tmp
    # JAVA_OPTS holds several options and is split on purpose.
    # shellcheck disable=SC2086
    exec setpriv --reuid="${owner%%:*}" --regid="${owner##*:}" --clear-groups -- java $JAVA_OPTS -jar /app/app.jar
fi
# shellcheck disable=SC2086
exec java $JAVA_OPTS -jar /app/app.jar
