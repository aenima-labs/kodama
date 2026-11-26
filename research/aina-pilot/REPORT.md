# Can a local model generate and compile Aina's memories?

Pilot of 26 November 2026 on an M3 Max, 36 GB, Ollama 0.40.16. Local models only, no spend.

## Verdict

| Job | Local model good enough? | Why |
|---|---|---|
| Generating sittings | **No** | Facts get said (80 of 81), but 7 of 10 sittings contradict the canon or their card |
| Compiling | **No** | 14 of 81 new facts filed correctly, 2 of 10 sittings never compiled, existing pages damaged |

Do not scale to 300 sittings with these models and this memorizer. The failure is quality, not speed.

`gemma4:e4b` (thinking off) is the better of the two local models, and is what was used for steps 4 and 5.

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
