"""Kodama brand mark / app icon generator (apps/donor/, apps/listener/).

Deterministically renders the K + Æ lockup from the vendored Cinzel variable
font instead of relying on one-off AI image generation. The donor app gets
an additional "DONOR" label (tracked caps, beneath the K) so it is
distinguishable from the listener app on a home screen; the listener app
gets the plain K/Æ mark.

uv run inv brand.marks      # regenerate every icon/mark PNG for both apps
uv run inv brand.preview    # render side-by-side previews at launcher sizes
"""

from pathlib import Path

from invoke import task
from PIL import Image, ImageDraw, ImageFilter, ImageFont

from tasks._utils import header, info, success

ROOT = Path(__file__).parent.parent
FONT_PATH = ROOT / "assets" / "brand" / "fonts" / "Cinzel-Variable.ttf"

DONOR_DIR = ROOT / "apps" / "donor"
LISTENER_DIR = ROOT / "apps" / "listener"

# ---- Kodama palette (2026-05-12 Kodama Design System v2) -------------------
FOREST_DEEP = (0x1F, 0x24, 0x18, 0xFF)
PARCHMENT = (0xF4, 0xED, 0xE0, 0xFF)
OCHRE = (0x8A, 0x6F, 0x3F, 0xFF)

# ---- Layout constants (fractions of the 1024 canvas) ------------------------
CANVAS_SIZE = 1024
K_CAP_FRACTION = 0.39
K_WEIGHT = 400  # Cinzel Regular — the variable font's own minimum weight
# Cinzel's Weight axis is clamped at 400 (Regular is already the thinnest
# named instance the font ships), so a visually thinner K needs an actual
# stroke-erosion pass rather than a smaller weight value. Rendered at
# K_ERODE_SUPERSAMPLE x and eroded by K_ERODE_KERNEL px, then downsampled —
# the erosion amount at final size is roughly K_ERODE_KERNEL / K_ERODE_SUPERSAMPLE.
K_ERODE_SUPERSAMPLE = 4
K_ERODE_KERNEL = 27
AE_TO_K_RATIO = 0.24  # Æ subscript height, relative to the K's cap height
AE_WEIGHT = 500
AE_GAP_FRACTION = 0.03  # gap between the K stem and Æ, relative to K width
DONOR_WEIGHT = 500
DONOR_WIDTH_RATIO = 1.0  # DONOR's tracked width, relative to the K's own width
DONOR_GAP_FRACTION = 0.20  # gap between the K baseline and DONOR, relative to K cap height
DONOR_TRACKING_FRACTION = 0.16  # letter-spacing, relative to DONOR font size

# The K's own bbox is always centered on the canvas, regardless of whether
# Æ/DONOR are present — the rest of the lockup is positioned relative to it.
# If Æ and/or DONOR would then spill past this margin, the whole lockup
# (K included) is rescaled uniformly around the K's own center.
CONTENT_FIT_FRACTION = 0.86

# Android adaptive icons only guarantee the central ~66% of the foreground
# layer survives every launcher mask (circle, squircle, rounded square).
ADAPTIVE_SAFE_SCALE = 0.66


def _weighted_font(size: int, weight: int) -> ImageFont.FreeTypeFont:
    font = ImageFont.truetype(str(FONT_PATH), size=size)
    font.set_variation_by_axes([weight])
    return font


def _font_for_height(
    target_height: float, weight: int, sample_text: str
) -> ImageFont.FreeTypeFont:
    """Return a Cinzel instance whose `sample_text` ink bbox is exactly
    `target_height` px tall, by rendering once at a reference size and
    rescaling (glyph metrics scale linearly with font size)."""
    probe = _weighted_font(1000, weight)
    bbox = probe.getbbox(sample_text)
    actual_height = bbox[3] - bbox[1]
    size = max(1, round(1000 * target_height / actual_height))
    return _weighted_font(size, weight)


def _font_for_tracked_width(
    target_width: float, weight: int, text: str, tracking_fraction: float
) -> tuple[ImageFont.FreeTypeFont, float]:
    """Return a Cinzel instance (and its tracking in px) such that `text`,
    rendered letter-by-letter with `tracking_fraction`-relative
    letter-spacing, has a total width of exactly `target_width` px."""
    probe = _weighted_font(1000, weight)
    bbox = probe.getbbox(text)
    width_1000 = bbox[2] - bbox[0]
    tracking_1000 = 1000 * tracking_fraction
    total_1000 = width_1000 + tracking_1000 * (len(text) - 1)
    size = max(1, round(1000 * target_width / total_1000))
    font = _weighted_font(size, weight)
    return font, font.size * tracking_fraction


