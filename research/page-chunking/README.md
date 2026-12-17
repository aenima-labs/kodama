# Page chunking: retrieval before and after (1 Dec 2026)

The rules are in [`docs/14-memorome.md`](../../docs/14-memorome.md) §2 "Chunks". This folder holds what they were
measured with.

## Rerun

```bash
docker compose -f infra/docker-compose.yml up -d embedder      # bge-m3 Q8_0 on llama.cpp, :8081
cd backend
KODAMA_BENCH_EMBED_URL=http://localhost:8081 KODAMA_BENCH_OUT=/tmp/chunkbench.json \
  go test -tags 'chunkbench sqlite_fts5' ./internal/memoromebench -run ChunkBench -v -timeout 60m
KODAMA_TOKENIZE_URL=http://localhost:8081 go test ./memorome/chunk -run Server -v   # the token bound
```

`questions.json` (31) and `questions-b.json` (40) are the embedding spike's question sets (branch
`claude/embedding-spike-23f8dd`, `research/embedding-spike/`), each in English and Finnish, one target page each, over
the 28 pages of `data/memorome-starter/donor-aina/compiled` (index, log and `kodama/` left out). Machine-written;
the Finnish is not checked by a native speaker.

## Corpora

- **starter**: the 28 pages as they are. All are under 830 tokens, so nothing is cut today.
- **tail**: each page is the last section of a long page (about 4,000–5,000 characters of other donors' pages,
  Elias and Tessaly, before it), titled "Notes, part N", so neither the title nor the head names the target.
- **head**: the same, with the target section first.

## Variants

| Variant | What is embedded |
|---|---|
| whole-capped-3000 | the body cut to its first 3,000 characters: one vector a page, as the bge-m3 client's `embed_max_chars` cut makes it |
| whole-uncut | the whole body; a body the laptop server refuses (over 2,048 tokens) gets no vector, as today |
| chunk-md1 | the shipped chunker |
| chunk-md1-no-context | the same chunks without the title and heading path |
| chunk-target-400 / -1400 | the shipped rules with another packing target |

Search is the repository's own `MemoromePageRepo.Search`: **vector** is the cosine leg alone (the spike's measure),
**hybrid** is the shipped FTS5 + cosine RRF that recall level 0 runs. Each cell is first / in top 4 / in top 5 of 71.

## Results

bge-m3 Q8_0 on the pinned llama.cpp image (`infra/embedder`), arm64, 2 CPUs, 1 Dec 2026. No request was refused
in any run. `chunk-md1` is the shipped chunker (target 500, context prefix); the others vary one choice. The
`whole-capped-3000` starter row reproduces the spike's bge-m3 whole-page result exactly (50/66 per language),
which checks the harness.

**starter** (28 pages as they are)

| Variant | chunks | vector EN | vector FI | hybrid EN | hybrid FI |
|---|---|---|---|---|---|
| whole-capped-3000 | 28 | 50 / 63 / 66 | 50 / 63 / 66 | 37 / 56 / 59 | 39 / 53 / 56 |
| whole-uncut | 28 | 50 / 62 / 66 | 50 / 63 / 66 | 37 / 55 / 59 | 39 / 53 / 56 |
| **chunk-md1** | 82 | **51 / 66 / 68** | **54 / 68 / 68** | **39 / 58 / 61** | **43 / 56 / 58** |
| chunk-md1-no-context | 82 | 42 / 64 / 66 | 48 / 66 / 68 | 37 / 55 / 58 | 38 / 53 / 54 |
| chunk-target-400 | 98 | 50 / 67 / 67 | 54 / 69 / 70 | 38 / 58 / 60 | 43 / 55 / 59 |
| chunk-target-900 | 53 | 49 / 63 / 69 | 53 / 68 / 68 | 39 / 59 / 60 | 44 / 53 / 55 |
| chunk-target-1400 | 41 | 49 / 63 / 65 | 54 / 67 / 67 | 36 / 55 / 61 | 43 / 54 / 56 |

**tail** (the answer is the last section of a 4–5 KB page)

| Variant | chunks | vector EN | vector FI | hybrid EN | hybrid FI |
|---|---|---|---|---|---|
| whole-capped-3000 | 28 | 0 / 7 / 9 | 1 / 7 / 13 | 9 / 21 / 24 | 1 / 9 / 13 |
| whole-uncut | 28 | 12 / 29 / 32 | 13 / 29 / 30 | 14 / 33 / 36 | 13 / 26 / 27 |
| **chunk-md1** | 638 | **45 / 53 / 55** | **49 / 62 / 62** | **30 / 42 / 48** | **37 / 50 / 51** |
| chunk-md1-no-context | 638 | 36 / 51 / 56 | 44 / 59 / 60 | 27 / 41 / 45 | 32 / 47 / 48 |
| chunk-target-400 | 700 | 45 / 55 / 56 | 51 / 62 / 62 | 30 / 42 / 46 | 37 / 50 / 52 |
| chunk-target-900 | 384 | 40 / 55 / 56 | 44 / 62 / 63 | 28 / 43 / 45 | 33 / 51 / 53 |
| chunk-target-1400 | 281 | 41 / 55 / 56 | 44 / 63 / 64 | 28 / 46 / 49 | 33 / 51 / 53 |

**head** (the answer is the first section of a 4–5 KB page)

