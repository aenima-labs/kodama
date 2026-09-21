"""Bonsai logotype (docs/15-logotype.md).

The working mark is the gold illustration at
`assets/brand/tree/reference/illustration.png`, traced into layered SVG
(tree + pot + ensō ring). `brand.marks` composites the shipped icons from
that SVG.

uv run inv brand-tree.explore        # trace, write mark.svg + tree PNGs
uv run inv brand.marks               # donor/listener icons, favicons, composer
"""

import math
import re
import subprocess
from pathlib import Path

from invoke import task
from PIL import Image, ImageFilter

from tasks._utils import check_prerequisites, header, info, success
from tasks.brand import (
    FOREST_DEEP,
    OCHRE,
    PARCHMENT,
    ROOT,
    _font_for_height,
    _render_glyph,
)

TREE_DIR = ROOT / "assets" / "brand" / "tree"
ILLUSTRATION = TREE_DIR / "reference" / "illustration.png"
HOUSE_PHOTO = TREE_DIR / "reference" / "bonsai.jpg"
OUT_DIR = Path("/tmp/kodama_logo")
MARK_SVG = TREE_DIR / "mark.svg"
# Still tree + pot (no ring). Parchment is the in-app / donor silhouette;
# gold is the listener mark. The disc is drawn in Flutter / brand.marks.
TREE_PNG = ROOT / "packages" / "kodama_core" / "assets" / "brand" / "tree_mark.png"
TREE_PNG_GOLD = ROOT / "packages" / "kodama_core" / "assets" / "brand" / "tree_mark_gold.png"

CANVAS = 1024
CENTER = CANVAS / 2

INK = "#F4EDE0"  # PARCHMENT
RING = "#8A6F3F"  # OCHRE
MONO = "#FFFFFF"

# Gold-on-white illustration: anything darker than this is ink.
INK_THRESHOLD = 240
# Horizontal split in source pixels — the gap between nebari and pot rim.
POT_Y = 988
POTRACE_ARGS = ["--turdsize", "20", "--alphamax", "1.0", "--opttolerance", "0.2"]

# Calligraphic ensō. Peak stroke is the sides, so it can stand in for Cinzel's O.
RING_R = 400
RING_W = 56
RING_GAP = 28
RING_GAP_CENTER = -55  # upper right

# Fit the traced tree so the pot sits inside the ring and foliage may break it.
FIT_HEIGHT = 780


def _hex(rgba: tuple[int, int, int, int]) -> str:
    return "#{:02X}{:02X}{:02X}".format(*rgba[:3])


assert _hex(PARCHMENT) == INK and _hex(OCHRE) == RING


# ---- geometry ----------------------------------------------------------------


def _ring(
    cx: float,
    cy: float,
    r: float,
    width: float,
    gap_deg: float,
    gap_center_deg: float,
    steps: int = 180,
) -> list[tuple[float, float]]:
    """Open ensō: heavy at the sides, light at top and bottom, tapering into
    both ends. Angles are screen-space degrees, 0 at 3 o'clock, clockwise."""
    start = gap_center_deg + gap_deg / 2
    sweep = 360 - gap_deg
    outer, inner = [], []
    for i in range(steps + 1):
        t = i / steps
        a = math.radians(start + sweep * t)
        end_taper = min(1.0, t / 0.05, (1 - t) / 0.08)
        stress = 0.45 + 0.55 * abs(math.cos(a)) ** 1.3
        w = width * stress * end_taper**0.6
        outer.append((cx + (r + w / 2) * math.cos(a), cy + (r + w / 2) * math.sin(a)))
        inner.append((cx + (r - w / 2) * math.cos(a), cy + (r - w / 2) * math.sin(a)))
    return outer + inner[::-1]


def _poly_d(pts: list[tuple[float, float]]) -> str:
    return "M" + " L".join(f"{x:.1f} {y:.1f}" for x, y in pts) + " Z"


def _svg(groups: dict[str, str], fills: dict[str, str] | None = None) -> str:
    fills = fills or {}
    body = "\n".join(
        f'  <g id="{gid}" fill="{fills.get(gid, INK)}">\n{paths}\n  </g>'
        for gid, paths in groups.items()
    )
    return (
        f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {CANVAS} {CANVAS}">\n'
        f"{body}\n</svg>\n"
    )


