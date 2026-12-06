# Can a local model generate and compile Aina's memories?

Pilot of 26 November 2026 on an M3 Max, 36 GB, Ollama 0.40.16. Local models only, no spend.

## Verdict

| Job | Local model good enough? | Why |
|---|---|---|
| Generating sittings | **No** | Facts get said (80 of 81), but 7 of 10 sittings contradict the canon or their card |
| Compiling | **No** | 14 of 81 new facts filed correctly, 2 of 10 sittings never compiled, existing pages damaged |

Do not scale to 300 sittings with these models and this memorizer. The failure is quality, not speed.

`gemma4:e4b` (thinking off) is the better of the two local models, and is what was used for steps 4 and 5.

A rerun on 2 December 2026 with one larger local model, `gpt-oss:20b`, reached the same verdict; see the last section.

## Step 3: the starter, compiled again (5 transcripts, 2 letters)

| | Hosted (existing) | `gemma4:e4b`, thinking off | `qwen3:8b`, thinking on |
|---|--:|--:|--:|
| Pages | 28 | 38 | 37 |
| entities / events / themes | 7 / 8 / 5 | 14 / 8 / 11 | 9 / 9 / 9 |
| voids / voice / synthesis | 4 / 2 / 2 | 0 / 3 / 2 | 5 / 3 / 2 |
| Words in page bodies | 4,886 | 3,061 | 1,453 |
| Frontmatter that follows SCHEMA.md | 28 | 7 | 2 |
| Empty pages | 0 | 1 | 8 |
| Reference facts found by expression, of 87 | 86 | 44 | 16 |
| Files compiled on the first pass | | 6 of 7 | 5 of 7 |
| Time, all passes | | 637 s | 3,259 s |
| Passes over the worker's 5-minute limit | | 0 | 3 |
| Largest prompt, tokens (context 32,768) | | 11,537 | 16,939 |

The fact count is an expression match against a list made from the same material the hosted pages keep, so it favours them and misses paraphrase. Reading `gemma4`'s misses, about a dozen are there in other words: roughly two thirds kept, several garbled. `qwen3` was not recounted.

