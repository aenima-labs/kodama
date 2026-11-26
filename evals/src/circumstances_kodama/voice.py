"""Kodama subject plugin for spoken trials.

Same contract as :class:`KodamaSubjectPlugin`, but the trial runs in a voice
session. A listener bot (``evals/recall/listener``) joins the session's
LiveKit room, keeps a microphone track open and plays the case's prepared
final utterance; Kodama hears it through its own VAD, Whisper and end-of-turn
check, replies, and synthesises the reply with Piper. The lead-in is still
written as ``scripted`` turns, as in text mode.

Per trial it records, besides what the text plugin records:

- what Whisper heard (``kodama.heard``),
- times measured at the listener, from the end of speech: first and last
  chunk of Kodama's reply audio (``voice.eos_to_first_audio_ms``,
  ``voice.eos_to_audio_ready_ms``), and the reply's playback length,
- Kodama's own span durations for that turn (``kodama.spans_ms``), from which
  speech-to-text, the end-of-turn check, the model calls and text-to-speech
  can be read.

A Kodama client plays a reply once all its chunks have arrived, so
``voice.eos_to_audio_ready_ms`` is the silence the listener hears.
"""

from __future__ import annotations

import base64
import hashlib
import uuid
from collections import defaultdict
from collections.abc import Sequence
from pathlib import Path
from typing import Any

import httpx
from circumstances.models import (
    Action,
    Event,
    MessageAction,
    MessageEvent,
    MetricEvent,
    ObservationEvent,
    PluginDescriptor,
    TrialSpec,
)

from .plugin import (
    KodamaSubjectPlugin,
    KodamaTrialSession,
    _events_from_turn,
    _patches,
    _play_history,
    _raise,
    _wait_embedded,
)


class KodamaVoiceTrialSession(KodamaTrialSession):
    def __init__(
        self,
        *,
        listener: httpx.AsyncClient,
        room_id: str,
        pack_root: Path,
        **kwargs: Any,
    ) -> None:
        super().__init__(**kwargs)
        self.listener = listener
        self.room_id = room_id
        self.pack_root = pack_root

    async def execute(self, action: Action, *, timeout_s: float) -> Sequence[Event]:
        if not isinstance(action, MessageAction) or action.role != "user":
            raise TypeError("a voice trial speaks authored user messages only")
        voice = self.trial.case.fixture.config.get("voice") or {}
        audio_path = self.pack_root / str(voice.get("final_audio") or "")
        audio = audio_path.read_bytes()
        if hashlib.sha256(audio).hexdigest() != voice.get("final_audio_sha256"):
            raise ValueError(f"{audio_path.name}: audio does not match the pack's hash")

        before = await self._user_turn_ids()
        spoken = await self.listener.post(
            f"/rooms/{self.room_id}/say",
            json={"wav_b64": base64.b64encode(audio).decode(), "timeout_s": timeout_s},
            timeout=timeout_s + 30,
        )
        _raise(spoken)
        heard = spoken.json()

        turn = await self._new_user_turn(before)
        if turn is None:
            events: list[Event] = [MessageEvent(sequence=0, role="user", content=action.content)]
        else:
            events = _events_from_turn(turn, user_text=action.content)
        events.extend(_voice_events(heard, turn))
        if turn is not None and turn.get("turn_id"):
            spans, record = await self._turn_trace(str(turn["turn_id"]))
            events.append(ObservationEvent(sequence=0, name="kodama.spans_ms", value=spans))
            events.extend(_record_events(record))
        return events

    async def _session(self) -> dict[str, Any]:
        response = await self.client.get(f"/v1/sessions/{self.session_id}")
        _raise(response)
        return response.json()

    async def _user_turn_ids(self) -> set[str]:
        doc = await self._session()
        return {str(t.get("turn_id")) for t in doc.get("turns") or []}

    async def _new_user_turn(self, before: set[str]) -> dict[str, Any] | None:
        doc = await self._session()
        fresh = [
            t
            for t in doc.get("turns") or []
            if str(t.get("turn_id")) not in before and t.get("kind") in {"", "user", None}
        ]
        return fresh[-1] if fresh else None

    async def _turn_trace(self, turn_id: str) -> tuple[dict[str, float], dict[str, Any] | None]:
        """Span durations of a turn and the turn's record.

        The record is the output of the span ``kodama.turn.record``: the
        recall record and every step time, the time to first audio included.
        The turn document is stored before the reply is spoken, so that time
        is only here.
        """
        response = await self.client.get(f"/v1/sessions/{self.session_id}/traces")
        _raise(response)
        return _trace_summary(response.json().get("traces") or [], turn_id)

    async def close(self) -> None:
        if self.closed:
            return
        try:
            response = await self.listener.delete(f"/rooms/{self.room_id}")
            if response.status_code not in {200, 404}:
                _raise(response)
        finally:
            await self.listener.aclose()
            await super().close()


