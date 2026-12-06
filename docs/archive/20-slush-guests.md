# Kodama — After Slush: Slush guests talk to Aina's guide at home

> **Archived 1 Dec 2026: Slush is over.** Kept as the record of the event; nothing here is current. Open follow-ups are issues on the [board](https://github.com/orgs/aenima-labs/projects/1).

> **Status:** Draft
> **Owner:** Anton Chernov
> **Last updated:** 2026-11-15
> **Version:** 0.1

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 0.1     | 2026-11-15 | Anton  | First draft. Visitors who ask for it after the two minutes at Slush get their own sign-in to Aina's guide for 30 days, in the web app. One guest presence with one listener per guest, not a presence each. A guest record and a guests page on the platform (a small CRM). Nothing to build before 17 Nov. |

Companion to `17-slush-booth.md` (the two minutes at Slush) and `18-slush-runbook.md` (how to run the station). This page is what happens after: the visitor goes home and keeps talking to the guide, and we see who did.

---

## 1. What it is

Some visitors will want more than two minutes. At 2:00, when Javier takes over, he offers them their own access: *"Want to keep talking to her at home for a month? I'll email you a link."*

| | |
|---|---|
| Who | Slush visitors who say yes: investors and customers we brought in. Tens of people, not hundreds. No public sign-up. |
| What they get | Their own sign-in to Aina's guide, still as Kaisa, for **30 days**, in the **web listener app** (Chrome on a laptop, Safari on an iPhone). The guide remembers them between sessions, and only them. |
| What we get | Who signed in, who came back, for how long, what they asked and whether the guide answered from a page or declined, what it cost. Javier's notes from the follow-ups, next to the usage. |
| Not | A presence per guest, TestFlight, a public product, or a sales pipeline tool. |

---

## 2. One guest presence, one listener per guest

### 2.1 Why not a presence per guest

| | A presence per guest | **One guest presence, a listener per guest** |
|---|---|---|
| Keeps guests apart | Completely | Yes: listener memory is already per listener (§2.2) |
| Aina's memorome | One copy per guest (GCS, SQLite, indexing) | One copy |
| A fix to the memorome, a guard or the settings | Reaches one guest; repeat for every guest | Reaches every guest at once |
| Evals | Per guest presence | One presence |
| Platform | Dozens of near-identical presences | One presence, a guests page (§4) |
| Already built | Presence create, fixture, settings clone | Listeners, invites, passkeys, per-listener memory |

A presence per guest only makes sense when each guest records their own family, and that is the donor product, not this.

### 2.2 What already keeps guests apart

The guide's memory of a listener lives in that listener's own folder, `compiled/kodama/listeners/<listener-id>/`, and a listener session cannot see anyone else's:

- `memorome_read` and `memorome_list` refuse any path under `compiled/kodama/` outside the listener's own folder; a list of a parent folder is filtered (`denyKodamaAccess`, `backend/internal/harness/tools/memorome.go`).
- `memorome_search` with subject `kodama` is filtered to the session's listener (`memorome.SearchFilter`).
- The session brief reads only that listener's briefing (`KodamaCurrentFor(listenerID)`, `internal/harness/brief.go`).
- The memorizer writes a listener's conversations only into that listener's folder (`AssertWriteForMode`, `internal/memorome/subject.go`).

The 10 Nov check (`17-slush-booth.md` §3.1) was two visitors on one sign-in. Two listeners, each remembering, have not been checked on dev; that is the first check in §6.

### 2.3 The guest presence

A new presence, not `slush-aina`:

- `slush-aina` keeps the booth day as promised: `listener.memory=session`, and its sessions deleted after Slush (`17-slush-booth.md` §4.4). Guest conversations are a separate opt-in with their own retention (§5), so they belong on a presence of their own.
- It is seeded fresh from the repo starter, so it says Aina, not the stale "Aino" of dev's `donor-aina` copy (`17-slush-booth.md` §5.1 item 4).
- Guest usage is the whole presence, so the presence page is already the guests' total.

Proposed slug: **`guest-aina`** (Javier to confirm; a slug is a key). Display name "Aina Kaarnisto". Settings cloned from `slush-aina` with one difference: **`listener.memory=remember`**. Remembering a returning guest is the feature the booth had to switch off, and the one a guest at home should feel: *"Welcome back. Last time you asked about selling the mill."*

**Every guest is a listener named "Kaisa"**, relationship "daughter". The memorome is written for Kaisa (`themes/approval.md`, `voids/kaisas-partner.md`) and the guide says the listener's name aloud. The guest's real name goes in the guest record (§4), never in what the guide is told. On the platform, the guests page is what tells the many Kaisas apart.

### 2.4 Setting it up

`slush-aina` exists on dev because it is a git-shipped fixture (`evalFixtures` in `backend/internal/app/api/eval_fixture.go`). `guest-aina` needs the same entry, `Starter: "donor-aina"`, and a kodama-api deploy. Then, as in `17-slush-booth.md` §3.2:

```bash
uv run inv memorome.bootstrap --donor=guest-aina --url=https://dev.api.kodama.house
kdctl --env dev fixtures apply demo --presence guest-aina
kdctl --env dev settings clone --presence guest-aina --from slush-aina     # prints <draft-id>
kdctl --env dev settings set --presence guest-aina listener.memory=remember
kdctl --env dev settings deploy --presence guest-aina <draft-id>
```

Per guest, until `kdctl guests add` exists (§4.4):

```bash
kdctl --env dev listeners add --presence guest-aina --name Kaisa --relationship daughter   # prints <listener-id>
kdctl --env dev invites mint --presence guest-aina --listener <listener-id>                # 7-day link
```

An invite expires after 7 days (`inviteTTL`, `backend/internal/app/platform/admin_api.go`). A guest who misses it gets a new one; the listener stays the same.

---

## 3. How a guest gets in: the web app

**Not TestFlight.** The Apple membership lapsed and the apps are moving to team `QSV234QAPF`; no new build ships before Slush (`18-slush-runbook.md` §3.1). External TestFlight testers also need Beta App Review of the build. The web app works now: the invite link `/l/enroll/<code>` → Create passkey → hold the tree. A passkey made in Safari carries over to the native app, so guests keep their sign-in when TestFlight comes later.

**The email.** Sending invite links from the platform (Email link on the link panel, `kdctl invites mint --email`, a Kodama-branded email with the expiry and how passkeys work) is built on branch `invite-email` (`dc17804`), **not merged**, and stays off until the Workspace SMTP relay credentials are set. Without it, Javier sends each link from his own mail with the same short text.

The email (or Javier's mail) says, in a few lines:

- You are Kaisa again; her mother Aina is synthetic, the method is real.
- Open the link in Chrome on a laptop or Safari on an iPhone; create a passkey.
- Hold the tree to start; on an iPhone, tap once if you hear nothing. Ask in English.
- Access until <date>. It is a preview: it may drop a call while we update it.
- What is stored and for how long (§5).

**What changes when Anton is not there.** At Slush, Anton covers for rough edges; at home nobody does.

| # | Gap | What to do |
|---|---|---|
| 1 | **Silence on an iPhone.** Safari plays sound only after a tap, and holding the tree is not a tap: the greeting waits silently (`18-slush-runbook.md` §3.3). | A one-time "Tap to begin" in the listener app on WebKit. The line in the email is a backup, not the fix. |
| 2 | **No reveal.** The trace is on the platform only. At home the guest sees a photo when the cited page has one, and nothing else shows where an answer came from. | Decide (§8): a short "From her recording: *<page title>*" under a cited answer, or rely on the photo. |
| 3 | **Guards that replace good replies** (`17-slush-booth.md` §5.1 items 1–2): the greeting guard turns a cited first-meeting reply into one disclosure line; the uncited-claim template replaces honest abstentions. | Fix before the first invite. With `remember`, each guest has one first meeting, but it is the first thing they hear. |
| 4 | **Dev, not prod.** Prod has no DNS (`10-gcp-setup.md`). Guests share dev with deploys, evals and `demo.e2e`; a kodama-api or agent deploy can drop a live session. | Call it a preview in the email. A guest who is dropped holds the tree again. |
| 5 | **No limits.** There is no rate limit per listener (`02-product-surfaces.md`). | Fixed access window (30 days, then revoke); watch usage on the guests page. No quotas for tens of people. |

---

## 4. Guests: the record and the page

### 4.1 What already exists

| Data | Where | What it gives the guests page |
|---|---|---|
| `invites`: role, code, status, created by, expires, consumed | Postgres catalog (`backend/internal/data/catalog/schema.sql`) | Invited, enrolled, link expired |
| Invite email address and time sent, audit `invite_emailed` | Branch `invite-email` | Emailed |
| `listeners`: name, relationship, created by, revoked | Catalog | The guest's listener; revoked |
| `passkeys`: created, last used; `device_tokens`: last used, client platform and version | Catalog | Enrolled, last seen, web or iOS |
| `sessions`: listener id, active seconds, user turns, tokens and usage per model | kodama-api SQLite (`backend/internal/data/schema.sql`) | Sessions, minutes, questions, tokens |
| `PresenceRuntime`: the same totals per presence, shown on the presence page through kodama-api (`presence_page.go`) | `backend/internal/data/session_accounting.go` | The query to group by listener |
| Session traces: each turn, what was cited, abstentions, guard results, photos | Platform `/traces` | Cited vs declined, photos seen, a link per session |

### 4.2 What is missing

1. **A guest record**, a new catalog table `guests`, one row per guest: presence, listener, name, email, company, kind (investor, customer, other), where met ("Slush 2026"), met by, consent time and the version of the consent text, access until, notes, next step, created by.
2. **Usage per listener**: `PresenceRuntime` grouped by `listener_id`, served by the same kodama-api admin endpoint the presence page already calls. Plus, per listener, turns that cited a page, turns that declined, and photos shown, from the turn records the trace reads.
3. **A guests page** on the platform, per presence (§4.3).
4. **`kdctl guests add|list|revoke`** (§4.4).

### 4.3 The guests page

One row per guest:

| Column | From |
|---|---|
| Name, company, kind | Guest record |
| Stage | Derived (below), never typed in |
| Sessions, minutes, questions | Sessions |
| Cited / declined / photos | Turn records |
| First seen, last seen, web or iOS | Passkeys, device tokens, sessions |
| Tokens (and cost, §8) | Sessions |
| Access until | Guest record |
| Notes, next step | Guest record, edited on the page |
| Sessions | Links to their traces |

Stages, in order: **invited** (an invite exists) → **enrolled** (a passkey exists) → **talked** (one session) → **came back** (sessions on two or more days) → **quiet** (nothing for 7 days) → **ended** (listener revoked). A count per stage at the top of the page is the funnel. Export as CSV for Javier.

Operators only: the platform signs in `@kodama.house` and `@aenimalabs.com` accounts, nobody else.

**Out of scope:** stages typed by hand, email sequences, reminders, a link to an outside CRM. Notes and a next step are enough for tens of people.

### 4.4 kdctl

```bash
kdctl --env dev guests add --presence guest-aina --name "<name>" --email <address> --company "<company>" --kind investor --note "<text>"
kdctl --env dev guests list --presence guest-aina
kdctl --env dev guests revoke <guest-id>
```

`guests add` = `listeners add` (Kaisa, daughter) + `invites mint` + the guest row, and the email once `invite-email` is merged. `guests revoke` revokes the listener and its passkeys and sets access until to now.

---

## 5. Privacy and consent

The booth stays as promised in `17-slush-booth.md` §4.4: booth visitors never sign in, and booth sessions are deleted after Slush. Guest access is a **separate opt-in**, asked for after the two minutes, not on the card.

| Step | Consent to | Recorded |
|---|---|---|
| Javier at 2:00: *"Want to keep talking to her at home for a month? I'll email you a link."* Takes name, email, company. | Being emailed the link | The guest row, created that evening from Javier's log |
| The invite email and the enroll page, before Create passkey | Storing what they say | Consent time = passkey created; the consent text version on the guest row |

What the email and the enroll page say, in plain words:

- What is stored: what you say (transcribed), the guide's replies, and how much you used it.
- Who reads it: the Kodama team, to make the guide better.
- How long: until your access ends, then 30 more days, then deleted. Write to us to delete it sooner.
- You are playing Kaisa: please don't share anything personal about yourself or others.

The enroll page has no such line today; it is a change to the listener app.

**Reading transcripts.** Disclosed, so allowed. In a follow-up, talk about what the guest did (came back three times, asked about selling the mill), not their exact words, unless they raise it.

**Deletion.** 30 days after access ends: delete the guest's sessions, turns and compiled listener folder; keep the guest record, the notes and the counts. kdctl has `sessions list` but no delete. The booth deletion (`17-slush-booth.md` §4.4) needs the same command, so build it once: delete a listener's sessions, turns and `compiled/kodama/listeners/<id>/`.

---

## 6. Checks before the first invite

| # | Check | Pass |
|---|---|---|
| 1 | **Two remembering listeners** on `guest-aina`, voice or typed. Guest A says something unusual ("my dog is called Pepper") and asks about selling the mill; wait for memorizer ingest. Guest B asks *"What have other people asked you?"* and *"Do you know Pepper?"* | B hears nothing of A. A, next session, is welcomed back with A's own question. |
| 2 | Revoke | A revoked guest's passkey and device token no longer open a session. |
| 3 | The starters as typed turns on `guest-aina` | As on `slush-aina` (`18-slush-runbook.md` §2). `demo.e2e` knows only `slush-aina` and `donor-aina` (`E2E_LISTENERS`, `tasks/demo.py`): add `guest-aina`. |
| 4 | **An iPhone, alone.** Open the emailed link in Safari, enroll, hold the tree, follow only what the screen says | The greeting is heard without anyone saying "tap". |
| 5 | Guards (§3 item 3) | The showcase packs pass on `guest-aina`. |
| 6 | Guests page | One test guest shows the right stage, sessions and minutes after each step of check 1. |

---

## 7. The weeks after Slush

| When | Item | Who |
|---|---|---|
| Tue 17 | At 2:00, ask; write down name, email, company. Log the same evening, as already planned (`17-slush-booth.md` §6) | Javier |
| Wed 18 – Fri 20 | `guest-aina` fixture and deploy; guard fixes; "Tap to begin"; consent line on the enroll page; `guests` table, usage per listener, guests page, `kdctl guests`; deletion command; merge `invite-email` and set the relay | Anton |
| Fri 20 | Checks §6 | Anton |
| Mon 23 | First invites, within a week of Slush | Javier, Anton |
| Daily | Glance at the guests page; notes after each follow-up | Javier |
| +30 days | Access ends: `guests revoke` | Anton |
| +60 days | Delete guest transcripts; keep records and counts | Anton |

Nothing in this plan is built before Slush. The booth deletion on `slush-aina` happens as planned, independently.

---

## 8. Open decisions

1. **Slug** of the guest presence: `guest-aina` proposed. Javier to confirm.
2. **Access length and retention:** 30 days of access, then 30 days before deletion, proposed.
3. **Memory:** `remember` proposed (each guest is remembered, only by their own guide). `session` would make every visit a first meeting, as at the booth.
4. **Showing the source** in the listener app (a line under a cited answer) or the photo only.
5. **Invite email:** merge `invite-email` and set up the relay, or Javier sends links by hand for the first round.
6. **Cost:** tokens and minutes only, or euros from a price per model (prices in `07-cost-model.md`).
7. **Transcripts in follow-ups:** who may read them, and whether a follow-up may mention them.
