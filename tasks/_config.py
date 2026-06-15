"""Shared config loader for invoke tasks.

Merges the YAML config files in the same order as the Go backend:
  config/base.yaml
  config/{KODAMA_ENV}.yaml  (default: local)
  config/secrets.yaml       (if present)
  env-var overrides         KODAMA__SECTION__KEY -> section.key

Usage:
    from tasks._config import load_config
    cfg = load_config()
    print(cfg.database.url)
"""

import os
from pathlib import Path

from omegaconf import OmegaConf

ROOT = Path(__file__).parent.parent
CONFIG_DIR = ROOT / "config"


def load_config():
    env = os.environ.get("KODAMA_ENV", "local")

    files = [
        CONFIG_DIR / "base.yaml",
        CONFIG_DIR / f"{env}.yaml",
    ]
    secrets = CONFIG_DIR / "secrets.yaml"
    if secrets.exists():
        files.append(secrets)

    cfgs = []
    for f in files:
        if f.exists():
            cfgs.append(OmegaConf.load(f))

    merged = OmegaConf.merge(*cfgs) if cfgs else OmegaConf.create({})

    # Apply KODAMA__SECTION__KEY env-var overrides
    dotted = {}
    for key, val in os.environ.items():
        if key.startswith("KODAMA__"):
            dotted_key = key[len("KODAMA__"):].lower().replace("__", ".")
            dotted[dotted_key] = val

    if dotted:
        overrides = OmegaConf.from_dotlist([f"{k}={v}" for k, v in dotted.items()])
        merged = OmegaConf.merge(merged, overrides)

    return merged
