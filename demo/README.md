# Demos

Start here for any Kodama demo. Both demos use the same synthetic presence, **Aina Kaarnisto** (73, founder of a weaving mill). Her daughter **Kaisa** is the listener. Aina is synthetic; say so once in every demo.

| | Slush quick demo | INSEAD final presentation |
|---|---|---|
| When | **Tue 17 Nov 2026**, in a private room, repeated all day | 3 Nov 2026 (done) |
| Format | ≤ 2 min per visitor. The visitor plays Kaisa and asks their own question | 15 min "Technology and the product", scripted scenes D0–D5 |
| Presence on dev | `slush-aina`: a clone with `listener.memory=session`, so every visitor gets a first meeting | `donor-aina`, which remembers its listeners. Leave it alone for full demos |
| Plan: what the demo is | [`docs/17-slush-booth.md`](../docs/17-slush-booth.md) | [`docs/16-demo.md`](../docs/16-demo.md) |
| On the day: how to run it | [`docs/18-slush-runbook.md`](../docs/18-slush-runbook.md) §3 | [`insead/presenter-script.md`](insead/presenter-script.md) (`inv demo.script` renders the PDF) |
| Automated checks | `inv demo.preflight`, `inv demo.e2e` | `inv demo.api`, `inv demo.web`, `inv demo.evals` |
| Devices | Laptop: Chrome "Booth" profile with a headset. Optional iPhone in **Safari** (see below) | Laptop browser, deck from a PDF |

## Slush: what to do, in order

1. **Passkeys, the day before.** Enroll Kaisa's passkey on each demo device ([runbook §3.1](../docs/18-slush-runbook.md#31-passkeys-one-per-device-set-up-the-day-before)). Mint the invite with `kdctl --env dev invites mint --presence slush-aina --listener <kaisa-id>`.
2. **iPhone: Safari, until a new TestFlight build is installed.** The apps are moving to a new Apple team and bundle IDs (see [Apple account](#ios-apps-and-the-apple-account) below). Delete any old Kodama TestFlight app from the phone first: it still claims invite links and ignores them. Then the invite opens in Safari and the passkey is saved for `kodama.house` in iCloud Keychain. The new native app uses that same passkey, so nobody enrolls twice. After the page loads, **tap the tree once** before holding it: Safari plays the guide's voice only after a tap.
3. **The evening before:** `uv run --group demo inv demo.e2e --level=full` (about 15 min; costs real tokens, so once).
4. **Every morning and after lunch:** `uv run --group demo inv demo.preflight` and `kdctl login --env dev` (the bearer lasts 24 h).
5. **Between visitors:** hold the tree to lock, tap the photo away, wipe the headset.
6. **After Slush:** revoke the test passkey and delete the booth sessions ([runbook §3.7](../docs/18-slush-runbook.md#37-after-slush)).
7. **Guests at home** (draft, nothing built): visitors who say yes at 2:00 get their own sign-in on a separate presence for 30 days ([`docs/20-slush-guests.md`](../docs/20-slush-guests.md)). On the day, Javier only asks and writes down name, email and company.

First time on a laptop: `uv run --group demo playwright install chromium`.

## What is in this folder

| Path | What |
|---|---|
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

## iOS apps and the Apple account

Anton's individual Apple Developer membership (team `H5GUXF2ES5`) has lapsed, and TestFlight uploads under it fail. The apps move to the **Chernov Consulting OU** team (`QSV234QAPF`, approved 15 Nov) under new bundle IDs `house.kodama.listener` and `house.kodama.donor`, because Apple only transfers apps that have had an App Store release. Steps: `docs/19-ios-apple-team.md` on branch `ios-chernov-consulting`. Neither demo needs the native apps: both run in the web listener app.