class KodamaVoiceSubjectPlugin(KodamaSubjectPlugin):
    descriptor = PluginDescriptor(
        id="kodama.voice",
        version="1",
        capabilities=["message.text", "kodama.memorome", "kodama.voice"],
    )

    def __init__(
        self,
        *,
        pack_root: Path,
        listener_url: str = "http://127.0.0.1:18090",
        livekit_url: str = "ws://livekit:7880",
        dtx: bool = False,
        **kwargs: Any,
    ) -> None:
        """listener_url is the bot's HTTP address as seen from this process;
        livekit_url is LiveKit's address as seen from the bot, inside the
        evaluation stack's network. dtx publishes the bot's microphone with
        Opus DTX (silence not sent), as a LiveKit client with default publish
        options does; see listener/bot.py."""
        super().__init__(**kwargs)
        self.pack_root = pack_root
        self.listener_url = listener_url
        self.livekit_url = livekit_url
        self.dtx = dtx

    async def prepare(self, trial: TrialSpec) -> KodamaVoiceTrialSession:
        fixture = trial.case.fixture
        if fixture.type != "kodama.memorome":
            raise ValueError(f"Kodama requires fixture type kodama.memorome, got {fixture.type}")
        memorome = fixture.config.get("memorome")
        if not isinstance(memorome, str) or not memorome:
            raise ValueError("Kodama fixture requires config.memorome")
        if not isinstance(fixture.config.get("voice"), dict):
            raise ValueError("a voice trial needs fixture.config.voice (recall/voice_pack.py)")
        client = httpx.AsyncClient(
            base_url=self.api_url.rstrip("/"),
            headers={"Authorization": f"Bearer {self.token}"},
            timeout=130,
        )
        listener = httpx.AsyncClient(base_url=self.listener_url, timeout=130)
        try:
            slug = f"eval-{uuid.uuid4().hex}"
            trial_body: dict[str, Any] = {
                "memorome_slug": memorome,
                "slug": slug,
                "patches": _patches(fixture.config.get("patches", [])),
            }
            settings_id = fixture.config.get("settings_id") or self.settings_id
            if isinstance(settings_id, str) and settings_id:
                trial_body["settings_id"] = settings_id
            created = await client.post("/v1/eval/trials", json=trial_body)
            _raise(created)
            presence_slug = str(created.json()["presence_slug"])
            if fixture.config.get("wait_embedded"):
                await _wait_embedded(client, presence_slug)
            # quiet: no spoken greeting, so the conversation holds only the
            # scripted lead-in and the measured turn, as in text mode.
            session = await client.post(
                "/v1/sessions",
                json={
                    "presence_slug": presence_slug,
                    "identity": f"eval-{uuid.uuid4().hex[:20]}",
                    "audio": True,
                    "quiet": True,
                },
            )
            _raise(session)
            created_session = session.json()
            if created_session.get("text_mode"):
                raise RuntimeError("Kodama opened a text session; the backend predates eval audio")
            session_id = str(created_session["session_id"])
            joined_room = await listener.post(
                "/rooms",
                json={
                    "url": self.livekit_url,
                    "token": created_session["livekit_token"],
                    "dtx": self.dtx,
                },
            )
            _raise(joined_room)
            room_id = str(joined_room.json()["room_id"])
            joined = await client.post(f"/v1/sessions/{session_id}/join")
            _raise(joined)
            await _play_history(client, session_id, fixture.config)
            return KodamaVoiceTrialSession(
                listener=listener,
                room_id=room_id,
                pack_root=self.pack_root,
                client=client,
                trial=trial,
                session_id=session_id,
                presence_slug=presence_slug,
                simulator_client=None,
                simulator_model="",
            )
        except BaseException:
            await listener.aclose()
            await client.aclose()
            raise


