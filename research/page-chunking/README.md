# Page chunking: retrieval before and after (1 Dec 2026)

The rules are in [`docs/14-memorome.md`](../../docs/14-memorome.md) §2 "Chunks". This folder holds what they were
measured with.

## Rerun

```bash
docker compose -f infra/docker-compose.yml up -d embedder      # bge-m3 Q8_0 on llama.cpp, :8081
cd backend
KODAMA_BENCH_EMBED_URL=http://localhost:8081 KODAMA_BENCH_OUT=/tmp/chunkbench.json \
  go test -tags 'chunkbench sqlite_fts5' ./internal/memorome -run ChunkBench -v -timeout 60m
KODAMA_TOKENIZE_URL=http://localhost:8081 go test ./internal/memorome/chunk -run Server -v   # the token bound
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
  more second-to-fifth places. Recall loads 4 pages, so this is the number level 0 feels on such pages.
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
- Max against other roll-ups (sum of the best two, softmax): max was kept as the spike's choice.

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
