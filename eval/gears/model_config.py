"""Live model provider resolution from env / CLI."""

from __future__ import annotations

import os
from dataclasses import dataclass

# provider → (env var for API key, default model id without provider prefix)
PROVIDERS: dict[str, tuple[str | None, str]] = {
    "anthropic": ("ANTHROPIC_API_KEY", "claude-sonnet-4-5"),
    "openai": ("OPENAI_API_KEY", "gpt-4o-mini"),
    "ollama": (None, "gemma3:4b"),
}

DEFAULT_PROVIDER = "anthropic"


@dataclass(frozen=True)
class LiveModelConfig:
    provider: str
    model_id: str  # bare model name (no provider: prefix)
    model_ref: str  # pydantic-ai "provider:model" string

    @property
    def api_key_env(self) -> str | None:
        return PROVIDERS[self.provider][0]


def resolve_live_model(
    *,
    provider: str | None = None,
    model_id: str | None = None,
) -> LiveModelConfig:
    """Resolve provider + model from args and env (EVAL_PROVIDER, EVAL_MODEL).

    EVAL_MODEL may be bare (`claude-sonnet-4-5`) or prefixed (`anthropic:claude-sonnet-4-5`
    / `openai:gpt-4o-mini`). A prefixed value sets both provider and model.
    """
    env_model = os.getenv("EVAL_MODEL", "").strip() or None
    env_provider = os.getenv("EVAL_PROVIDER", "").strip().lower() or None

    mid = model_id or env_model
    prov = (provider or env_provider or DEFAULT_PROVIDER).lower()

    if mid and ":" in mid:
        head, _, rest = mid.partition(":")
        if head.lower() in PROVIDERS and rest:
            prov = head.lower()
            mid = rest

    if prov not in PROVIDERS:
        known = ", ".join(sorted(PROVIDERS))
        raise ValueError(f"unknown EVAL_PROVIDER {prov!r}; expected one of: {known}")

    if not mid:
        mid = PROVIDERS[prov][1]

    return LiveModelConfig(
        provider=prov,
        model_id=mid,
        model_ref=f"{prov}:{mid}",
    )


def require_api_key(cfg: LiveModelConfig) -> None:
    env_name = cfg.api_key_env
    if env_name is None:
        return
    if not os.getenv(env_name):
        raise RuntimeError(
            f"{env_name} missing for provider={cfg.provider}. "
            f"Set it in eval/.env (see eval/.env.example)."
        )
