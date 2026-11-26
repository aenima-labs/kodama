# Reading of the qwen3:8b baseline (thinking on), all 37 pages

## Wrong
1. `events/loss-of-major-customer-1993.md` and four other pages put the customer's failure in 1993; it was spring 1992. The January 1993 letter says "last year".
2. `entities/martta-kaarnisto.md`, `entities/eero-kaarnisto.md`: both given the surname Kaarnisto. Martta is Aina's mother; Eero is Kaisa's son and no surname is on record.
3. `voids/name-origin-kaarnisto.md`: ties the family name to the tree spirit and calls it unconfirmed. Kodama is the spirit; Kaarnisto is bark; Aina said so.
4. `entities/eero-kaarnisto.md`: "studies computer science". She said "something with computers".
5. `voids/childhood-room.md`: "she does not walk through her childhood room today".

## Invented or leaked from the instructions
- The cue "kitchen radio" is copied from the example in SCHEMA.md onto links all over the memorome (count above), including the mill and its founding.
- `themes/quality-improvement.md`: "compete in premium markets". `voice/persona-spec.md` was created although the schema says it is engine-owned.
- Third-person generalities in themes and synthesis ("leadership", "long-term vision").

## Lost
- Eight pages have no body at all: Elias, Kaisa, Mikko, the cottage, the succession and three voids.
- Nearly all of sittings 2, 4 and 5 (16 of 87 reference facts kept overall).
- Sitting 2 failed (one reply ran past the 10-minute call limit at about 21,000 tokens). The 2009 staff letter failed (20-minute pass limit, 13 calls, 24 tool errors).

## Broken form
- Several pages keep their frontmatter inside a ```yaml fence in the body, so they have no status, importance, date or sources.
- Only the two engine-owned voice pages pass the frontmatter check.

## Good
- It did create voids (5), unlike gemma4, though most are empty or miscast; the declined topics are still not filed as declined.
- `entities/weavers-kaarnisto-kutomo-oy.md` keeps 29, 41, 11 correctly.
