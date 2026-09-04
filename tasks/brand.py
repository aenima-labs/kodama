"""Kodama brand mark / app icon generator (apps/donor/, apps/listener/).

Deterministically renders the K + Æ lockup from the vendored Cinzel variable
font instead of relying on one-off AI image generation. The donor app adds a
"D" superscript at the K's upper-right (mirroring the existing Æ subscript
at the lower-right) so it's distinguishable from the listener app on a home
screen and on its own lock screen; the listener app keeps the plain K/Æ mark.

uv run inv brand.marks          # regenerate every icon/mark PNG for both apps
uv run inv brand.preview        # render side-by-side previews at launcher sizes
uv run inv brand.icon-composer  # regenerate the iOS 26 Icon Composer .icon packages
"""

import json
import math
from dataclasses import dataclass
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

# The donor app's differentiator: a single "D" superscript at the K's
# upper-right, sized and gapped to match the existing Æ subscript at the
# lower-right — the two read as one register, a diagonal bracket around the
# K, rather than a label competing for attention.
D_WEIGHT = 500
D_TO_K_RATIO = AE_TO_K_RATIO
D_GAP_FRACTION = AE_GAP_FRACTION

# The K + D union is always centered on the canvas (see render_mark) — if
# that union would spill past this margin, the whole lockup (K included) is
# rescaled uniformly around the canvas center.
CONTENT_FIT_FRACTION = 0.86

# Android adaptive icons only guarantee the central ~66% of the foreground
# layer survives every launcher mask (circle, squircle, rounded square).
ADAPTIVE_SAFE_SCALE = 0.66

# Circular safe-zone radius (Android adaptive icon foreground), as a
# fraction of the canvas size — matches the platform's guaranteed-visible
# 66%-diameter circle.
SAFE_ZONE_RADIUS_FRACTION = 0.33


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


def _label_glyph(
    text: str, target_height: float, weight: int, fill: tuple[int, int, int, int]
) -> Image.Image:
    font = _font_for_height(target_height, weight, sample_text=text)
    return _render_glyph(font, text, fill)


@dataclass
class _Layout:
    size: int
    k_img: Image.Image
    k_x: float
    k_y: float
    ae_img: Image.Image
    ae_x: float
    ae_y: float
    d_img: Image.Image | None
    d_x: float
    d_y: float


