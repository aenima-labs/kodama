"""Component model for the Kodama architecture diagram.

One place to edit. `tasks/docs.py` turns this into Graphviz DOT and renders
`docs/img/kodama-components.{dot,svg,png}`. Vocabulary follows
`docs/13-glossary.md` (Apps and services, presence, memorome).
"""

from dataclasses import dataclass, field

# Brand palette (see tasks/brand.py; kept as hex for Graphviz).
FOREST_DEEP = "#1F2418"
PARCHMENT = "#F4EDE0"
OCHRE = "#8A6F3F"
INK = "#2B2B2B"
MIST = "#E8E2D4"
SAGE = "#B7BFA3"
SLATE = "#6B7280"
CLAY = "#C89B6D"


@dataclass(frozen=True)
class Node:
    id: str
    label: str
    note: str = ""


@dataclass(frozen=True)
class Cluster:
    id: str
    label: str
    fill: str
    nodes: tuple[Node, ...]
    note: str = ""


@dataclass(frozen=True)
class Edge:
    src: str
    dst: str
    label: str = ""
    style: str = "solid"
    both: bool = False


@dataclass(frozen=True)
class Diagram:
    title: str
    clusters: tuple[Cluster, ...]
    edges: tuple[Edge, ...]
    legend: tuple[tuple[str, str], ...] = field(default_factory=tuple)


KODAMA = Diagram(
    title="Kodama components",
    clusters=(
        Cluster(
            id="family",
            label="Family apps (Flutter)",
            fill=MIST,
            nodes=(
                Node("donor_app", "donor app", "apps/donor\niOS · macOS · web"),
                Node("listener_app", "listener app", "apps/listener\niOS · macOS"),
            ),
        ),
        Cluster(
            id="operator",
            label="Operator",
            fill=MIST,
            nodes=(
                Node("desk", "platform desk", "admin/frontend\nNext.js"),
            ),
        ),
        Cluster(
            id="admin_run",
            label="kodama-admin  ·  Cloud Run",
            fill=PARCHMENT,
            note="platform.kodama.house",
            nodes=(
                Node("admin_web", "Next desk", "rewrites /v1 · /auth"),
            ),
        ),
        Cluster(
            id="platform",
            label="kodama-platform  ·  Cloud Run",
            fill=PARCHMENT,
            note="run.app URI",
            nodes=(
                Node("platform_api", "platform API", "cmd/platform\n/v1/admin · /v1/eval-runs"),
                Node("oauth", "Google OAuth", "@kodama.house\n@aenimalabs.com"),
                Node("orchestrator", "eval orchestrator", "starts gears-run"),
            ),
        ),
        Cluster(
            id="api",
            label="kodama-api  ·  Cloud Run",
            fill=PARCHMENT,
            note="api.kodama.house",
            nodes=(
                Node("rest", "session REST", "/v1/sessions · /v1/presences\n/v1/eval/trials"),
                Node("agent", "agent worker", "adk-go harness\nfast path · tools"),
                Node("pipeline", "pipeline worker", "embeddings · memorizer"),
                Node("nats", "embedded NATS", "JetStream"),
            ),
        ),
        Cluster(
            id="jobs",
            label="Jobs",
            fill=MIST,
            nodes=(
                Node("gears_run", "gears-run", "Cloud Run Job\npython gears"),
            ),
        ),
        Cluster(
            id="stores",
            label="Stores",
            fill=SAGE,
            nodes=(
                Node("postgres", "Postgres catalog", "Cloud SQL\npresences · operators · invites\nnfc_keys · eval_runs"),
                Node("sqlite", "SQLite", "sessions · turns · onboarding\nmemorome index (FTS5 + embeddings)\nLitestream → GCS"),
                Node("memorome_fs", "memorome files", "GCS FUSE\n{slug}/raw · {slug}/compiled"),
            ),
        ),
        Cluster(
            id="external",
            label="External",
            fill=MIST,
            nodes=(
                Node("livekit", "LiveKit Cloud", "WebRTC SFU"),
                Node("providers", "STT · LLM · TTS", "OpenAI · Anthropic · Gemini\nElevenLabs · Ollama (local)"),
                Node("google", "Google Identity", "OIDC"),
            ),
        ),
    ),
    edges=(
        # Family apps
        Edge("donor_app", "rest", "HTTPS"),
        Edge("listener_app", "rest", "HTTPS"),
        Edge("donor_app", "livekit", "WebRTC", both=True),
        Edge("listener_app", "livekit", "WebRTC", both=True),
        Edge("livekit", "agent", "WebRTC", both=True),
        # Operator
        Edge("desk", "admin_web", "HTTPS"),
        Edge("admin_web", "platform_api", "rewrite"),
        Edge("platform_api", "oauth", "session cookie"),
        Edge("oauth", "google", "OIDC", style="dashed"),
        Edge("platform_api", "postgres", "SQL"),
        Edge("platform_api", "orchestrator", ""),
        Edge("orchestrator", "gears_run", "run job", style="dashed"),
        # Product
        Edge("rest", "postgres", "SQL"),
        Edge("rest", "sqlite", "SQL"),
        Edge("rest", "nats", "publish"),
        Edge("nats", "agent", "sessions.start"),
        Edge("nats", "pipeline", "memorome.maintain"),
        Edge("agent", "sqlite", "SQL"),
        Edge("agent", "memorome_fs", "files"),
        Edge("agent", "providers", "HTTPS"),
        Edge("pipeline", "sqlite", "SQL"),
        Edge("pipeline", "memorome_fs", "files"),
        Edge("pipeline", "providers", "HTTPS"),
        # Evals
        Edge("gears_run", "rest", "eval trials"),
        Edge("gears_run", "postgres", "results"),
    ),
    legend=(
        ("solid", "request / data path"),
        ("dashed", "control / identity"),
    ),
)
