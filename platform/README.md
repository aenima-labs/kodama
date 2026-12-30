# Kodama platform

The web app for operators: presences and their settings, prompt versions, conversation traces and eval runs. The pages are a Next.js app in [`frontend/`](frontend/). Its API is the Go program in [`backend/cmd/platform`](../backend/cmd/platform/), and Next passes requests on to it. In the cloud both ship in one container.

## Test

You need Node 24 and pnpm.

```bash
cd platform/frontend
pnpm install
pnpm lint && pnpm typecheck && pnpm test
```

## Run

The [laptop stack](../docs/23-operations.md#laptop-stack) starts the API on port 8090. Then, from the repository root:

```bash
uv run inv platform.run    # http://localhost:3000
```