def _layout_mark(
    *,
    size: int,
    include_donor: bool,
    scale: float,
    circular_safe_zone: bool,
    _fit_correction: float = 1.0,
) -> _Layout:
    """Position the K, Æ, and (if `include_donor`) D glyphs on a `size` x
    `size` canvas — shared by `render_mark` (which flattens the result into
    one image) and `render_mark_layers` (which keeps each glyph on its own
    same-size transparent layer, for the iOS 26 Icon Composer `.icon`
    package). See `render_mark` for the full placement rules."""
    k_cap = size * K_CAP_FRACTION * scale * _fit_correction
    ae_cap = k_cap * AE_TO_K_RATIO
    fg = PARCHMENT

    k_img = _render_eroded_glyph(
        k_cap, K_WEIGHT, "K", fg, K_ERODE_KERNEL, K_ERODE_SUPERSAMPLE
    )
    ae_font = _font_for_height(ae_cap, weight=AE_WEIGHT, sample_text="Æ")
    ae_img = _render_glyph(ae_font, "Æ", OCHRE)

    # Everything below is computed in a frame where the K's own top-left ink
    # corner is the origin (0, 0) — absolute placement, including the
    # recentring, is applied once at the end.
    k_baseline = k_img.height
    ae_gap = k_img.width * AE_GAP_FRACTION
    ae_x = k_img.width + ae_gap
    ae_y = k_baseline - ae_img.height / 2

    d_img: Image.Image | None = None
    d_x = d_y = 0.0
    if include_donor:
        d_img = _label_glyph("D", k_cap * D_TO_K_RATIO, D_WEIGHT, fg)
        d_gap = k_img.width * D_GAP_FRACTION
        d_x = k_img.width + d_gap
        d_y = -d_img.height / 2

    # The K + D union — never the Æ, whose lower-right overhang is a
    # deliberate, unfixed asymmetry — is what gets vertically centred on
    # the canvas.
    union_top = min(0.0, d_y)
    union_bottom = max(k_img.height, d_y + d_img.height if d_img else 0.0)
    union_height = union_bottom - union_top

    k_x = (size - k_img.width) / 2
    k_y = (size - union_height) / 2 - union_top

    ae_x += k_x
    ae_y += k_y
    if d_img is not None:
        d_x += k_x
        d_y += k_y

    # Check whether the composition spills past its allowed margin — if so,
    # rescale the whole lockup uniformly around the canvas center and
    # re-derive the whole layout at the smaller size, rather than shifting
    # anything off-center to compensate.
    corners = [
        (k_x, k_y),
        (k_x + k_img.width, k_y + k_img.height),
        (ae_x, ae_y),
        (ae_x + ae_img.width, ae_y + ae_img.height),
    ]
    if d_img is not None:
        corners += [
            (d_x, d_y),
            (d_x + d_img.width, d_y + d_img.height),
        ]

    center = size / 2
    if circular_safe_zone:
        allowed = size * SAFE_ZONE_RADIUS_FRACTION
        overflow = max(
            1.0,
            *(math.hypot(cx - center, cy - center) / allowed for cx, cy in corners),
        )
    else:
        half = size / 2 - size * (1 - CONTENT_FIT_FRACTION) / 2
        overflow = max(
            1.0,
            *(abs(cx - center) / half for cx, cy in corners),
            *(abs(cy - center) / half for cx, cy in corners),
        )

    if overflow > 1.0 and _fit_correction == 1.0:
        return _layout_mark(
            size=size,
            include_donor=include_donor,
            scale=scale,
            circular_safe_zone=circular_safe_zone,
            _fit_correction=1.0 / overflow,
        )

    return _Layout(size, k_img, k_x, k_y, ae_img, ae_x, ae_y, d_img, d_x, d_y)


def render_mark(
    *,
    size: int = CANVAS_SIZE,
    include_donor: bool = False,
    transparent: bool,
    scale: float = 1.0,
    circular_safe_zone: bool = False,
) -> Image.Image:
    """Render the K, with a small Æ subscript at its lower-right and,
    when `include_donor` is set, a "D" superscript at its upper-right
    (mirroring the Æ across the K's cap line) on a `size` x `size` canvas.

    Whatever the D superscript adds above the K's cap line is folded into
    the vertical centring: the union of the K's own bbox and the D's bbox is
    what gets centred on the canvas. The Æ keeps its original, intentionally
    asymmetric lower-right overhang whether or not `include_donor` is set —
    it is never part of the centring union.

    `scale` shrinks the whole lockup around the canvas center (used for the
    Android adaptive-icon foreground, which must fit inside the launcher
    mask's safe zone). If `circular_safe_zone` is set, the self-correction
    pass checks a circular safe radius (matching Android's guaranteed
    visible ~66%-diameter circle) instead of the square canvas margin used
    for the regular, full-bleed icon.
    """
    layout = _layout_mark(
        size=size,
        include_donor=include_donor,
        scale=scale,
        circular_safe_zone=circular_safe_zone,
    )
    background = (0, 0, 0, 0) if transparent else FOREST_DEEP
    canvas = Image.new("RGBA", (layout.size, layout.size), background)
    canvas.alpha_composite(layout.k_img, (round(layout.k_x), round(layout.k_y)))
    canvas.alpha_composite(layout.ae_img, (round(layout.ae_x), round(layout.ae_y)))
    if layout.d_img is not None:
        canvas.alpha_composite(layout.d_img, (round(layout.d_x), round(layout.d_y)))
    return canvas


