"""Editable PPTX from the rendered slides.

Reads out/slides/manifest.json (written by `render.ts png`). Each figure is a
picture cropped from the render; eyebrow, title, caption, footer and speaker
notes are native text so they can be edited. PowerPoint cannot carry the
figure animation, so every reveal step becomes its own slide; pass
--final-only for one slide per figure. Fonts (Cinzel, IBM Plex) must be
installed on the machine that opens the file.

    uv run python explainer/scripts/export_pptx.py [--final-only] [--embed-video] [--out PATH]
"""

from __future__ import annotations

import argparse
import json
import tempfile
from pathlib import Path

from PIL import Image
from pptx import Presentation
from pptx.dml.color import RGBColor
from pptx.enum.text import MSO_ANCHOR, PP_ALIGN
from pptx.util import Emu, Inches, Pt

ROOT = Path(__file__).resolve().parent.parent
OUT = ROOT / "out"

SLIDE_PX = (1920, 1080)
FIG_BOX = (128, 280, 1792, 960)  # left, top, right, bottom in slide pixels (GRID in packages/kit/src/layout.tsx)
IN_PER_PX = 13.333 / 1920

THEMES = {
    "plate": {"bg": "F4EDE0", "title": "3D4A2F", "eyebrow": "8A6F3F", "footer": "7A6235"},
    "night": {"bg": "1F2418", "title": "F4EDE0", "eyebrow": "C9B48A", "footer": "C9B48A"},
    "moss": {"bg": "3D4A2F", "title": "F4EDE0", "eyebrow": "C9B48A", "footer": "C9B48A"},
}


def px(v: float) -> Emu:
    return Inches(v * IN_PER_PX)


def rgb(hex6: str) -> RGBColor:
    return RGBColor.from_string(hex6)


def add_text(slide, x, y, w, h, text, *, font, size, color, bold=False, italic=False, align=PP_ALIGN.LEFT, spacing=None, anchor=MSO_ANCHOR.TOP):
    box = slide.shapes.add_textbox(px(x), px(y), px(w), px(h))
    tf = box.text_frame
    tf.word_wrap = True
    tf.margin_left = tf.margin_right = tf.margin_top = tf.margin_bottom = 0
    tf.vertical_anchor = anchor
    p = tf.paragraphs[0]
    p.alignment = align
    run = p.add_run()
    run.text = text
    f = run.font
    f.name = font
    f.size = Pt(size)
    f.bold = bold
    f.italic = italic
    f.color.rgb = rgb(color)
    if spacing is not None:
        run._r.get_or_add_rPr().set("spc", str(int(spacing * 100)))
    return box


def set_background(slide, hex6: str) -> None:
    fill = slide.background.fill
    fill.solid()
    fill.fore_color.rgb = rgb(hex6)


def crop(src: Path, box: tuple[int, int, int, int], dest: Path) -> Path:
    img = Image.open(src)
    sx = img.width / SLIDE_PX[0]
    sy = img.height / SLIDE_PX[1]
    scaled = (round(box[0] * sx), round(box[1] * sy), round(box[2] * sx), round(box[3] * sy))
    img.crop(scaled).save(dest)
    return dest


def notes_text(s: dict, step_label: str | None) -> str:
    parts = [s["notes"]]
    if step_label:
        parts.append(f"Step: {step_label}")
    if s.get("facts"):
        parts.append("Facts shown: " + ", ".join(s["facts"]) + " (see explainer/data/facts.yaml for sources).")
    return "\n\n".join(parts)


def build(final_only: bool, embed_video: bool, out: Path) -> Path:
    manifest = json.loads((OUT / "slides" / "manifest.json").read_text())
    slides = manifest["slides"]
    prs = Presentation()
    prs.slide_width = Inches(13.333)
    prs.slide_height = Inches(7.5)
    blank = prs.slide_layouts[6]
    tmp = Path(tempfile.mkdtemp(prefix="explainer-pptx-"))

    for s in slides:
        t = THEMES[s["theme"]]
        variants: list[tuple[str | None, str]]
        if final_only or not s["steps"]:
            variants = [(None, s["image"])]
        else:
            variants = [(st["label"], st["image"]) for st in s["steps"]]
        for vi, (label, image_rel) in enumerate(variants):
            slide = prs.slides.add_slide(blank)
            set_background(slide, t["bg"])
            image = OUT / image_rel
            is_last = vi == len(variants) - 1
            if s["bare"]:
                pic = slide.shapes.add_picture(str(image), 0, 0, prs.slide_width, prs.slide_height)
                pic.name = f"{s['id']} full slide"
                pic._element.nvPicPr.cNvPr.set("descr", s["title"])
            else:
                add_text(slide, 128, 128, 1300, 34, f"•  {s['eyebrow']}", font="Cinzel", size=12, color=t["eyebrow"], spacing=0.5)
                add_text(slide, 1292, 128, 500, 34, "KODAMA", font="Cinzel", size=12, bold=True, color=t["title"], align=PP_ALIGN.RIGHT, spacing=3.6)
                add_text(slide, 128, 180, 1664, 80, s["title"], font="Cinzel", size=28, bold=True, color=t["title"])
                fig = crop(image, FIG_BOX, tmp / f"{s['id']}-{vi}.png")
                video = OUT / "clips" / f"{s['id']}.mp4"
                left, top = px(FIG_BOX[0]), px(FIG_BOX[1])
                width, height = px(FIG_BOX[2] - FIG_BOX[0]), px(FIG_BOX[3] - FIG_BOX[1])
                if embed_video and is_last and video.exists():
                    shape = slide.shapes.add_movie(str(video), left, top, width, height, poster_frame_image=str(fig), mime_type="video/mp4")
                else:
                    shape = slide.shapes.add_picture(str(fig), left, top, width, height)
                shape.name = f"{s['id']} figure"
                shape._element.xpath(".//p:cNvPr")[0].set("descr", f"{s['title']} {s['caption']}")
                add_text(slide, 128, 984, 1544, 34, s["caption"], font="IBM Plex Serif", size=12, italic=True, color=t["footer"])
                add_text(slide, 1692, 984, 100, 34, s.get("page", f"{s['index'] + 1:02d}"), font="IBM Plex Serif", size=12, color=t["footer"], align=PP_ALIGN.RIGHT)
            slide.notes_slide.notes_text_frame.text = notes_text(s, label)

    out.parent.mkdir(parents=True, exist_ok=True)
    prs.save(out)
    return out


def main() -> None:
    ap = argparse.ArgumentParser()
    ap.add_argument("--final-only", action="store_true")
    ap.add_argument("--embed-video", action="store_true")
    ap.add_argument("--out", default=str(OUT / "kodama-how-it-works.pptx"))
    args = ap.parse_args()
    path = build(args.final_only, args.embed_video, Path(args.out))
    n = len(Presentation(path).slides)
    print(f"pptx {path.relative_to(ROOT.parent)}  ({n} slides)")


if __name__ == "__main__":
    main()
