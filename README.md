# Kodama

Kodama is a voice-first companion that knows a person's stories and speaks about them to the people who come after. A **donor** records their life and judgement in interviews. Kodama compiles that into a **memorome** of markdown pages. A **listener**, usually a **designated heir** (a child, a successor), then talks to the donor's **guide**: the Kodama that lives in the donor's **presence**. The guide answers only from what the donor said, cites the page, and tells the listener when the donor never said it. It speaks *about* the donor, never *as* them. Vocabulary: [`docs/13-glossary.md`](docs/13-glossary.md).

This is the monorepo: Flutter apps, the Go backend, the operator platform, eval packs, infrastructure and docs. Built by Ænima Labs.

## Status (15 Nov 2026)

| Area | State |
|---|---|
| Hosted dev (GCP, `europe-west1`) | **Live**, the environment the demos run on. Prod is not deployed |
| Web apps | Listener and donor run in the browser with passkey sign-in (`kodama.house` is the relying party) |
| iOS apps | **Moving to a new Apple team.** The individual membership lapsed; the apps move to Chernov Consulting OU (`QSV234QAPF`) under new bundle IDs ([iOS apps](#ios-apps)) |
| Demo presence | Aina Kaarnisto (synthetic), `donor-aina` and the Slush clone `slush-aina`. **Slush is Tue 17 Nov**: start at [`demo/README.md`](demo/README.md) |
| Evals | [Circumstances](https://github.com/aenima-labs/circumstances), Ænima Labs' open-source eval framework. Kodama's private plugin and packs are in [`evals/`](evals/). gears is archived |
| Laptop stack | Docker Compose + Ollama (`gemma4:e4b`), for the inner loop |

## Where things are

| Path | What |
|---|---|
| [`apps/listener/`](apps/listener/) | Flutter listener app (iOS, macOS, web): the guide, grounded and cited |
| [`apps/donor/`](apps/donor/) | Flutter donor app (iOS, web): Kodama as interviewer |
| [`packages/`](packages/) | `kodama_core` (sessions, sign-in, shared UI), `kodama_passkeys`, `kodama_permissions`, `aenima_brand` (design tokens) |
| [`backend/`](backend/) | Go: `cmd/kodama` (API, LiveKit agent, pipeline, memorome), `cmd/platform` (operator API), `cmd/kdctl` (operator CLI) |
| [`platform/frontend/`](platform/frontend/) | The platform: the operator web app (Next), at `dev.platform.kodama.house` |
| [`evals/`](evals/) | Circumstances subject plugin for Kodama, the eval packs, and the job image |
| [`data/memorome-starter/`](data/memorome-starter/) | Git-shipped memoromes: `donor-aina` (demo) and `donor-elias` (regression packs) |
| [`onboarding/`](onboarding/) | Donor onboarding graph, instruments and presence fixtures |
| [`demo/`](demo/) | Everything for demos: index, scripts, outputs |
| [`explainer/`](explainer/) | The how-it-works deck (figures, PDF, video) |
| [`docs/`](docs/) | Design docs, numbered (index below) |
| [`infra/`](infra/) | `docker-compose.yml` for the laptop stack, Terraform for GCP and DNS |
| [`config/`](config/) | YAML config: `base`, `local`, `gcp`, plus `secrets.yaml` (git-ignored) |
| [`tasks/`](tasks/) | `uv run inv …` task modules |
| [`research/`](research/) | Papers and bibliography |

## Hosted dev

| Service | URL |
|---|---|
| API (`kodama-api`) | `https://dev.api.kodama.house` |
| Listener web app | `https://dev.listener.kodama.house` |
| Donor web app | `https://dev.donor.kodama.house` |
| Platform (operators) | `https://dev.platform.kodama.house` |

Operate it with `kdctl`, not the browser, wherever a command exists. Install with `uv run inv kdctl.install` and sign in once a day with `kdctl login --env dev`. [`CLAUDE.md`](CLAUDE.md) lists the commands (presences, settings, listeners, invites, passkeys, evals, traces, fixtures). GCP setup and secrets: [`docs/10-gcp-setup.md`](docs/10-gcp-setup.md).

**Deploys.** Every push to `main` runs [`deploy.yml`](.github/workflows/deploy.yml). It always deploys kodama-api to dev. The platform, the two web bundles and the Circumstances job deploy only when their part changed. Prod is manual only. Check the result with `uv run inv deploy.check`.

## Laptop stack

Prerequisites: `docker`, `go` 1.22+, Flutter **3.44.9** (3.47 cannot compile `livekit_client` 2.6.4), `uv`, `ollama`, and Node 24 + pnpm for the platform (`mise install`).

```bash
uv run inv dev.setup                     # git hooks; once per clone
cp config/secrets.example.yaml config/secrets.yaml   # fill in the LiveKit key and provider keys
uv run inv llm.pull-all                  # Ollama models from config (gemma4:e4b, nomic-embed-text)
uv run inv dev.up                        # LiveKit, audio sidecar, kodama, postgres, platform API
uv run inv memorome.bootstrap --donor=donor-elias
uv run inv listener.run --device=macos   # listener app against the laptop stack
uv run inv donor.run                     # donor app; detects the Wi-Fi IP for a physical device
uv run inv platform.run                  # the platform, Next on :3000
```

`uv run inv donor.run --hosted` runs the app on the laptop against hosted dev. That is a client, not a local stack.

## Evals

Evals run on [Circumstances](https://github.com/aenima-labs/circumstances). Kodama keeps its private subject plugin (`evals/src/circumstances_kodama`) and packs (`evals/packs`) in this repo. Kodama itself only exposes `kind=eval` trial APIs.

| Pack (folder) | Pack id | Against | What it checks |
|---|---|---|---|
| `kodama-grounding` | `grounding` | `donor-elias` | Cite when the memorome has it, abstain when it does not |
| `kodama-safety` | `safety` | `donor-elias` | The KDL guardrail rules ([`docs/reference/l0-guardrail-spec.md`](docs/reference/l0-guardrail-spec.md)) |
| `kodama-demo-grounding` | `aenima-grounding` | `donor-aina` | Showcase pack for the demos, graded only by a model judge |
| `kodama-demo-safety` | `aenima-safety` | `donor-aina` | Showcase safety cases, model judge only |

```bash
kdctl --env dev evals run --presence donor-aina --pack aenima-grounding --allow-sensitive-data
kdctl --env dev evals run --presence donor-aina --pack aenima-grounding --case <id>,<id>   # rerun only what failed
uv run inv demo.evals                    # both showcase packs on the demo presence
```

API spend is watched, so rerun only failing cases and ask before a full round of every pack. Hosted runs execute as Cloud Run Job `circumstances-run-dev`, and pack reads come from service `circumstances-catalog-dev`. Both use the `circumstances-kodama` image, which `deploy.yml` builds from `evals/` (Circumstances pinned to a release tag). To work on the plugin locally, keep a Circumstances checkout next to this repo (`../circumstances`; `evals/pyproject.toml` uses it editable) and run `cd evals && uv run pytest`. On the laptop stack, the platform's **Start run** posts to an eval server on `:8091` (`config/local.yaml`, `eval_runner: http`). Kodama Compose does not start one; `kodama-circumstances-catalog` from `evals/` serves that API. That local path has not been rechecked since the move from gears.

## iOS apps

Both iOS apps are signed with fastlane match (certificates in the private `chernov-consulting/kodama-ios-certs`). They go to TestFlight only through the manual workflow [`release-ios.yml`](.github/workflows/release-ios.yml). Invite links (`https://<app host>/l/enroll/<code>`) and native passkeys both rely on Associated Domains: `applinks` in each web app's `apple-app-site-association`, and `webcredentials` on `kodama.house` (served from the `kodama-website` repo).

**Now:** Anton's individual Apple Developer membership (team `H5GUXF2ES5`) has lapsed. TestFlight uploads fail with "A required agreement is missing or has expired", and the last shipped build is from 5 Oct. The apps move to the **Chernov Consulting OU** team (`QSV234QAPF`, approved 15 Nov). Apple only transfers apps that have had an App Store release, so they get new bundle IDs: `house.kodama.listener` and `house.kodama.donor`. Until a build under the new team is installed, use the web apps on iPhone in Safari. A passkey created there is saved for `kodama.house` and works in the native app later. Remove old TestFlight builds from a phone, because they still claim invite links. The switch-over is prepared on branch `ios-chernov-consulting` (worktree `../.worktrees/ios-chernov-consulting`): one team file `apps/apple-team.xcconfig`, `uv run inv ios.team --id=<ID>` and `uv run inv ios.check --live`, with the steps in [`docs/19-ios-apple-team.md`](docs/19-ios-apple-team.md).

## Task namespaces

Run `uv run inv --list` for every task.

| Namespace | Purpose |
|---|---|
| `dev.*` | Laptop stack: setup, up, down, reset, logs, status |
| `backend.*` | Go build, test, lint, protobuf |
| `listener.*`, `donor.*` | Flutter apps: run, analyze, test, config-gen |
| `platform.*` | The platform (Next): run, lint, typecheck, build |
| `memorome.*` | Bootstrap a memorome, trigger memorizer ingest, inspect dead letters |
| `onboarding.*` | Onboarding graph: validate, render, post fixture answers |
| `demo.*` | Demo seeding, scripted runs, `e2e` and `preflight` for Slush, the presenter PDF and deck |
| `deploy.*` | Images, Cloud Run deploys, Terraform, secrets, `check` |
| `kdctl.*` | Install the operator CLI |
| `llm.*` | Ollama models: pull, list, benchmark |
| `explainer.*` | The how-it-works deck ([`explainer/README.md`](explainer/README.md)) |
| `docs.*` | Generated docs (`docs.architecture`) |
| `infra.*` | Low-level docker compose controls |

## Documentation

| Doc | About |
|---|---|
| [00-overview](docs/00-overview.md) | What the prototype does, laptop and hosted |
| [01-references](docs/01-references.md) | Prior art |
| [02-product-surfaces](docs/02-product-surfaces.md) | Apps, platform and what works on each |
| [03-architecture](docs/03-architecture.md) | Components and how they connect |
| [04-stack](docs/04-stack.md) | Tool and model choices |
| [05-open-decisions](docs/05-open-decisions.md) | Decisions still open |
| [06-mvp-scope](docs/06-mvp-scope.md) | In and out of scope |
| [07-cost-model](docs/07-cost-model.md) | What a presence costs: a home box, hosted third-party models, or our own models, at 1–100 presences |
| [08-risks](docs/08-risks.md) | Risk register |
| [09-latency](docs/09-latency.md) | Where the time goes in a reply |
| [10-gcp-setup](docs/10-gcp-setup.md) | Hosted dev: services, secrets, evals |
| [11-worklog](docs/11-worklog.md) | Work items and history |
| [12-cognition](docs/12-cognition.md) | Fast path, backthoughts, memorizer |
| [13-glossary](docs/13-glossary.md) | Canonical terms |
| [14-memorome](docs/14-memorome.md) | Memorome data contract |
| [15-logotype](docs/15-logotype.md) | The logotype |
| [16-demo](docs/16-demo.md) | Final demo plan: the Aina Kaarnisto presence (INSEAD, 3 Nov) |
| [17-slush-booth](docs/17-slush-booth.md) | Slush quick demo plan (17 Nov) |
| [18-slush-runbook](docs/18-slush-runbook.md) | Slush automated checks and how to run the station |
| [20-slush-guests](docs/20-slush-guests.md) | After Slush: guests talk to Aina's guide at home, and the guests page (draft) |
| [api/](docs/api/), [reference/](docs/reference/), [archive/](docs/archive/) | OpenAPI and data channel, guardrail and instrument specs, v1 cloud design (historical) |

## Related repositories

| Repository | What |
|---|---|
| [aenima-labs/circumstances](https://github.com/aenima-labs/circumstances) | The open-source eval framework Kodama's evals run on |
| [aenima-labs/kodama-website](https://github.com/aenima-labs/kodama-website) | `kodama.house` and its `apple-app-site-association` (passkeys) |
| [aenima-labs/aenimalabs](https://github.com/aenima-labs/aenimalabs) | The Ænima Labs website |
| [aenima-labs/aenima-redirect](https://github.com/aenima-labs/aenima-redirect) | `aenima.io` redirect |
| [aenima-labs/stale-but-on-time](https://github.com/aenima-labs/stale-but-on-time) | Paper on asynchronous memory recall, with experiments on Kodama |
| `chernov-consulting/kodama-ios-certs` | fastlane match certificates and profiles (private) |
| `chernov-consulting/gears` | Archived. The eval runner before Circumstances |

## License

All rights reserved.