def _render_glyph(
    font: ImageFont.FreeTypeFont, text: str, fill: tuple[int, int, int, int]
) -> Image.Image:
    """Render `text` and crop tightly to its ink bounding box, so the
    returned image's (0, 0) is the glyph's own top-left ink corner."""
    bbox = font.getbbox(text)
    pad = 4
    w = (bbox[2] - bbox[0]) + pad * 2
    h = (bbox[3] - bbox[1]) + pad * 2
    img = Image.new("RGBA", (w, h), (0, 0, 0, 0))
    draw = ImageDraw.Draw(img)
    draw.text((pad - bbox[0], pad - bbox[1]), text, font=font, fill=fill)
    ink_bbox = img.getchannel("A").getbbox()
    if ink_bbox is None:
        raise RuntimeError(f"Cinzel produced no ink for {text!r} — glyph missing?")
    return img.crop(ink_bbox)


def _render_tracked(
    font: ImageFont.FreeTypeFont,
    text: str,
    fill: tuple[int, int, int, int],
    tracking: float,
) -> Image.Image:
    """Render `text` letter-by-letter with manual tracking (letter-spacing),
    bottom-aligned (a reasonable baseline approximation for all-caps text
    with no descenders, which is all DONOR needs)."""
    glyphs = [_render_glyph(font, ch, fill) for ch in text]
    total_w = sum(g.width for g in glyphs) + tracking * (len(glyphs) - 1)
    max_h = max(g.height for g in glyphs)
    img = Image.new("RGBA", (round(total_w), max_h), (0, 0, 0, 0))
    x = 0.0
    for g in glyphs:
        img.paste(g, (round(x), max_h - g.height), g)
        x += g.width + tracking
    return img


def _render_eroded_glyph(
    target_height: float,
    weight: int,
    text: str,
    fill: tuple[int, int, int, int],
    erode_kernel: int,
    supersample: int,
) -> Image.Image:
    """Like `_render_glyph`, but renders at `supersample`x and erodes the
    alpha mask by `erode_kernel` px before downsampling — a genuinely
    thinner stroke than any weight the font itself offers."""
    big_font = _font_for_height(target_height * supersample, weight, text)
    big_img = _render_glyph(big_font, text, fill)
    eroded = big_img.filter(ImageFilter.MinFilter(erode_kernel))
    ink_bbox = eroded.getchannel("A").getbbox()
    if ink_bbox is None:
        raise RuntimeError(f"Erosion removed all ink for {text!r} — kernel too large?")
    eroded = eroded.crop(ink_bbox)
    final_size = (
        max(1, round(eroded.width / supersample)),
        max(1, round(eroded.height / supersample)),
    )
    return eroded.resize(final_size, Image.LANCZOS)


def render_mark(
    *,
    size: int = CANVAS_SIZE,
    include_donor: bool,
    transparent: bool,
    scale: float = 1.0,
    _fit_correction: float = 1.0,
) -> Image.Image:
    """Render the K (with a small Æ subscript to its lower-right, and an
    optional DONOR label beneath) on a `size` x `size` canvas. The K's own
    bbox is always centered on the canvas — Æ and DONOR are positioned
    relative to the K, never the other way around. `scale` shrinks the
    whole lockup around the K's center (used for the Android adaptive-icon
    foreground, which must fit inside the launcher mask's ~66% safe zone).
    Internally self-corrects once (rescaling everything, K included) if Æ
    or DONOR would otherwise spill past the canvas margin."""
    k_cap = size * K_CAP_FRACTION * scale * _fit_correction
    ae_cap = k_cap * AE_TO_K_RATIO
    fg = PARCHMENT

    k_img = _render_eroded_glyph(
        k_cap, K_WEIGHT, "K", fg, K_ERODE_KERNEL, K_ERODE_SUPERSAMPLE
    )
    ae_font = _font_for_height(ae_cap, weight=AE_WEIGHT, sample_text="Æ")
    ae_img = _render_glyph(ae_font, "Æ", OCHRE)

    # The K is always centered on the canvas — independent of Æ/DONOR.
    k_x = (size - k_img.width) / 2
    k_y = (size - k_img.height) / 2

    # Æ subscript: to the K's lower-right, dropped below the baseline like
    # a proper subscript — its own vertical center sits on the K's
    # baseline (the bottom of the K's own ink bbox, since it has no
    # descender), rather than resting on top of it.
    ae_gap = k_img.width * AE_GAP_FRACTION
    ae_x = k_x + k_img.width + ae_gap
    k_baseline = k_y + k_img.height
    ae_y = k_baseline - ae_img.height / 2

    donor_img = None
    donor_x = donor_y = 0.0
    if include_donor:
        donor_font, tracking = _font_for_tracked_width(
            target_width=k_img.width * DONOR_WIDTH_RATIO,
            weight=DONOR_WEIGHT,
            text="DONOR",
            tracking_fraction=DONOR_TRACKING_FRACTION,
        )
        donor_img = _render_tracked(donor_font, "DONOR", fg, tracking)

        donor_x = k_x + k_img.width / 2 - donor_img.width / 2
        donor_y = k_y + k_img.height + k_cap * DONOR_GAP_FRACTION

    # Check whether Æ/DONOR spill past the margin around the (fixed) K —
    # if so, rescale the whole lockup uniformly and re-center the (smaller)
    # K, rather than shifting anything off-center to compensate.
    margin = size * (1 - CONTENT_FIT_FRACTION) / 2
    overflow = 1.0
    overflow = max(overflow, (ae_x + ae_img.width) / (size - margin))
    if donor_img is not None:
        overflow = max(overflow, (donor_y + donor_img.height) / (size - margin))
    if overflow > 1.0 and _fit_correction == 1.0:
        return render_mark(
            size=size,
            include_donor=include_donor,
            transparent=transparent,
            scale=scale,
            _fit_correction=1.0 / overflow,
        )

    background = (0, 0, 0, 0) if transparent else FOREST_DEEP
    canvas = Image.new("RGBA", (size, size), background)
    canvas.alpha_composite(k_img, (round(k_x), round(k_y)))
    canvas.alpha_composite(ae_img, (round(ae_x), round(ae_y)))
    if donor_img is not None:
        canvas.alpha_composite(donor_img, (round(donor_x), round(donor_y)))
    return canvas