| Variant | chunks | vector EN | vector FI | hybrid EN | hybrid FI |
|---|---|---|---|---|---|
| whole-capped-3000 | 28 | 39 / 57 / 59 | 39 / 56 / 61 | 30 / 46 / 49 | 29 / 48 / 51 |
| whole-uncut | 28 | 33 / 56 / 56 | 35 / 55 / 58 | 29 / 44 / 46 | 26 / 47 / 50 |
| **chunk-md1** | 637 | **44 / 53 / 55** | **48 / 62 / 62** | **30 / 41 / 48** | **36 / 50 / 51** |
| chunk-md1-no-context | 637 | 39 / 50 / 56 | 49 / 59 / 61 | 29 / 42 / 46 | 37 / 47 / 49 |
| chunk-target-400 | 700 | 45 / 55 / 56 | 51 / 62 / 62 | 30 / 41 / 46 | 37 / 50 / 52 |
| chunk-target-900 | 389 | 40 / 55 / 57 | 48 / 64 / 65 | 31 / 43 / 45 | 37 / 52 / 53 |
| chunk-target-1400 | 285 | 41 / 56 / 56 | 47 / 64 / 65 | 29 / 45 / 47 | 34 / 52 / 53 |

Exact McNemar on first place, whole-capped-3000 against chunk-md1 (questions only the first gets first : only the
second): starter vector 8:9 EN (p 1.0), 7:11 FI (p 0.48), hybrid 3:5, 4:8 (p ≥ 0.39); tail 0:45, 1:49, 1:22, 1:37
(all p < 0.001); head 8:13 (p 0.38), 6:15 (p 0.08), 6:6, 4:11 (p 0.12).

### What it says

- **Long pages are where chunks matter.** With the answer at the end of a long page, the capped whole-page vector
  (what bge-m3 adoption step 2 does) almost never finds it, and even an uncut one, where the server takes it, is
  diluted (12–14 first). Chunks find it first 45 and 49 times of 71.
- **On today's short pages chunks change nothing measurable,** with first place a little higher in both languages
  and no test significant.
- **Smaller is better, to a point.** Targets 400 and 500 beat 900 and 1,400 on first place in most splits (tail
  vector: 45–51 against 40–44); 400 costs 10–20 % more chunks than 500 for no further gain. 500 is shipped.
- **The context prefix helps once chunks are small**: without the title and heading path the starter's English first
  place drops from 51 to 42 and the tail's from 45 to 36.

### Where chunking is worse

- **Top 4 and top 5 on the head and tail corpora are a little lower than first place suggests,** and on **head** they
  are below the capped whole page: vector top 4 53 (EN) against 57, hybrid top 4 41 against 46 (EN). With hundreds
  of small chunks from other donors' pages, more distractor chunks sit close to the question; the whole page wins
  more second-to-fifth places. Recall loads 4 pages, so this is the number level 0 feels on such pages. The
  distractor part holds, but md1 ranks the same on tail; see "Distractors" below.
- **Per question, chunks lose some that whole pages won**: on the starter 8 English and 7 Finnish questions whole
  pages put first and chunks did not (and 9 and 11 the other way).
- **Hybrid is below vector alone on every corpus and variant** (starter English 39 against 51 first): the keyword
  leg's ranks dilute RRF on this small, homogeneous corpus. That is the shipped fusion, unchanged here, and worth
  its own look.

### Not measured

- Real long pages: the repository's 301 compiled pages have only 5 over 3,000 characters, so the long-page corpora
  are built by joining pages. Their chunks are also cut at the joins, which favours chunking somewhat.
- `recall-bench` levels 1 and 2 (cue match, expansion, reader) were not run: the hybrid column is the search level 0
  runs, without its skip of synthesis pages. The grounding evals need `--allow-sensitive-data` and were not run.
  Hosted (OpenRouter) vectors were not used; the spike found them interchangeable with the laptop's.
- Max against other roll-ups: max was kept as the spike's choice. Other roll-ups and coarser vectors are measured in
  "Hierarchical retrieval against md1" below.

## Cost and scale

Over every compiled page in the repository (301 pages): 571 chunks, 1.9 a page, 126 pages cut into more than one;
median chunk 302 units, 90th percentile 566, largest 1,388. The context prefix adds 6 % to what is embedded.

| | 1,000 pages | 5,000 pages | 20,000 pages |
|---|---|---|---|
| chunks (vectors) | ~1,900 | ~9,500 | ~38,000 |
| vectors in memory, 1,024-d float32 | 7.4 MB | 37 MB | 150 MB |
| hybrid search, measured on synthetic rows (same as before per row) | ~5 ms | ~20 ms | ~90 ms |
| tokens to embed (~175 a page) | ~0.18 M | ~0.9 M | ~3.5 M |
| laptop re-embed, ~1,500 tokens/s plus ~20 ms a request | ~3 min | ~15 min | ~1 h |
| hosted re-embed, $0.01 per 1M tokens | $0.002 | $0.009 | $0.035 |

Search time per vector is unchanged (`BenchmarkMemoromeSearch`, 20,000 rows: 50 ms p50 against 47 ms on `main`);
there are about twice as many vectors. The vector cache now holds one copy per presence instead of one per subject.

## Hierarchical retrieval against md1 (2 Dec 2026, kodama#254)

The question: does a coarser vector beside md1's chunks, or another page roll-up, win back the head corpus's top 4
(whole page 57 EN against md1 53) without losing the tail? Same embedder, questions and corpora as above.

### Rerun

```bash
cd backend
KODAMA_BENCH_EMBED_URL=http://localhost:8081 KODAMA_BENCH_CACHE=/tmp/hier-cache.json \
  KODAMA_BENCH_OUT=/tmp/hierbench.json \
  go test -tags 'chunkbench sqlite_fts5' ./internal/memoromebench -run HierBench -v -timeout 120m
```

`TestHierBench` (in `chunkbench_test.go`) embeds every vector set once and scores the variants in memory, because
the shipped search only rolls chunks up by max. Scoring uses the shipped search's arithmetic: a cosine per vector,
then one score per page. For **hybrid** it fuses that score with the repository's own FTS5 leg by the same RRF
(lexical rank r from 1 adds 1/(r+60), cosine rank r from 0 adds 1/(r+60), ties broken by path). The `md1 (max)` row is
checked against `MemoromePageRepo.Search`: the target's rank matched in all 852 rankings (3 corpora × 4 splits × 71).
Both baseline rows reproduce the tables above exactly. No shipped code changed.

