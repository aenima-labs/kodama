# kdctl

`kdctl` is the operator CLI for the platform desk. Install it once, from the repo root, next to Homebrew's other binaries:

```bash
uv run inv kdctl.install
```

That writes `$(brew --prefix)/bin/kdctl` (`/opt/homebrew/bin/kdctl` on this Mac). It is then on PATH. Call `kdctl` directly. Do not `go run` it, and do not drive the desk in a browser, when a command below covers the job.

Sign in once a day. The bearer stays in the macOS keychain and is not printed:

```bash
kdctl login --env dev
```

Use it for presences, settings, listeners, invites, passkeys, evals, traces, and the model catalog:

```bash
kdctl --env dev presences get donor-aino
kdctl --env dev settings clone --presence donor-aino
kdctl --env dev settings set --presence donor-aino llm.model=<model>
kdctl --env dev settings deploy --presence donor-aino <draft-id>
kdctl --env dev evals run --presence donor-aino --pack aenima-grounding
kdctl --env dev traces show <session-id>
kdctl --env dev models
```

`--env` is `dev` or `prod`. `--json` is for scripts. `settings clone` prints the new id. `llm.model` is the voice model (`models.realtime`). Embeddings are deployment config, not a presence setting. A missing login exits 3.