def _save_opaque(img: Image.Image, path: Path) -> None:
    """Flatten to RGB (no alpha) — required for iOS App Store icons."""
    path.parent.mkdir(parents=True, exist_ok=True)
    rgb = Image.new("RGB", img.size, FOREST_DEEP[:3])
    rgb.paste(img, mask=img.split()[-1])
    assert rgb.mode == "RGB"
    rgb.save(path)


def _save_transparent(img: Image.Image, path: Path) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    img.save(path)


@task
def marks(c):
    """Regenerate every donor/listener icon and mark PNG from Cinzel."""
    header(c, "Rendering Kodama brand marks from Cinzel...")

    donor_icon = render_mark(include_donor=True, transparent=False, scale=1.0)
    _save_opaque(donor_icon, DONOR_DIR / "icon" / "app_icon.png")
    info(c, f"  Wrote {DONOR_DIR / 'icon' / 'app_icon.png'}")

    donor_fg = render_mark(
        include_donor=True, transparent=True, scale=ADAPTIVE_SAFE_SCALE
    )
    _save_transparent(donor_fg, DONOR_DIR / "icon" / "app_icon_foreground.png")
    info(c, f"  Wrote {DONOR_DIR / 'icon' / 'app_icon_foreground.png'}")

    donor_mark = render_mark(include_donor=False, transparent=True, scale=1.0)
    _save_transparent(
        donor_mark, DONOR_DIR / "assets" / "brand" / "kodama_mark_transparent.png"
    )
    info(c, f"  Wrote {DONOR_DIR / 'assets' / 'brand' / 'kodama_mark_transparent.png'}")

    old_mark = DONOR_DIR / "assets" / "brand" / "kodama_mark.png"
    if old_mark.exists():
        old_mark.unlink()
        info(c, f"  Removed obsolete {old_mark}")

    listener_icon = render_mark(include_donor=False, transparent=False, scale=1.0)
    _save_opaque(listener_icon, LISTENER_DIR / "icon" / "app_icon.png")
    info(c, f"  Wrote {LISTENER_DIR / 'icon' / 'app_icon.png'}")

    listener_fg = render_mark(
        include_donor=False, transparent=True, scale=ADAPTIVE_SAFE_SCALE
    )
    _save_transparent(listener_fg, LISTENER_DIR / "icon" / "app_icon_foreground.png")
    info(c, f"  Wrote {LISTENER_DIR / 'icon' / 'app_icon_foreground.png'}")

    success(c, "Brand marks regenerated.")


@task
def preview(c, out="/tmp/kodama_icon_preview.png"):
    """Render a side-by-side preview grid at launcher sizes (120px, 60px)
    for both apps, to sanity-check legibility before committing."""
    header(c, "Rendering icon preview grid...")

    variants = [
        ("donor", render_mark(include_donor=True, transparent=False, scale=1.0)),
        ("listener", render_mark(include_donor=False, transparent=False, scale=1.0)),
    ]
    sizes = [1024, 180, 120, 60]

    cell = max(sizes) + 20
    grid = Image.new(
        "RGB", (cell * len(sizes), cell * len(variants)), (0x20, 0x20, 0x20)
    )
    for row, (_name, img) in enumerate(variants):
        for col, s in enumerate(sizes):
            thumb = img.convert("RGB").resize((s, s), Image.LANCZOS)
            x = col * cell + (cell - s) // 2
            y = row * cell + (cell - s) // 2
            grid.paste(thumb, (x, y))

    out_path = Path(out)
    grid.save(out_path)
    success(c, f"Preview written to {out_path}")
