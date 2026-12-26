#!/bin/sh
# 以 root 启动时，改用数据目录所有者的身份运行：
# - Docker 新建的挂载目录属于 root，交给内置用户 10001；
# - 已有所有者的目录保持不变，宿主机上仍能直接读取和备份。
# 用 --user 启动时不做改动。
set -eu
if [ "$(id -u)" = 0 ]; then
    owner=$(stat -c '%u:%g' /data)
    if [ "${owner%%:*}" = 0 ]; then
        chown 10001:10001 /data
        owner=10001:10001
    fi
    export HOME=/tmp
    exec setpriv --reuid="${owner%%:*}" --regid="${owner##*:}" --clear-groups -- /app/mars-printer-hub
fi
exec /app/mars-printer-hub
