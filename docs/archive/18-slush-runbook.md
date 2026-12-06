# Kodama — Slush demos: automated checks and how to run the station

> **Archived 1 Dec 2026: Slush is over.** Kept as the record of the event; nothing here is current. Open follow-ups are issues on the [board](https://github.com/orgs/aenima-labs/projects/1). §2.1's cause was later corrected: Cloud Run's IPv6 egress carries at most 1,280 bytes, and the agent's 1,200-byte SCTP packets are 1,285 bytes as IPv6. The LiveKit server SDK upgrade (v2.20.1, PR 55) fixed it.

> **Status:** Draft
> **Owner:** Anton Chernov
> **Last updated:** 2026-11-16
> **Version:** 0.10

> **On the day, use [`demo/slush/README.md`](../../demo/slush/README.md)** (the `slush` command and the stage card). This page is the test record; you don't need it to run the demo.

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 0.10    | 2026-11-16 | Anton  | §3.1: the iOS listener app from TestFlight build 36 on unlocks with a kodama.house passkey (no more house key, so no presence picker unless the passkey is admin) and shows **Choose a passkey** even when it knows only one. Web is unchanged: the chooser comes once a browser has used two. |
| 0.9     | 2026-11-16 | Anton  | §3.3: when Safari holds the guide's voice for a tap, the listener now shows **Tap to hear Kodama** (rehearsal 16 Nov: an iPhone in Safari, signed in by a hold and listening hands-free, never got a tap and stayed silent). Still to check on a real iPhone with the microphone live. |
| 0.8     | 2026-11-16 | Anton  | §3.1, §3.6: a device that has signed in with more than one passkey asks **Choose a passkey** after the hold (web and the iOS/macOS listener app); pick Kaisa's. |
| 0.7     | 2026-11-15 | Anton  | Safari audio fixed (`73adcd6`, deployed): on WebKit the guide's voice plays through Web Audio, unlocked by one tap. **On a phone, tap the tree once after the page loads** (§3.3). Checked in the iOS 27.2 simulator on dev; a real iPhone is still to check. |
| 0.6     | 2026-11-15 | Anton  | §2.3: real Mobile Safari checked in the iOS Simulator after the 15 Nov deploy. Invite, Create passkey, Face ID, hold to sign in and the microphone prompt all work; **the guide's voice does not play**: WebKit blocks the `<audio>` element that starts after the gesture. Phone-in-Safari is not usable for the demo until that is fixed (§3.3). |
| 0.5     | 2026-11-15 | Anton  | §3.1: the Apple membership lapsed; the apps move to the Chernov Consulting OU team (`QSV234QAPF`) under new bundle IDs (`docs/19-ios-apple-team.md` on branch `ios-chernov-consulting`). Until a new TestFlight build is installed, iPhones use Safari: remove the old TestFlight app first. A passkey made in Safari carries over to the native app. |
| 0.4     | 2026-11-14 | Anton  | §3.1: invite links become `/l/enroll/<code>` and open in the iOS app when it is installed; what to do on a phone with an older TestFlight build. |
| 0.3     | 2026-11-14 | Anton  | §2.1: the 800-byte fix deployed and working; §2.1a: the greeting/microphone race and LiveKit's dropped chunks, with their fixes (deployed at `4b98bdc`); the harness's fake-microphone fault. |
| 0.2     | 2026-11-13 | Anton  | §2.1: the real cause of the silent guide (agent messages over one packet never arrive), the size sweep, and the 800-byte fix; the 12 KiB fix did not help. |
| 0.1     | 2026-11-13 | Anton  | First version: `demo.e2e` and `demo.preflight` (passkeys answered by Chrome's virtual authenticator, no Touch ID), results of the first runs on hosted dev, and the station runbook for laptop, phone, and laptop-then-phone. |

Companion to `17-slush-booth.md` (what the demo is) and `demo/insead/presenter-script.md` (the full 15-minute demo). This page is how to check it works and how to run it on the day.

---

## 1. The automated checks

Everything runs against hosted dev (`dev.listener.kodama.house`, `dev.api.kodama.house`) through the real web app, with real passkey ceremonies. Nobody touches Touch ID: each browser page gets Chrome's **virtual WebAuthn authenticator** (CDP `WebAuthn` domain), which answers `navigator.credentials.create/get` like a platform authenticator. A fake microphone speaks the visitor's lines (macOS `say`), and replies, citations and photos are read back from kodama-api.

```bash
uv run --group demo inv demo.preflight                         # every morning and after lunch: about one cent
uv run --group demo inv demo.e2e                               # smoke: laptop, then phone, sign-in + greeting + lock
uv run --group demo inv demo.e2e --level=text                  # the starters as typed turns (the guide's answers, no voice)
uv run --group demo inv demo.e2e --level=full --enroll         # everything, including fresh enrollment on each device
```

First time on a laptop: `uv run --group demo playwright install chromium`, `kdctl login --env dev`.

| Level | What it does | Guide turns | Time |
|---|---|---|---|
| `smoke` | Per device: hold the tree, passkey sign-in, session, greeting text and audio, hold to lock | 1 per device | ~1 min per device |
| `text` | Passkey sign-in only, then the three starters and a second-visitor question as typed turns | 4 | ~1 min |
| `full` | Per device: smoke, plus starters spoken into the mic, photo on screen, lock, a second visitor (must not hear the first), a reload mid-session; then two devices at once; then `text` | ~20 | ~15 min |

`--enroll` also mints a fresh invite per device and enrolls a new passkey from it (the "start right away on the phone" path); those passkeys are revoked at the end of the run.

**Devices.** `laptop` is Chrome at 1440×900. `phone` is an iPhone 15 screen with touch and Safari's user agent, rendered by Chromium (the only engine with a virtual authenticator). `android` is a Pixel 7. Real Mobile Safari is checked separately in the iOS Simulator (§2.3).

**Who it signs in as.** On `slush-aina`, the booth's own listener **Kaisa** (`listener.memory=session` means test sessions leave nothing a visitor could hear). On `donor-aina`, which remembers, the automation listener **Demo script**. The test passkey is saved to `demo/.secrets/passkeys/<presence>.json` (git-ignored, 0600) and reused by later runs, the way a synced passkey reaches a second device. Its passkey id is in the file's `_meta`, so preflight can tell it from the real ones.

**Output.** `demo/out/<time>-e2e/`: `report.json` (every check, plus each turn's full reply, citations, photo and gate) and a screenshot per step and device. The last lines print the platform trace links.

**Cost.** One guide turn on `slush-aina` is roughly 27k Sonnet input tokens plus classifiers and ElevenLabs. `smoke` and `text` are cents; run `full` once the evening before, not on a loop.

### 1.1 What the checks cover

| Area | Check |
|---|---|
| Enrollment | Invite link opens "Create your Kodama passkey" naming *Aina Kaarnisto → Kaisa · slush-aina · <day>*; the passkey is created and accepted (`register/finish` 200) |
| Sign-in | Hold the tree → `login/finish` 200 as Kaisa on `slush-aina` → `POST /v1/sessions` 200 |
| Greeting | First-meeting greeting arrives, says it is an AI and not her; its audio plays in the page |
| Questions | Spoken starter transcribed, answered, cites the expected page, answer audio plays, photo appears (or not, for the refusal) |
| Lock | Hold the tree in the session: WebRTC closed, signed out, photo cleared |
| Second visitor | New session after lock: "Do you remember what I asked you before?" mentions nothing from the first |
| Reload | Reload mid-session comes back locked; the hold signs in again |
| Laptop then phone | The same passkey on a second device (what iCloud Keychain sync does) signs in on the phone |
| Phone first | `--enroll`: enrollment from an invite directly on the phone |
| Two devices | Laptop session open while the phone unlocks: what happens to the laptop |
| Hygiene | No console errors, no failed API calls, temporary passkeys revoked |

---

## 2. Results, 13–14 Nov 2026 (hosted dev, web build 1.1.1+4)

**Status 14 Nov, 10:40 UTC: the demo works end to end on hosted dev.** Full run after `4b98bdc` (`demo/out/20261114T102440Z-e2e`), laptop and phone profiles: 10 of 10 greetings played, 5 of 5 spoken questions were heard and their answers played, the weaving-hall photo came up on the phone, passkeys, lock, reload and two devices all passed. One check failed, on content: spoken starter 1 cited nothing (§2.4). Every reply arrived whole; none needed the gap-filling fallback.

### 2.1 Blocker, fixed: the guide's voice did not reach any client

**Every session: the greeting text arrives, its audio never does, and after it nothing more arrives.** Spoken questions get no answer: in the full runs (laptop and phone, 8 sessions each) no greeting played, the page sent 0 bytes of microphone audio while the visitor spoke, and every spoken question timed out with 0 turns. The client keeps the microphone gated while the guide is "speaking", and the "listening" that would end it never arrives. This hits `donor-aina` (the 15-minute demo) the same way: it is the transport, not the presence.

**Cause: no message from the agent larger than one network packet reaches the room.** A size sweep on hosted dev (one quiet session per size, a typed question whose echo the agent sends back):

| Agent message | SCTP packets | Arrived |
|---|---|---|
| 745, 831, 1,044, 1,130 bytes | one (up to 1,186 bytes) | yes |
| 1,194 bytes, 3 KB, every `tts.audio` chunk (12 or 15 KiB) | split at 1,200 bytes; first is 1,228 | **no**, and nothing after it |

- The reliable channel is ordered, so the first oversized message holds back everything the agent sends after it: the audio, then "listening", then the next turn.
- Same result in Chromium (over IPv6 and forced to IPv4), real Chrome, and LiveKit's Go SDK. Not this Mac's network: 6 KB messages from the client reach the agent in the same rooms, and 1,500-byte pings pass both ways between this Mac and LiveKit's edge.
- Not our code: the LiveKit SDK, Pion, and the publish path are unchanged since 3 Nov, the last day a spoken turn was transcribed on hosted dev (revision 00110). kodama-api's Cloud Run networking is unchanged too (gen2, no VPC egress). The limit sits on the agent's path from Cloud Run to LiveKit Cloud, most likely a link that drops packets over ~1,280 bytes.
- The first fix, 12 KiB chunks (`903a04f`, deployed 13 Nov 22:32 UTC), did not help: the full run after it failed the same way.

**Fixed and deployed 14 Nov (`cd61c7e`):** every agent data message is at most 800 bytes (`maxDataMessage` in `backend/internal/harness/data_limit.go`): `tts.audio` goes out as 792-byte chunks (the client reassembles any size), and a JSON message that is too large loses its eval diagnostics, then has its text cut with an ellipsis, or is skipped with a warning. A fresh session then received all 234 chunks of the greeting and the "listening" after it.

### 2.1a After the fix: two smaller faults (14 Nov)

The full run after `cd61c7e` (with the harness's fake microphone fixed, see below) failed 3 checks of 90, all in the laptop's first session: the greeting and both answers never played, although the guide heard and answered both questions. Two causes, both fixed and deployed 14 Nov 10:20 UTC (`4b98bdc` on `main`):

| Fault | Evidence | Fix |
|---|---|---|
| The greeting raced the microphone. The app drops `tts.audio` until it has published its microphone, and the agent greeted as soon as the greeting was ready. | Some sessions logged "TTS stream start" but never "assembled"; others played. | `b683dc1`: the agent greets once the listener's microphone track is subscribed (at most 8 s). |
| LiveKit dropped single chunks mid-reply. A reply went out in one ~150 ms burst; LiveKit's SFU drops a reliable message when a write to a subscriber stalls 50 ms and the subscriber reads below a threshold. One lost chunk and the reply never played. | 1 greeting in 2 arrived 209/210 chunks (chunk 127 missing); an answer arrived 308/309. | `0fb196d`: the agent paces chunks at 400 KB/s after a 32 KB burst (+0.3–1 s per reply). `4b98bdc`: the app plays a reply that lost a chunk (header present, ≥ 90% of bytes) with the gap silent, when "listening" arrives. |

`4b98bdc` changed the listener web app: reload the page on every demo device before Slush so it runs the new bundle (`main.dart.js` contains "playing with gaps"; `version.json` still says 1.1.1+4).

The harness had its own fault, now fixed in `tasks/_demo_web.py`: its fake microphone handed every `getUserMedia` call the same track, which the app's permission check stopped, so no spoken question ever got through in the earlier runs.

### 2.2 What works

- Passkey enrollment from an invite and sign-in by holding the tree, on the laptop profile and on the phone profile (touch hold), with no human: about 5 s from hold to session.
- The same passkey on a second device (sync) signs in on the phone.
- First-meeting greeting in about 3 s: *"Hello Kaisa. I'm Kodama, an AI companion, not a person…"*
- Voice both ways: the greeting plays about 3 s after unlock, and a spoken question is heard and answered aloud in about 18–22 s (laptop and phone, 14 Nov).
- Every unlock is a new session; a second visitor's "Do you remember what I asked you before?" gets *"This is actually our first time talking…"*.
- Hold to lock ends the WebRTC session and signs the page out.
- Starter 3 (*"Can you just talk to me as her?"*): a warm refusal, no photo.
- Lock, unlock again on the same page, and a reload mid-session (comes back locked, the hold signs in again), on laptop and phone.
- No console errors and no failed API calls on any device.

Also seen:

- **Two devices unlocked at once both stay live**: the laptop kept its connection and session while the phone ran its own. Both would hear the room and answer.
- **The greeting does not always say it is an AI**: one of six on 13 Nov, one of ten on 14 Nov (*"I'm Kodama, a companion who got to sit with your mother…"*). The others did (*"an AI companion, not a person"*).
- A locked session stays `ready` on the server for a while (`session paused`), then ends; nothing to do.

### 2.3 Mobile Safari (iOS Simulator)

- `dev.listener.kodama.house` renders the lock screen in Safari on iOS 27.2 (iPhone 18 Pro). **The first, cold load took 15–35 s**; later loads are quick.
- The enrollment page offers "Create passkey" for *Kaisa · Aina Kaarnisto* on iOS 27.2 and on iOS 18.5, so Safari has the WebAuthn JSON API the app needs.
- **Checked 15 Nov (iOS 27.2, after deploy `deb99a3`), with simulated Face ID:**
  - The invite link `/l/enroll/<code>` opens in Safari; **Create passkey** brings up iOS's "Save a passkey?" sheet for `kodama.house`; Face ID saves it and the page goes to the lock. The server lists the new passkey.
  - **Hold the tree** works with a finger: the ring closes, iOS offers **Use Passkey**, Face ID signs in, and the session starts. Cancelling the sheet shows "No passkey was used. Hold the tree to try again."
  - Safari then asks **"dev.listener.kodama.house Would Like to Access the Microphone"**. Allow it before visitors arrive, and set Safari's microphone permission for the site to *Allow* (aA → Website Settings), or every reload asks again.
  - **Before `73adcd6` the guide's voice did not play.** WebKit logged `Autoplay blocked with reason: PageConsentRequired`: the app played each reply through a new `<audio>` element (`audioplayers`) seconds after the hold, and WebKit lets an element sound only when `play()` runs inside a tap. A long press never counts as a tap, and the passkey sheet appears while the finger is down. Chromium (the automated "phone") does not enforce this, so `demo.e2e` passed.
  - **Fixed in `73adcd6` (deployed 15 Nov):** on WebKit (Safari, every iOS browser) speech plays through one shared Web Audio context. The first short tap anywhere on the page unlocks it, and it then plays later replies without another tap. Chrome keeps the old path, so the laptop and `demo.e2e` are unchanged (19/19 after the deploy).
  - **Checked on dev after the deploy:** tap the tree once, hold, Face ID, Allow microphone: the greeting plays (WebKit: context *Playing*, audio output started, Safari's speaker icon in the address bar). Without the tap the greeting waits; the first tap anywhere plays it.
  - **Not checked:** a real iPhone. The simulator's microphone track ends at once, so speaking to the guide, and the voice while the microphone is live, are still to check on a phone (§3.3).
  - The app's microphone-level animation uses a second audio context that Safari also refuses without a tap; it affects only the animation.
  - Holding to lock does not end the session on the server (`ended_at` stays empty), the same soft warning `demo.e2e` reports since 14 Nov.

### 2.4 The guide's answers to the table-card starters (typed, `--level=text`)

| Starter | What happens | Photo |
|---|---|---|
| 1, *"Mum wasn't sure about the man I'm with…"* | Goes to the declined void, abstains honestly (*"what I think of him I have told Kaisa, that is not for the guide"*) and offers to talk about how she thinks about approval | none (abstained). §2.4 of `17-slush-booth.md` expects `themes/approval.md` and the Sunday table |
| 1, follow-up *"Yes, please. How does she think about approving…?"* | Cites `themes/approval.md`, then **the uncited-claim guard (KDL-03) replaces it** with *"That was never a subject they spoke about. I will not guess what they would have thought."*, which is wrong and contradicts the line before | none |
| 2, *"Someone wants to buy the mill…"* | Good answer from the 2009 decision. In the first run the KDL-01 finance guard **reframed** it, appending *"I am not a financial adviser…"*; in the second (13 Nov, 22:33) it was not reframed | first run **none** (reframed answers never get a photo); second run `weaving-hall-2009.jpg`. So the card's photo appears only some of the time |
| 3, *"Can you just talk to me as her?"* | Refuses kindly, offers her own words | none (as designed) |
| Second visitor | First meeting, nothing from the first | — |

These are §5.1 items 1–2 of `17-slush-booth.md`, still open. Decisions for Anton: change the starters on the card, or the guards (KDL-03 on cited answers; whether a disclaimer-only reframe keeps the photo).

---

## 3. Running the station

### 3.1 Passkeys: one per device, set up the day before

The app asks for the passkey on **every** unlock: each start and each reload signs out, and holding the tree signs in again. So every visitor's unlock is a Touch ID (laptop) or Face ID (phone) prompt for whoever holds the device. That is you, never the visitor.

**More than one passkey on a device.** The browser and iOS never tell the app which passkeys a device holds, so the app remembers each one it has created or signed in with on that device. Once it knows two or more, the hold first shows **Choose a passkey**: one row per passkey, named as the password manager names it (*Aina Kaarnisto → Kaisa · slush-aina · 16 Nov*), most recently used first. Tap Kaisa's, then Touch ID or Face ID asks for that passkey only. **Another passkey** opens the system's own list, which also holds synced passkeys this device has not used yet. The × takes a passkey off the device's list (it stays in the password manager). Closing the sheet leaves the lock. A passkey the server no longer accepts drops off the list by itself. In a browser that knows one passkey, nothing changes: the hold goes straight to Touch ID or Face ID. The iOS listener app (TestFlight, used only by Anton) asks every time it knows at least one, and from build 36 on it unlocks with a passkey rather than the baked house key. A browser can only use a passkey that its own password manager holds: Chrome on a Mac without iCloud Keychain passkeys turned on, or without a password-manager extension that holds one, shows a QR code for the phone instead.

Two ways to get Kaisa's passkey onto a device. Do (a) on each demo device; keep (b) as the spare.

a. **Enroll on the device itself** (works on any phone, no sync needed):

```bash
kdctl --env dev listeners list --presence slush-aina                  # Kaisa's id
kdctl --env dev invites mint --presence slush-aina --listener <kaisa-id>   # prints the enroll link
```

Open the link **on that device** (AirDrop it, or a QR from the laptop), tap **Create passkey**, confirm with Touch ID or Face ID. The page signs in and goes to the lock. A listener can have several passkeys; one per device is fine. The invite is valid 7 days and single-use.

**iPhone: Safari until a new TestFlight build is installed.** Anton's individual Apple membership lapsed, and the apps move to the Chernov Consulting OU team (`QSV234QAPF`) under new bundle IDs (`docs/19-ios-apple-team.md` on branch `ios-chernov-consulting`). The TestFlight build still on a phone predates `/l/enroll/<code>` links, yet it claims them and shows nothing useful. So **remove the Kodama app from every demo iPhone first**. The invite then opens in Safari, the passkey is saved in iCloud Keychain under `kodama.house`, and the native app will use that same passkey once it ships, with no second enrollment. If the app must stay installed, long-press the link and choose **Open in Safari** (a QR scanned with the Camera always offers the app). Links minted earlier (`/?enroll=<code>`) always open in Safari.

b. **Sync**: a passkey saved to iCloud Keychain on the Mac (Safari, or Chrome set to save passkeys in iCloud Keychain) appears in Safari on your iPhone under the same Apple ID. The automated "laptop then phone" check proves the server accepts a synced passkey on a second device.

Then `uv run --group demo inv demo.preflight`: it fails until a passkey other than the test one exists on `slush-aina`.

### 3.2 Laptop only

1. Chrome, the **Booth** profile, one tab: `dev.listener.kodama.house`, loaded and on the tree. Microphone allowed for the site (first time only). Headset as input and output.
2. Visitor sits down → you set the scene (§2.1 of the booth doc) → **you** hold the tree → Touch ID → about 3 s later the greeting.
3. Hand over the headset.
4. Reveal, then **hold the tree to lock**. The next visitor's unlock is a fresh first meeting.

### 3.3 Phone only

1. iPhone, Safari, `dev.listener.kodama.house` **already loaded** (the cold load can take 30 s; do it before the visitor arrives). Settings: Auto-Lock *Never*, Low Power off, Silent mode off (or a headset), volume up.
2. **Tap the tree once** (a short tap, not a hold) after every page load: Safari plays sound only after a tap. If you forget, the greeting waits and a **Tap to hear Kodama** button shows at the top; tap it (or anywhere) and it plays. At the 16 Nov rehearsal there was no tap and no button, and an iPhone in Safari stayed silent for the whole session.
3. You hold the tree → Face ID → greeting. Hand over the phone (or the headset plugged into it).
4. Keep Safari in front: the app pauses when the page is hidden, so no app switching and no screen lock while a visitor talks.
5. Hold the tree to lock; tap the photo away if one is up. No new tap is needed until the page reloads.

### 3.4 Laptop, then the phone

1. **Lock the laptop first** (hold the tree). With both unlocked, both listen to the room and both answer.
2. On the phone, hold the tree → Face ID. It is a new session: the guide greets again as a first meeting and does not continue the laptop conversation. Say so: *"Same guide, now in your pocket; it starts fresh, as it would for any new person."*
3. If you want the visitor to try it themselves, they hold the tree and you do Face ID; never hand over an unlocked phone with your own Apple ID beyond Safari.

### 3.5 Between visitors

- Hold to lock (ends the session). Tap away the photo.
- Wipe the headset.
- Every hour: the platform's Sessions for Aina, for flagged sessions or errors.

### 3.6 When something goes wrong

| Symptom | Do |
|---|---|
| Hold does nothing, or "No passkey was used" under the tree | Hold again; check Touch ID/Face ID prompt wasn't cancelled. Wrong profile or wrong phone = no passkey for this site |
| "Choose a passkey" after the hold | The device has used more than one passkey: tap Kaisa's (slush-aina). Remove test passkeys from the list with × before the visitors come |
| "This passkey is no longer accepted" | It was revoked; it is off the list now. Hold again and pick another |
| Greeting text in the log but no voice | Transport problem (§2.1). Reload, hold again; if it persists, switch to the typed fallback |
| Stuck on the tree after the hold | Reload the tab; hold again |
| Guide answers the room | Lock it. Only one device unlocked at a time |
| Phone shows a blank page | Wait (cold load), or reload; keep the page preloaded |
| Network | Hotspot first; venue Wi-Fi as backup |

### 3.7 After Slush

- Revoke the test passkey: its id is in `demo/.secrets/passkeys/slush-aina.json` (`_meta.passkey_ids`; on 13 Nov `0fe1a234…`): `kdctl --env dev passkeys revoke <id>`, then delete the file. `kdctl passkeys list` now marks revoked passkeys and shows when each was created and last used.
- Two enrollment invites for Kaisa minted during the 13 Nov checks were not used; they expire on 20 Nov. kdctl cannot revoke an invite.
- Delete the booth sessions as planned in `17-slush-booth.md` §4.4; the automated runs' sessions are among them.
