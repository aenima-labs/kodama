"""How-it-works explainer (explainer/) — data-driven figures rendered to PDF,
HTML, video and PPTX in the Kodama monograph style.

uv run inv explainer.setup                 # pnpm install + toolchain checks
uv run inv explainer.dev                   # gallery + presenter on :5273
uv run inv explainer.data                  # export facts from the repo into explainer/data
uv run inv explainer.build                 # png, pdf, html, pptx + contact sheets
uv run inv explainer.build --formats=video --figs=voice-turn
uv run inv explainer.figure --id=voice-turn --clip
uv run inv explainer.sheet                 # contact sheets only
uv run inv explainer.lint                  # typecheck, fact drift, text budgets
uv run inv explainer.publish               # copy finals into the Drive concept folder

The palette is the IVC53 summary (Drive: 08 - INSEAD /IVC53/style-reference);
the grid and type are the final presentation deck of 2026-10-26.
Quality rules: explainer/REFERENCES.md.
"""

import datetime as dt
import os
import re
import shutil
from pathlib import Path

from invoke import task

from tasks._utils import check_prerequisites, error, header, info, success

REPO = Path(__file__).parent.parent
EXPLAINER = REPO / "explainer"
OUT = EXPLAINER / "out"

DRIVE_ROOT = Path(
    os.environ.get(
        "KODAMA_DRIVE_ROOT",
        str(
            Path.home()
            / "Library/CloudStorage/GoogleDrive-anton@chernov.io/My Drive/projects/aenima"
        ),
    )
)
PUBLISH_DIR = DRIVE_ROOT / "02 - Concept" / "HowItWorks"

ALL_FORMATS = ("png", "pdf", "html", "pptx", "sheet")


def _pnpm(c, args: str, pty: bool = True) -> None:
    with c.cd(str(EXPLAINER)):
        c.run(f"mise exec -- pnpm {args}", pty=pty)


def _render(c, command: str, args: str = "") -> None:
    _pnpm(c, f"exec tsx scripts/render.ts {command} {args}".strip())


def _py(c, script: str, args: str = "") -> None:
    c.run(f"uv run python explainer/scripts/{script} {args}".strip(), pty=True)


@task
def setup(c):
    """Install JS dependencies and check the render toolchain."""
    header(c, "Installing explainer dependencies...")
    _pnpm(c, "install")
    check_prerequisites(["ffmpeg"])
    if not Path("/Applications/Google Chrome.app").exists():
        info(c, "  Google Chrome not found; installing Playwright's Chromium.")
        _pnpm(c, "exec playwright-core install chromium")
    success(c, "Explainer toolchain ready.")


@task
def data(c):
    """Export architecture, memorome, onboarding graph and bonsai into explainer/data.

    Also fails if tokens.json drifted from the app palette, or if a number in
    data/facts.yaml no longer appears in its source file.
    """
    from tasks import _explainer_data as exporters

    header(c, "Exporting explainer data from the repo...")
    for path in exporters.export_all():
        info(c, f"  wrote {path.relative_to(REPO)}")
    problems = exporters.check_tokens() + exporters.check_facts()
    for p in problems:
        info(c, f"  DRIFT {p}")
    if problems:
        error(f"{len(problems)} drift problem(s); fix the source or update data/facts.yaml")
    success(c, "Explainer data is current.")


@task
def dev(c, port=5273):
    """Run the gallery and presenter with hot reload."""
    header(c, f"Explainer gallery on http://localhost:{port}/?mode=gallery")
    _pnpm(c, f"--filter @explainer/deck exec vite --port {port} --host 127.0.0.1")


@task(
    help={
        "formats": f"Comma list from {','.join(ALL_FORMATS)},video (default: {','.join(ALL_FORMATS)})",
        "figs": "Comma list of figure ids (default: all)",
        "fps": "Frame rate for video clips",
    }
)
def build(c, formats=",".join(ALL_FORMATS), figs="", fps=30):
    """Render the deck: PNG stills, PDF, single-file HTML, PPTX, contact sheets, clips."""
    wanted = {f.strip() for f in formats.split(",") if f.strip()}
    unknown = wanted - set(ALL_FORMATS) - {"video"}
    if unknown:
        error(f"Unknown formats: {sorted(unknown)}")
    figs_arg = f"--figs={figs}" if figs else ""
    OUT.mkdir(parents=True, exist_ok=True)

    needs_png = wanted & {"png", "pptx", "sheet"}
    if needs_png:
        header(c, "Rendering slide stills and reveal steps...")
        _render(c, "png", figs_arg)
    if "pdf" in wanted:
        header(c, "Rendering PDF...")
        _render(c, "pdf")
    if "html" in wanted:
        header(c, "Building single-file HTML presenter...")
        _render(c, "html")
    if "video" in wanted:
        header(c, "Capturing clips...")
        _render(c, "video", f"{figs_arg} --fps={fps} --format=mp4,gif")
    if "pptx" in wanted:
        header(c, "Exporting PPTX (one slide per figure, to drop into the final deck; and one per reveal step)...")
        _py(c, "export_pptx.py", "--final-only")
        _py(c, "export_pptx.py", f"--out {OUT / 'kodama-how-it-works-steps.pptx'}")
    if "sheet" in wanted:
        header(c, "Building contact sheets...")
        _py(c, "contact_sheet.py")
    success(c, f"Built {', '.join(sorted(wanted))} into {OUT.relative_to(REPO)}/")


@task(help={"id": "Figure id", "clip": "Also capture an MP4/GIF clip", "scale": "Device scale for the PNG"})
def figure(c, id, clip=False, scale=1.5):
    """Render one figure: its reveal steps as PNG and, with --clip, an MP4/GIF."""
    header(c, f"Rendering figure {id}...")
    _render(c, "png", f"--figs={id} --scale={scale}")
    if clip:
        _render(c, "video", f"--figs={id} --format=mp4,gif")
    success(c, f"See {OUT.relative_to(REPO)}/slides and {OUT.relative_to(REPO)}/clips")


