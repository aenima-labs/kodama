"""Kodama brand mark / app icon generator (apps/donor/, apps/listener/).

Composites the traced bonsai (`assets/brand/tree/mark.svg`) onto a flat
ground. Donor: parchment tree on ochre. Listener: gold-leaf tree
(`KodamaColors.gold`) on forest-deep. Neither icon has a disc or paper grain. Æ and D are gone.

`brand.marks` also bumps each app's build number so the next install
replaces the cached home-screen icon.

Run `uv run inv brand-tree.explore` first so mark.svg and the core PNGs exist.

uv run inv brand.marks          # regenerate icons and bump both apps' build numbers
uv run inv brand.bump           # bump both apps' build numbers only
uv run inv brand.preview        # render side-by-side previews at launcher sizes
uv run inv brand.icon-composer  # regenerate the iOS 26 Icon Composer .icon packages
"""

from __future__ import annotations

import json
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
# Gold leaf (KodamaColors.gold). Brighter than OCHRE, which reads brown on
# forest-deep; the in-app tree is already drawn in this gold.
GOLD = (0xC9, 0xA2, 0x4E, 0xFF)

INK_HEX = "#F4EDE0"
RING_HEX = "#8A6F3F"
GOLD_HEX = "#C9A24E"

CANVAS_SIZE = 1024

# Android adaptive icons only guarantee the central ~66% of the foreground
# layer survives every launcher mask (circle, squircle, rounded square).
ADAPTIVE_SAFE_SCALE = 0.66

# Tree inside the guaranteed-visible circle.
TREE_SAFE_FRACTION = 0.62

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


def _ground(size: int, *, donor: bool) -> Image.Image:
    """Flat icon ground. Donor is ochre; listener is forest-deep.

    Ochre is the ground the parchment tree already reads on (the old disc).
    A lighter gold leaf would swallow the cream silhouette. No paper grain:
    the icon should read as a single colour at launcher size.
    """
    color = OCHRE if donor else FOREST_DEEP
    return Image.new("RGBA", (size, size), color)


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
        svg = svg.replace(INK_HEX, GOLD_HEX)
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


def render_mark(
    *,
    size: int = CANVAS_SIZE,
    donor: bool,
    transparent: bool,
    safe_zone: bool = False,
) -> Image.Image:
    """Listener: gold-leaf tree on forest-deep. Donor: parchment tree on ochre.

    `safe_zone` shrinks the tree into Android's guaranteed-visible circle.
    Opaque variants composite onto the app's ground.
    """
    tree_frac = ADAPTIVE_SAFE_SCALE if safe_zone else TREE_SAFE_FRACTION
    tree = _scale_centered(_tree_layer(gold=not donor, size=size), size, tree_frac)
    if transparent:
        return tree
    canvas = _ground(size, donor=donor)
    canvas.alpha_composite(tree)
    return canvas


def render_mark_layers(*, size: int = CANVAS_SIZE, donor: bool) -> dict[str, Image.Image]:
    """Per-part full-canvas layers for Icon Composer."""
    return {
        "washi": _ground(size, donor=donor),
        "tree": _scale_centered(
            _tree_layer(gold=not donor, size=size), size, TREE_SAFE_FRACTION
        ),
    }


def _save_opaque(img: Image.Image, path: Path) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    rgb = img.convert("RGB")
    rgb.save(path)


def _save_transparent(img: Image.Image, path: Path) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    img.save(path)


_VERSION_RE = re.compile(r"^version:\s*(\d+\.\d+\.\d+)\+(\d+)\s*$", re.MULTILINE)