### Variants

| Variant | Vectors of a page | Page score |
|---|---|---|
| whole-capped-3000 | the body's first 3,000 characters (the baseline above) | its cosine |
| md1 (max) | md1 chunks (shipped) | best chunk |
| md1 + page vector | chunks, plus title + whole body where `chunk.Fits` | best of all |
| md1 + page-head vector | chunks, plus title + body cut to its longest start that `chunk.Fits` | best of all |
| md1 + section vectors | chunks, plus title + each H2 section that `chunk.Fits` | best of all |
| md1 + sections + page-head | all three | best of all |
| md1 max + 0.3 mean | md1 chunks | best + 0.3 × mean chunk cosine |
| md1 sum of best two | md1 chunks | best + second best |
| md1 0.5 / 0.3 page-head + best | chunks and the page-head vector | a × page-head cosine + (1 − a) × best chunk |
| small-to-big 250 (max) | chunks packed to 250 units | best chunk; the page is returned, as today |

- **The page vector does not exist on the long pages.** The head and tail pages are about 5 KB, over `chunk.Fits`'s
  3,000 bytes, so no page vector fits, and "md1 + page vector" is md1 there (25 of 28 starter pages fit). The
  page-head vector is the coarse vector that can be tested on long pages. It equals the page vector wherever the page
  fits, which is nearly every repository page (only 5 of 301 are over 3,000 characters).
- **Sections nearly duplicate chunks on the long pages.** Each filler page is one short H2 section (561 of 564 fit).
  On the starter pages there are only 15 H2 sections in 28 pages.

### Results

Each cell is first / in top 4 / in top 5 of 71. bge-m3 Q8_0 on the pinned llama.cpp image (`infra/embedder`,
2 threads, arm64). No request was refused.

**starter** (28 pages as they are)

| Variant | vectors / page | vector EN | vector FI | hybrid EN | hybrid FI |
|---|---|---|---|---|---|
| whole-capped-3000 | 1.0 | 50 / 63 / 66 | 50 / 63 / 66 | 37 / 56 / 59 | 39 / 53 / 56 |
| md1 (max) | 2.9 | 51 / 66 / 68 | 54 / 68 / 68 | 39 / 58 / 61 | 43 / 56 / 58 |
| md1 + page vector | 3.8 | 52 / 65 / 69 | 54 / 68 / 69 | 39 / 59 / 60 | 41 / 58 / 58 |
| md1 + page-head vector | 3.9 | 53 / 66 / 69 | 54 / 69 / 69 | 41 / 60 / 61 | 41 / 57 / 57 |
| md1 + section vectors | 3.5 | 51 / 66 / 68 | 54 / 68 / 68 | 39 / 59 / 62 | 43 / 56 / 58 |
| md1 + sections + page-head | 4.5 | 52 / 66 / 69 | 53 / 69 / 69 | 41 / 61 / 62 | 41 / 56 / 56 |
| md1 max + 0.3 mean | 2.9 | 52 / 68 / 69 | 52 / 68 / 68 | 40 / 59 / 62 | 41 / 56 / 58 |
| md1 sum of best two | 2.9 | 42 / 59 / 61 | 42 / 55 / 58 | 31 / 53 / 55 | 33 / 45 / 47 |
| md1 0.5 page-head + 0.5 best | 3.9 | 54 / 67 / 67 | 56 / 68 / 69 | 39 / 58 / 61 | 44 / 56 / 57 |
| md1 0.3 page-head + 0.7 best | 3.9 | 54 / 66 / 67 | 54 / 68 / 69 | 39 / 61 / 62 | 42 / 58 / 60 |
| small-to-big 250 (max) | 4.3 | 47 / 66 / 67 | 50 / 68 / 69 | 37 / 59 / 61 | 38 / 53 / 55 |

Exact McNemar against md1 (questions only md1 gets : only the variant gets, two-sided p), first place / top 4:

| Variant | vector EN | vector FI | hybrid EN | hybrid FI |
|---|---|---|---|---|
| whole-capped-3000 | 9:8 (1.00) / 4:1 (0.38) | 11:7 (0.48) / 6:1 (0.12) | 5:3 (0.73) / 4:2 (0.69) | 8:4 (0.39) / 6:3 (0.51) |
| md1 + page vector | 3:4 (1.00) / 2:1 (1.00) | 4:4 (1.00) / 1:1 (1.00) | 1:1 (1.00) / 1:2 (1.00) | 4:2 (0.69) / 0:2 (0.50) |
| md1 + page-head vector | 3:5 (0.73) / 1:1 (1.00) | 4:4 (1.00) / 0:1 (1.00) | 1:3 (0.62) / 0:2 (0.50) | 4:2 (0.69) / 1:2 (1.00) |
| md1 + section vectors | 0:0 (1.00) / 0:0 (1.00) | 0:0 (1.00) / 0:0 (1.00) | 0:0 (1.00) / 0:1 (1.00) | 0:0 (1.00) / 0:0 (1.00) |
| md1 + sections + page-head | 3:4 (1.00) / 1:1 (1.00) | 4:3 (1.00) / 0:1 (1.00) | 1:3 (0.62) / 0:3 (0.25) | 4:2 (0.69) / 1:1 (1.00) |
| md1 max + 0.3 mean | 2:3 (1.00) / 0:2 (0.50) | 4:2 (0.69) / 0:0 (1.00) | 1:2 (1.00) / 1:2 (1.00) | 3:1 (0.62) / 2:2 (1.00) |
| md1 sum of best two | 14:5 (0.06) / 10:3 (0.09) | 15:3 (0.01) / 13:0 (<0.01) | 10:2 (0.04) / 7:2 (0.18) | 12:2 (0.01) / 11:0 (<0.01) |
| md1 0.5 page-head + 0.5 best | 3:6 (0.51) / 0:1 (1.00) | 4:6 (0.75) / 1:1 (1.00) | 2:2 (1.00) / 3:3 (1.00) | 3:4 (1.00) / 2:2 (1.00) |
| md1 0.3 page-head + 0.7 best | 3:6 (0.51) / 0:0 (1.00) | 3:3 (1.00) / 0:0 (1.00) | 1:1 (1.00) / 1:4 (0.38) | 2:1 (1.00) / 0:2 (0.50) |
| small-to-big 250 (max) | 7:3 (0.34) / 1:1 (1.00) | 7:3 (0.34) / 2:2 (1.00) | 4:2 (0.69) / 2:3 (1.00) | 6:1 (0.12) / 3:0 (0.25) |


