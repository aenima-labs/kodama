# Writing brief: long pages and questions (kodama#258)

> The brief the six writers worked from, kept as the set's provenance. Their part files (`parts/q-A.json` to
> `q-F.json`) were merged into `../questions-long.json`, with ids `r001` to `r486`.

You are writing part of a synthetic memorome for a retrieval benchmark. The pages are the compiled
memory of one invented donor, Ros Achterberg. Read `SCHEMA.md` in this folder first: its facts are
fixed, and every page must agree with them. Everything else about your pages you invent.

## Pages

Write each page you are assigned to `compiled/<path>` in this folder. Each page:

- **Body 3,600 to 7,500 characters** after the front matter (vary the lengths across your pages:
  some near 4,000, some near 7,000). Count with `wc -c` or the checker.
- Starts with `# <Title>`, one or two short intro paragraphs, then **4 to 7 `## ` sections**. An
  occasional `### ` subsection, bullet list or numbered list is fine. Quote Ros in `>` blockquotes
  now and then, in her own voice (plain, dry, a little Dutch in her English).
- Written as the memorizer writes: third person, past and present tense, about Ros ("Ros remembers
  ...", "She says ..."), never as Ros speaking for herself outside quotes. Relative links to other
  pages in the corpus are welcome, e.g. `[Ted](../entities/ted-kowalczyk.md)`.
- **Dense with specific, concrete detail spread over the whole page**: names, places, years, objects,
  amounts, colours, habits, things she said. The beginning, middle and end of every page must each
  hold several facts nobody else's page has. Do not put the interesting part only at the top.
- Stay inside your page's scope. Other subjects may be mentioned in passing, but do not invent new
  detail about a subject another page owns (the page list below says who owns what).
- Front matter, as in `data/memorome-starter/donor-aina/compiled/` (look at one page there):

```yaml
---
title: <Title, same as the H1>
tags: [<3 to 5 tags>]
status: unverified
importance: medium            # or high / low
importance_context: <one line>
asserted: 2026-11-<day>T00:00:00Z
updated: 2026-11-<day>T00:00:00Z
sources:
    - raw/transcripts/session-ros-<n>.md
revisions: []
---
```

## Questions

For each of your pages write **9 questions**, into your part file `parts/q-<letter>.json`:

```json
[
  {"target": "entities/ted-kowalczyk.md", "en": "What brand of tuning hammer did her husband swear by?", "answer": "an old Hale hammer with a rosewood handle", "position": "start"}
]
```

- `target` is the page path under `compiled/`. `answer` is a **verbatim substring of that page's
  body**, 15 to 80 characters, that holds the answer, and occurs **once** in the page and **in no
  other page**.
- **Placement: per page, 3 answers in the first third of the body, 3 in the middle third, 3 in the
  last third**, by character offset. Plan the page so it has the facts to make this possible.
- The questions are what a grandchild, a child or an old friend would ask Kodama about Ros: short (5
  to 16 words), conversational, specific. Refer to people as Ros would be referred to by family:
  "Ros", "she", "her husband", "her brother", "Grandma", by name sometimes. Mix question forms (what,
  where, why, how, who, when, which).
- **Paraphrase.** Do not reuse the answer sentence's wording; at most one or two of its content
  words. Do not name the page title. A question must not be answerable from the title alone.
- **One page only.** Ask about details only your page holds, never about the facts in `SCHEMA.md`
  (birth years, dates of the big events), which many pages repeat. If another page might answer it
  too, choose another detail.
- No yes/no questions, no questions about the page itself ("what does this page say").

## Check

Run the checker on your part file until your own pages show `start 3 middle 3 end 3` and there are
no errors on your pages or questions (lines about other writers' pages that are still being
written can be ignored):

```bash
python3 research/page-chunking/donor-ros/check.py --fix research/page-chunking/donor-ros/parts/q-<letter>.json
```

`--fix` rewrites each `position` from the text and adds `offset`; move facts or choose other answers
until the counts balance. If an answer is reported in another page, choose a longer, more specific
quote. Do not edit anyone else's pages or files. Do not commit.

## Page list (54 pages, six writers)

A (family of origin): `entities/father-cornelis.md`, `entities/mother-geertje.md`,
`entities/marieke.md`, `entities/joost.md`, `entities/vlissingen-house.md` (the childhood house on
the Nieuwendijk), `events/flood-1953.md`, `events/joost-quarrel-and-reconciliation.md` (1990–2008),
`events/return-to-vlissingen-2015.md`, `themes/language-and-belonging.md`.

B (Hull and Ted): `events/leaving-for-hull-1968.md`, `events/hull-years-1968-1972.md` (the fish-dock
office, night school, lodgings), `entities/gwen-pryce.md`, `events/meeting-ted-1971.md`,
`events/wedding-1974.md`, `entities/ted-kowalczyk.md` (who he was, his trade and habits),
`themes/marriage.md`, `events/ted-illness-and-death-2019.md`, `themes/grief.md`.

C (career): `entities/hydrographic-office.md`, `entities/samuel-oduya.md`,
`events/first-survey-voyage-1978.md`, `events/falklands-chart-rush-1982.md`,
`events/pen-to-computer-1989.md`, `events/newfoundland-secondment-1993.md`,
`events/redundancy-1996.md`, `themes/maps-and-honesty.md`, `themes/work-and-craft.md`.

D (children and Taunton home): `entities/imke.md`, `entities/pieter.md`, `entities/lotte.md`,
`entities/grandchildren.md`, `entities/canal-road-house.md`, `entities/bramble.md` (the dog),
`events/burglary-1988.md`, `events/lotte-wedding-2012.md`, `themes/raising-children.md`.

E (Bristol): `entities/the-long-ruler.md` (the shop), `events/opening-the-shop-1997.md`,
`events/shop-flood-2007.md`, `events/closing-the-shop-2021.md`, `entities/kestrel.md` (the
narrowboat), `events/canal-trip-2003.md`, `entities/allotment-plot-31.md`,
`events/breast-cancer-2011.md`, `themes/aging-and-the-body.md`.

F (themes): `themes/money-and-thrift.md`, `themes/faith-and-doubt.md`, `themes/friendship.md`,
`themes/the-sea.md`, `themes/cooking-and-food.md`, `themes/politics-and-civic-life.md`,
`themes/music-and-the-choir.md`, `themes/reading-and-books.md`, `voice/sayings-and-phrases.md`.
