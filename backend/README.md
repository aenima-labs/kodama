# Kodama backend

One Go program holds the voice agent, the API, the memory engine and the jobs that turn interviews into memory pages.

## Where to start reading

| Path | What is there |
|---|---|
| [`memorome/`](memorome/) | The memory engine as a library: page rules, indexing, search and compilation. It imports nothing else from Kodama, and a test enforces that |
| [`internal/harness/`](internal/harness/) | A conversation: turn taking, early drafts, source checks, safety rules and speech |
| [`internal/app/`](internal/app/) | The services: `api`, `agent`, `pipeline` (the memorizer) and `platform` (the operator API) |
| [`internal/model/`](internal/model/) | Speech and language model providers |
| [`internal/data/`](internal/data/) | SQLite for sessions, Postgres for the presence catalog |

| Command | What it is |
|---|---|
| `cmd/kodama` | The backend in one binary |
| `cmd/platform` | The operator API |
| `cmd/kdctl` | The operator command line |
| `cmd/memorome-compile` | Compiles transcript files into memory pages |
| `cmd/recall-bench` | Measures search on labelled questions |
| `cmd/onboarding-tool` | Checks the onboarding definitions |

[The architecture](../docs/03-architecture.md) explains how the parts fit, and [how it thinks](../docs/12-cognition.md) follows one turn.

## Test

You need Go, a C compiler and libopus (`libopus-dev` and `libopusfile-dev` on Debian and Ubuntu, `opus` and `opusfile` with Homebrew). The `sqlite_fts5` tag turns on SQLite's full-text search and is always needed.

```bash
go test -tags sqlite_fts5 -short ./...
go vet -tags sqlite_fts5 ./...
golangci-lint run ./...          # version 2
```

The catalog tests are skipped unless `KODAMA_TEST_POSTGRES_URL` points to a Postgres database.

## Run

The backend needs LiveKit and model providers beside it. Use the [laptop stack](../docs/23-operations.md#laptop-stack).
