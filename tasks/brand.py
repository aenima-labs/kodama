"""Kodama brand mark / app icon generator (apps/donor/, apps/listener/).

Composites the traced bonsai (`assets/brand/tree/mark.svg`) onto a washi
ground. Donor: parchment tree on an ochre disc. Listener: gold tree, no disc.
Æ and D are gone.

Run `uv run inv brand-tree.explore` first so mark.svg and the core PNGs exist.

uv run inv brand.marks          # regenerate every icon/mark PNG for both apps
uv run inv brand.preview        # render side-by-side previews at launcher sizes
uv run inv brand.icon-composer  # regenerate the iOS 26 Icon Composer .icon packages
"""

from __future__ import annotations

import json
import math
import re
import subprocess
from pathlib import Path

from invoke import task
from PIL import Image, ImageDraw, ImageFont

from tasks._utils import check_prerequisites, header, info, success

ROOT = Path(__file__).parent.parent
FONT_PATH = ROOT / "assets" / "brand" / "fonts" / "Cinzel-Variable.ttf"
TREE_SVG = ROOT / "assets" / "brand" / "tree" / "mark.svg"

DONOR_DIR = ROOT / "apps" / "donor"
LISTENER_DIR = ROOT / "apps" / "listener"

# ---- Kodama palette (2026-05-12 Kodama Design System v2) -------------------
FOREST_DEEP = (0x1F, 0x24, 0x18, 0xFF)
PARCHMENT = (0xF4, 0xED, 0xE0, 0xFF)
OCHRE = (0x8A, 0x6F, 0x3F, 0xFF)

INK_HEX = "#F4EDE0"
RING_HEX = "#8A6F3F"

CANVAS_SIZE = 1024

# Android adaptive icons only guarantee the central ~66% of the foreground
# layer survives every launcher mask (circle, squircle, rounded square).
ADAPTIVE_SAFE_SCALE = 0.66

# Tree inside the guaranteed-visible circle.
TREE_SAFE_FRACTION = 0.62

# Disc fitted to the placed tree (same fractions as MarkGeometry on the
# 1024 tree PNG). Bottom sits at pot mid-height; top clears the canopy.
INK_TOP = 158 / 1024
POT_TOP = 828 / 1024
INK_BOTTOM = 939 / 1024
POT_MID_IN_INK = ((POT_TOP + INK_BOTTOM) / 2 - INK_TOP) / (INK_BOTTOM - INK_TOP)
DISC_PAD = 0.06  # extra disc above the canopy, as a fraction of tree height

# ---- Cinzel helpers (shared with brand_tree.explore's comparison sheet) -----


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


# ---- paper grain (same hash family as kodama_core paperGrain) ---------------

_GRAIN_TILE: Image.Image | None = None


_STAINED_TILE: dict[tuple[tuple[int, int, int], int], Image.Image] = {}


def _hash(x: int, y: int) -> float:
    h = x * 374761393 + y * 668265263
    h = (h ^ (h >> 13)) * 1274126177
    h = h ^ (h >> 16)
    return (h & 0x7FFFFFFF) / 0x7FFFFFFF


def _paper_grain(x: float, y: float) -> float:
    ix, iy = math.floor(x), math.floor(y)
    fx, fy = x - ix, y - iy
    u = fx * fx * (3 - 2 * fx)
    v = fy * fy * (3 - 2 * fy)
    a = _hash(ix, iy)
    b = _hash(ix + 1, iy)
    c = _hash(ix, iy + 1)
    d = _hash(ix + 1, iy + 1)
    return a * (1 - u) * (1 - v) + b * u * (1 - v) + c * (1 - u) * v + d * u * v


def _grain_tile() -> Image.Image:
    """Luminance 0..255 of the felt tooth, shared by ground and disc."""
    global _GRAIN_TILE
    if _GRAIN_TILE is not None:
        return _GRAIN_TILE
    size = 256
    img = Image.new("L", (size, size))
    px = img.load()
    freq = size / 48
    for y in range(size):
        for x in range(size):
            g = (
                _paper_grain(x / freq * 0.41, y / freq * 0.23) * 0.6
                + _paper_grain(x / freq * 1.9 + 7, y / freq * 1.7) * 0.4
            )
            px[x, y] = round(g * 255)
    _GRAIN_TILE = img
    return img