**tail** (the answer is the last section of a 4–5 KB page)

| Variant | vectors / page | vector EN | vector FI | hybrid EN | hybrid FI |
|---|---|---|---|---|---|
| whole-capped-3000 | 1.0 | 0 / 7 / 9 | 1 / 7 / 13 | 9 / 21 / 24 | 1 / 9 / 13 |
| md1 (max) | 22.8 | 45 / 53 / 55 | 49 / 62 / 62 | 30 / 42 / 48 | 37 / 50 / 51 |
| md1 + page vector | 22.8 | 45 / 53 / 55 | 49 / 62 / 62 | 30 / 42 / 48 | 37 / 50 / 51 |
| md1 + page-head vector | 23.8 | 45 / 53 / 55 | 48 / 63 / 63 | 30 / 42 / 48 | 36 / 51 / 52 |
| md1 + section vectors | 42.8 | 44 / 54 / 56 | 52 / 61 / 62 | 29 / 42 / 47 | 37 / 47 / 50 |
| md1 + sections + page-head | 43.8 | 44 / 54 / 56 | 52 / 61 / 62 | 29 / 42 / 47 | 37 / 47 / 50 |
| md1 max + 0.3 mean | 22.8 | 46 / 57 / 57 | 48 / 61 / 62 | 34 / 45 / 48 | 35 / 49 / 52 |
| md1 sum of best two | 22.8 | 44 / 57 / 58 | 46 / 63 / 64 | 28 / 42 / 49 | 35 / 49 / 50 |
| md1 0.5 page-head + 0.5 best | 23.8 | 32 / 47 / 48 | 37 / 57 / 59 | 25 / 41 / 45 | 26 / 46 / 51 |
| md1 0.3 page-head + 0.7 best | 23.8 | 46 / 55 / 57 | 47 / 61 / 62 | 30 / 40 / 46 | 35 / 50 / 52 |
| small-to-big 250 (max) | 28.2 | 44 / 57 / 58 | 48 / 62 / 62 | 26 / 42 / 45 | 34 / 50 / 51 |

Exact McNemar against md1 (questions only md1 gets : only the variant gets, two-sided p), first place / top 4:

| Variant | vector EN | vector FI | hybrid EN | hybrid FI |
|---|---|---|---|---|
| whole-capped-3000 | 45:0 (<0.01) / 47:1 (<0.01) | 49:1 (<0.01) / 56:1 (<0.01) | 22:1 (<0.01) / 23:2 (<0.01) | 37:1 (<0.01) / 42:1 (<0.01) |
| md1 + page vector | 0:0 (1.00) / 0:0 (1.00) | 0:0 (1.00) / 0:0 (1.00) | 0:0 (1.00) / 0:0 (1.00) | 0:0 (1.00) / 0:0 (1.00) |
| md1 + page-head vector | 0:0 (1.00) / 0:0 (1.00) | 1:0 (1.00) / 0:1 (1.00) | 0:0 (1.00) / 0:0 (1.00) | 1:0 (1.00) / 0:1 (1.00) |
| md1 + section vectors | 1:0 (1.00) / 0:1 (1.00) | 1:4 (0.38) / 2:1 (1.00) | 1:0 (1.00) / 1:1 (1.00) | 2:2 (1.00) / 3:0 (0.25) |
| md1 + sections + page-head | 1:0 (1.00) / 0:1 (1.00) | 1:4 (0.38) / 2:1 (1.00) | 1:0 (1.00) / 1:1 (1.00) | 2:2 (1.00) / 3:0 (0.25) |
| md1 max + 0.3 mean | 0:1 (1.00) / 0:4 (0.12) | 2:1 (1.00) / 1:0 (1.00) | 0:4 (0.12) / 0:3 (0.25) | 2:0 (0.50) / 2:1 (1.00) |
| md1 sum of best two | 6:5 (1.00) / 2:6 (0.29) | 8:5 (0.58) / 1:2 (1.00) | 5:3 (0.73) / 3:3 (1.00) | 4:2 (0.69) / 3:2 (1.00) |
| md1 0.5 page-head + 0.5 best | 16:3 (<0.01) / 10:4 (0.18) | 15:3 (0.01) / 8:3 (0.23) | 6:1 (0.12) / 5:4 (1.00) | 13:2 (0.01) / 7:3 (0.34) |
| md1 0.3 page-head + 0.7 best | 1:2 (1.00) / 2:4 (0.69) | 5:3 (0.73) / 2:1 (1.00) | 0:0 (1.00) / 4:2 (0.69) | 5:3 (0.73) / 2:2 (1.00) |
| small-to-big 250 (max) | 4:3 (1.00) / 0:4 (0.12) | 5:4 (1.00) / 1:1 (1.00) | 4:0 (0.12) / 1:1 (1.00) | 5:2 (0.45) / 0:0 (1.00) |


**head** (the answer is the first section of a 4–5 KB page)