# ---- illustration trace ------------------------------------------------------


def illustration_mask() -> Image.Image:
    """Black tree on white — potrace's input convention. A 3px close fills
    the paper-grain holes in the gold wash without welding the leaves."""
    lum = Image.open(ILLUSTRATION).convert("L")
    mask = lum.point(lambda v: 0 if v < INK_THRESHOLD else 255)
    return mask.filter(ImageFilter.MinFilter(3)).filter(ImageFilter.MaxFilter(3))


def _layer_mask(full: Image.Image, keep_below: bool) -> Image.Image:
    """Keep either the pot (y >= POT_Y) or the tree (y < POT_Y).

    The pot gets a heavier morphological close so the illustration's paper
    tooth does not leave holes that show the washi through as a second colour.
    """
    layer = Image.new("L", full.size, 255)
    if keep_below:
        crop = full.crop((0, POT_Y, full.width, full.height))
        # Ink is 0: MinFilter dilates ink, MaxFilter erodes it — a close.
        crop = crop.filter(ImageFilter.MinFilter(11)).filter(
            ImageFilter.MaxFilter(11)
        )
        layer.paste(crop, (0, POT_Y))
    else:
        crop = full.crop((0, 0, full.width, POT_Y))
        layer.paste(crop, (0, 0))
    return layer


def _potrace_paths(mask: Image.Image, name: str) -> tuple[str, str]:
    pbm = OUT_DIR / f"{name}.pbm"
    svg = OUT_DIR / f"{name}.potrace.svg"
    mask.convert("1").save(pbm)
    subprocess.run(["potrace", str(pbm), "-s", "-o", str(svg), *POTRACE_ARGS], check=True)
    text = svg.read_text()
    transform = re.search(r'<g transform="([^"]+)"', text).group(1)
    paths = re.findall(r'<path d="([^"]+)"/>', text)
    return transform, "\n".join(f'    <path d="{d}"/>' for d in paths)


def build_mark() -> str:
    """Trace the illustration into `tree` and `pot` groups and sit them in
    the ensō. Foliage is allowed to break the ring; the pot stays inside."""
    OUT_DIR.mkdir(parents=True, exist_ok=True)
    full = illustration_mask()
    ink = full.point(lambda v: 255 - v)
    bbox = ink.getbbox()
    if bbox is None:
        raise RuntimeError("illustration produced no ink")
    left, top, right, bottom = bbox
    subject_w, subject_h = right - left, bottom - top
    scale = FIT_HEIGHT / subject_h
    ox = CENTER - (left + subject_w / 2) * scale
    # Vertically: drop the pot a little below centre so the canopy fills the O.
    oy = CENTER + 36 - (top + subject_h / 2) * scale

    tree_tf, tree_paths = _potrace_paths(_layer_mask(full, keep_below=False), "trace_tree")
    pot_tf, pot_paths = _potrace_paths(_layer_mask(full, keep_below=True), "trace_pot")
    assert tree_tf == pot_tf
    outer = f"translate({ox:.2f},{oy:.2f}) scale({scale:.5f})"
    groups = {
        "ring": f'    <path d="{_poly_d(_ring(CENTER, CENTER, RING_R, RING_W, RING_GAP, RING_GAP_CENTER))}"/>',
        "tree": f'    <g transform="{outer}"><g transform="{tree_tf}">\n{tree_paths}\n    </g></g>',
        "pot": f'    <g transform="{outer}"><g transform="{pot_tf}">\n{pot_paths}\n    </g></g>',
    }
    return _svg(groups, fills={"ring": RING})


# ---- rendering ---------------------------------------------------------------


def _without_group(svg: str, gid: str) -> str:
    return re.sub(rf'  <g id="{gid}".*?\n  </g>\n', "", svg, flags=re.DOTALL)


def _mono(svg: str) -> str:
    return svg.replace(INK, MONO).replace(RING, MONO)


