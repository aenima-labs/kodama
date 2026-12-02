# kdctl

`kdctl` is the operator CLI for the platform. Install it once, from the repo root, next to Homebrew's other binaries:

```bash
uv run inv kdctl.install
```

That writes `$(brew --prefix)/bin/kdctl` (`/opt/homebrew/bin/kdctl` on this Mac). It is then on PATH. Call `kdctl` directly. Do not `go run` it, and do not drive the platform in a browser, when a command below covers the job.

Sign in once a day. The bearer stays in the macOS keychain and is not printed:

```bash
kdctl login --env dev
```

Use it for presences, settings, listeners, invites, passkeys, evals, traces, and the model catalog:

```bash
kdctl --env dev presences get donor-aina
kdctl --env dev presences set donor-aina --display-name "Aina Kaarnisto"
kdctl --env dev settings clone --presence donor-aina
kdctl --env dev settings set --presence donor-aina llm.model=<model>
kdctl --env dev settings deploy --presence donor-aina <draft-id>
kdctl --env dev evals run --presence donor-aina --pack aenima-grounding --allow-sensitive-data
kdctl --env dev traces show <session-id>
kdctl --env dev models
kdctl --env dev fixtures apply demo --presence donor-aina
kdctl --env dev invites mint --presence donor-aina --listener <listener-id> --email <address> --note "<text>"
```

`fixtures apply <name> --presence <slug>` resets a presence to the known-good state in `onboarding/fixtures/<name>.yaml`: display name, status, the donor's onboarding answers, the L1 self-portrait answers from `onboarding/fixtures/<responses>/l1_responses.yaml`, and onboarding marked complete, so neither the donor app nor the interviewer starts onboarding again. It overwrites whatever is there, so run it after a demo has changed the presence. The persona values are data in that YAML file; kodama-api reads it from its image, so an edit to it reaches hosted dev with the next kodama-api deploy.

`settings set` also pins a stored prompt version: `prompts.friend=3` (likewise `prompts.interviewer`, `prompts.schema_default`, `prompts.recall_reader`). A prompt edit reaches a presence only through that pin. `--env` is `dev` or `prod`. `--json` is for scripts. `settings clone` prints the new id. `llm.model` is the voice model (`models.realtime`). `fillers=off|light|normal|heavy` is how much Kodama says while a reply is prepared, and `fillers.after_ms=N` the wait before the first phrase. `recall=tool|wait|background|both` is where memorome recall sits on a listener's reply path (`tool`, the default, leaves it to the model's `memorome_search`); `recall.tool=on|off`, `recall.wait_level=N` and `recall.background_level=N` refine it (`docs/12-cognition.md` §4.1): level 0 is the fused search, 1 adds filters, cues and links, and 2 has a model, the recall reader, keep the pages the reply needs. `recall.neighbors=on` also offers the listener's reply model `memorome_neighbors`, the walk along a page's links (default `off`); it needs the lookup tools, so a mode that withholds them takes `recall.tool=on` with it. `recall_reader.provider=…` and `recall_reader.model=…` pick that model (`models.recall_reader`; each provider defaults to its fast model, Ollama to the deployment's `ollama.model`), `recall_reader.temperature=T` (0 to 2; 0, the default, leaves it to the provider) its sampling, and `prompts.recall_reader` its prompt. `memorizer.jobs=off` keeps a presence's sessions from the memorizer during an evaluation run. Embeddings are deployment config, not a presence setting. A missing login exits 3.

## Work tracking

Kodama's work is tracked as issues on the Ænima Labs board (https://github.com/orgs/aenima-labs/projects/1), not in files here. Start from a ticket: find or open one before writing code. `hq` lives in `aenima-labs/hq` (`/Users/achernov/projects/aenima/hq/bin/hq` on Anton's Mac):

- `hq start kodama#N` when you take it; work on a branch.
- The PR body says `Closes #N`; when the PR is open, `hq review kodama#N`.
- Docs say how things work now. Status, plans, to-dos and open decisions go in issues, never in `docs/`.
- Merge only after CI is green and Anton agrees. Never `gh pr merge --auto`: `main` has no required checks, so it merges at once.

The rest of the loop (new tickets, blocking, decisions, the `anton` label) is in `aenima-labs/hq` `AGENTS.md`.
