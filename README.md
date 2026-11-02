# Aenima

Monorepo for the Kodama prototype — a voice-first companion that knows a person's stories and speaks about them to the people who come after.

**Goal:** voice-in / voice-out conversation between the Flutter apps and a backend — laptop stack (compose) or GCP-dev (`dev.api.kodama.house`). The only git-shipped donor memorome is Elias (`data/memorome-starter/donor-elias/`). NFC and real auth are still deferred. Vocabulary: [`docs/13-glossary.md`](docs/13-glossary.md).

## Quick start

Prerequisites: `docker`, `go` 1.22+, `flutter` stable, `uv`, `ollama`.

```bash
# 1. Pull the local models (GPU inference on Mac via Ollama)
uv run inv llm.pull --model=gemma3:4b
ollama pull nomic-embed-text

# 2. Copy the secrets template and fill in (LiveKit key locally; MinIO is gone)
cp config/secrets.example.yaml config/secrets.yaml

# 3. Start the backend stack + run migrations
uv run inv dev.up

# 4. Bootstrap the donor memorome (replaces the old corpus.seed step)
uv run inv memorome.bootstrap --donor=donor-elias

# 5. Launch the listener app (macOS desktop)
uv run inv listener.run --device=macos

# 6. In a separate terminal, launch the donor app (auto-detects LAN IP for physical device)
uv run inv donor.run               # physical iOS device — auto-detects Wi-Fi IP
uv run inv donor.run --device=macos  # macOS target
```

The **donor app** (`apps/donor/`) connects as an interviewer — Kodama asks for your name and where you live.
The **listener app** (`apps/listener/`) connects as a friend — Kodama recalls what you shared and grounds claims about Elias in the memorome.

Q&A and KDL eval packs live in the sibling [gears](https://github.com/chernov-consulting/gears) repo (Kodama still exposes `kind=eval` trials and `GET /v1/sessions/{id}`).

The operator desk is `uv run inv platform.run` (Next on `:3000`). The same desk work from a terminal is `kdctl`, installed once with `uv run inv kdctl.install` into Homebrew's bin (`/opt/homebrew/bin`). Then `kdctl login --env dev`. Desk **Start run** needs a gears job-server on the dev stack; Kodama Compose does not start it. In the gears checkout: `docker compose -f docker-compose.job.yml up --build`. Then in `config/local.yaml`:

```yaml
platform:
  eval_runner: http
  eval_job_url: http://host.docker.internal:8091
```

Restart the platform container after that change. Gears posts results to platform `:8090`, not the desk origin `:3000`. Without `eval_runner: http`, Start run records an error (`eval_runner=none`).

## Task namespaces

| Namespace | Purpose |
|-----------|---------|
| `dev.*` | Start/stop/reset the local stack |
| `platform.*` | Platform desk (Next on :3000) |
| `backend.*` | Go build, test, lint, proto-gen |
| `listener.*` | Flutter listener app — run, analyze, test, config-gen |
| `donor.*` | Flutter donor app — run, analyze, test, config-gen |
| `infra.*` | Low-level docker compose controls |
| `corpus.*` | Deprecated. Use `memorome.bootstrap` / `dev.reset`. |
| `memorome.*` | Bootstrap donor memorome, trigger memorizer ingest |
| `llm.*` | Pull models, list, benchmark |
| `explainer.*` | How-it-works deck: data export, build (PDF, HTML, video, PPTX), publish. See [explainer/README.md](explainer/README.md) |
| `kdctl.*` | Install the operator CLI onto the Homebrew bin path |

Run `uv run inv --list` for a full list.

## Layout

```
config/           YAML configuration (base + per-env + secrets)
docs/             Architecture, stack, design decisions
docs/archive/     Snapshot of v1 cloud architecture docs
backend/          Go monorepo (api, agent-worker, pipeline-worker)
apps/donor/       Flutter app — donor role (Kodama as interviewer), including web
apps/listener/    Flutter app — listener role (Kodama as grounded friend), including web
packages/         kodama_core (shared session, login, UI), aenima_brand (tokens), kodama_permissions
infra/            docker-compose.yml + service Dockerfiles
tasks/            Pyinvoke task modules
```

## Documentation

| Doc | Purpose |
|-----|---------|
| [docs/13-glossary.md](docs/13-glossary.md) | Canonical terms (memorome, presence, donor, listener) |
| [docs/00-overview.md](docs/00-overview.md) | What this prototype does |
| [docs/01-references.md](docs/01-references.md) | Prior art we lean on |
| [docs/03-architecture.md](docs/03-architecture.md) | Local stack architecture |
| [docs/04-stack.md](docs/04-stack.md) | Concrete tool choices |
| [docs/06-mvp-scope.md](docs/06-mvp-scope.md) | IN / OUT for this prototype |
| [docs/archive/](docs/archive/) | v1 cloud architecture (historical) |

## License

All rights reserved.
