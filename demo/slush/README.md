# Slush, Tue 17 Nov: the station

Each visitor plays Kaisa for two minutes and asks Aina's guide their own question. It runs on the presence `slush-aina` on dev, where every visit is a first meeting. **The stage script is [`card.html`](card.html)** (`slush card`, then ⌘P: one A4 page).

Everything else you need is one command, `slush`:

| Command | When | What it does |
|---|---|---|
| `slush ready` | Tonight, every morning, after lunch, whenever in doubt | Checks network (ms), API, app, sign-in, presence, first-meeting setting, Kaisa, passkeys. About 1 s, free. Says **READY** or tells you the fix. `--fix` repairs the presence. |
| `slush open` | Before the first visitor | Opens the listener app in its own window, Chrome profile **Booth** |
| `slush watch` | All day, in a terminal beside the app | After each answer: the question, the pages it came from (or that it declined), the photo, and **the line to say**; during the tour, the layer. Clears itself 3 min after a visit |
| `slush reveal` | When someone wants the details | The same once, and opens the full trace on the platform |
| `slush link` | A new device needs Kaisa's passkey | QR code for a phone; `--here` opens it in the station window for this laptop |
| `slush test` | After a deploy, or if something feels off | One automated visit (1 min, about a cent); `--full` is everything (15 min, real tokens) |

The demo itself runs in the browser only. If the platform sign-in expires, `watch` and `reveal` stop, the demo does not; `slush ready` signs you in again.

## Tonight, once

```bash
demo/slush/slush install
```

Then `slush` works from any folder.

1. `slush ready`: it should end with **READY**.
2. `slush open`. The first time, Chrome makes the Booth profile: skip its sign-in offer and allow the microphone.
3. `slush link --here`, then **Create passkey** and Touch ID in the station window. Then `slush ready` lists the new passkey.
4. Spare iPhone: delete any old Kodama TestFlight app, run `slush link`, scan the QR with the Camera, open it in Safari, then **Create passkey** and Face ID. In Safari: aA → Website Settings → Microphone: Allow. In Settings, set Auto-Lock to Never.
5. `slush test --full`, once (15 min). If it says Chromium is missing, run `uv run --group demo playwright install chromium` first.
6. `slush card`, then ⌘P. Print [`handout.pdf`](handout.pdf) for visitors (A4, one page, 100 % scale: the family, the mill, what to ask, L0–L3, our contacts; source `handout.html`). Charge the laptop, the phone, both headsets and the hotspot.

## Morning, and after lunch

```bash
slush ready
slush open
slush watch
```

Put the station window on the left and the `watch` terminal on the right (⌘+ to make the text bigger). Set the headset as the Mac's input and output. Do one warm-up visit yourself, then lock.

## Each visitor

Follow the card: set the scene → hold the tree → hand over the headset → stay silent → read the line from `slush watch` → take the headset back → lock.

Between visitors: lock, tap the photo away, wipe the headset.

## Show how it works

When someone asks how it works, say (or let them say) **"show me how it works"**. Any wording that asks how it works, how it knows, or what is under the hood does the same. Kodama walks through its four layers, one per turn, top down, in about 80 seconds:

| Beat | Layer | What it says, from this presence's pages |
|---|---|---|
| 1 | **L3** her pages | It reads her pages and says only what they say. If this visit already had an answer, it names that page. Where she never said, there is a page too: what she thinks of AI. |
| 2 | **L2** her sittings | Five sittings this autumn; every page comes from her words there. |
| 3 | **L1** her self-portrait | Her questionnaires set how it talks about her; her rule that it must never pretend to be her. |
| 4 | **L0** rules for everyone | Never speaks as her, no medical, legal or money advice, keeps other people's secrets, never makes her up. |

Beats 1 to 3 end with "Shall I go on?". **"Go on"**, "yes" or "next" plays the next one. Any other question leaves the tour and is answered as usual; asking for the tour again picks up where it stopped. Talking over it stops it, like any reply. The listener screen shows a card with the layer, and `slush watch` prints `TOUR 2/4 · L2 · HER SITTINGS` with the pages and a line to say.

The lines are in [`backend/internal/harness/tours/slush-aina.yaml`](../../backend/internal/harness/tours/slush-aina.yaml). They are spoken as written (no model call, so no wait) and still pass the same guards as any answer. A change reaches dev with the next deploy of main.

## If it breaks

| What you see | Do |
|---|---|
| Hold does nothing | Hold longer, your finger on Touch ID. Still nothing: ⌘R, hold again |
| Greeting on screen, no sound | Is the headset the output? ⌘R, hold again |
| Silence > 30 s after "Hmm" | Lock, unlock, ask it yourself as Kaisa |
| "Could not reply" | Lock, unlock: a fresh visit |
| "I'm Kodama, not Emma" | It misheard "Aina". Say "Mum" |
| It answers you, not the visitor | Lock it. Talk only while it's locked |
| Everything slow | `slush ready` shows the ms. Use the hotspot |
| Laptop down | iPhone in Safari: **tap the tree once**, then hold. If **Tap to hear Kodama** shows, tap it |

## After Slush

- The test passkey in `demo/.secrets/passkeys/slush-aina.json` is still the one `demo.e2e` signs in with; revoke it (`kdctl --env dev passkeys revoke <id>`, id in `_meta.passkey_ids`) only when the e2e moves to another presence.
- Visitors are promised their questions are deleted afterwards ([`docs/archive/17-slush-booth.md`](../../docs/archive/17-slush-booth.md) §4.4). `kdctl --env dev sessions delete --presence slush-aina --until <date>` lists what goes; add `--yes` to delete it. Keep what was asked first, without names: [`questions.md`](questions.md).

## Where things are

- [`slush.py`](slush.py) is the tool. The presence, listener, URLs and Chrome profile are constants at the top.
- [`docs/archive/17-slush-booth.md`](../../docs/archive/17-slush-booth.md) (the design), [`docs/archive/18-slush-runbook.md`](../../docs/archive/18-slush-runbook.md) (the test record) and [`docs/archive/20-slush-guests.md`](../../docs/archive/20-slush-guests.md) (after Slush) are the archived background. You don't need them on the day.
