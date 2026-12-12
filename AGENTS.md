# Mars Printer Hub

- The repository has a Spring Boot backend in `backend/` and a Vite frontend in `frontend/`. Read each module's guidance before working in it.
- Build from the repository root with `docker build -t mars-printer-hub:local .`. Follow README.md for local development and verification.
- Keep UI routes in sync with the MVC page mappings. Keep the single `/api` prefix and test client regeneration when changing backend endpoint paths.
- Keep deployment credentials, private hosts, logs and real printer data out of Git, build inputs, screenshots and issue reports. Use synthetic fixtures. Review PRIVACY.md before publishing.
