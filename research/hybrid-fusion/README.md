# Hybrid fusion: why FTS5 + cosine RRF ranks below cosine alone (2 Dec 2026)

Ticket: aenima-labs/kodama#253. `MemoromePageRepo.Search` (`backend/memorome/store/memorome_search.go`) fuses the
FTS5 keyword leg and the bge-m3 cosine leg with reciprocal rank fusion, k = 60. The page-chunking bench found it
below its cosine leg on every corpus and variant (starter English first place 39 against 51). Recall level 0, the
`memorome_search` tool and deep recall's seeds all use this search.

## Rerun

The bench runs on the page-chunking branch (aenima-labs/kodama#64): it needs chunk vectors and its bench helpers.

```bash
docker compose -f infra/docker-compose.yml up -d embedder      # bge-m3 Q8_0 on llama.cpp, :8081
cd backend
KODAMA_BENCH_EMBED_URL=http://localhost:8081 KODAMA_BENCH_CACHE=/tmp/vec-cache.json \
KODAMA_BENCH_OUT=/tmp/fusionbench.json \
  go test -tags 'chunkbench sqlite_fts5' ./internal/memorome -run FusionBench -v
python3 -I ../research/hybrid-fusion/diagnose.py /tmp/fusionbench.json starter
```

`fusionbench_test.go` stores the chunk bench's corpora (starter, tail, head) with the shipped chunker `md1`. For
each question it reads both legs' whole rankings, with BM25 and cosine scores, and re-fuses them offline. It fails
unless re-fusing with the shipped rule gives exactly what `Search` returns, both with every page and at level 0's
k = 7 (each leg reads 14 pages). The tables below are at level 0's depth; with every page read they differ by a
question or two.

## Questions

- **spike**: the embedding spike's 71 questions (`../page-chunking/questions*.json`), each in English and Finnish.
  Machine-written paraphrases; the Finnish is not checked by a native speaker.
- **keyword** (`questions-keyword.json`, new): 26 questions built on exact tokens of one page each: names (Raija,
  Pentti, Martta), places (Helsinki, the Baltics), dates (14 October 2009, January 1993, Midsummer 2024), rare words
  (accordion, auction, dividend, kaarna), and bare phrases ("Kaarnisto Kutomo Oy", "preferred_name"). The Finnish
  versions inflect the names as Finnish does ("Pentistä", "Helsingissä"). Also machine-written.

All 28 starter pages are in English, so every Finnish question is cross-language for the keyword leg.

## Diagnosis

Starter corpus, spike questions, shipped fusion against the cosine leg alone:

| | English | Finnish |
|---|---|---|
| cosine first | 51 | 54 |
| keyword leg alone first | 28 | 0 |
| hybrid first | 39 | 43 |
| cosine first, hybrid not (lost) | 17 | 11 |
| hybrid first, cosine not (won) | 5 | 0 |
| pages the keyword leg returns (of 28) | 27.3 | 8.4 |
| query terms / of them in the target page | 11.3 / 5.9 | 7.7 / 0.4 |
| lost, winner in the keyword top 3 | 13 of 17 | 9 of 11 |

**What happens.** The keyword query is every token of the question joined with OR, stop words included ("what",
"did", "she", "the"). On 28 pages it matches nearly all of them, so the keyword leg is a full ranking. RRF gives
each page a vote by rank alone, and the vote does not depend on how good the match is.

- **English.** The target is in the keyword leg in all 17 losses, but low: keyword rank 4 to 24, median 9. A page
  with keyword rank 1–3 and cosine rank 2–6 then outscores the cosine winner. In 12 of the 17 losses the cosine
  margin over the overtaking page was 0.05 or more, a clear lead that rank fusion throws away. Example q07, "What does
  her son do for work?": the target, Mikko's page, is cosine 1 and keyword 9. Eero's page wins with keyword 1 on
  "her", "son", "for" and cosine 3.
- **Finnish.** The keyword leg matches almost nothing real. It matches only "aina", which is the donor's name and
  also the Finnish word for "always", plus "on", "he" and "ja". All of these are in more than half of the pages, and
  FTS5 clamps such a term's IDF to 1e-6. In 10 of the 11 losses the winning page's BM25 is 0.000. RRF still turns
  that leg into full votes (1/61, 1/62, …) for pages in an order that carries no meaning, and those votes
  overtake the cosine winner.

**Which explanation the data supports:**

1. **The keyword leg dilutes RRF.** Supported, with a narrower cause than the README guessed. Rank fusion discards
   the keyword leg's scores, and an OR query over every token makes that leg rank nearly every page. Corpus size is
   not the root: on a large corpus the leg still returns its 2k best matches with equal-weight votes. Changing k does
   not help. k = 30, 120 and 250 give the shipped first place exactly. Only k ≤ 5 helps, because it makes the cosine
   leg's first place dominate.
2. **The benchmark is the problem.** Partly. On paraphrases the keyword leg is weak (28 of 71 first in English),
   so an equal vote costs. On the keyword questions it is strong: keyword alone gets 26 of 26 English first, and
   there the shipped hybrid beats cosine alone (26 against 23 on the starter, 21 against 20 on long pages). So the
   spike set under-represents what the keyword leg is for. It is not the whole story, though: a fusion exists that
   does well on both sets (below).
3. **FTS5 tokenisation hurts Finnish.** Not the cause of the gap. The Finnish loss comes from cross-language
   noise: English pages and Finnish questions. Tokenisation is real but harmless here: the keyword leg alone finds
   13 of the 26 Finnish keyword questions against 26 of 26 English, because inflected names do not match ("Pentistä"
   is not "Pentti", "Helsingissä" is not "Helsinki"). The cosine leg covers those questions, and no fusion below loses
   a Finnish keyword question. Finnish pages were not tested.

## Fixes tried

All of these are at level 0's depth (14 pages a leg). Each cell is first / top 4 / top 5. In brackets: exact
McNemar on first place against the shipped fusion, as questions only shipped gets first : questions only the rule
gets first, with p.

- **floor**: keyword hits with BM25 ≤ 0.01 get no vote. This drops the clamped-IDF matches. A match on a term that is
  in fewer than half the pages scores far above the floor; the lowest seen was 0.15.
- **raw cos + λ kw**: score fusion. The score is the page's best-chunk cosine plus λ × BM25 ÷ the best BM25 of the
  query.
- **convex**: the same, with the cosine min-max normalised over the leg.

**Spike questions (71 per cell)**

| Rule | starter EN | starter FI | tail EN | tail FI | head EN | head FI |
|---|---|---|---|---|---|---|
| shipped (RRF k60) | 39 / 58 / 59 | 43 / 56 / 57 | 30 / 41 / 46 | 37 / 49 / 50 | 30 / 41 / 46 | 36 / 49 / 50 |
| cosine only | 51 / 66 / 68 (5:17, p 0.017) | 54 / 68 / 68 (0:11, p 0.001) | 45 / 53 / 55 (2:17, p 0.001) | 49 / 62 / 62 (0:12, p <0.001) | 44 / 53 / 55 (2:16, p 0.001) | 48 / 62 / 62 (0:12, p <0.001) |
| keyword only | 28 / 45 / 46 (12:1, p 0.003) | 4 / 23 / 28 (39:0, p <0.001) | 14 / 35 / 37 (16:0, p <0.001) | 3 / 15 / 19 (34:0, p <0.001) | 14 / 35 / 37 (16:0, p <0.001) | 3 / 15 / 19 (34:1, p <0.001) |
| RRF k120 (k30 and k250: same first place) | 39 / 58 / 59 (0:0, p 1) | 43 / 56 / 57 (0:0, p 1) | 30 / 41 / 45 (0:0, p 1) | 37 / 49 / 50 (0:0, p 1) | 30 / 41 / 45 (0:0, p 1) | 36 / 49 / 50 (0:0, p 1) |
| RRF k10 | 42 / 58 / 60 (0:3, p 0.25) | 44 / 56 / 57 (0:1, p 1) | 30 / 44 / 47 (0:0, p 1) | 38 / 50 / 50 (0:1, p 1) | 30 / 44 / 47 (0:0, p 1) | 37 / 50 / 50 (0:1, p 1) |
| RRF k60, keyword weight 0.25 | 47 / 59 / 59 (1:9, p 0.021) | 47 / 56 / 57 (0:4, p 0.125) | 32 / 44 / 46 (0:2, p 0.5) | 39 / 50 / 50 (0:2, p 0.5) | 32 / 44 / 46 (0:2, p 0.5) | 38 / 50 / 50 (0:2, p 0.5) |
| RRF k10, keyword weight 0.25, floor | 51 / 69 / 69 (2:14, p 0.004) | 54 / 68 / 68 (0:11, p 0.001) | 39 / 54 / 58 (0:9, p 0.004) | 48 / 62 / 62 (0:11, p 0.001) | 39 / 54 / 58 (0:9, p 0.004) | 47 / 62 / 62 (0:11, p 0.001) |
| RRF k60, keyword only BM25 ≥ 4 | 42 / 69 / 71 (4:7, p 0.549) | 54 / 68 / 68 (0:11, p 0.001) | 42 / 53 / 54 (4:16, p 0.012) | 49 / 62 / 62 (0:12, p <0.001) | 41 / 53 / 54 (4:15, p 0.019) | 48 / 62 / 62 (0:12, p <0.001) |
| RRF k60, keyword top 3 only | 39 / 63 / 68 (1:1, p 1) | 39 / 67 / 68 (4:0, p 0.125) | 26 / 56 / 57 (7:3, p 0.344) | 36 / 56 / 60 (2:1, p 1) | 26 / 55 / 57 (7:3, p 0.344) | 35 / 56 / 60 (2:1, p 1) |
| convex λ 0.2, floor | 52 / 68 / 69 (3:16, p 0.004) | 54 / 68 / 68 (0:11, p 0.001) | 46 / 56 / 59 (2:18, p <0.001) | 48 / 62 / 62 (0:11, p 0.001) | 45 / 56 / 59 (2:17, p 0.001) | 47 / 62 / 62 (0:11, p 0.001) |
| raw cos + 0.02 kw, floor | 52 / 69 / 69 (3:16, p 0.004) | 54 / 68 / 68 (0:11, p 0.001) | 47 / 58 / 59 (1:18, p <0.001) | 48 / 62 / 62 (0:11, p 0.001) | 46 / 58 / 59 (1:17, p <0.001) | 47 / 62 / 62 (0:11, p 0.001) |
| **raw cos + 0.05 kw, floor** | **55 / 68 / 69** (0:16, p <0.001) | **54 / 68 / 68** (0:11, p 0.001) | **42 / 55 / 59** (0:12, p <0.001) | **48 / 62 / 62** (0:11, p 0.001) | **42 / 55 / 59** (0:12, p <0.001) | **47 / 62 / 62** (0:11, p 0.001) |
| raw cos + 0.10 kw, floor | 49 / 63 / 65 (0:10, p 0.002) | 54 / 68 / 68 (0:11, p 0.001) | 33 / 51 / 56 (4:7, p 0.549) | 48 / 61 / 62 (0:11, p 0.001) | 33 / 50 / 55 (4:7, p 0.549) | 47 / 61 / 62 (0:11, p 0.001) |

**Keyword questions (26 per cell)**

| Rule | starter EN | starter FI | tail EN | tail FI | head EN | head FI |
|---|---|---|---|---|---|---|
| shipped (RRF k60) | 26 / 26 / 26 | 19 / 23 / 24 | 21 / 24 / 24 | 17 / 19 / 20 | 21 / 24 / 24 | 16 / 19 / 20 |
| cosine only | 23 / 26 / 26 (3:0, p 0.25) | 19 / 23 / 24 (0:0, p 1) | 20 / 23 / 23 (3:2, p 1) | 18 / 20 / 21 (0:1, p 1) | 20 / 23 / 23 (3:2, p 1) | 17 / 20 / 21 (0:1, p 1) |
| keyword only | 26 / 26 / 26 (0:0, p 1) | 13 / 15 / 17 (7:1, p 0.07) | 22 / 25 / 25 (2:3, p 1) | 9 / 13 / 17 (8:0, p 0.008) | 22 / 25 / 25 (2:3, p 1) | 9 / 13 / 17 (8:1, p 0.039) |
| RRF k10, keyword weight 0.25, floor | 26 / 26 / 26 (0:0, p 1) | 19 / 23 / 24 (0:0, p 1) | 23 / 24 / 25 (0:2, p 0.5) | 18 / 20 / 21 (0:1, p 1) | 23 / 24 / 25 (0:2, p 0.5) | 17 / 20 / 21 (0:1, p 1) |
| convex λ 0.2, floor | 25 / 26 / 26 (1:0, p 1) | 19 / 23 / 24 (0:0, p 1) | 22 / 24 / 25 (1:2, p 1) | 18 / 20 / 21 (0:1, p 1) | 21 / 24 / 25 (2:2, p 1) | 17 / 20 / 21 (0:1, p 1) |
| raw cos + 0.02 kw, floor | 24 / 26 / 26 (2:0, p 0.5) | 19 / 23 / 24 (0:0, p 1) | 24 / 26 / 26 (1:4, p 0.375) | 18 / 20 / 21 (0:1, p 1) | 23 / 26 / 26 (2:4, p 0.688) | 17 / 20 / 21 (0:1, p 1) |
| **raw cos + 0.05 kw, floor** | **26 / 26 / 26** (0:0, p 1) | **19 / 23 / 24** (0:0, p 1) | **26 / 26 / 26** (0:5, p 0.063) | **18 / 20 / 21** (0:1, p 1) | **26 / 26 / 26** (0:5, p 0.063) | **17 / 20 / 21** (0:1, p 1) |

The full grid has 50 rules at both depths, including other k values, weights, relative BM25 cuts, a keyword vote
only inside the cosine top m, and convex λ values. `KODAMA_BENCH_OUT` writes all of it, and the test log prints it.

### What it says

- **Score fusion with the floor is the best rule tried.** At λ = 0.05 it is never below the shipped fusion on first
  place in any split: 0 questions lost, 16 + 11 gained on the starter. It gets all 26 English keyword questions
  first on every corpus. The shipped fusion gets 21 of them on long pages, and cosine alone 20–23.
- **Against cosine alone**, λ = 0.05 is 4 better on starter English first place (55 against 51) and within one in
  Finnish. It is 2–3 worse on long-page English (42 against 44–45), and better on English keyword questions (26
  against 20–23). λ = 0.02 trades the other way: 52 on the starter, 46–47 on long pages, 23–24 on keyword questions.
- **The floor only matters for Finnish.** Without it, the clamped-IDF noise costs score fusion 3–5 Finnish first
  places (λ 0.05: 49 against 54 on the starter, 45 against 48 on the tail).
- **Rank-based fixes do not reach it.** Changing k, weighting the keyword leg, cutting at a BM25 threshold, or
  keeping only the keyword top m each repairs one split and costs another. A BM25 threshold is also tied to corpus
  size, because IDF grows with the page count.

## Recommendation

1. **Replace RRF in `Search` with score fusion:** best-chunk cosine + 0.05 × BM25 ÷ the query's best BM25. Keyword
   hits with BM25 ≤ 0.01 get nothing. Keep path as the tie-break. Laptop and hosted both use bge-m3 vectors and the
   same SQLite FTS5, so they stay the same.
2. **Before shipping, check the score's consumers.** Deep recall level 1 (`internal/deeprecall/expand.go`) adds
   `ExpandWeight × seed score` and its own RRF over cue matches to the search's `RRFScore`. It was tuned on RRF's
   ~0.03 scale, and a cosine-scale score (~0.5–0.8) would swamp the cue and link terms. Either keep a rank-derived
   score for level 1 or retune it with `recall-bench`. `RRFScore` is also what `memorome_search` and the eval MCP
   report.
3. **Keep the keyword question set in the bench.** The spike set alone would have argued for dropping the keyword
   leg (cosine alone looks best), which loses names and dates on long pages.

The benchmark is part of the problem, because it holds almost no questions the keyword leg exists for. But the
fusion is the larger part: on the same benchmark, score fusion beats both the shipped fusion and cosine alone on
short pages.

## Shipped (kodama#259)

`Search` fuses by score since memorome contract 1.14 (`docs/14-memorome.md` §2 "Fusion"). The rule is cosine +
0.05 × BM25 ÷ best BM25, with hits at or below BM25 0.01 adding nothing. It differs from the rule tested above in one
way: a keyword hit outside the cosine leg's best 2k pages gets its own cosine instead of 0. The bench now checks that
`Search` returns exactly what `scoreFusion` gives, and tests the other rules against the RRF `Search` ran before.
At level 0's depth, first / top 4 / top 5 (McNemar on first place against RRF):

| | starter EN | starter FI | tail EN | tail FI | keyword EN, starter / tail |
|---|---|---|---|---|---|
| RRF k60 (before) | 39 / 58 / 59 | 43 / 56 / 57 | 30 / 41 / 46 | 37 / 49 / 50 | 26 / 21 |
| `Search` now | 55 / 68 / 69 (0:16) | 54 / 68 / 68 (0:11) | 42 / 54 / 57 (0:12) | 48 / 62 / 62 (0:11) | 26 / 26 |

Deep recall, starter pages, K = 5, before → after (first / top 4 / top 5; recall never returns the 4 synthesis
targets):

| | spike EN | spike FI | keyword EN | keyword FI |
|---|---|---|---|---|
| level 0 | 35/54/56 → 51/64/64 | 43/55/57 → 53/65/66 | 26/26/26 → 26/26/26 | 19/23/24 → 19/23/24 |
| level 1 | 7/19/22 → 5/22/27 | 8/25/26 → 7/29/29 | 2/11/13 → 5/11/12 | 5/15/18 → 5/11/14 |

- **Level 0.** The changes are significant: in English, first place 0:16 (p < 0.001), top 4 0:10 (p 0.002); in
  Finnish, first place 0:10 (p 0.002).
- **Level 1.** No change is significant. The largest is Finnish keyword top 4, 4:0, p 0.125. Level 1 seeds from
  the search's order by rank (`deeprecall.SearchWeight`), and link expansion dominates it either way: before the
  change, Elias's page was its first answer for 62 of 194 questions.
  kodama#264 fixed that ([`research/recall-expansion/`](../recall-expansion/README.md)).

## Limits

- **λ and the floor were chosen on these questions.** Four λ values were tried, so the chosen cell is optimistic.
  The keyword set is 26 questions written for this test. Re-check λ on real listener questions (the booth questions
  on `slush-aina`) before trusting the third digit.
- **Single-question queries.** Level 0's query is the last three utterances joined, which is longer and has more
  stop words. That makes the OR leg noisier still, but it was not measured.
- **Finnish pages were not tested.** Every page is English, so the Finnish numbers measure cross-language search,
  not Finnish tokenisation of Finnish text.
- **The scale is bge-m3's.** λ is in bge-m3 cosine units; changing the embedder means re-checking it.
- **Not run:** `recall-bench` levels 1–2, and the grounding evals, which need `--allow-sensitive-data`.