@task
def sheet(c):
    """Rebuild contact sheets from the latest PNG render (run `build --formats=png` first)."""
    _py(c, "contact_sheet.py")


@task
def typecheck(c):
    """Typecheck the explainer workspace."""
    header(c, "Typechecking explainer...")
    _pnpm(c, "exec tsc --noEmit -p tsconfig.json")
    success(c, "Typecheck passed.")


@task
def lint(c):
    """Typecheck, check fact drift, then enforce the figure text and step budgets."""
    typecheck(c)
    from tasks import _explainer_data as exporters

    header(c, "Checking facts and tokens...")
    problems = exporters.check_tokens() + exporters.check_facts()
    for p in problems:
        info(c, f"  DRIFT {p}")
    if problems:
        error(f"{len(problems)} drift problem(s)")
    header(c, "Checking figure budgets...")
    _render(c, "lint")
    success(c, "Explainer lint passed.")


_CHANGELOG_ROW = re.compile(r"^\| (\d+\.\d+) +\|", re.MULTILINE)


def _readme(version: str, today: str, note: str, existing: str | None) -> str:
    row = f"| {version} | {today} | Anton  | {note} |"
    if existing is None:
        return f"""# Kodama: how it works (deck)

> **Status:** Draft
> **Owner:** Anton Chernov
> **Last updated:** {today}
> **Version:** {version}

## Changelog

| Version | Date       | Author | Summary of changes |
|---------|------------|--------|--------------------|
{row}

---

## What this is

How Kodama works, as slides to drop into the final presentation: no cover, the final deck's chrome, numbered 14 to 20 in its How section, where the demo sits: Meet Aino, the example donor; the platform, where it runs, the four layers as implemented, compiling the memorome, what a memorome is, and cite or abstain. Three more go to the deck's addendum as A16 to A18: backthoughts, the ethical framework in operation, and how we work with evals.

## Files

- `*_HowItWorks_v{version}.pdf`: the deck, vector, 16:9.
- `*_HowItWorks_v{version}.html`: single-file presenter. Open in a browser; arrow keys step through each figure, `n` shows notes, `f` is full screen.
- `*_HowItWorks_v{version}.pptx`: one slide per figure, to drop into the final deck. Editable titles and notes; install the Cinzel and IBM Plex fonts first.
- `*_HowItWorks_v{version}_steps.pptx`: the same, one slide per reveal step, for presenting the build-up.
- `clips/`: MP4 and GIF of the animated figures.
- `sheet.png`, `sheet-steps.png`: contact sheets for quick review on a phone.

## How it is produced

Source lives in the `kodama` repo under `explainer/`. Rebuild with `uv run inv explainer.build` and publish with `uv run inv explainer.publish`. The slides picture the concepts; they carry no performance figures and no model names.
"""
    text = re.sub(r"(> \*\*Last updated:\*\*) .*", rf"\1 {today}", existing)
    text = re.sub(r"(> \*\*Version:\*\*) .*", rf"\1 {version}", text)
    if f"| {version} " not in text:
        marker = "|---------|------------|--------|--------------------|\n"
        text = text.replace(marker, marker + row + "\n", 1)
    return text


@task(help={"version": "Deck version, e.g. 0.1", "note": "Changelog line for the Drive README"})
def publish(
    c,
    version="1.2",
    note="Meet Aino, the demo presence, opens the How section, and every slide uses her memorome. How section, pages 14 to 20: Meet Aino, platform, where it runs, four layers implemented, compiling, memorome, cite or abstain. Addendum A16 to A18: backthoughts, the ethical framework, evals.",
):
    """Copy the built deck into Drive: 02 - Concept/HowItWorks/ (named by the Drive convention)."""
    if not DRIVE_ROOT.exists():
        error(f"Drive folder not found: {DRIVE_ROOT} (set KODAMA_DRIVE_ROOT)")
    today = dt.date.today().isoformat()
    stem = f"{today}_Kodama_HowItWorks_v{version}"
    PUBLISH_DIR.mkdir(parents=True, exist_ok=True)
    (PUBLISH_DIR / "clips").mkdir(exist_ok=True)

    header(c, f"Publishing to {PUBLISH_DIR}...")
    copies = {
        OUT / "kodama-how-it-works.pdf": PUBLISH_DIR / f"{stem}.pdf",
        OUT / "kodama-how-it-works.html": PUBLISH_DIR / f"{stem}.html",
        OUT / "kodama-how-it-works.pptx": PUBLISH_DIR / f"{stem}.pptx",
        OUT / "kodama-how-it-works-steps.pptx": PUBLISH_DIR / f"{stem}_steps.pptx",
        OUT / "sheet.png": PUBLISH_DIR / "sheet.png",
        OUT / "sheet-steps.png": PUBLISH_DIR / "sheet-steps.png",
    }
    clips = OUT / "clips"
    if clips.exists():
        for clip in sorted(clips.iterdir()):
            copies[clip] = PUBLISH_DIR / "clips" / clip.name
    for src, dst in copies.items():
        if not src.exists():
            info(c, f"  skip {src.name} (not built)")
            continue
        shutil.copy2(src, dst)
        info(c, f"  {dst.relative_to(DRIVE_ROOT)}")

    readme = PUBLISH_DIR / "README.md"
    existing = readme.read_text(encoding="utf-8") if readme.exists() else None
    readme.write_text(_readme(version, today, note, existing), encoding="utf-8")
    success(c, f"Published v{version}.")
