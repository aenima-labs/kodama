"""Docs task namespace — generated documentation assets.

    uv run inv docs.architecture            # render docs/img/kodama-components.{dot,svg,png}
    uv run inv docs.architecture --check    # fail if the committed SVG is stale

The component model lives in tasks/_architecture.py. Rendering uses
pygraphviz (wheels bundle Graphviz, so no brew step).
"""

import tempfile
from pathlib import Path

import pygraphviz as pgv
from invoke import task

from tasks import _architecture as arch
from tasks._utils import error, header, info, success

REPO = Path(__file__).parent.parent
IMG_DIR = REPO / "docs" / "img"
BASENAME = "kodama-components"

FONT = "Helvetica"


def _escape(text: str) -> str:
    return (
        text.replace("&", "&amp;")
        .replace("<", "&lt;")
        .replace(">", "&gt;")
        .replace("\n", '<br align="left"/>')
    )


def _node_label(node: arch.Node) -> str:
    title = f'<b>{_escape(node.label)}</b>'
    if not node.note:
        return f"<{title}>"
    note = f'<font point-size="9" color="{arch.SLATE}">{_escape(node.note)}</font>'
    return f'<<table border="0" cellborder="0" cellspacing="0"><tr><td align="left">{title}</td></tr><tr><td align="left">{note}</td></tr></table>>'


def build_graph(diagram: arch.Diagram) -> pgv.AGraph:
    g = pgv.AGraph(
        name="kodama",
        directed=True,
        strict=False,
        rankdir="TB",
        splines="spline",
        nodesep="0.3",
        ranksep="0.75",
        pad="0.4",
        bgcolor="white",
        fontname=FONT,
        label=f"<<b>{_escape(diagram.title)}</b>>",
        labelloc="t",
        fontsize="18",
        fontcolor=arch.FOREST_DEEP,
        newrank="true",
    )
    g.node_attr.update(
        shape="box",
        style="rounded,filled",
        fillcolor="white",
        color=arch.OCHRE,
        fontname=FONT,
        fontsize="11",
        fontcolor=arch.INK,
        margin="0.18,0.10",
    )
    g.edge_attr.update(
        fontname=FONT,
        fontsize="9",
        fontcolor=arch.SLATE,
        color=arch.SLATE,
        arrowsize="0.7",
        penwidth="1.1",
    )

    for cluster in diagram.clusters:
        sub = g.add_subgraph(
            name=f"cluster_{cluster.id}",
            label=_cluster_label(cluster),
            style="rounded,filled",
            fillcolor=cluster.fill,
            color=cluster.fill,
            fontname=FONT,
            fontsize="12",
            fontcolor=arch.FOREST_DEEP,
            labeljust="l",
            margin="14",
        )
        for node in cluster.nodes:
            sub.add_node(node.id, label=_node_label(node))

    for edge in diagram.edges:
        attrs: dict[str, str] = {"style": edge.style}
        if edge.label:
            attrs["label"] = edge.label
        if edge.both:
            attrs["dir"] = "both"
        g.add_edge(edge.src, edge.dst, **attrs)

    if diagram.legend:
        legend = g.add_subgraph(
            name="cluster_legend",
            label="",
            style="invis",
        )
        rows = "".join(
            f'<tr><td align="left"><font point-size="9" color="{arch.SLATE}">{_escape(style)}: {_escape(text)}</font></td></tr>'
            for style, text in diagram.legend
        )
        legend.add_node(
            "legend",
            shape="plaintext",
            label=f'<<table border="0" cellborder="0" cellspacing="0">{rows}</table>>',
        )
    return g


def _cluster_label(cluster: arch.Cluster) -> str:
    title = f"<b>{_escape(cluster.label)}</b>"
    if not cluster.note:
        return f"<{title}>"
    return f'<{title}<br/><font point-size="9" color="{arch.SLATE}">{_escape(cluster.note)}</font>>'


def render(diagram: arch.Diagram, out_dir: Path) -> dict[str, Path]:
    out_dir.mkdir(parents=True, exist_ok=True)
    g = build_graph(diagram)
    dot_path = out_dir / f"{BASENAME}.dot"
    svg_path = out_dir / f"{BASENAME}.svg"
    png_path = out_dir / f"{BASENAME}.png"
    dot_path.write_text(g.string(), encoding="utf-8")
    g.layout(prog="dot")
    g.draw(str(svg_path), format="svg")
    g.draw(str(png_path), format="png", args="-Gdpi=144")
    return {"dot": dot_path, "svg": svg_path, "png": png_path}


@task
def architecture(c, check=False):
    """Render the component architecture image into docs/img/.

    Usage:
        uv run inv docs.architecture
        uv run inv docs.architecture --check   # CI: fail if docs/img is stale
    """
    if check:
        header(c, "Checking docs/img/kodama-components.dot is up to date...")
        with tempfile.TemporaryDirectory() as tmp:
            fresh = render(arch.KODAMA, Path(tmp))
            committed = IMG_DIR / f"{BASENAME}.dot"
            if not committed.is_file():
                error(f"{committed} missing — run `uv run inv docs.architecture`")
            if fresh["dot"].read_text(encoding="utf-8") != committed.read_text(encoding="utf-8"):
                error("docs/img/kodama-components.dot is stale — run `uv run inv docs.architecture`")
        success(c, "Architecture diagram is up to date.")
        return

    header(c, "Rendering architecture diagram...")
    paths = render(arch.KODAMA, IMG_DIR)
    for kind, path in paths.items():
        info(c, f"  {kind}: {path.relative_to(REPO)}")
    success(c, "Rendered docs/img/kodama-components.{dot,svg,png}.")
