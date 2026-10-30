# Kodama — Logotype

> **Status:** Shipped
> **Owner:** Anton Chernov
> **Last updated:** 2026-10-05
> **Version:** 0.8

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
| 0.8     | 2026-10-05 | Anton  | Listener icon tree is gold leaf (`#C9A24E`, `KodamaColors.gold`), not ochre (`#8A6F3F`). Ochre read brown on forest-deep (3.3:1); gold is 6.6:1 and matches the in-app tree. |
| 0.7     | 2026-09-22 | Anton  | Icon grounds are flat. `brand.marks` bumps both apps' build numbers so the installed icon refreshes. |
| 0.6     | 2026-09-22 | Anton  | Donor icon drops the disc. Parchment tree on a full ochre-gold ground; listener stays gold on forest-deep. |
| 0.5     | 2026-09-21 | Anton  | Donor disc is icon-only, stained into washi, fitted to the canopy. Lock/session are tree + stars. Rail Presence icon is the bonsai. |
| 0.4     | 2026-09-21 | Anton  | Tree is the mark. Donor: parchment on ochre disc. Listener: gold tree. Washi baked into icons. Lock-screen beat; stardust is the living layer. Leaf-fall playground withdrawn. |
| 0.3     | 2026-09-18 | Anton  | Animation: still tree + `PresenceDrive` particles, not animated SVG. Stardust-sphere and canopy-leaf variants in a "Mark motion" playground. |
| 0.2     | 2026-09-18 | Anton  | Discarded parametric (a) and hand-SVG (b). Working mark is the gold illustration, traced like (c). |
| 0.1     | 2026-09-18 | Anton  | Brief for replacing the K/Æ lockup with an ensō-and-bonsai mark. Three silhouette candidates, comparison sheet, decision criteria. |

---

## 1. Outcome

The mark is the traced bonsai. Cinzel K / Æ / D are gone from icons, favicons, and the lock screen.

- **Donor icon** — parchment tree on a flat ochre-gold ground. No disc, no grain.
- **Listener icon** — gold-leaf (`#C9A24E`) tree and pot on a flat forest-deep ground.
- **Lock / session** — parchment tree, no disc (it swallowed the stars). Listener gold is a second raster (`tree_mark_gold.png`).
- **Admin** — unchanged. The platform desk is not the Kodama companion mark.

`uv run inv brand-tree.explore` traces the illustration, closes pot holes, and writes both tree PNGs. `uv run inv brand.marks` composites flat icon grounds, Icon Composer layers (`washi` / `tree`), and donor web favicons, then bumps each app's `version: x.y.z+N` (and the generated iOS/Android version files) so the installed icon refreshes.

## 2. Why the pot looked two-toned

The mark was parchment ink with a `ShaderMask` (`BlendMode.modulate`) tiling a gray paper-grain (`InkMark`). On thin branches the grain was almost invisible; on the **large solid pot** it read as dirty patches. The trace also left holes in the pot (the illustration’s gold wash had paper tooth; a 3px close did not fill them), so forest-deep washi showed through as a second colour.

Fix: a heavier morphological close on the pot band only (`y >= POT_Y`), and **no grain on the tree**. Icon grounds are flat palette fills.

## 3. Lock-screen beat

The object you unlock is the object you sit with.

1. **Rest** — parchment tree, no disc. Idle brush ensō still orbits as the hold invitation.
2. **Hold** — existing ensō fill. The tree does not shrink away.
3. **Complete** — ensō dries. Tree stays. `KODAMA` in Cinzel fades in **under** the mark box, holds ~900ms (`KMotion.wordmark`), fades out. Stardust ramps around the canopy (`StardustSpherePainter` + `PresenceClock` at `SessionMood.waking` → `idle`).
4. **Then** `onUnlock` (connect).

Default session visual: `PresenceStyle.bonsaiStardust` (static tree + stardust). Other styles remain in the Presence visual gallery.

## 4. Motion

Flutter has no SMIL/CSS SVG runtime, and this codebase has no `flutter_svg`, Rive or Lottie — every living visual is a `CustomPainter` fed by `PresenceClock`. The tree is a still asset; particles around it read `PresenceDrive`:

| Drive axis | Stardust reading |
|---|---|
| `flow` (−1..+1) | wind direction: down / held / up |
| `energy` | wind strength (via the integrated `flowPhase`) |
| `turbulence` | gustiness — per-mote wobble and the wind's lean |
| `mutation` | swirl in place when nothing travels (thinking orbits, does not blow away) |
| `warmth`, `errorTint` | colour along the ink ramp: moss → ochre → parchment; terra on error |
| `voice` | shine — halo radius and brightness |
| `presence` | mote count and overall opacity |

Stardust lives in an invisible sphere centred on the canopy (`MarkGeometry`): 4-spike sparks with a soft bloom and a slight ice-blue mix, not pollen beads. Canopy leaf-fall on the mark was withdrawn. Session-wide `PresenceStyle.leafFall` is unchanged.

## 5. How the silhouette is made

The working mark is a gold *moyogi* illustration (`assets/brand/tree/reference/illustration.png`) — S-curve trunk, individual leaves, shallow oval pot — traced with `potrace` into layered SVG (`tree` / `pot` / `ring`). The ring is unused in the shipped lockup; it remains in the SVG for the comparison sheet.

## 6. What makes it read as *bonsai*

1. **Shallow, wide pot.** The single strongest cue. Survives 60 px.
2. **S-curve trunk with visible taper**, apex roughly above the base.
3. **Individual leaves**, not a round crown or welded cloud-pads.
4. **Asymmetry.** One long, low branch; the overall outline an off-centre triangle.
5. **Silhouette only** in the SVG. Icon grounds are flat fills, not grain on the tree.

## 7. References

- Illustration (working mark): `assets/brand/tree/reference/illustration.png`.
- Photo (inspiration): `assets/brand/tree/reference/bonsai.jpg`.
- *Moyogi* rules: [Bonsai Today — Moyogi](https://bonsaitoday.com/articles/basics/styles/moyogi-informal-upright-style/).
- Yōtei title treatment informed the early O-as-symbol sketches. The donor icon is a full ochre-gold ground, not a letter and not a disc.