def bump_build(app_dir: Path) -> str:
    """Increment the +build in pubspec and sync the generated native version files.

    pubspec.yaml is the source of truth (`version: x.y.z+N`). Flutter maps
    that to iOS CFBundleVersion and Android versionCode. Those generated
    files can lag the pubspec, so an install keeps the old home-screen icon.
    Writing all three together is what makes a new icon actually replace it.
    """
    pubspec = app_dir / "pubspec.yaml"
    text = pubspec.read_text()
    match = _VERSION_RE.search(text)
    if match is None:
        raise RuntimeError(f"{pubspec} has no 'version: x.y.z+build' line")
    name = match.group(1)
    build = int(match.group(2)) + 1
    pubspec.write_text(_VERSION_RE.sub(f"version: {name}+{build}", text, count=1))

    xcconfig = app_dir / "ios" / "Flutter" / "Generated.xcconfig"
    if xcconfig.exists():
        generated = xcconfig.read_text()
        generated = re.sub(
            r"^FLUTTER_BUILD_NAME=.*$", f"FLUTTER_BUILD_NAME={name}", generated, flags=re.MULTILINE
        )
        generated = re.sub(
            r"^FLUTTER_BUILD_NUMBER=.*$",
            f"FLUTTER_BUILD_NUMBER={build}",
            generated,
            flags=re.MULTILINE,
        )
        xcconfig.write_text(generated)

    props = app_dir / "android" / "local.properties"
    if props.exists():
        local = props.read_text()
        if re.search(r"^flutter\.versionName=", local, flags=re.MULTILINE):
            local = re.sub(
                r"^flutter\.versionName=.*$",
                f"flutter.versionName={name}",
                local,
                flags=re.MULTILINE,
            )
        else:
            local = local.rstrip() + f"\nflutter.versionName={name}\n"
        if re.search(r"^flutter\.versionCode=", local, flags=re.MULTILINE):
            local = re.sub(
                r"^flutter\.versionCode=.*$",
                f"flutter.versionCode={build}",
                local,
                flags=re.MULTILINE,
            )
        else:
            local = local.rstrip() + f"\nflutter.versionCode={build}\n"
        if not local.endswith("\n"):
            local += "\n"
        props.write_text(local)

    return f"{name}+{build}"


def _save_web_icon(fg: Image.Image, path: Path, size: int, *, donor: bool) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    base = _ground(fg.width, donor=donor)
    base.alpha_composite(fg)
    thumb = base.convert("RGB").resize((size, size), Image.LANCZOS)
    thumb.save(path)


# Dart field on BrandPalette -> (python module, python name).
_PALETTE_COPIES = {
    "kodamaForestDeep": [
        ("tasks.brand", "FOREST_DEEP"),
        ("tasks._architecture", "FOREST_DEEP"),
    ],
    "kodamaParchment": [
        ("tasks.brand", "PARCHMENT"),
        ("tasks._architecture", "PARCHMENT"),
    ],
    "kodamaOchre": [
        ("tasks.brand", "OCHRE"),
        ("tasks._architecture", "OCHRE"),
    ],
    "kodamaGold": [("tasks.brand", "GOLD")],
}


def _palette_hex() -> dict[str, str]:
    """Named Kodama colors from BrandPalette, the single source of truth."""
    import re as _re

    src = (ROOT / "packages" / "aenima_brand" / "lib" / "src" / "primitives" / "brand_palette.dart").read_text()
    found = {}
    for name, _ in _PALETTE_COPIES.items():
        match = _re.search(rf"static const {name} = Color\(0x([0-9A-Fa-f]{{8}})\)", src)
        if match is None:
            raise RuntimeError(f"BrandPalette has no {name}")
        found[name] = "#" + match.group(1)[2:].upper()
    return found