def _stained_tile(
    base_rgb: tuple[int, int, int], contrast: float
) -> Image.Image:
    """Grain centred on 1.0 so the palette colour is the mean, not a floor.

    `contrast` is how far lift walks around 1.0 (0.10 → 0.90..1.10).
    """
    key = (base_rgb, round(contrast * 1000))
    cached = _STAINED_TILE.get(key)
    if cached is not None:
        return cached
    grain = _grain_tile()
    size = grain.size[0]
    img = Image.new("RGB", (size, size))
    gp = grain.load()
    px = img.load()
    r0, g0, b0 = base_rgb
    for y in range(size):
        for x in range(size):
            lift = 1.0 + (gp[x, y] / 255 - 0.5) * 2 * contrast
            px[x, y] = (
                min(255, max(0, round(r0 * lift))),
                min(255, max(0, round(g0 * lift))),
                min(255, max(0, round(b0 * lift))),
            )
    _STAINED_TILE[key] = img
    return img


def _stained(
    base_rgb: tuple[int, int, int, int] | tuple[int, int, int],
    size: int,
    contrast: float = 0.14,
) -> Image.Image:
    return (
        _stained_tile(base_rgb[:3], contrast)
        .resize((size, size), Image.LANCZOS)
        .convert("RGBA")
    )


def _washi(size: int) -> Image.Image:
    return _stained(FOREST_DEEP, size, contrast=0.16)


# ---- tree raster -------------------------------------------------------------


def _strip_ring(svg: str) -> str:
    return re.sub(r'  <g id="ring".*?\n  </g>\n', "", svg, flags=re.DOTALL)


def _rsvg(svg: str, size: int, stem: str) -> Image.Image:
    tmp = Path("/tmp/kodama_logo")
    tmp.mkdir(parents=True, exist_ok=True)
    src = tmp / f"{stem}.svg"
    out = tmp / f"{stem}.png"
    src.write_text(svg)
    subprocess.run(
        ["rsvg-convert", "-w", str(size), "-h", str(size), str(src), "-o", str(out)],
        check=True,
    )
    return Image.open(out).convert("RGBA")


def _tree_layer(*, gold: bool, size: int = CANVAS_SIZE) -> Image.Image:
    if not TREE_SVG.exists():
        raise FileNotFoundError(
            f"{TREE_SVG} missing — run `uv run inv brand-tree.explore` first"
        )
    svg = _strip_ring(TREE_SVG.read_text())
    if gold:
        svg = svg.replace(INK_HEX, RING_HEX)
    return _rsvg(svg, size, "brand_tree_gold" if gold else "brand_tree_parchment")


