# Recall level 1: hub pages and link expansion (kodama#264)

On the starter pages, deep recall level 1 put the question's page first far less often than level 0: 5 of the spike's
71 English questions against 51. Its first answer was Elias's page for 71 of 216 questions. This finds why, measures
the ways to fix it, and ships the one that keeps level 0's first place and still brings linked pages in.

```
docker compose -f infra/docker-compose.yml up -d embedder      # bge-m3 Q8_0 on llama.cpp, :8081
cd backend
KODAMA_BENCH_EMBED_URL=http://localhost:8081 KODAMA_BENCH_CACHE=/tmp/vec-cache.json \
  go test -tags 'chunkbench sqlite_fts5' ./internal/memoromebench -run FusionBench -v   # the "recall level" lines
git apply ../research/recall-expansion/grid.patch   # the rule grid below; revert it afterwards
```

The bench is `TestFusionBench` (`backend/internal/memoromebench/fusionbench_test.go`, see
[`research/hybrid-fusion/`](../hybrid-fusion/README.md)). It stores the 28 starter pages of `donor-aina` with their
front matter, so links, cues and validity are real. Level 0 loads 5 pages, and level 1 loads 12, level 2's reading
pool; first and top 5 are the same for both. `grid.patch` adds a temporary switch (`search.Exp`) and runs every
rule below in one pass.

## Questions

- **spike:** the embedding spike's 71 questions, English and Finnish, one target page each
  ([`research/page-chunking/`](../page-chunking/README.md)). The search finds most targets directly.
- **keyword:** 26 questions on names, dates and rare words ([`research/hybrid-fusion/`](../hybrid-fusion/README.md)).
- **link:** 22 English questions written for this test ([`questions-link.json`](questions-link.json)). Each asks about
  one page (the target) and needs a page linked to it that the question does not name (the companion). An example is
  "How did she meet her husband?", whose companion is Elias's page. This set measures what expansion is for. The
  spike and keyword sets can only show what it breaks.

## Why

Level 1 seeds from the search's order by rank, adds a cue-match leg, and expands the best 8 seeds one link. Two things
together made hubs win:

1. **Flat seeds.** The search's n-th hit scored 2/(n + 60), so its first twenty hits lay between 0.033 and 0.025. A
   link bonus worth half a seed was more than the gap between first and twentieth.
2. **Summed expansion.** A neighbour added 0.5 × seed × link weight from every seed that linked it. In the starter
   memorome, seven pages share a link with Elias's page and seven with Kaisa's, and most of those links take the
   page's high importance. With
   two or three seeds linking it, a hub scored more than the best seed.

The cue leg and the time filter are not the cause. With expansion off, level 1 matches level 0 within one question
on every set.

## Rules measured

Target first / in the top 5, and the link set's companion in the top 4 / 5. "k" is the rank fusion constant of the
search and cue legs, "w" the expansion weight. "max" means a neighbour takes the best seed's offer, and "sum" adds
them all.

| Rule | spike EN first / top 5 | spike FI first / top 5 | keyword EN / FI first | link first | link companion top 4 / 5 |
|---|---|---|---|---|---|
| level 0 | 51 / 64 | 53 / 66 | 26 / 19 | 16 | 16 / 18 |
| level 1 before: sum, k 60, w 0.5 | 5 / 27 | 7 / 29 | 5 / 5 | 6 | 14 / 14 |
| no cue, no expansion | 51 / 65 | 53 / 66 | 25 / 18 | 16 | 16 / 18 |
| cue, no expansion | 51 / 65 | 53 / 66 | 25 / 18 | 16 | 16 / 18 |
| max, k 60, w 0.5 | 33 / 41 | 32 / 42 | 16 / 11 | 14 | 17 / 18 |
| max, k 60, new pages only | 51 / 65 | 53 / 66 | 25 / 18 | 16 | 16 / 18 |
| expansion as a rank leg, w 0.25 | 40 / 58 | 42 / 58 | 19 / 13 | 15 | 16 / 20 |
| sum, k 1, w 0.25 | 35 / 56 | 34 / 64 | 23 / 16 | 14 | 18 / 20 |
| **max, k 1, w 0.25 (shipped)** | **52 / 63** | **53 / 65** | **25 / 18** | **16** | **18 / 21** |
| max, k 1, w 0.5 | 52 / 58 | 52 / 65 | 25 / 18 | 16 | 21 / 21 |
| max, k 5, w 0.25 | 49 / 64 | 49 / 67 | 25 / 17 | 17 | 17 / 20 |
| max, k 10, w 0.25 | 40 / 63 | 43 / 67 | 19 / 14 | 15 | 17 / 20 |
| below its seed, k 1, w 0.5 | 52 / 57 | 52 / 64 | 25 / 18 | 16 | 20 / 21 |
| below its seed, k 60, w 0.5 | 51 / 54 | 52 / 60 | 25 / 18 | 16 | 19 / 21 |
| search score seeds, max, w 0.1 | 49 / 63 | 51 / 66 | 24 / 19 | 17 | 18 / 19 |
| search score seeds, sum, w 0.1 | 24 / 52 | 22 / 56 | 16 / 15 | 11 | 16 / 17 |

