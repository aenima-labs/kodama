"""Contact sheets for review: every slide's final frame, and every figure's steps.

    uv run python explainer/scripts/contact_sheet.py

Writes out/sheet.png (finals) and out/sheet-steps.png (reveal steps per figure).
Look at these against the rubric in explainer/REFERENCES.md before polishing.
"""

from __future__ import annotations

import json
from pathlib import Path

from PIL import Image, ImageDraw, ImageFont

ROOT = Path(__file__).resolve().parent.parent
OUT = ROOT / "out"
BG = (0x14, 0x17, 0x0F)
FG = (0xE6, 0xDF, 0xCF)
MUTED = (0x9A, 0x93, 0x80)

MONO = "/System/Library/Fonts/Menlo.ttc"


def font(size: int) -> ImageFont.ImageFont:
    try:
        return ImageFont.truetype(MONO, size)
    except OSError:
        return ImageFont.load_default()


def thumb(path: Path, w: int) -> Image.Image:
    img = Image.open(path).convert("RGB")
    return img.resize((w, round(w * img.height / img.width)), Image.LANCZOS)


def finals(slides: list[dict]) -> Image.Image:
    cols = 3
    tw, gap, label_h = 600, 20, 34
    th = round(tw * 9 / 16)
    rows = (len(slides) + cols - 1) // cols
    sheet = Image.new("RGB", (cols * (tw + gap) + gap, rows * (th + label_h + gap) + gap), BG)
    d = ImageDraw.Draw(sheet)
    f = font(17)
    for i, s in enumerate(slides):
        x = gap + (i % cols) * (tw + gap)
        y = gap + (i // cols) * (th + label_h + gap)
        sheet.paste(thumb(OUT / s["image"], tw), (x, y))
        d.text((x, y + th + 8), f"{s.get('page', s['index'] + 1)} {s['id']}  ·  {len(s['steps'])} steps  ·  {s['duration']:.1f} s", font=f, fill=FG)
    return sheet


def steps(slides: list[dict]) -> Image.Image:
    cols = 5
    tw, gap, label_h = 380, 14, 30
    th = round(tw * 9 / 16)
    rows = len(slides)
    sheet = Image.new("RGB", (cols * (tw + gap) + gap + 190, rows * (th + label_h + gap) + gap), BG)
    d = ImageDraw.Draw(sheet)
    f = font(15)
    for r, s in enumerate(slides):
        y = gap + r * (th + label_h + gap)
        d.text((gap, y + th // 2 - 10), f"{s.get('page', s['index'] + 1)}\n{s['id']}", font=f, fill=FG)
        for c, st in enumerate(s["steps"][:cols]):
            x = 190 + gap + c * (tw + gap)
            sheet.paste(thumb(OUT / st["image"], tw), (x, y))
            d.text((x, y + th + 6), f"{c + 1} {st['label']}", font=f, fill=MUTED)
    return sheet


def main() -> None:
    manifest = json.loads((OUT / "slides" / "manifest.json").read_text())
    slides = manifest["slides"]
    finals(slides).save(OUT / "sheet.png")
    steps(slides).save(OUT / "sheet-steps.png")
    print(f"sheet {OUT / 'sheet.png'}\nsheet {OUT / 'sheet-steps.png'}")


if __name__ == "__main__":
    main()
