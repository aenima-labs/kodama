"""Exporters for the how-it-works explainer.

Read the repo's own sources of truth and write explainer/data/*.json with
provenance, so figures draw real structures and never typed-in copies.
`check_facts` fails when a number's source no longer mentions it.
"""

from __future__ import annotations

import datetime as dt
import json
import re
import subprocess
from pathlib import Path

import yaml

from tasks import _architecture as arch

REPO = Path(__file__).parent.parent
EXPLAINER = REPO / "explainer"
DATA = EXPLAINER / "data"
TOKENS = EXPLAINER / "packages" / "kit" / "tokens.json"
STARTER = REPO / "data" / "memorome-starter" / "donor-aino"
MARK_SVG = REPO / "assets" / "brand" / "tree" / "mark.svg"
BRAND_PALETTE = REPO / "packages" / "aenima_brand" / "lib" / "src" / "primitives" / "brand_palette.dart"
ONBOARDING = REPO / "onboarding"


def _git_sha() -> str:
    out = subprocess.run(
        ["git", "-C", str(REPO), "rev-parse", "--short", "HEAD"],
        capture_output=True,
        text=True,
        check=False,
    )
    return out.stdout.strip() or "unknown"


def _provenance(sources: list[str]) -> dict:
    return {
        "generated": dt.datetime.now(dt.timezone.utc).isoformat(timespec="seconds"),
        "git_sha": _git_sha(),
        "sources": sources,
    }