def _scale_centered(img: Image.Image, size: int, fraction: float) -> Image.Image:
    """Place `img` centred on a `size` canvas, scaled so its max side is
    `fraction` of `size`."""
    canvas = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    bbox = img.getchannel("A").getbbox()
    if bbox is None:
        return canvas
    cropped = img.crop(bbox)
    target = max(1, round(size * fraction))
    scale = target / max(cropped.size)
    nw, nh = max(1, round(cropped.width * scale)), max(1, round(cropped.height * scale))
    fitted = cropped.resize((nw, nh), Image.LANCZOS)
    canvas.alpha_composite(fitted, ((size - nw) // 2, (size - nh) // 2))
    return canvas


def _disc_for_tree(tree: Image.Image) -> Image.Image:
    """Ochre stain, same grain as the washi ground, fitted to the canopy."""
    size = tree.size[0]
    bbox = tree.getchannel("A").getbbox()
    img = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    if bbox is None:
        return img
    _, y0, _, y1 = bbox
    h = max(1, y1 - y0)
    top = y0 - DISC_PAD * h
    bottom = y0 + POT_MID_IN_INK * h
    r = max(1.0, (bottom - top) / 2)
    cy = (top + bottom) / 2
    cx = size / 2
    stained = _stained(OCHRE, size, contrast=0.10)
    mask = Image.new("L", (size, size), 0)
    ImageDraw.Draw(mask).ellipse((cx - r, cy - r, cx + r, cy + r), fill=255)
    stained.putalpha(mask)
    return stained


def render_mark(
    *,
    size: int = CANVAS_SIZE,
    donor: bool,
    transparent: bool,
    safe_zone: bool = False,
) -> Image.Image:
    """Listener: gold tree. Donor: parchment tree on an ochre stain.

    `safe_zone` shrinks the tree into Android's guaranteed-visible circle.
    The disc follows the placed tree. Opaque variants composite onto washi.
    """
    tree_frac = ADAPTIVE_SAFE_SCALE if safe_zone else TREE_SAFE_FRACTION
    tree = _scale_centered(_tree_layer(gold=not donor, size=size), size, tree_frac)

    fg = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    if donor:
        fg.alpha_composite(_disc_for_tree(tree))
    fg.alpha_composite(tree)

    if transparent:
        return fg
    canvas = _washi(size)
    canvas.alpha_composite(fg)
    return canvas


def render_mark_layers(*, size: int = CANVAS_SIZE, donor: bool) -> dict[str, Image.Image]:
    """Per-part full-canvas layers for Icon Composer."""
    layers: dict[str, Image.Image] = {}
    layers["washi"] = _washi(size)
    tree = _scale_centered(
        _tree_layer(gold=not donor, size=size), size, TREE_SAFE_FRACTION
    )
    if donor:
        layers["disc"] = _disc_for_tree(tree)
    layers["tree"] = tree
    return layers


def _save_opaque(img: Image.Image, path: Path) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    rgb = img.convert("RGB")
    rgb.save(path)


def _save_transparent(img: Image.Image, path: Path) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    img.save(path)


def _save_web_icon(fg: Image.Image, path: Path, size: int, *, washi: bool) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    if washi:
        base = _washi(fg.width)
        base.alpha_composite(fg)
        thumb = base.convert("RGB").resize((size, size), Image.LANCZOS)
    else:
        thumb = fg.resize((size, size), Image.LANCZOS)
    thumb.save(path)


@task
def marks(c):
    """Regenerate every donor/listener icon and mark PNG from the bonsai SVG."""
    check_prerequisites(["rsvg-convert"])
    header(c, "Rendering Kodama brand marks from the bonsai...")

    donor_icon = render_mark(donor=True, transparent=False)
    _save_opaque(donor_icon, DONOR_DIR / "icon" / "app_icon.png")
    info(c, f"  Wrote {DONOR_DIR / 'icon' / 'app_icon.png'}")

    donor_fg = render_mark(donor=True, transparent=True, safe_zone=True)
    _save_transparent(donor_fg, DONOR_DIR / "icon" / "app_icon_foreground.png")
    info(c, f"  Wrote {DONOR_DIR / 'icon' / 'app_icon_foreground.png'}")

    donor_mark = render_mark(donor=True, transparent=True)
    _save_transparent(
        donor_mark, DONOR_DIR / "assets" / "brand" / "kodama_mark_transparent.png"
    )
    info(c, f"  Wrote {DONOR_DIR / 'assets' / 'brand' / 'kodama_mark_transparent.png'}")

    old_mark = DONOR_DIR / "assets" / "brand" / "kodama_mark.png"
    if old_mark.exists():
        old_mark.unlink()
        info(c, f"  Removed obsolete {old_mark}")

    listener_icon = render_mark(donor=False, transparent=False)
    _save_opaque(listener_icon, LISTENER_DIR / "icon" / "app_icon.png")
    info(c, f"  Wrote {LISTENER_DIR / 'icon' / 'app_icon.png'}")

    listener_fg = render_mark(donor=False, transparent=True, safe_zone=True)
    _save_transparent(listener_fg, LISTENER_DIR / "icon" / "app_icon_foreground.png")
    info(c, f"  Wrote {LISTENER_DIR / 'icon' / 'app_icon_foreground.png'}")

    listener_brand = LISTENER_DIR / "assets" / "brand"
    listener_mark = render_mark(donor=False, transparent=True)
    _save_transparent(listener_mark, listener_brand / "kodama_mark_transparent.png")
    info(c, f"  Wrote {listener_brand / 'kodama_mark_transparent.png'}")

    for app_dir in (DONOR_DIR, LISTENER_DIR):
        pubspec = app_dir / "pubspec.yaml"
        if pubspec.exists():
            info(c, f"  flutter_launcher_icons in {app_dir.name}...")
            with c.cd(app_dir):
                c.run("dart run flutter_launcher_icons", pty=False)

    # flutter_launcher_icons overwrites web icons from the opaque source;
    # rewrite them so maskable uses the safe-zone foreground on washi.
    if (DONOR_DIR / "web").is_dir():
        web_icons = DONOR_DIR / "web" / "icons"
        web_icons.mkdir(parents=True, exist_ok=True)
        _save_web_icon(donor_mark, DONOR_DIR / "web" / "favicon.png", 32, washi=True)
        info(c, f"  Wrote {DONOR_DIR / 'web' / 'favicon.png'}")
        for icon_size in (192, 512):
            _save_web_icon(
                donor_mark, web_icons / f"Icon-{icon_size}.png", icon_size, washi=True
            )
            _save_web_icon(
                donor_fg,
                web_icons / f"Icon-maskable-{icon_size}.png",
                icon_size,
                washi=True,
            )
            info(c, f"  Wrote {web_icons / f'Icon-{icon_size}.png'}")

    success(c, "Brand marks regenerated.")


@task
def preview(c, out="/tmp/kodama_icon_preview.png"):
    """Render a side-by-side preview grid at launcher sizes for both apps."""
    header(c, "Rendering icon preview grid...")
    check_prerequisites(["rsvg-convert"])

    variants = [
        ("donor", render_mark(donor=True, transparent=False)),
        ("listener", render_mark(donor=False, transparent=False)),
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

ICON_COMPOSER_TINTED_TREE = (0xFF, 0xFF, 0xFF, 0xFF)
ICON_COMPOSER_TINTED_DISC = (0x8C, 0x8C, 0x8C, 0xFF)


def _extended_srgb(rgba: tuple[int, int, int, int]) -> str:
    r, g, b, a = (c / 255 for c in rgba)
    return f"extended-srgb:{r:.5f},{g:.5f},{b:.5f},{a:.5f}"


def _icon_composer_layer(
    name: str,
    image_name: str,
    default_fill: tuple[int, int, int, int] | None,
    tinted_fill: tuple[int, int, int, int],
) -> dict:
    layer: dict = {
        "name": name,
        "image-name": image_name,
        "glass": False,
        "fill-specializations": [
            {"appearance": "tinted", "value": {"solid": _extended_srgb(tinted_fill)}},
        ],
    }
    if default_fill is not None:
        layer["fill"] = {"solid": _extended_srgb(default_fill)}
    return layer


def _icon_composer_group(layer: dict) -> dict:
    return {
        "name": layer["name"],
        "layers": [layer],
        "shadow": {"kind": "none"},
        "specular": False,
        "translucency": {"enabled": False, "value": 0.0},
    }


@task
def icon_composer(c):
    """Regenerate the iOS 26 Icon Composer `.icon` packages (washi / disc /
    tree) for both apps."""
    check_prerequisites(["rsvg-convert"])
    header(c, "Exporting iOS 26 Icon Composer packages...")

    for app_dir, donor in ((DONOR_DIR, True), (LISTENER_DIR, False)):
        layer_imgs = render_mark_layers(donor=donor)
        icon_dir = app_dir / "ios" / "Runner" / "AppIcon.icon"
        assets_dir = icon_dir / "Assets"
        assets_dir.mkdir(parents=True, exist_ok=True)

        # Drop leftover K/Æ/D art from the previous lockup.
        for stale in ("k.png", "ae.png", "d.png"):
            p = assets_dir / stale
            if p.exists():
                p.unlink()

        layer_specs = []
        layer_imgs["washi"].save(assets_dir / "washi.png")
        layer_specs.append(
            _icon_composer_layer("Washi", "washi.png", None, FOREST_DEEP)
        )
        if donor:
            layer_imgs["disc"].save(assets_dir / "disc.png")
            layer_specs.append(
                _icon_composer_layer("Disc", "disc.png", None, ICON_COMPOSER_TINTED_DISC)
            )
        tree_fill = PARCHMENT if donor else OCHRE
        layer_imgs["tree"].save(assets_dir / "tree.png")
        layer_specs.append(
            _icon_composer_layer("Tree", "tree.png", tree_fill, ICON_COMPOSER_TINTED_TREE)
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