def render_mark_layers(
    *, size: int = CANVAS_SIZE, include_donor: bool = False
) -> dict[str, Image.Image]:
    """Like `render_mark`, but keeps the K, Æ, and (if `include_donor`) D
    glyphs on their own same-size transparent canvases instead of
    flattening them into one image — for the iOS 26 Icon Composer `.icon`
    package, which composites its layers itself (see `brand.icon_composer`).
    """
    layout = _layout_mark(
        size=size, include_donor=include_donor, scale=1.0, circular_safe_zone=False
    )
    layers = {"k": (layout.k_img, layout.k_x, layout.k_y)}
    layers["ae"] = (layout.ae_img, layout.ae_x, layout.ae_y)
    if layout.d_img is not None:
        layers["d"] = (layout.d_img, layout.d_x, layout.d_y)

    out: dict[str, Image.Image] = {}
    for name, (img, x, y) in layers.items():
        canvas = Image.new("RGBA", (layout.size, layout.size), (0, 0, 0, 0))
        canvas.alpha_composite(img, (round(x), round(y)))
        out[name] = canvas
    return out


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


def _save_maskable_web_icon(fg: Image.Image, path: Path, size: int) -> None:
    """Write a web app-manifest "maskable" icon at `size`x`size`.

    flutter_launcher_icons's own `web.generate` output doesn't actually
    produce safe-zone-padded maskable art — it just relabels the flat,
    full-bleed icon, so a masking browser can clip straight through the D.
    This instead reuses `fg` (the same safe-zone-scaled artwork already
    generated for the Android adaptive foreground) composited onto an
    opaque background, so the maskable icons keep everything inside the
    same guaranteed-visible safe zone."""
    path.parent.mkdir(parents=True, exist_ok=True)
    base = Image.new("RGBA", fg.size, FOREST_DEEP)
    base.alpha_composite(fg)
    thumb = base.convert("RGB").resize((size, size), Image.LANCZOS)
    thumb.save(path)


@task
def marks(c):
    """Regenerate every donor/listener icon and mark PNG from Cinzel."""
    header(c, "Rendering Kodama brand marks from Cinzel...")

    donor_icon = render_mark(include_donor=True, transparent=False, scale=1.0)
    _save_opaque(donor_icon, DONOR_DIR / "icon" / "app_icon.png")
    info(c, f"  Wrote {DONOR_DIR / 'icon' / 'app_icon.png'}")

    donor_fg = render_mark(
        include_donor=True,
        transparent=True,
        scale=ADAPTIVE_SAFE_SCALE,
        circular_safe_zone=True,
    )
    _save_transparent(donor_fg, DONOR_DIR / "icon" / "app_icon_foreground.png")
    info(c, f"  Wrote {DONOR_DIR / 'icon' / 'app_icon_foreground.png'}")

    # flutter_launcher_icons's web.generate output already wrote
    # Icon-192/512.png; overwrite just the "maskable" pair with true
    # safe-zone-padded art (see _save_maskable_web_icon). No-op if the app
    # has no web/ platform configured (e.g. listener).
    if (DONOR_DIR / "web" / "icons").is_dir():
        for icon_size in (192, 512):
            maskable_path = DONOR_DIR / "web" / "icons" / f"Icon-maskable-{icon_size}.png"
            _save_maskable_web_icon(donor_fg, maskable_path, icon_size)
            info(c, f"  Wrote {maskable_path}")

    # The donor app's lock screen (apps/donor/lib/screen/lock_screen.dart)
    # shows this same mark — it gets the "D" too, so the unlock gesture
    # reads as donor-specific from the very first frame, not just the
    # home-screen icon.
    donor_mark = render_mark(include_donor=True, transparent=True, scale=1.0)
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
        include_donor=False,
        transparent=True,
        scale=ADAPTIVE_SAFE_SCALE,
        circular_safe_zone=True,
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


# ---- iOS 26 Icon Composer (.icon) export -----------------------------------
# Apple doesn't publish an `icon.json` schema — this follows the shape
# empirically reverse-engineered by
# https://github.com/wendyliga/skills/blob/main/skills/icon-composer/SKILL.md
# (and its fixtures) from real Icon Composer output. Open the generated
# `.icon` in Xcode 26's Icon Composer to confirm before relying on it.

# On an image layer, Icon Composer's `fill` recolors the artwork through
# its own alpha channel — the PNG's own baked-in RGB is irrelevant once a
# `fill` is set, only its shape matters. That lets one asset serve every
# appearance, so these are the *only* place each layer's color is defined
# for Icon Composer (independent of PARCHMENT/OCHRE, which still apply to
# the flat app_icon.png / launcher assets from `brand.marks`).
ICON_COMPOSER_TINTED_K = (0xFF, 0xFF, 0xFF, 0xFF)  # pure white — Apple's mono
# /tinted legibility guidance calls for one fully-white element.
ICON_COMPOSER_TINTED_AE = (0x8C, 0x8C, 0x8C, 0xFF)  # mid-gray, kept distinct
# from the white K/D so the Æ accent still reads once the system replaces
# every hue with its own tint color.


