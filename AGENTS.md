# Mars Printer Hub

- The repository has a Go backend in `server/` and a Vite frontend in `frontend/`. Read each module's `AGENTS.md` before working in it.
- Versions 1.x used a Spring Boot backend. Its last release is the `v1.0.7` tag; do not bring that code back.
- Build from the repository root with `docker build -t mars-printer-hub:local .`. Follow README.md for local development and verification.
- When adding a frontend route, add it to `pages` in `server/internal/web/web.go`. When changing an endpoint, update `server/internal/openapi/openapi.json` and regenerate the frontend client with `npm run openapi`. Keep the single `/api` prefix.
- The backend supports SQLite (default) and MySQL. Every new migration goes in both `server/internal/database/migrations/sqlite/` and `.../mysql/` with the same version. CI runs the backend tests on both databases.
- Existing users upgrade by changing only the image tag. Keep the environment variable names (including `SPRING_DATASOURCE_*`) and never change a published migration.
- Pushing a `vX.Y.Z` tag publishes that version and `latest`; `vX.Y.Z-beta.N` publishes only that version.
- Keep deployment credentials, private hosts, logs and real printer data out of Git, build inputs, screenshots and issue reports. Use synthetic fixtures. Review PRIVACY.md before publishing.
