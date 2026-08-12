"""Tests for live provider/model resolution."""

import os

import pytest

from gears.model_config import resolve_live_model, require_api_key


def test_default_anthropic(monkeypatch):
    monkeypatch.delenv("EVAL_PROVIDER", raising=False)
    monkeypatch.delenv("EVAL_MODEL", raising=False)
    cfg = resolve_live_model()
    assert cfg.provider == "anthropic"
    assert cfg.model_ref == "anthropic:claude-sonnet-4-5"


def test_openai_from_env(monkeypatch):
    monkeypatch.setenv("EVAL_PROVIDER", "openai")
    monkeypatch.setenv("EVAL_MODEL", "gpt-4o-mini")
    cfg = resolve_live_model()
    assert cfg.model_ref == "openai:gpt-4o-mini"
    assert cfg.api_key_env == "OPENAI_API_KEY"


def test_prefixed_model_overrides_provider(monkeypatch):
    monkeypatch.setenv("EVAL_PROVIDER", "anthropic")
    monkeypatch.setenv("EVAL_MODEL", "openai:gpt-4o-mini")
    cfg = resolve_live_model()
    assert cfg.provider == "openai"
    assert cfg.model_id == "gpt-4o-mini"


def test_ollama_model_with_colon(monkeypatch):
    monkeypatch.setenv("EVAL_PROVIDER", "ollama")
    monkeypatch.setenv("EVAL_MODEL", "gemma3:4b")
    cfg = resolve_live_model()
    # gemma3 is not a known provider, so full string stays as model under ollama
    assert cfg.provider == "ollama"
    assert cfg.model_ref == "ollama:gemma3:4b"


def test_cli_args_override_env(monkeypatch):
    monkeypatch.setenv("EVAL_PROVIDER", "anthropic")
    monkeypatch.setenv("EVAL_MODEL", "claude-sonnet-4-5")
    cfg = resolve_live_model(provider="openai", model_id="gpt-4o-mini")
    assert cfg.model_ref == "openai:gpt-4o-mini"


def test_require_api_key(monkeypatch):
    monkeypatch.delenv("OPENAI_API_KEY", raising=False)
    cfg = resolve_live_model(provider="openai", model_id="gpt-4o-mini")
    with pytest.raises(RuntimeError, match="OPENAI_API_KEY"):
        require_api_key(cfg)