def _swap_accent(svg: str) -> str:
    """Ring in parchment, tree and pot in ochre — the illustration's own gold."""
    return svg.replace(INK, "\0").replace(RING, INK).replace("\0", RING)


def _rasterize(svg: str, size: int, name: str) -> Image.Image:
    src = OUT_DIR / f"{name}.svg"
    out = OUT_DIR / f"{name}.png"
    src.write_text(svg)
    subprocess.run(
        ["rsvg-convert", "-w", str(size), "-h", str(size), str(src), "-o", str(out)],
        check=True,
    )
    return Image.open(out).convert("RGBA")


def _on_forest(img: Image.Image) -> Image.Image:
    bg = Image.new("RGBA", img.size, FOREST_DEEP)
    bg.alpha_composite(img)
    return bg


def _wordmark(mark: Image.Image, cap: int = 150, tracking: float = 0.10) -> Image.Image:
    """KODAMA in Cinzel with the O swapped for `mark`."""
    font = _font_for_height(cap, weight=600, sample_text="K")
    o_bbox = font.getbbox("O")
    o_h = o_bbox[3] - o_bbox[1]
    ring_extent = (RING_R + RING_W / 2) * 2 / CANVAS
    mark_px = round(o_h * 1.04 / ring_extent)
    mark_img = mark.resize((mark_px, mark_px), Image.LANCZOS)

    letters = list("KODAMA")
    track = cap * tracking
    boxes = [font.getbbox(ch) for ch in letters]
    widths = [(b[2] - b[0]) * (1.02 if ch == "O" else 1.0) for ch, b in zip(letters, boxes)]
    total = sum(widths) + track * (len(letters) - 1)
    canvas = Image.new("RGBA", (round(total) + cap, cap * 3), (0, 0, 0, 0))
    origin_y = cap
    x = cap / 2
    for ch, b, w in zip(letters, boxes, widths):
        if ch == "O":
            cx = x + w / 2
            cy = origin_y + (b[1] + b[3]) / 2
            canvas.alpha_composite(
                mark_img, (round(cx - mark_px / 2), round(cy - mark_px / 2))
            )
        else:
            glyph = _render_glyph(font, ch, PARCHMENT)
            canvas.alpha_composite(glyph, (round(x), round(origin_y + b[1])))
        x += w + track
    return canvas.crop(canvas.getbbox())


def _label(img: Image.Image, text: str) -> Image.Image:
    font = _font_for_height(18, weight=500, sample_text="A")
    out = Image.new("RGBA", (img.width, img.height + 32), (0x20, 0x20, 0x20, 0xFF))
    out.alpha_composite(img, (0, 0))
    glyph = _render_glyph(font, text, (0xAA, 0xAA, 0xAA, 0xFF))
    out.alpha_composite(glyph, (4, img.height + 8))
    return out