| Variant | vectors / page | vector EN | vector FI | hybrid EN | hybrid FI |
|---|---|---|---|---|---|
| whole-capped-3000 | 1.0 | 39 / 57 / 59 | 39 / 56 / 61 | 30 / 46 / 49 | 29 / 48 / 51 |
| md1 (max) | 22.8 | 44 / 53 / 55 | 48 / 62 / 62 | 30 / 41 / 48 | 36 / 50 / 51 |
| md1 + page vector | 22.8 | 44 / 53 / 55 | 48 / 62 / 62 | 30 / 41 / 48 | 36 / 50 / 51 |
| md1 + page-head vector | 23.8 | 45 / 53 / 53 | 50 / 62 / 62 | 29 / 41 / 46 | 34 / 50 / 51 |
| md1 + section vectors | 42.8 | 43 / 54 / 56 | 51 / 61 / 62 | 29 / 42 / 47 | 36 / 47 / 50 |
| md1 + sections + page-head | 43.8 | 45 / 54 / 54 | 51 / 61 / 61 | 29 / 43 / 47 | 35 / 49 / 49 |
| md1 max + 0.3 mean | 22.8 | 45 / 57 / 57 | 48 / 61 / 62 | 34 / 45 / 48 | 35 / 49 / 52 |
| md1 sum of best two | 22.8 | 43 / 57 / 58 | 45 / 63 / 64 | 28 / 42 / 49 | 34 / 49 / 50 |
| md1 0.5 page-head + 0.5 best | 23.8 | 51 / 61 / 61 | 54 / 63 / 67 | 32 / 47 / 47 | 38 / 49 / 56 |
| md1 0.3 page-head + 0.7 best | 23.8 | 50 / 60 / 61 | 50 / 65 / 66 | 34 / 46 / 49 | 37 / 51 / 55 |
| small-to-big 250 (max) | 28.2 | 44 / 57 / 58 | 48 / 62 / 62 | 26 / 42 / 45 | 34 / 50 / 51 |

Exact McNemar against md1 (questions only md1 gets : only the variant gets, two-sided p), first place / top 4:

| Variant | vector EN | vector FI | hybrid EN | hybrid FI |
|---|---|---|---|---|
| whole-capped-3000 | 13:8 (0.38) / 5:9 (0.42) | 15:6 (0.08) / 10:4 (0.18) | 6:6 (1.00) / 3:8 (0.23) | 11:4 (0.12) / 7:5 (0.77) |
| md1 + page vector | 0:0 (1.00) / 0:0 (1.00) | 0:0 (1.00) / 0:0 (1.00) | 0:0 (1.00) / 0:0 (1.00) | 0:0 (1.00) / 0:0 (1.00) |
| md1 + page-head vector | 0:1 (1.00) / 1:1 (1.00) | 2:4 (0.69) / 1:1 (1.00) | 1:0 (1.00) / 2:2 (1.00) | 4:2 (0.69) / 2:2 (1.00) |
| md1 + section vectors | 1:0 (1.00) / 0:1 (1.00) | 1:4 (0.38) / 2:1 (1.00) | 1:0 (1.00) / 1:2 (1.00) | 2:2 (1.00) / 3:0 (0.25) |
| md1 + sections + page-head | 0:1 (1.00) / 1:2 (1.00) | 2:5 (0.45) / 2:1 (1.00) | 1:0 (1.00) / 2:4 (0.69) | 4:3 (1.00) / 2:1 (1.00) |
| md1 max + 0.3 mean | 0:1 (1.00) / 0:4 (0.12) | 1:1 (1.00) / 1:0 (1.00) | 0:4 (0.12) / 0:4 (0.12) | 1:0 (1.00) / 2:1 (1.00) |
| md1 sum of best two | 6:5 (1.00) / 2:6 (0.29) | 8:5 (0.58) / 1:2 (1.00) | 5:3 (0.73) / 3:4 (1.00) | 4:2 (0.69) / 3:2 (1.00) |
| md1 0.5 page-head + 0.5 best | 3:10 (0.09) / 1:9 (0.02) | 2:8 (0.11) / 1:2 (1.00) | 3:5 (0.73) / 2:8 (0.11) | 4:6 (0.75) / 4:3 (1.00) |
| md1 0.3 page-head + 0.7 best | 1:7 (0.07) / 1:8 (0.04) | 2:4 (0.69) / 0:3 (0.25) | 1:5 (0.22) / 2:7 (0.18) | 2:3 (1.00) / 2:3 (1.00) |
| small-to-big 250 (max) | 4:4 (1.00) / 0:4 (0.12) | 4:4 (1.00) / 1:1 (1.00) | 4:0 (0.12) / 1:2 (1.00) | 4:2 (0.69) / 0:0 (1.00) |

### Distractors: what holds places 2 to 5 when md1 misses on head

There are 18 English and 9 Finnish head questions where md1's vector leg does not put the target in the top 4. For
each, `KODAMA_BENCH_OUT` lists places 1–5 and the target: page, cosine, the winning chunk, and whether that chunk is
the page's own (Aina) section or the other donors' filler.