The full grid had 45 rules. Two more variants are not in the table:

- "below its seed" caps a page at the best seed that linked it.
- "search score seeds" seeds from the search's own fused score (cosine + keyword, kodama#259) instead of its rank.

Results:

- **Max is needed at every k.** Sum loses first place even with steep seeds (k 1: 35 against 52).
- **Max alone is not enough at k 60.** The seeds are so close that one link bonus still reorders the top (33 first).
  Expansion that only adds pages the search did not find, at k 60, never reaches the top 12. It is the same as
  turning expansion off.
- **Steep seeds keep the search's order.** At k 1 the search's first hit scores 1, its second 2/3 and its fifth 1/3.
  A high-importance neighbour of the first hit gains 0.25, the score of the seventh hit.
- **w 0.5 brings more companions (21 in the top 4) but pushes targets out of the top 5:** spike English 58 against
  64, 7:1, p 0.070. "Below its seed" costs the same way. w 0.25 keeps the top 5.

## Shipped

`search.FusionK` = 1, `search.ExpandWeight` = 0.25, and a neighbour takes the best seed's offer
(`memorome/search/expand.go`). Exact McNemar against level 0, as "level 0 only : level 1 only":

| Set | Level 0 first / top 4 / top 5 | Level 1 before | Level 1 after | First vs level 0 | Top 5 vs level 0 |
|---|---|---|---|---|---|
| spike EN | 51/64/64 | 5/22/27 | 52/60/63 | 0:1, p 1.000 | 2:1, p 1.000 |
| spike FI | 53/65/66 | 7/29/29 | 53/65/65 | 0:0 | 1:0, p 1.000 |
| keyword EN | 26/26/26 | 5/11/12 | 25/25/25 | 1:0, p 1.000 | 1:0, p 1.000 |
| keyword FI | 19/23/24 | 5/11/14 | 18/23/24 | 1:0, p 1.000 | 1:1, p 1.000 |
| link EN | 16/22/22 | 6/14/16 | 16/22/22 | 0:0 | 0:0 |
| link EN, companion | 3/16/18 | 4/14/14 | 3/18/21 | | 0:3, p 0.250 |

- **First answers.** Level 1's most frequent first answers over the 216 questions are now level 0's:
  declining the offer 20, approval 17, choosing Kodama 14. Before, they were Elias 71, choosing Kodama 31 and Kaisa 27.
- **Link questions.** Target and companion are both in the top 5 for 21 of 22 questions, against 18 for level 0 and
  10 before the fix.
- **The keyword question level 1 loses** in English, it also loses with expansion off. That loss comes from level 1's
  time filter, not from expansion.

## Limits

- **The rule was chosen on these questions.** The grid had 45 rules, so the shipped row is optimistic. The spike's
  Finnish questions translate its English ones, so they are not an independent sample.
- **The link set is small and written from the links.** Its 22 questions are English only, and each companion is a
  page the target links to. The set shows that expansion still reaches linked pages, but not how often a reply needs
  them. No companion gain is significant (0:3, p 0.250).
- **One memorome of 28 pages.** A real presence has more pages and links per hub. Max caps what any hub gains from
  one link, so more links cannot add up again, but k and w were not checked on a larger memorome.
- **Not run:**
  - `recall-bench`: it needs a database with a presence and labelled queries, and the presences that have both hold a
    real donor's pages.
  - Level 2's model reader.
  - The grounding evals: they need `--allow-sensitive-data`.
