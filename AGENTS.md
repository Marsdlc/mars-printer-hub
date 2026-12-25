# Mars Printer Hub

- The repository has a Spring Boot backend in `backend/` and a Vite frontend in `frontend/`. Read each module's guidance before working in it.
- `server/` is the Go backend that will replace `backend/` (see `docs/plans/go-rewrite.md` and `server/AGENTS.md`). Until the switch, releases are still built from `backend/`.
- Build from the repository root with `docker build -t mars-printer-hub:local .`. Follow README.md for local development and verification.
- Keep UI routes in sync with the MVC page mappings. Keep the single `/api` prefix and test client regeneration when changing backend endpoint paths.
- The backend supports SQLite (default) and MySQL. Every new Flyway migration goes in both `backend/src/main/resources/db/migration/mysql/` and `.../sqlite/` with the same version. Do not use database-specific functions in MyBatis-Plus Wrappers or `.apply()`; handle dialect differences only with `databaseId` in mapper XML. CI (`.github/workflows/ci.yml`) runs the backend tests once per database.
- Keep deployment credentials, private hosts, logs and real printer data out of Git, build inputs, screenshots and issue reports. Use synthetic fixtures. Review PRIVACY.md before publishing.
