# Demos

Start here for any Kodama demo. Both demos use the same synthetic presence, **Aina Kaarnisto** (73, founder of a weaving mill). Her daughter **Kaisa** is the listener. Aina is synthetic; say so once in every demo.

| | Slush quick demo | INSEAD final presentation |
|---|---|---|
| When | Tue 17 Nov 2026 (done), in a private room, repeated all day | 3 Nov 2026 (done) |
| Format | ≤ 2 min per visitor. The visitor plays Kaisa and asks their own question | 15 min "Technology and the product", scripted scenes D0–D5 |
| Presence on dev | `slush-aina`: a clone with `listener.memory=session`, so every visitor gets a first meeting | `donor-aina`, which remembers its listeners. Leave it alone for full demos |
| Plan: what the demo is | [`docs/archive/17-slush-booth.md`](../docs/archive/17-slush-booth.md) (archived) | [`docs/16-demo.md`](../docs/16-demo.md) (the persona); run of show in [`docs/archive/16-demo-run-of-show.md`](../docs/archive/16-demo-run-of-show.md) |
| On the day: how to run it | [`slush/README.md`](slush/README.md) and the stage card `slush/card.html` | [`insead/presenter-script.md`](insead/presenter-script.md) (`inv demo.script` renders the PDF) |
| Automated checks | `slush ready`, `slush test` (runs `inv demo.e2e`) | `inv demo.api`, `inv demo.web`, `inv demo.evals` |
| Devices | Laptop: Chrome "Booth" profile with a headset. Spare iPhone in **Safari** (tap the tree once before holding) | Laptop browser, deck from a PDF |

## Slush on the day

Everything is in [`slush/`](slush/README.md): one command, `slush` (`ready`, `open`, `watch`, `reveal`, `link`, `test`, `card`), and a one-page stage card. Install it once with `demo/slush/slush install`. The plan for guests who wanted more after the two minutes is archived in [`docs/archive/20-slush-guests.md`](../docs/archive/20-slush-guests.md); it was not built.

## What is in this folder

| Path | What |
|---|---|
| `slush/` | The Slush station: the `slush` command, its run sheet and the printable stage card |
| `insead/presenter-script.md` | INSEAD presenter script, timed per slide |
| `insead/script.yaml` | INSEAD run of show as data; `inv demo.api` and `inv demo.web` play it on `donor-aina` |
| `family_photos.py` | Generates Aina's 17 synthetic family photos (Vertex `gemini-3-pro-image`). Both demos and the explainer use them |
| `out/` | Run output, git-ignored: `<time>/` from `demo.api` / `demo.web`, `<time>-e2e/` from `demo.e2e` (report and screenshots) |
| `.secrets/` | Git-ignored: listener tokens, and the test passkeys `passkeys/<presence>.json` used by `demo.e2e` |

## Where the rest lives

| What | Where |
|---|---|
| Aina's memorome (the pages the guide cites) | [`data/memorome-starter/donor-aina/`](../data/memorome-starter/donor-aina/) (photos in `raw/media/photos/`) |
| Presence fixtures | `onboarding/fixtures/demo.yaml`, `onboarding/fixtures/aina/`; `slush-aina` is seeded from Aina's starter (`backend/internal/app/api/eval_fixture.go`) |
| Showcase eval packs | [`evals/packs/kodama-demo-grounding`](../evals/packs/kodama-demo-grounding) and [`kodama-demo-safety`](../evals/packs/kodama-demo-safety) (pack ids `aenima-grounding`, `aenima-safety`), run by Circumstances |
| Demo tasks | [`tasks/demo.py`](../tasks/demo.py); the browser harness is [`tasks/_demo_e2e.py`](../tasks/_demo_e2e.py) |
| Deck and slides | [`explainer/`](../explainer/README.md); `inv demo.deck` splices them into the final deck |

## iOS apps

Neither demo needs the native apps: both run in the web listener app. Their signing and releases are in [`docs/19-ios-apple-team.md`](../docs/19-ios-apple-team.md).