def _write(name: str, payload: dict) -> Path:
    DATA.mkdir(parents=True, exist_ok=True)
    path = DATA / name
    path.write_text(json.dumps(payload, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    return path


# ---- architecture -----------------------------------------------------------


def export_architecture() -> Path:
    overlay = yaml.safe_load((DATA / "overrides" / "maturity.yaml").read_text(encoding="utf-8"))
    nodes_over = overlay["nodes"]
    clusters = []
    seen: set[str] = set()
    for cluster in arch.KODAMA.clusters:
        nodes = []
        for n in cluster.nodes:
            over = nodes_over.get(n.id)
            if over is None:
                raise SystemExit(f"explainer.data: node '{n.id}' has no entry in overrides/maturity.yaml")
            seen.add(n.id)
            nodes.append(
                {
                    "id": n.id,
                    "label": n.label,
                    "note": n.note,
                    "maturity": over["maturity"],
                    "glyph": over["glyph"],
                    "why": over["why"],
                }
            )
        clusters.append({"id": cluster.id, "label": cluster.label, "note": cluster.note, "nodes": nodes})
    stale = set(nodes_over) - seen
    if stale:
        raise SystemExit(f"explainer.data: overrides name nodes that no longer exist: {sorted(stale)}")
    edges = [
        {"src": e.src, "dst": e.dst, "label": e.label, "style": e.style, "both": e.both}
        for e in arch.KODAMA.edges
    ]
    planned = [{"id": k, **v} for k, v in overlay["planned_nodes"].items()]
    return _write(
        "architecture.json",
        {
            "provenance": _provenance(["tasks/_architecture.py", "explainer/data/overrides/maturity.yaml"]),
            "title": arch.KODAMA.title,
            "clusters": clusters,
            "edges": edges,
            "planned": planned,
        },
    )


# ---- memorome ---------------------------------------------------------------

_FM = re.compile(r"\A---\n(.*?)\n---\n(.*)\Z", re.DOTALL)
_MD_LINK = re.compile(r"\]\(([^)#\s]+\.md)\)")


def _page_id(rel: Path) -> str:
    return rel.with_suffix("").as_posix().removeprefix("compiled/")


def export_memorome() -> Path:
    pages = []
    edges = []
    for md in sorted((STARTER / "compiled").rglob("*.md")):
        rel = md.relative_to(STARTER)
        text = md.read_text(encoding="utf-8")
        match = _FM.match(text)
        fm = yaml.safe_load(match.group(1)) if match else {}
        body = match.group(2) if match else text
        fm = fm or {}
        parts = rel.parts  # compiled / <category> / ...
        subject = "kodama" if len(parts) > 1 and parts[1] == "kodama" else "donor"
        category = parts[1] if len(parts) > 2 else "meta"
        if subject == "kodama":
            category = "kodama"
        pid = _page_id(rel)
        pages.append(
            {
                "id": pid,
                "path": rel.as_posix(),
                "title": fm.get("title") or md.stem,
                "category": category,
                "subject": subject,
                "tags": fm.get("tags", []),
                "status": fm.get("status", "unverified" if category not in ("meta", "kodama") else None),
                "importance": fm.get("importance"),
                "lifecycle": fm.get("lifecycle"),
                "origin": fm.get("origin"),
                "priority": fm.get("priority"),
                "updated": str(fm.get("updated", "")),
                "chars": len(text),
            }
        )
        for target in _MD_LINK.findall(body):
            resolved = (md.parent / target).resolve()
            try:
                dest = _page_id(resolved.relative_to(STARTER.resolve()))
            except ValueError:
                continue
            edges.append({"from": pid, "to": dest, "via": "body"})
        for link in fm.get("links", []) or []:
            dest = _page_id(Path(link["to"]))
            edges.append(
                {
                    "from": pid,
                    "to": dest,
                    "via": "frontmatter",
                    "kind": link.get("kind"),
                    "importance": link.get("importance"),
                    "stated_by": link.get("stated_by"),
                    "cues": link.get("cues", []),
                }
            )
    ids = {p["id"] for p in pages}
    edges = [e for e in edges if e["to"] in ids and e["from"] != e["to"]]
    return _write(
        "memorome-aino.json",
        {
            "provenance": _provenance(["data/memorome-starter/donor-aino/compiled"]),
            "donor": "Aino Kaarnisto (synthetic demo presence)",
            "raw_present_in_starter": (STARTER / "raw").exists(),
            "pages": pages,
            "edges": edges,
        },
    )


# ---- onboarding graph -------------------------------------------------------


def export_onboarding() -> Path:
    manifest = yaml.safe_load((ONBOARDING / "onboarding.yaml").read_text(encoding="utf-8"))
    sections = []
    for sec in manifest["sections"]:
        graph = yaml.safe_load((ONBOARDING / sec["file"]).read_text(encoding="utf-8"))
        nodes = []
        for n in graph["nodes"]:
            nodes.append(
                {
                    "id": n["id"],
                    "type": n.get("type"),
                    "next": [x["to"] for x in (n.get("next") or [])],
                    "on_request": bool(n.get("on_request")),
                    "skippable": bool(n.get("skippable")),
                    "ref": n.get("ref"),
                }
            )
        sections.append({"id": graph["id"], "entry": graph.get("entry"), "nodes": nodes})
    return _write(
        "onboarding.json",
        {
            "provenance": _provenance(["onboarding/onboarding.yaml", "onboarding/graph/*.yaml"]),
            "version": manifest.get("version"),
            "sections": sections,
            "node_count": sum(len(s["nodes"]) for s in sections),
        },
    )


# ---- bonsai mark ------------------------------------------------------------


def export_bonsai() -> Path:
    svg = MARK_SVG.read_text(encoding="utf-8")
    groups = {}
    for gid in ("ring", "tree", "pot"):
        m = re.search(rf'<g id="{gid}"[^>]*>\n(.*?)\n  </g>', svg, re.DOTALL)
        if not m:
            raise SystemExit(f"explainer.data: group '{gid}' missing in {MARK_SVG}")
        groups[gid] = m.group(1).strip()
    vb = re.search(r'viewBox="0 0 (\d+) (\d+)"', svg)
    return _write(
        "bonsai.json",
        {
            "provenance": _provenance(["assets/brand/tree/mark.svg"]),
            "viewBox": int(vb.group(1)) if vb else 1024,
            **groups,
        },
    )


# ---- checks -----------------------------------------------------------------

_APP_TOKEN_MAP = {
    "forest-deep": "kodamaForestDeep",
    "parchment": "kodamaParchment",
    "moss": "kodamaMoss",
    "ochre": "kodamaOchre",
    "gold": "kodamaGold",
    "leaf": "kodamaLeaf",
    "oxblood": "kodamaTerra",
}


def check_tokens() -> list[str]:
    """tokens.json must agree with the app's BrandPalette where they overlap."""
    tokens = json.loads(TOKENS.read_text(encoding="utf-8"))["palette"]
    dart = BRAND_PALETTE.read_text(encoding="utf-8")
    problems = []
    for name, dart_name in _APP_TOKEN_MAP.items():
        m = re.search(rf"{dart_name}\s*=\s*Color\(0xFF([0-9A-Fa-f]{{6}})\)", dart)
        if not m:
            problems.append(f"{dart_name} not found in brand_palette.dart")
            continue
        app_hex = f"#{m.group(1).upper()}"
        if tokens[name]["hex"].upper() != app_hex:
            problems.append(f"{name}: tokens.json {tokens[name]['hex']} != app {app_hex}")
    return problems


def check_facts() -> list[str]:
    facts = yaml.safe_load((DATA / "facts.yaml").read_text(encoding="utf-8"))["facts"]
    problems = []
    for fid, f in facts.items():
        src = REPO / f["source"]
        if not src.exists():
            problems.append(f"{fid}: source {f['source']} does not exist")
            continue
        if f.get("status") not in {"code", "doc", "claim"}:
            problems.append(f"{fid}: bad status {f.get('status')!r}")
        needle = f.get("needle")
        if needle and needle not in src.read_text(encoding="utf-8", errors="ignore"):
            problems.append(f"{fid}: '{needle}' no longer appears in {f['source']}")
    return problems


def export_facts() -> Path:
    facts = yaml.safe_load((DATA / "facts.yaml").read_text(encoding="utf-8"))["facts"]
    return _write(
        "facts.json",
        {"provenance": _provenance(["explainer/data/facts.yaml"]), "facts": facts},
    )


def export_all() -> list[Path]:
    return [
        export_architecture(),
        export_memorome(),
        export_onboarding(),
        export_bonsai(),
        export_facts(),
    ]