def _extended_srgb(rgba: tuple[int, int, int, int]) -> str:
    r, g, b, a = (c / 255 for c in rgba)
    return f"extended-srgb:{r:.5f},{g:.5f},{b:.5f},{a:.5f}"


def _icon_composer_layer(
    name: str,
    image_name: str,
    default_fill: tuple[int, int, int, int],
    tinted_fill: tuple[int, int, int, int],
) -> dict:
    """One Icon Composer layer, glass effects off — Kodama's design system
    explicitly avoids "glass, chrome, futurism" (see the Kodama Design
    System doc), and a "tinted" appearance specialization mapping this
    layer's color to a gray tone for mono-mode legibility."""
    return {
        "name": name,
        "image-name": image_name,
        "glass": False,
        "fill": {"solid": _extended_srgb(default_fill)},
        "fill-specializations": [
            {"appearance": "tinted", "value": {"solid": _extended_srgb(tinted_fill)}},
        ],
    }


def _icon_composer_group(layer: dict) -> dict:
    """Each glyph gets its own Liquid-Glass group, with every glass/shadow/
    translucency effect explicitly disabled — see `_icon_composer_layer`."""
    return {
        "name": layer["name"],
        "layers": [layer],
        "shadow": {"kind": "none"},
        "specular": False,
        "translucency": {"enabled": False, "value": 0.0},
    }


@task
def icon_composer(c):
    """Regenerate the iOS 26 Icon Composer `.icon` packages (layered K/Æ/D
    art + icon.json) for both apps, from the same Cinzel primitives as
    `brand.marks`.

    Each glyph (K, Æ, and, for the donor app, D) is exported as its own
    full-canvas transparent PNG, already positioned exactly as `brand.marks`
    positions it — so no Icon Composer "position" (scale/translation) needs
    reverse-engineering; the artwork's own pixels already encode the layout.

    This is a best-effort export against Icon Composer's undocumented
    `.icon` format (see the module-level comment above `_extended_srgb`).
    Open the result in Xcode 26's Icon Composer to confirm before wiring a
    target's app icon source to it — that wiring is itself a manual,
    one-time step in Xcode, not something this task does.
    """
    header(c, "Exporting iOS 26 Icon Composer packages...")

    for app_dir, include_donor in ((DONOR_DIR, True), (LISTENER_DIR, False)):
        layer_imgs = render_mark_layers(include_donor=include_donor)
        icon_dir = app_dir / "ios" / "Runner" / "AppIcon.icon"
        assets_dir = icon_dir / "Assets"
        assets_dir.mkdir(parents=True, exist_ok=True)

        layer_imgs["k"].save(assets_dir / "k.png")
        layer_imgs["ae"].save(assets_dir / "ae.png")
        layer_specs = [
            _icon_composer_layer("K", "k.png", PARCHMENT, ICON_COMPOSER_TINTED_K),
            _icon_composer_layer("Æ", "ae.png", OCHRE, ICON_COMPOSER_TINTED_AE),
        ]
        if include_donor:
            layer_imgs["d"].save(assets_dir / "d.png")
            layer_specs.append(
                _icon_composer_layer("D", "d.png", PARCHMENT, ICON_COMPOSER_TINTED_K)
            )

        icon_json = {
            "fill": {"solid": _extended_srgb(FOREST_DEEP)},
            "groups": [_icon_composer_group(layer) for layer in layer_specs],
            "supported-platforms": {"squares": ["iOS"]},
        }
        (icon_dir / "icon.json").write_text(
            json.dumps(icon_json, indent=2, ensure_ascii=False) + "\n"
        )
        info(c, f"  Wrote {icon_dir}")

    success(
        c,
        "Icon Composer packages regenerated — verify in Xcode 26's Icon "
        "Composer before wiring a target's app icon source to them.",
    )
