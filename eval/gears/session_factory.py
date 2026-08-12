"""HTTP bootstrap for eval trials: clone → session → preserve|purge."""

from __future__ import annotations

import os
from dataclasses import dataclass
from datetime import datetime, timezone
from typing import Any

import httpx


@dataclass
class SessionHandle:
    """Credentials for joining a LiveKit room as the eval participant."""

    url: str
    token: str
    session_id: str
    identity: str
    presence_slug: str


class SessionFactory:
    """Owns eval trial HTTP lifecycle. Room I/O stays in RoomTransport."""

    def __init__(
        self,
        *,
        api_base: str,
        eval_token: str,
        preserve: bool = False,
        timeout_s: float = 60.0,
    ) -> None:
        self._api_base = api_base.rstrip("/") + "/"
        self._eval_token = eval_token
        self._preserve = preserve
        self._timeout_s = timeout_s
        self._trial_slug: str | None = None
        self._client = httpx.AsyncClient(
            base_url=self._api_base,
            headers={"Authorization": f"Bearer {eval_token}"},
            timeout=timeout_s,
        )

    @classmethod
    def from_env(cls) -> SessionFactory:
        api_base = os.environ.get("KODAMA_API_URL", "http://127.0.0.1:8080")
        eval_token = os.environ.get("KODAMA_EVAL_TOKEN", "dev-eval-token")
        preserve = os.environ.get("EVAL_PRESERVE", "").lower() in ("1", "true", "yes")
        return cls(api_base=api_base, eval_token=eval_token, preserve=preserve)

    def set_preserve(self, preserve: bool) -> None:
        self._preserve = preserve

    async def aclose(self) -> None:
        await self._client.aclose()

    async def create(self, fixture: dict[str, Any]) -> SessionHandle:
        source = (
            fixture.get("source_presence_slug")
            or _slug_from_wiki_snapshot(fixture.get("wiki_snapshot"))
            or "donor-elias"
        )
        task_id = fixture.get("id", "trial")
        stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
        slug = f"eval-{task_id}-{stamp}".replace("_", "-")[:80]

        trial = await self._client.post(
            "/v1/eval/trials",
            json={
                "source_presence_slug": source,
                "slug": slug,
                "display_name": f"Eval: {task_id}",
            },
        )
        trial.raise_for_status()
        body = trial.json()
        self._trial_slug = body["presence_slug"]

        identity = f"eval-{task_id}"[:64]
        session = await self._client.post(
            "/v1/sessions",
            json={
                "presence_slug": self._trial_slug,
                "identity": identity,
                "text_mode": True,
            },
        )
        session.raise_for_status()
        sbody = session.json()
        return SessionHandle(
            url=sbody["livekit_url"],
            token=sbody["livekit_token"],
            session_id=sbody["session_id"],
            identity=sbody.get("identity") or identity,
            presence_slug=self._trial_slug,
        )

    async def finish(self, *, preserve: bool | None = None) -> None:
        keep = self._preserve if preserve is None else preserve
        slug = self._trial_slug
        self._trial_slug = None
        if keep or not slug:
            return
        resp = await self._client.delete(f"/v1/eval/trials/{slug}")
        if resp.status_code not in (204, 404):
            resp.raise_for_status()


def _slug_from_wiki_snapshot(snap: str | None) -> str | None:
    if not snap:
        return None
    # e.g. data/wiki-starter/donor-elias → donor-elias
    return snap.rstrip("/").split("/")[-1]