def _voice_events(heard: dict[str, Any], turn: dict[str, Any] | None) -> list[Event]:
    events: list[Event] = [
        ObservationEvent(sequence=0, name="kodama.voice_outcome", value=heard.get("outcome")),
        ObservationEvent(
            sequence=0,
            name="kodama.heard",
            value=str((turn or {}).get("user") or heard.get("heard") or ""),
        ),
        ObservationEvent(sequence=0, name="kodama.voice_timeline", value=heard.get("timeline") or []),
        ObservationEvent(sequence=0, name="kodama.voice_dtx", value=bool(heard.get("dtx"))),
        # The reply's audio clips as the listener received them.
        ObservationEvent(sequence=0, name="kodama.voice_clips", value=heard.get("clips") or []),
    ]
    speech = (turn or {}).get("speech")
    if isinstance(speech, dict):
        events.append(ObservationEvent(sequence=0, name="kodama.speech", value=speech))
    for name, key, unit in (
        ("voice.speech_ms", "speech_ms", "ms"),
        ("voice.eos_to_first_audio_ms", "first_tts_chunk_ms", "ms"),
        ("voice.eos_to_audio_ready_ms", "tts_ready_ms", "ms"),
        ("voice.reply_audio_s", "tts_audio_s", "s"),
    ):
        value = heard.get(key)
        if isinstance(value, (int, float)):
            events.append(MetricEvent(sequence=0, name=name, value=float(value), unit=unit))
    return events


TURN_RECORD_SPAN = "kodama.turn.record"


def _trace_summary(
    traces: list[dict[str, Any]], turn_id: str
) -> tuple[dict[str, float], dict[str, Any] | None]:
    totals: dict[str, float] = defaultdict(float)
    record: dict[str, Any] | None = None
    for trace in traces:
        if trace.get("turn_id") != turn_id:
            continue
        for span in trace.get("spans") or []:
            start, end = span.get("start_unix_nano"), span.get("end_unix_nano")
            if isinstance(start, int) and isinstance(end, int) and end >= start:
                totals[str(span.get("name"))] += (end - start) / 1e6
            if span.get("name") == TURN_RECORD_SPAN and isinstance(span.get("output"), dict):
                record = span["output"]
    return {name: round(ms, 1) for name, ms in sorted(totals.items())}, record


def _record_events(record: dict[str, Any] | None) -> list[Event]:
    """Kodama's own record of a spoken turn, as measured on the server.

    ``server.first_audio_ms`` counts from the moment the VAD handed the
    utterance over, which is the end of speech plus the VAD's end-silence
    wait. The listener bot's ``voice.eos_to_first_audio_ms`` counts from the
    true end of speech, so the two differ by about that wait.
    """
    if not isinstance(record, dict):
        return []
    events: list[Event] = [ObservationEvent(sequence=0, name="kodama.turn_record", value=record)]
    timing = record.get("timing")
    if isinstance(timing, dict):
        for key, name in (
            ("first_audio_ms", "server.first_audio_ms"),
            ("reply_audio_ms", "server.reply_audio_ms"),
            ("speak_ms", "server.speak_ms"),
        ):
            value = timing.get(key)
            if isinstance(value, (int, float)) and value > 0:
                events.append(MetricEvent(sequence=0, name=name, value=float(value), unit="ms"))
    return events