def render_mark_row(svg: str) -> Image.Image:
    tree_only = _rasterize(_without_group(svg, "ring"), 1024, "mark_tree")
    mark = _rasterize(svg, 1024, "mark_full")
    mono = _rasterize(_mono(svg), 1024, "mark_mono")
    swapped = _rasterize(_swap_accent(svg), 1024, "mark_swapped")

    cells: list[Image.Image] = []
    cells.append(_label(_on_forest(tree_only).resize((320, 320), Image.LANCZOS), "tree, no ring"))
    cells.append(_label(_on_forest(mark).resize((320, 320), Image.LANCZOS), "mark"))
    cells.append(_label(_on_forest(swapped).resize((320, 320), Image.LANCZOS), "ochre tree, parchment ring"))
    for s in (180, 120, 60):
        cell = Image.new("RGBA", (200, 320), FOREST_DEEP)
        thumb = _on_forest(mark).resize((s, s), Image.LANCZOS)
        cell.alpha_composite(thumb, ((200 - s) // 2, (320 - s) // 2))
        cells.append(_label(cell, f"{s} px"))
    mono_cell = Image.new("RGBA", (200, 320), (0x14, 0x14, 0x14, 0xFF))
    mono_cell.alpha_composite(mono.resize((180, 180), Image.LANCZOS), (10, 70))
    cells.append(_label(mono_cell, "mono (tinted)"))

    for img, caption in (
        (mark, "KODAMA, parchment tree"),
        (swapped, "KODAMA, ochre tree"),
    ):
        word = _wordmark(img)
        word_cell = Image.new("RGBA", (word.width + 80, 320), FOREST_DEEP)
        word_cell.alpha_composite(word, (40, (320 - word.height) // 2))
        cells.append(_label(word_cell, caption))

    gap = 12
    width = sum(c.width for c in cells) + gap * (len(cells) + 1)
    height = max(c.height for c in cells) + gap * 2 + 30
    row = Image.new("RGBA", (width, height), (0x20, 0x20, 0x20, 0xFF))
    title = _render_glyph(
        _font_for_height(22, weight=600, sample_text="A"),
        "ILLUSTRATION",
        (0xEE, 0xEE, 0xEE, 0xFF),
    )
    row.alpha_composite(title, (gap, 6))
    x = gap
    for c in cells:
        row.alpha_composite(c, (x, gap + 30))
        x += c.width + gap
    return row


def render_reference_row() -> Image.Image:
    ill = Image.open(ILLUSTRATION).convert("RGBA")
    mask = illustration_mask().convert("RGBA")
    h = 320
    cells = []
    for img, caption in ((ill, "illustration"), (mask, "threshold + close")):
        thumb = img.resize((round(img.width * h / img.height), h), Image.LANCZOS)
        cells.append(_label(thumb, caption))
    if HOUSE_PHOTO.exists():
        photo = Image.open(HOUSE_PHOTO).convert("RGBA")
        cells.append(
            _label(
                photo.resize((round(photo.width * h / photo.height), h), Image.LANCZOS),
                "house bonsai (inspiration)",
            )
        )
    gap = 12
    width = sum(c.width for c in cells) + gap * (len(cells) + 1)
    height = max(c.height for c in cells) + gap * 2 + 30
    row = Image.new("RGBA", (width, height), (0x20, 0x20, 0x20, 0xFF))
    title = _render_glyph(
        _font_for_height(22, weight=600, sample_text="A"),
        "REFERENCE",
        (0xEE, 0xEE, 0xEE, 0xFF),
    )
    row.alpha_composite(title, (gap, 6))
    x = gap
    for c in cells:
        row.alpha_composite(c, (x, gap + 30))
        x += c.width + gap
    return row


def _stack(rows: list[Image.Image]) -> Image.Image:
    width = max(r.width for r in rows)
    height = sum(r.height for r in rows)
    sheet = Image.new("RGBA", (width, height), (0x20, 0x20, 0x20, 0xFF))
    y = 0
    for r in rows:
        sheet.alpha_composite(r, (0, y))
        y += r.height
    return sheet


# ---- tasks -------------------------------------------------------------------


@task
def explore(c, out=str(OUT_DIR / "sheet.png")):
    """Trace the gold illustration into assets/brand/tree/mark.svg and render
    the comparison sheet (tree, mark, launcher sizes, mono, KODAMA wordmark)
    to /tmp/kodama_logo/sheet.png."""
    check_prerequisites(["rsvg-convert", "potrace"])
    header(c, "Tracing the bonsai illustration...")
    OUT_DIR.mkdir(parents=True, exist_ok=True)
    TREE_DIR.mkdir(parents=True, exist_ok=True)

    svg = build_mark()
    MARK_SVG.write_text(svg)
    info(c, f"  Wrote {MARK_SVG}")

    TREE_PNG.parent.mkdir(parents=True, exist_ok=True)
    tree_svg = _without_group(svg, "ring")
    tree_png = _rasterize(tree_svg, 1024, "tree_mark")
    tree_png.save(TREE_PNG, optimize=True)
    info(c, f"  Wrote {TREE_PNG}")
    gold_png = _rasterize(_swap_accent(tree_svg), 1024, "tree_mark_gold")
    gold_png.save(TREE_PNG_GOLD, optimize=True)
    info(c, f"  Wrote {TREE_PNG_GOLD}")

    sheet = _stack([render_reference_row(), render_mark_row(svg)])
    sheet.convert("RGB").save(out)
    success(c, f"Sheet written to {out}")
