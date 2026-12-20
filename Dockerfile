FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS web
WORKDIR /build/frontend
COPY frontend/package*.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run lint && npm test && npm run build

FROM --platform=$BUILDPLATFORM maven:3.9-eclipse-temurin-21 AS build
WORKDIR /build/backend
COPY backend/pom.xml ./
COPY backend/src/ src/
COPY --from=web /build/frontend/dist/ /build/frontend/dist/
RUN --mount=type=cache,target=/root/.m2 mvn -B -ntp -Pweb clean verify && cp target/mars-printer-hub-*.jar /tmp/app.jar

FROM eclipse-temurin:21-jre-noble AS runtime
# 应用以数据目录所有者的身份运行（见 docker/entrypoint.sh），日志目录需对任意用户可写
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /app/logs /data && chown 10001:10001 /app/logs /data && chmod 1777 /app/logs
WORKDIR /app
ENV JAVA_OPTS="-Xms64m -Xmx512m -XX:+UseG1GC -XX:G1PeriodicGCInterval=60000 -XX:MaxMetaspaceSize=256m -XX:ReservedCodeCacheSize=64m" \
    SPRING_PROFILES_ACTIVE=prod
COPY --from=build /tmp/app.jar ./app.jar
COPY LICENSE THIRD_PARTY_NOTICES.md ./
COPY --chmod=755 docker/entrypoint.sh ./entrypoint.sh
# 默认 SQLite 数据库位于 /data/mars-printer-hub.db，请挂载到本机磁盘，不要用 SMB 或 NFS 共享
VOLUME ["/data"]
EXPOSE 8123
ENTRYPOINT ["/app/entrypoint.sh"]
