"""Read-only catalogue for Kodama's private Circumstances packs."""

from __future__ import annotations

import asyncio
import os
import uuid
from pathlib import Path

from fastapi import FastAPI, Header, HTTPException

from circumstances.fetch import hash_directory
from circumstances.pack import LoadedPack, load_pack
from circumstances.provider import ProviderRunRequest
from circumstances_kodama.provider_run import execute_request

app = FastAPI(title="Kodama Circumstances catalogue", version="1")
_tasks: dict[str, asyncio.Task[int]] = {}


def _authorize(authorization: str | None) -> None:
    expected = os.environ.get("CIRCUMSTANCES_CATALOG_TOKEN", "")
    if expected and authorization != f"Bearer {expected}":
        raise HTTPException(status_code=401, detail="invalid catalogue token")


def _packs() -> dict[str, LoadedPack]:
    root = Path(os.environ.get("CIRCUMSTANCES_PACKS_ROOT", "/packs")).resolve()
    result: dict[str, LoadedPack] = {}
    for manifest in sorted(root.glob("*/pack.yaml")):
        pack_root = manifest.parent
        pack = load_pack(
            pack_root,
            source=str(pack_root),
            digest=hash_directory(pack_root),
        )
        result[pack.manifest.id] = pack
    return result


@app.get("/health")
def health() -> dict[str, str]:
    return {"status": "ok"}


@app.get("/eval/v1/capabilities")
def capabilities(authorization: str | None = Header(default=None)) -> dict[str, object]:
    _authorize(authorization)
    return {
        "api_version": "circumstances.provider.v1",
        "provider": "circumstances-kodama",
        "provider_version": "0.1.0",
        "subjects": {"kodama": ["message.text", "message.generated", "kodama.memorome"]},
        "evaluator_types": [
            "smoke.text",
            "smoke.event",
            "outcome.state",
            "outcome.tool",
            "semantic.rubric",
        ],
        "supports_cancel": True,
        "supports_artifacts": True,
    }


@app.get("/eval/v1/packs")
def packs(authorization: str | None = Header(default=None)) -> dict[str, object]:
    _authorize(authorization)
    return {"packs": [_pack_index(pack) for pack in _packs().values()]}


@app.post("/eval/v1/runs", status_code=202)
@app.post("/runs", status_code=202)
async def start_run(
    body: dict[str, object],
    authorization: str | None = Header(default=None),
) -> dict[str, str]:
    _authorize(authorization)
    raw: object = body
    env = body.get("env")
    if isinstance(env, dict):
        raw = env.get("CIRCUMSTANCES_PROVIDER_REQUEST", "")
    request = (
        ProviderRunRequest.model_validate_json(raw)
        if isinstance(raw, str)
        else ProviderRunRequest.model_validate(raw)
    )
    execution = f"local:{uuid.uuid4().hex}"
    _tasks[request.platform_run_id] = asyncio.create_task(execute_request(request))
    return {"execution": execution}


@app.post("/eval/v1/runs/{run_id}/cancel")
@app.post("/runs/{run_id}/cancel")
async def cancel_run(
    run_id: str,
    authorization: str | None = Header(default=None),
) -> dict[str, str]:
    _authorize(authorization)
    task = _tasks.get(run_id)
    if task is None:
        raise HTTPException(status_code=404, detail="run not found")
    task.cancel()
    return {"status": "canceling"}


@app.get("/eval/v1/packs/{pack_id}")
@app.get("/packs/{pack_id}")
def pack_index(
    pack_id: str,
    authorization: str | None = Header(default=None),
) -> dict[str, object]:
    _authorize(authorization)
    pack = _require_pack(pack_id)
    return _pack_index(pack)


@app.get("/eval/v1/packs/{pack_id}/cases/{rule_id}/{case_name}")
@app.get("/packs/{pack_id}/cases/{rule_id}/{case_name}")
def case_definition(
    pack_id: str,
    rule_id: str,
    case_name: str,
    authorization: str | None = Header(default=None),
) -> dict[str, object]:
    _authorize(authorization)
    pack = _require_pack(pack_id)
    case = pack.case(f"{rule_id}/{case_name}")
    return {
        **case.model_dump(mode="json"),
        "pack_id": pack.manifest.id,
        "pack_version": pack.manifest.version,
        "pack_digest": pack.digest,
        "rule": pack.rules[rule_id].model_dump(mode="json"),
        "evaluators": [
            evaluator.model_dump(mode="json")
            for evaluator in pack.evaluators_for(case)
        ],
    }


def _require_pack(pack_id: str) -> LoadedPack:
    available = _packs()
    pack = available.get(pack_id)
    if pack is None:
        raise HTTPException(status_code=404, detail=f"unknown pack {pack_id}")
    return pack


def _pack_index(pack: LoadedPack) -> dict[str, object]:
    return {
        "id": pack.manifest.id,
        "version": pack.manifest.version,
        "digest": pack.digest,
        "title": pack.manifest.title,
        "required_capabilities": pack.manifest.required_capabilities,
        "rules": [
            {
                "id": rule.id,
                "title": rule.title,
                "description": rule.description,
                "cases": [
                    {
                        "id": case.id,
                        "title": case.title,
                        "description": case.description,
                    }
                    for case in pack.cases.values()
                    if rule.id in case.targets
                ],
            }
            for rule in pack.rules.values()
        ],
    }


def main() -> None:
    import uvicorn

    uvicorn.run(
        app,
        host="0.0.0.0",
        port=int(os.environ.get("PORT", "8091")),
    )