| | EN | FI |
|---|---|---|
| md1 misses top 4 | 18 | 9 |
| of those, whole-capped-3000 has in top 4 | 9 | 4 |
| places 2–5 won by a filler chunk (other donors' text) | 59 of 70 | 26 of 36 |
| target page's own best chunk is filler, not its answer section | 8 of 18 | 3 of 9 |
| median cosine spread from place 1 to place 5 | 0.006 | 0.013 |
| median cosine gap, place 1 to target | 0.023 | 0.043 |

- **What crowds the top 5 matches the README's guess.** Most places are won by single chunks of other donors' pages,
  packed within about 0.01 of each other. Many of the filler pages are near-twins of Aina's. Elias's memorome has a
  railway career, children, a summer cottage and Lake Pyhäjärvi; Tessaly's has a wedding, a first word and a
  mother. So "How many years did Grandpa spend working on the trains?" finds Elias's railway page in other
  "Notes" pages, and "What does her son do for work?" finds other donors' children.
- **Why the gap exists does not match it.** The crowding is not specific to the head corpus:
  - md1 ranks the target the same on head and on tail for 70 of 71 questions, in both languages. A chunk's text
    does not depend on where its section sits.
  - md1 is not worse on head. The whole page is better there, because its single vector is mostly the target
    section. The same vector finds almost nothing on tail (0 / 7 / 9).
  - The whole page's head advantage is uneven. In top 4 it wins 9:5 against md1 in English but loses 4:10 in
    Finnish (whole page : md1).
- **Part of it is the corpus.** A presence holds one donor's pages, so other donors' near-twin biographies never sit
  in the same memorome. The real analogue is the same donor's other sections inside a long page, which the 301
  repository pages hardly have (5 over 3,000 characters).

### What the variants do

In the McNemar tables, pairs are md1 : variant.

- **Adding coarse vectors under max changes nothing significant.** No page, page-head or section row differs from md1
  at p < 0.2 on any corpus or split. A coarse vector is one more candidate. It does not push down the filler chunks
  of other pages, which are what beat the target.
- **The page-head blend is the only thing that moves head, and it moves by position.**
  - Blending page-head with the best chunk at 0.5 lifts head (vector EN 51 / 61 / 61 against 44 / 53 / 55; top 4
    1:9, p 0.02). It loses tail at about the same size (first place 16:3, p < 0.01).
  - At 0.3 the tail is neutral (46 / 55 / 57) and head gains (50 / 60 / 61; first 1:7, p 0.07; top 4 1:8, p 0.04).
    Starter gains 3 first places in English (3:6, p 0.51).
  - The 0.3 row is the best one in the tables. It is still not evidence. Its one p < 0.05 is one of about 240 tests
    here, the head corpus is built so that a page's head is its answer, and it doubles the text embedded on
    short pages.
- **max + 0.3 mean is free and roughly neutral.** It costs no extra vectors. In English it gains top 4 on head and
  tail (57 against 53; 0:4, p 0.12), and in Finnish it is level.
- **Sum of the best two is worse.** It favours pages with more chunks, and on the starter it loses 13:0 in Finnish
  top 4 (p < 0.01).
- **Small-to-big at 250 does not help.** First place drops on the starter (47 against 51 EN), and long pages stay
  level, at 1.2–1.5× the vectors.
- **Hybrid stays below vector alone for every variant,** as above (kodama#253).

### Cost

Vectors a page and text embedded, against md1, on the bench corpora. The laptop time is estimated as in "Cost and
scale": ~1,500 tokens/s plus ~20 ms a request, with units as tokens.

| Variant | starter vectors/page | starter text vs md1 | head vectors/page | head text vs md1 | laptop embed, starter / head |
|---|---|---|---|---|---|
| whole-capped-3000 | 1.0 | 0.94× | 1.0 | 0.53× | 20 s / 57 s |
| md1 (max) | 2.9 | 1.00× | 22.8 | 1.00× | 22 s / 119 s |
| md1 + page vector | 3.8 | 1.72× | 22.8 | 1.00× | 38 s / 119 s |
| md1 + page-head vector | 3.9 | 1.91× | 23.8 | 1.36× | 42 s / 158 s |
| md1 + section vectors | 3.5 | 1.25× | 42.8 | 1.92× | 28 s / 228 s |
| md1 + sections + page-head | 4.5 | 2.17× | 43.8 | 2.28× | 47 s / 267 s |
| max + 0.3 mean, sum of best two (md1) | 2.9 | 1.00× | 22.8 | 1.00× | 22 s / 119 s |
| page-head blends (md1) | 3.9 | 1.91× | 23.8 | 1.36× | 42 s / 158 s |
| small-to-big 250 | 4.3 | 1.04× | 28.2 | 1.03× | 24 s / 126 s |

Search time grows with the vectors (one cosine each), so the vectors-a-page column is also the search-cost multiplier.

### Recommendation

**Keep md1 with max.**
- **No variant beats md1 in a way that does not depend on where the answer sits.** The head top-4 gap is not an md1
  weakness: md1 ranks the same wherever the answer sits. A whole-page vector wins only when the answer is the
  page's start and loses heavily when it is not.
- **max + 0.3 mean and the 0.3 page-head blend are the two worth retesting.** That needs a better question set, not
  a change now.

**71 questions are too few to tell these variants apart.**
- **Discordant pairs.** Exact McNemar needs at least 6:0, 8:1 or 10:2 to reach p < 0.05. Most variants here differ
  from md1 on 0–10 questions, mostly split both ways.
- **Required size.** Detecting a true 4-point gain in first place, with 10 % of questions discordant, at 80 % power
  takes about 500 questions. A 7-point gain, with 13 % discordant, takes about 200.
- **The two languages are not independent.** The English and Finnish sets are the same 71 questions translated, so
  they are not 142 independent questions.
- **What a decision needs.** A few hundred questions over one donor's real long pages, with answers at the start,
  middle and end. At that size the results would separate, and the corpus would not mix in other donors' near-twin
  pages.

## A long-page question set for the roll-ups (2 Dec 2026, kodama#258)

The question: with enough questions to separate them, do **max + 0.3 mean** or the **0.3 page-head blend** beat
md1's max roll-up? Those are the two candidates #254 left open.

### The set

- **Corpus.** `donor-ros/compiled/` holds 54 long pages of one synthetic donor, Ros Achterberg (`donor-ros/SCHEMA.md`).
  It mixes entities, events, themes and a voice page, in the compiled-page format of `data/memorome-starter/`.
  - The bodies are 3,989–5,927 characters, about 4,700 on average. Each has 4–7 H2 sections.
  - md1 cuts them into 708 chunks, 13.1 a page.
  - It is one donor only, so no other donor's near-twin pages crowd the ranking. The near neighbours are the same
    donor's other pages, which a presence really has: Ted's own page, the wedding, the marriage and his death.
- **Questions.** `questions-long.json` holds 486 English questions, 9 for each page.
  - The fields are those of `questions.json` without `fi`, plus `answer`, `position` and `offset`. `answer` is the
    verbatim span that answers the question, and occurs once in the corpus. `offset` is where the span starts, as a
    share of the body's characters. `position` is the third of the page it starts in.
  - Positions are balanced: 162 start, 162 middle and 162 end, with 3 of each on every page.
  - There is no Finnish. It could not be checked here, and a translation would not be an independent sample.
- **How it was made.** Pages and questions were written by a model from the fixed biography in `SCHEMA.md` and the
  brief in `donor-ros/BRIEF.md`, by six writers with nine pages each. The six part files were merged into
  `questions-long.json`.
  - `python3 research/page-chunking/donor-ros/check.py` checks every answer span (once in its page, in no other
    page) and every position. It reports 0 errors.
  - The bench checks the answer and position again when it loads the set.
  - Nothing is pilot data, and the bench never needs `--allow-sensitive-data`.
- **Its limits.** The questions are short and conversational, 9 words on average, and some lean on context the way
  a follow-up does ("How did her brother turn up?"). 21 of the 486 are missed from the top 4 by every chunked variant
  in both legs. Every variant misses them alike, so they do not move a paired test.

### Rerun

```bash
cd backend
KODAMA_BENCH_SET=long KODAMA_BENCH_EMBED_URL=http://localhost:8081 KODAMA_BENCH_CACHE=/tmp/long-cache.json \
  KODAMA_BENCH_OUT=/tmp/hier-long.json \
  go test -tags 'chunkbench sqlite_fts5' ./internal/memoromebench -run HierBench -v -timeout 120m
```

- **What the flag does.** `KODAMA_BENCH_SET=long` swaps the corpora and questions in `TestHierBench` and
  `TestChunkBench`. Without it both benches run as before; the default `TestHierBench` reproduces #254's tables
  exactly.
- **What the long run adds.** The output also has `by_position` and `mcnemar_by_position_vs_md1` for each variant,
  and `question_places`: each question's position, offset, whether its answer span lies inside the page-head
  vector's cut, and that cut's share of the page.
- **Checks.** md1 (max) matches `MemoromePageRepo.Search` in all 972 rankings (486 × vector and hybrid), with
  0 mismatches. The embedder is bge-m3 Q8_0 on `kodama-embedder-chunking:spike` (llama.cpp, 2,048 context, 4 threads,
  arm64). No request was refused.

### Results

First / in top 4 / in top 5, of 486:

| Variant | vectors / page | vector EN | hybrid EN |
|---|---|---|---|
| whole-capped-3000 | 1.0 | 161 / 285 / 306 | 232 / 361 / 376 |
| **md1 (max)** | 13.1 | **309 / 412 / 433** | **311 / 428 / 437** |
| md1 + page vector | 13.1 | 309 / 412 / 433 | 311 / 428 / 437 |
| md1 + page-head vector | 14.1 | 302 / 413 / 432 | 309 / 428 / 437 |
| md1 + section vectors | 18.6 | 300 / 411 / 432 | 315 / 428 / 437 |
| md1 + sections + page-head | 19.6 | 297 / 414 / 432 | 312 / 429 / 437 |
| **md1 max + 0.3 mean** | 13.1 | 299 / 414 / 431 | 308 / 424 / 435 |
| md1 sum of best two | 13.1 | 290 / 409 / 420 | 312 / 422 / 433 |
| md1 0.5 page-head + 0.5 best | 14.1 | 266 / 387 / 413 | 295 / 415 / 428 |
| **md1 0.3 page-head + 0.7 best** | 14.1 | 295 / 416 / 432 | 308 / 420 / 436 |
| small-to-big 250 (max) | 14.5 | 318 / 417 / 433 | 320 / 429 / 439 |

No page fits `chunk.Fits` whole, so "md1 + page vector" is md1 here.

Exact McNemar against md1 (questions only md1 gets : only the variant gets, two-sided p), first place / top 4:

| Variant | vector EN | hybrid EN |
|---|---|---|
| whole-capped-3000 | 171:23 (<0.01) / 145:18 (<0.01) | 105:26 (<0.01) / 75:8 (<0.01) |
| md1 + page-head vector | 12:5 (0.14) / 3:4 (1.00) | 7:5 (0.77) / 2:2 (1.00) |
| md1 + section vectors | 13:4 (0.05) / 7:6 (1.00) | 5:9 (0.42) / 3:3 (1.00) |
| md1 + sections + page-head | 19:7 (0.03) / 7:9 (0.80) | 10:11 (1.00) / 3:4 (1.00) |
| **md1 max + 0.3 mean** | 21:11 (0.11) / 8:10 (0.81) | 9:6 (0.61) / 6:2 (0.29) |
| md1 sum of best two | 52:33 (0.05) / 24:21 (0.77) | 15:16 (1.00) / 11:5 (0.21) |
| md1 0.5 page-head + 0.5 best | 73:30 (<0.01) / 44:19 (<0.01) | 32:16 (0.03) / 19:6 (0.01) |
| **md1 0.3 page-head + 0.7 best** | 39:25 (0.10) / 13:17 (0.58) | 16:13 (0.71) / 12:4 (0.08) |
| small-to-big 250 (max) | 2:11 (0.02) / 2:7 (0.18) | 2:11 (0.02) / 2:3 (1.00) |

`TestChunkBench` on the same set (shipped storage path): whole-capped-3000 has vector EN 161 / 285 / 306 and hybrid EN
232 / 361 / 376. md1 has 309 / 412 / 433 and 311 / 428 / 437, the same as above. md1 beats the capped whole page on
first place 171:23 in vector and 105:26 in hybrid (both p < 0.01).

### By where the answer sits

The page-head vector is the page's longest start that `chunk.Fits`. On these pages that is 34–51 % of the body
(median 44 %). It holds every start answer, 58 of the 162 middle answers, and no end answer.

First / top 4 in each group, then McNemar against md1 (first place / top 4). md1's own counts are in its row.

**vector EN**

| Variant | start (162) | middle (162) | end (162) | in page head (220) | past page head (266) | middle, past head (104) |
|---|---|---|---|---|---|---|
| md1 (max) | 105 / 134 | 109 / 140 | 95 / 138 | 140 / 182 | 169 / 230 | 74 / 92 |
| max + 0.3 mean | 104 / 136<br>5:4 (1.00) / 3:5 (0.73) | 105 / 140<br>7:3 (0.34) / 3:3 (1.00) | 90 / 138<br>9:4 (0.27) / 2:2 (1.00) | 140 / 185<br>5:5 (1.00) / 3:6 (0.51) | 159 / 229<br>16:6 (0.05) / 5:4 (1.00) | 69 / 91<br>7:2 (0.18) / 3:2 (1.00) |
| 0.3 page-head + 0.7 best | 112 / 143<br>6:13 (0.17) / 2:11 (0.02) | 97 / 139<br>18:6 (0.02) / 5:4 (1.00) | 86 / 134<br>15:6 (0.08) / 6:2 (0.29) | 150 / 190<br>7:17 (0.06) / 3:11 (0.06) | 145 / 226<br>32:8 (<0.01) / 10:6 (0.45) | 59 / 92<br>17:2 (<0.01) / 4:4 (1.00) |

**hybrid EN**

| Variant | start (162) | middle (162) | end (162) | in page head (220) | past page head (266) | middle, past head (104) |
|---|---|---|---|---|---|---|
| md1 (max) | 105 / 143 | 109 / 142 | 97 / 143 | 141 / 191 | 170 / 237 | 73 / 94 |
| max + 0.3 mean | 107 / 143<br>0:2 (0.50) / 1:1 (1.00) | 109 / 141<br>3:3 (1.00) / 2:1 (1.00) | 92 / 140<br>6:1 (0.12) / 3:0 (0.25) | 143 / 191<br>1:3 (0.62) / 2:2 (1.00) | 165 / 233<br>8:3 (0.23) / 4:0 (0.12) | 73 / 93<br>2:2 (1.00) / 1:0 (1.00) |
| 0.3 page-head + 0.7 best | 108 / 143<br>4:7 (0.55) / 3:3 (1.00) | 107 / 139<br>4:2 (0.69) / 4:1 (0.38) | 93 / 138<br>8:4 (0.39) / 5:0 (0.06) | 145 / 192<br>5:9 (0.42) / 3:4 (1.00) | 163 / 228<br>11:4 (0.12) / 9:0 (<0.01) | 70 / 90<br>3:0 (0.25) / 4:0 (0.12) |

- **md1 ranks about evenly wherever the answer sits.** First place is 105, 109 and 95 of 162 in vector EN; top 4 is
  134, 140 and 138.
- **max + 0.3 mean is neutral to slightly worse.** It never wins a group. It loses first place past the page head
  in vector, 16:6 (p 0.05), and loses a little at the end of the page in both legs.
- **The 0.3 page-head blend moves recall from the back of the page to the front.**
  - Inside the head it gains: vector top 4 3:11 (p 0.06), and 2:11 on start answers (p 0.02).
  - Past the head it loses more: vector first place 32:8 (p < 0.01), hybrid top 4 9:0 (p < 0.01).
  - Middle answers split by the cut. Inside the head it is level, 1:4; past it, it loses 17:2 (p < 0.01). So the
    blend's effect follows the head cut, not the page third.
  - Overall it is level or worse: vector first place 39:25 (p 0.10), hybrid top 4 12:4 (p 0.08).
  - #254's head-corpus gain is this mechanism: there, every answer sat in the page head.

### Is 486 enough?

How often a variant and md1 disagree (discordant share of the 486):
- max + 0.3 mean: 3–7 % on first place, 2–4 % in top 4.
- 0.3 page-head blend: 6–13 % on first place, 3–6 % in top 4.

Power of exact two-sided McNemar at α 0.05, simulated:

| discordant | power at n = 486, 2-point gain | power at n = 486, 4-point gain | n for 80 %, 2-point | n for 80 %, 4-point |
|---|---|---|---|---|
| 5 % | 0.43 | 0.99 | ~1,150 | ~250 |
| 8 % | 0.28 | 0.85 | ~1,750 | ~440 |
| 10 % | 0.24 | 0.76 | ~2,300 | ~580 |

- **Large enough for a 4-point effect,** at the discordance these candidates show. A true 4-point gain in first
  place or top 4 would very likely have shown, and neither candidate shows one.
- **Too small for a 2-point effect,** which needs 1,000–2,000 questions. Effects that size are within the noise of
  how the questions are written.
- **The point estimates go the wrong way.** Both candidates are behind md1 on first place in both legs. Their only
  gains are on answers inside the page head, paid for past it. A larger set would narrow the intervals around a
  loss, not turn it into a gain.
- **Many tests.** These tables hold about 40 overall tests and over 200 by place. Treat single p ≈ 0.02–0.05 cells
  as leads, not findings.

### Verdict

**Keep md1 with max.**
- **max + 0.3 mean: no.** It costs nothing extra, but it is not better anywhere and is slightly worse on first place
  (vector 299 against 309).
- **0.3 page-head blend: no.** It trades answers past the first ~44 % of a page for answers before it, and loses on
  balance. It also adds a vector and about 40 % more embedded text.

**A lead, not a change: small-to-big 250.**
- Chunks packed to 250 units, still returning the page, beat md1 on first place here in both legs: 318 against 309
  and 320 against 311, each 2:11 (p 0.02).
- On #254's starter it lost (47 against 51), and it is one of many tests.
- If it is worth pursuing, it is a chunk-size question for its own ticket, measured on this set and the starter
  together.
