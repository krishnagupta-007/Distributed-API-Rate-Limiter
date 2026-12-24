# Throttle Dashboard

React + Vite + TypeScript dashboard for the Go/Gin + Redis rate limiter.

## Run locally
```bash
cd frontend
npm install
npm run dev
```
Open http://localhost:5173. Start the Go API and Redis separately (see the repository root). The dashboard polls `GET /health` and sends real test requests to `GET /api/resource` with an `X-API-Key` header. Set the backend URL in the dashboard if it is not running at `http://localhost:8080`.

## Notes
- Request rows and summary cards reflect requests made in this browser session.
- The traffic chart is illustrative, not Prometheus/backend telemetry.
- Limit/window sliders are display-only; configure the Go service with `RATE_LIMIT`, `RATE_WINDOW_SECONDS`, and `RATE_LIMIT_ALGORITHM` environment variables.
- For cross-origin development, configure CORS in the Go API before using a separate frontend origin.