@task
def check(c):
    """Fail if a copied brand color disagrees with BrandPalette.

    Python tasks, pubspecs and web manifests repeat the Kodama hexes because
    they cannot import Dart. This is the check that they still match.
    """
    import importlib

    header(c, "Checking brand color copies against BrandPalette...")
    palette = _palette_hex()
    problems = []

    for dart_name, copies in _PALETTE_COPIES.items():
        expected = palette[dart_name]
        for module_name, attr in copies:
            value = getattr(importlib.import_module(module_name), attr)
            if isinstance(value, tuple):
                got = "#{:02X}{:02X}{:02X}".format(*value[:3])
            else:
                got = str(value).upper()
            if got != expected:
                problems.append(f"{module_name}.{attr} is {got}, BrandPalette.{dart_name} is {expected}")

    forest = palette["kodamaForestDeep"]
    ochre = palette["kodamaOchre"]
    for app, splash, icon_bg in (
        ("donor", forest, ochre),
        ("listener", forest, forest),
    ):
        pubspec = (ROOT / "apps" / app / "pubspec.yaml").read_text()
        if f'color: "{splash}"' not in pubspec and f"color: '{splash}'" not in pubspec:
            problems.append(f"apps/{app}/pubspec.yaml splash color is not {splash}")
        if f'adaptive_icon_background: "{icon_bg}"' not in pubspec:
            problems.append(f"apps/{app}/pubspec.yaml adaptive icon background is not {icon_bg}")
        index = ROOT / "apps" / app / "web" / "index.html"
        if index.exists() and f'content="{forest}"' not in index.read_text():
            problems.append(f"apps/{app}/web/index.html theme-color is not {forest}")
        manifest = ROOT / "apps" / app / "web" / "manifest.json"
        if manifest.exists():
            text = manifest.read_text()
            for key in ("background_color", "theme_color"):
                if f'"{key}": "{forest}"' not in text:
                    problems.append(f"{manifest.relative_to(ROOT)} {key} is not {forest}")

    if problems:
        for problem in problems:
            info(c, f"  {problem}")
        raise SystemExit(1)
    success(c, "Brand color copies match BrandPalette.")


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
    # rewrite them so maskable uses the safe-zone foreground.
    for app_dir, mark, fg, donor in (
        (DONOR_DIR, donor_mark, donor_fg, True),
        (LISTENER_DIR, listener_mark, listener_fg, False),
    ):
        if not (app_dir / "web").is_dir():
            continue
        web_icons = app_dir / "web" / "icons"
        web_icons.mkdir(parents=True, exist_ok=True)
        _save_web_icon(mark, app_dir / "web" / "favicon.png", 32, donor=donor)
        info(c, f"  Wrote {app_dir / 'web' / 'favicon.png'}")
        for icon_size in (192, 512):
            _save_web_icon(mark, web_icons / f"Icon-{icon_size}.png", icon_size, donor=donor)
            _save_web_icon(
                fg, web_icons / f"Icon-maskable-{icon_size}.png", icon_size, donor=donor
            )
            info(c, f"  Wrote {web_icons / f'Icon-{icon_size}.png'}")

    icon_composer(c)
    bump(c)
    success(c, "Brand marks regenerated.")


@task
def bump(c):
    """Bump both apps' build numbers so the next install replaces cached icons."""
    header(c, "Bumping donor and listener build numbers...")
    for app_dir in (DONOR_DIR, LISTENER_DIR):
        version = bump_build(app_dir)
        info(c, f"  {app_dir.name} {version}")
    success(c, "Build numbers bumped. The next install replaces the home-screen icon.")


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
    """Regenerate the iOS 26 Icon Composer `.icon` packages (washi / tree)
    for both apps. Donor ground is ochre; listener stays forest-deep."""
    check_prerequisites(["rsvg-convert"])
    header(c, "Exporting iOS 26 Icon Composer packages...")

    for app_dir, donor in ((DONOR_DIR, True), (LISTENER_DIR, False)):
        layer_imgs = render_mark_layers(donor=donor)
        icon_dir = app_dir / "ios" / "Runner" / "AppIcon.icon"
        assets_dir = icon_dir / "Assets"
        assets_dir.mkdir(parents=True, exist_ok=True)

        # Drop leftover K/Æ/D art and the donor disc from earlier lockups.
        for stale in ("k.png", "ae.png", "d.png", "disc.png"):
            p = assets_dir / stale
            if p.exists():
                p.unlink()

        ground = OCHRE if donor else FOREST_DEEP
        layer_specs = []
        layer_imgs["washi"].save(assets_dir / "washi.png")
        layer_specs.append(
            _icon_composer_layer("Washi", "washi.png", None, ground)
        )
        tree_fill = PARCHMENT if donor else GOLD
        layer_imgs["tree"].save(assets_dir / "tree.png")
        layer_specs.append(
            _icon_composer_layer("Tree", "tree.png", tree_fill, ICON_COMPOSER_TINTED_TREE)
        )

        icon_json = {
            "fill": {"solid": _extended_srgb(ground)},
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