- **gemma4, wrong:** the dye-house (not the home) secured the loan; the adviser asked Aina the question she asked them; Martta is surnamed Kaarnisto; the 2009 offer is spread over six pages. The whole 1992 sitting was lost while the pass reported success. Neither declined topic became a void. The mill's page ended as a placeholder.
- **qwen3, wrong:** the 1992 customer failure moved to 1993; empty pages for Elias, Kaisa and Mikko; frontmatter inside the body; the example cue "kitchen radio" copied from SCHEMA.md onto 9 pages. One reply ran to about 21,000 tokens without ending.
- qwen3 with thinking off, one file: pages with frontmatter and no bodies. gemma4 with thinking on (Kodama's default), two tries: no pages.

Page-by-page notes: `baseline/reading-gemma4.md`, `baseline/reading-qwen3.md`.

## Step 4: ten new sittings (`gemma4:e4b`)

| | |
|---|---|
| Attempts | 19 (9 of 10 sittings regenerated once) |
| Time per attempt | 89 s on average, 28 minutes in all |
| Length | 2,741–3,718 words, mean 3,182 (target 2,500) |
| Largest prompt | 6,541 of 16,384 tokens |
| Passed the automatic check on the first try | 3 of 10 |
| Card facts Aina says, in the version kept (by reading) | 80 of 81 |
| Kept versions free of contradictions | 3 of 10 (1, 3, 6; sitting 6 repeats blocks word for word) |

- 7 sittings were regenerated because the automatic check failed, and 2 more (1 and 4) because reading found a contradiction. Of those two, one then passed.
- The check is not usable alone: it failed complete sittings and passed contradicting ones. 12 of the 19 attempts were read.
- Typical errors: Elias still on the railway after 2001 or spoken of as alive after 2021; Aina with a supervisor at her own mill; Mikko in the weaving hall he telephones from Stockholm; a 1992 bankruptcy before 1989.
- The voice drifts from the starter: padded, abstract, repeating ("It was a different kind of..."). Real sittings run 330–1,200 words and are far plainer.

Verdicts per sitting: `sittings/review.yaml`.

## Step 5: compiling the ten on top of the starter

| Sitting | Passes | Result | Seconds, all passes | Pages new / updated |
|--:|--:|---|--:|--:|
| 1 | 1 | ok | 130 | 12 / 2 |
| 2 | 2 | **failed**: wrote nothing | 193 | 0 / 0 |
| 3 | 1 | ok | 209 | 8 / 1 |
| 4 (retelling) | 2 | **failed**: wrote nothing | 177 | 0 / 0 |
| 5 | 1 | ok | 102 | 5 / 0 |
| 6 | 2 | ok | 144 | 4 / 0, and it wrote over `index.md` and `log.md` |
| 7 | 2 | ok | 98 | 0 / 1 |
| 8 | 1 | ok | 161 | 5 / 2 |
| 9 | 1 | ok | 189 | 4 / 3 |
| 10 (retelling) | 2 | ok | 317 | 3 / 0 |

- **Success:** 5 of 10 on the first pass, 8 of 10 after one retry. No call timeout, no pass limit; all 7 failed passes wrote nothing. 15 passes, 29 minutes, 88 model calls, 1.10 M tokens in, 75 k out.
- **Lost writes:** Ollama could not parse 42 of the model's tool calls and dropped them without an error; 5 of the 8 successful passes lost calls this way. Of 141 calls that did reach Kodama, 52 returned an error (mostly wrong argument names or broken YAML).
- **No prompt was cut:** largest 19,040 of 32,768 tokens; the Ollama log shows no truncation.

All passes of all runs: `measurements.md`.

## Step 6: what ended up in the memory

| Of 81 card facts | |
|---|--:|
| Correct | 14 |
| Partial or garbled | 13 |
| Wrong | 2 |
| Missing | 52 |
| Aina's own quoted sentences kept | 0 of 10 |

Per card: `judgement.yaml`. Facts that did arrive were usually on one page.

- **Retellings:** neither updated its existing page. One never compiled; the other made three theme pages and left the 2009 event page untouched.
- **Pages:** 41 new (24 of them themes), 12 with empty bodies, 4 with valid frontmatter.
- **Damage to the starter:**
  - The first sitting rewrote the session-start brief and life overview. They lost Aina's birth year, Mikko, the 2027 handover and the "declined, do not ask again" lines.
  - Sitting 9 destroyed `entities/eero.md`: the body is now one line of escaped JSON.
  - Sitting 6 overwrote the append-only change log; none of its 31 entries remain.
- **Invented:** interpretation filed as Aina's belief ("a hierarchy of survival"), Kaisa as "a purely conceptual designer", a surname for Eero. Contradictions in the sittings were filed as fact.

## Examples

**Good.** Baseline, `themes/lesson-on-judgement.md`: the three rules, correct.
> "The correct question is not, 'Is he good enough?' but rather, 'Are you more yourself with him, or less?'"

**Mostly good.** `entities/raija.md`: Raija, the re-set warp and "She can stay", on one page.

**Bad: invented.** `themes/love-vs-structure.md`:
> "This suggests a hierarchy of survival: 1. The Physical Structure ... 3. The Emotion"

**Bad: destroyed.** `entities/eero.md` after sitting 9 (frontmatter reduced to `title: eero`):
> `\n# Eero, Kaisa's son\n\n[Kaisa](kaisa-kaarnisto.md)'s son ... ","metadata":{"asserted":"2026-12-01T00:00:00Z"...`

Also `entities/sewing-room.md`: frontmatter and links, no text at all.

## 300 sittings on this laptop

| | Estimate |
|---|--:|
| Generating, one attempt each | 7.5 h |
| Generating, with one regeneration for 9 in 10 | 14 h |
| Compiling, at 172 s a sitting including one retry | 14 h |
| Total | about 28 h |

This is a floor, and it buys a memory that fails the checks above. The compile figure was measured on 28–69 pages. By extrapolation, not measurement: at several hundred pages a folder listing alone approaches the 32k context, so prompts would grow and be cut. About 1 in 5 sittings would stay uncompiled.

For pricing a hosted compile: about 110 k input and 7.5 k output tokens per sitting at this size, so at least 33 M and 2.2 M for 300.

## Gaps on the way to compiling locally and serving hosted

Fixed on this branch:
1. No way to compile a file. `memorome-compile` (`uv run inv memorome.compile`) does it, resumes, and logs every pass.
2. Context length and thinking could not be set. Added `ollama.num_ctx` and `ollama.think`.
3. A pass that wrote nothing counted as done. The command now fails it. **The pipeline worker still marks such a session maintained.**

Open:
4. Partly dropped calls are still silent; only the Ollama log shows them. (Commit `6f7efac` blames gemma4's missing pages on thinking; the dropped calls are the larger cause.)
5. `memorome_write` accepts unknown link kinds, links to missing pages, empty bodies, file names with spaces, overwrites of `log.md` and `index.md`, and a rewrite that destroys a page. This guard is worth having whatever model compiles.
6. The memorizer is told neither which pages exist nor the session date up front, and it duplicates pages. The command passes the file header for the date.
7. Local pages are embedded with `nomic-embed-text` (768-d); hosted uses `text-embedding-3-small` (1536-d), so every page must be re-embedded after the move (not tried).
8. I found no way to upload a compiled tree. `PUT /v1/eval/fixtures/{slug}` loads a starter that ships with the code, so `aina-full` would need to ship that way or get an import path.
9. `config/local.yaml` embeds with OpenAI; a local run must force local embeddings (the command does).
10. Ollama sees about 10 GiB free beside the Docker VM and evicts one model to load another.
11. Nothing checks a sitting or a page against the canon. Expression checks are not enough.

## What I would do next

1. Add the write guard (gap 5) and make dropped writes visible (3, 4).
2. Compile these same ten sittings with the hosted memorizer, to learn whether the faults are the model's or the memorizer's. It spends money, so it needs your yes.
3. If local is still wanted, try one larger model on the same ten files: `gpt-oss:20b` or a 26–32B model such as `gemma4:26b` (about 14–20 GB; needs the Docker VM stopped or shrunk). I have not tested or downloaded either, and the names and sizes are from memory.

Limits of this pilot: one run per configuration, ten sittings, one reader (me), and the two baseline models differ in thinking mode as well as weights.

## Rerun with a larger model: `gpt-oss:20b` (2 December 2026)

The same ten cards, the same automatic check, reading and judgement, with one larger local model. Branch `claude/aina-pilot-large-model`, cut from `main`, so the memorizer's write guard and the current `SCHEMA.md` are in effect. Because both changed since the first pilot, the first pilot's ten sittings were also compiled again with `gemma4:e4b` on this branch (the control, commit `eec5c17`). The control's memory was counted by expression only, not read.

`gpt-oss:20b` is 14 GB on disk and 12 GB loaded, runs fully on the GPU with a 32,768-token context, and always reasons (level medium here). It fitted with the one running stack container stopped; Docker Desktop's settings were not touched.

**Verdict: do not scale to 300 with `gpt-oss:20b` either.** It writes sittings no better than `gemma4:e4b` and 2.5 times slower. It compiles more safely (no page destroyed, every page well-formed, no call lost in Ollama), but 3 of 10 sittings never compiled, 19 of 81 facts were filed correctly, and the session-start brief was overwritten again.

| | `gemma4:e4b`, first pilot | `gemma4:e4b`, control (guard on) | `gpt-oss:20b` (guard on) |
|---|--:|--:|--:|
| **Sittings** | | same sittings | |
| Free of contradictions, of 10 | 3 | | 2 |
| Card facts said, of 81 | 80 | | 80 |
| Passed the automatic check on the first try, of 10 | 3 | | 2 |
| Seconds per attempt | 89 | | 226 |
| **Compile** | | | |
| Compiled on the first pass, of 10 | 5 | 8 | 6 |
| Compiled after one retry, of 10 | 8 | 9 | 7 |
| Passes, seconds in all | 15, 1,719 | 12, 2,587 | 14, 1,143 |
| Passes over the worker's 5-minute limit | 0 | 2 | 0 |
| Largest prompt, of 32,768 tokens | 19,040 | 32,075 | 29,474 |
| Tool calls that reached Kodama | 141 | 161 | 105 |
| Writes refused by the guard | no guard | 94 | 14 |
| Calls dropped by Ollama | 42 | 23 | 0 |
| **Memory, of 81 card facts** | | | |
| Correct | 14 | not read | 19 |
| Partial or garbled | 13 | not read | 18 |
| Wrong | 2 | not read | 2 |
| Missing | 52 | not read | 42 |
| Found by expression | | 22 | 22 |
| Aina's quoted sentences kept, of 10 | 0 | not read | 0 |
| **Pages** | | | |
| New pages, of them empty | 41, 12 | 21, 0 | 17, 0 |
| Valid frontmatter, all pages | 29 of 69 | 44 of 49 | 45 of 45 |
| Starter pages destroyed | 1, and the change log | 0 | 0 |
| Session-start brief overwritten | yes | yes | yes |
| **Time** | | | |
| Seconds per sitting: generate, compile | 169, 172 | –, 259 | 407, 114 |
| Projected for 300 sittings | about 28 h | | about 43 h |

No prompt was cut in any of the three runs. For this run the Ollama log shows 215 requests and none truncated.

**Sittings.** Eight of the ten kept versions contradict the canon, their card or themselves. Typical: Aina counts euros at the 1986 auction; the wedding gift is a pocket watch and later a wall clock; the cot blanket hangs above the crib and is also with Eero in Helsinki; the looms and the weavers are in her kitchen at home. The regenerated sitting 10 turned her letter into the buyer's letter announcing the sale, so the first attempt was compiled. The prose is lists of short sentences on one stem ("I kept it in a jar. I kept it in a box."). The automatic check passed none of the eight regenerations, mostly wrongly: the model writes "seventy‑second" with a non-breaking hyphen, which the cards' expressions do not match. One version per card was read, and both of sitting 10. Verdicts: `sittings-gpt-oss-20b/review.yaml`.

**Compile, per sitting.**

| Sitting | Passes | Result | Seconds, all passes | Pages new / updated |
|--:|--:|---|--:|--:|
| 1 | 1 | ok | 81 | 1 / 0 |
| 2 | 1 | ok | 107 | 5 / 1 |
| 3 | 2 | ok | 127 | 1 / 1 |
| 4 (retelling) | 2 | **failed**: wrote nothing | 137 | 0 / 0 |
| 5 | 1 | ok | 92 | 2 / 0 |
| 6 | 1 | ok | 163 | 6 / 1 |
| 7 | 2 | **failed**: tool call was not valid JSON | 46 | 0 / 0 |
| 8 | 2 | **failed**: wrote nothing | 69 | 0 / 0 |
| 9 | 1 | ok | 150 | 1 / 3 |
| 10 (retelling) | 1 | ok | 173 | 1 / 2 |

- **Refused by the guard, 14 writes:** unparseable frontmatter 6, unknown link kind 3, link to a missing page 2, and one each of a bad file name, an empty append and a rewrite that would have shrunk the brief. After a refusal the model usually sent a corrected write.
- **Dropped by Ollama: none.** `gpt-oss` calls arrive whole. Four other calls failed in Kodama: two to tools it misnamed (`memorue_list`, `memoriome_read`), one with wrong arguments, one read of a page that does not exist.
- **How it fails instead.** Five passes searched or read and then ended without writing anything. Two more, both of sitting 7, ended on a call whose arguments were not valid JSON (`{"folder":"compiled/entities","}`); the memorizer treats that as fatal and ends the pass, where it could hand the error back to the model.
- All passes: `measurements.md`.

**Memory.** Per card: `judgement-gpt-oss-20b.yaml`.

- **What is better:** every page has a body and valid frontmatter, no starter page was destroyed, and the change log kept its entries. The event pages for the cotton mill, the wedding and the last repayment are mostly right.
- **Retellings:** sitting 4 never compiled. Sitting 10 made a new event page linked as part of the 2009 page and left that page untouched.
- **Brief:** `synthesis/current.md` was rewritten four times and is now a brief about 14 October 2009 only. Aina's birth year, the list of what was covered and both "declined, do not ask again" lines are gone. The guard stopped one of the rewrites; a rewrite of the same length passes it.
- **Wrong or invented:** the birth page's links call Elias the father of Eero, and the life overview says Aina gave birth to her grandson. "Stopped at three" became three looms, and twenty past three became 20:30. Martta got a second page under the surname Kaarnisto. Contradictions in the sittings were filed as fact (the clock on a stand in the hall, a blanket eight inches square).
- **Clutter:** five "theme" pages of one or two sentences from one sitting (the bank clerk, the receipt on the table), written in the first person.

**300 sittings.** About 34 h to generate (226 s an attempt, 1.8 attempts a sitting) and 9.5 h to compile (114 s a sitting including the retry), so about 43 h. About 3 in 10 sittings would stay uncompiled. Compile prompts already reach 29,474 of 32,768 tokens at 45 pages; that is the history of one pass with many searches, and it would be cut on a larger memory.

**What the three runs separate.** The guard, not the model, is what stopped pages being destroyed: the control shows it with `gemma4:e4b`. The larger model adds well-formed calls and frontmatter. Neither fixes what the sittings say or how much of a sitting gets filed.

**What I would do next.**

1. In the memorizer: return a malformed tool call to the model instead of ending the pass, and ask again when a pass ends without a write, as it already does for dropped calls. These two would probably recover the three lost sittings.
2. Protect the brief: a rewrite of `synthesis/current.md` should keep its sections, not only its length.
3. Generation is the harder problem and the same for both models. A larger local model did not fix it; checking each sitting against the canon with a second model pass, or generating with a hosted model, are the options left.

Limits: one run, ten sittings, one reader; the control's memory was not read; seven of the eighteen generated attempts were not read.
