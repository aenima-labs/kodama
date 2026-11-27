"""Listener bot for the live voice evaluation.

Joins a Kodama session's LiveKit room as the listener, keeps a microphone
track open (silence between utterances, as a real microphone sends), speaks a
prepared WAV when asked, and times what comes back over the data channel.

It runs inside the evaluation stack's Docker network so WebRTC media stays on
the bridge network. The evaluation runner on the host drives it over HTTP:

    POST   /rooms              {"url", "token"}            -> {"room_id"}
    POST   /rooms/{id}/say     {"wav_b64", "timeout_s"}    -> timings and outcome
    DELETE /rooms/{id}

Times are reported relative to the end of speech: the moment the last speech
frame has been played out of the bot's audio source, before the trailing
silence Kodama's voice activity detector waits for.
"""

from __future__ import annotations

import asyncio
import base64
import io
import json
import time
import uuid
import wave
from dataclasses import dataclass, field
from typing import Any

import numpy as np
from clips import clip_timeline
from fastapi import FastAPI, HTTPException
from livekit import rtc
from pydantic import BaseModel

RATE = 48000
FRAME_MS = 10
FRAME_SAMPLES = RATE * FRAME_MS // 1000
# Small source queue so capture_frame paces the feeder in real time and the
# recorded end of speech is at most this far ahead of what left the bot.
QUEUE_MS = 60
WAITING_NOTICE = "waiting in case"

app = FastAPI()


def _pcm48k(wav_bytes: bytes) -> np.ndarray:
    with wave.open(io.BytesIO(wav_bytes)) as w:
        if w.getsampwidth() != 2:
            raise ValueError("16-bit WAV required")
        rate, channels = w.getframerate(), w.getnchannels()
        samples = np.frombuffer(w.readframes(w.getnframes()), dtype=np.int16)
    if channels > 1:
        samples = samples.reshape(-1, channels).mean(axis=1).astype(np.int16)
    if rate == RATE:
        return samples
    n_out = round(len(samples) * RATE / rate)
    x_old = np.linspace(0.0, 1.0, num=len(samples), endpoint=False)
    x_new = np.linspace(0.0, 1.0, num=n_out, endpoint=False)
    return np.interp(x_new, x_old, samples.astype(np.float32)).astype(np.int16)


@dataclass
class Listener:
    room: rtc.Room
    source: rtc.AudioSource
    dtx: bool = False
    speech: asyncio.Queue[np.ndarray] = field(default_factory=asyncio.Queue)
    feeder: asyncio.Task[None] | None = None
    # Set by the feeder: wall-clock ns when the last speech frame played out.
    eos_ns: int | None = None
    speech_start_ns: int | None = None
    spoken: asyncio.Event = field(default_factory=asyncio.Event)
    inbox: asyncio.Queue[dict[str, Any]] = field(default_factory=asyncio.Queue)
    # One entry per audio clip of the reply, in the order they arrived. The
    # bot does not advertise a clip queue, so a reply is one clip; bundles
    # from the w003 branch with speech.clauses on have several.
    clips: list[dict[str, Any]] = field(default_factory=list)

    async def feed(self) -> None:
        silence = rtc.AudioFrame.create(RATE, 1, FRAME_SAMPLES)
        while True:
            try:
                pcm = self.speech.get_nowait()
            except asyncio.QueueEmpty:
                await self.source.capture_frame(silence)
                continue
            self.speech_start_ns = time.time_ns()
            for start in range(0, len(pcm), FRAME_SAMPLES):
                chunk = pcm[start : start + FRAME_SAMPLES]
                frame = rtc.AudioFrame.create(RATE, 1, FRAME_SAMPLES)
                buf = np.frombuffer(frame.data, dtype=np.int16)
                buf[:] = 0
                buf[: len(chunk)] = chunk
                await self.source.capture_frame(frame)
            await self.source.wait_for_playout()
            self.eos_ns = time.time_ns()
            self.spoken.set()

    def on_data(self, packet: rtc.DataPacket) -> None:
        now = time.time_ns()
        if packet.topic == "tts.audio":
            payload = bytes(packet.data)
            offset = int.from_bytes(payload[0:4], "big")
            total = int.from_bytes(payload[4:8], "big")
            body = payload[8:]
            clip = self.clips[-1] if self.clips else None
            if clip is None or clip["total"] != total or offset == 0 and clip.get("ready_ns"):
                clip = {"total": total, "parts": {}, "first_ns": now}
                self.clips.append(clip)
            clip["parts"][offset] = body
            if not clip.get("ready_ns") and sum(len(p) for p in clip["parts"].values()) >= total:
                clip["ready_ns"] = now
                self.inbox.put_nowait({"type": "tts.ready", "ns": now})
            return
        try:
            message = json.loads(bytes(packet.data))
        except ValueError:
            return
        if isinstance(message, dict):
            message["ns"] = now
            self.inbox.put_nowait(message)


rooms: dict[str, Listener] = {}


class Join(BaseModel):
    url: str
    token: str
    # Opus DTX stops sending packets while the microphone is silent. Kodama's
    # VAD counts end silence in received frames, so with DTX on its 900 ms
    # end-silence wait stretches to however long the comfort-noise packets
    # take. Off by default so the VAD sees the continuous stream it expects;
    # on reproduces what a LiveKit client with default publish options sends.
    dtx: bool = False


class Say(BaseModel):
    wav_b64: str
    timeout_s: float = 120.0


@app.get("/health")
async def health() -> dict[str, str]:
    return {"status": "ok"}


@app.post("/rooms")
async def join(body: Join) -> dict[str, Any]:
    room = rtc.Room()
    await room.connect(body.url, body.token, rtc.RoomOptions(auto_subscribe=True))
    source = rtc.AudioSource(RATE, 1, queue_size_ms=QUEUE_MS)
    track = rtc.LocalAudioTrack.create_audio_track("microphone", source)
    await room.local_participant.publish_track(
        track, rtc.TrackPublishOptions(source=rtc.TrackSource.SOURCE_MICROPHONE, dtx=body.dtx)
    )
    listener = Listener(room=room, source=source, dtx=body.dtx)
    room.on("data_received", listener.on_data)
    listener.feeder = asyncio.create_task(listener.feed())
    room_id = uuid.uuid4().hex
    rooms[room_id] = listener
    deadline = time.monotonic() + 30
    while not room.remote_participants:
        if time.monotonic() > deadline:
            raise HTTPException(504, "Kodama did not join the room")
        await asyncio.sleep(0.05)
    return {"room_id": room_id, "remote": sorted(room.remote_participants)}


@app.post("/rooms/{room_id}/say")
async def say(room_id: str, body: Say) -> dict[str, Any]:
    listener = rooms.get(room_id)
    if listener is None:
        raise HTTPException(404, "unknown room")
    wav_bytes = base64.b64decode(body.wav_b64)
    pcm = _pcm48k(wav_bytes)
    while not listener.inbox.empty():
        listener.inbox.get_nowait()
    listener.clips.clear()
    listener.spoken.clear()
    listener.eos_ns = None
    await listener.speech.put(pcm)
    await listener.spoken.wait()
    eos = listener.eos_ns or time.time_ns()

    timeline: list[dict[str, Any]] = []
    outcome = "timeout"
    heard, agent_text, last_notice = "", "", ""
    saw_thinking = False
    deadline = time.monotonic() + body.timeout_s
    while time.monotonic() < deadline:
        try:
            msg = await asyncio.wait_for(listener.inbox.get(), timeout=0.5)
        except TimeoutError:
            continue
        kind = msg.get("type")
        entry = {"t_ms": round((msg["ns"] - eos) / 1e6, 1), "type": kind}
        if kind == "agent.state":
            entry["state"] = msg.get("state")
        elif kind == "transcript":
            entry["role"] = msg.get("role")
            if msg.get("role") == "user":
                heard = " ".join(filter(None, [heard, str(msg.get("text") or "")]))
            elif msg.get("role") == "agent":
                agent_text = str(msg.get("text") or "")
        elif kind in {"agent.notice", "agent.error"}:
            entry["message"] = msg.get("message")
        elif kind == "agent.metrics":
            entry.update({k: v for k, v in msg.items() if k not in {"type", "ns"}})
        timeline.append(entry)

        if kind == "agent.error":
            outcome = "error"
            break
        if kind == "agent.notice":
            last_notice = str(msg.get("message") or "")
        if kind == "agent.state" and msg.get("state") != "listening":
            saw_thinking = True
        if kind == "agent.state" and msg.get("state") == "listening" and saw_thinking:
            if any(c.get("ready_ns") for c in listener.clips):
                outcome = "reply"
                break
            if WAITING_NOTICE not in last_notice.lower():
                outcome = "no_reply"
                break
            saw_thinking = False

    clips = clip_timeline(listener.clips, eos)
    first = clips[0] if clips else {}
    seconds = [c["audio_s"] for c in clips if c["audio_s"] is not None]
    return {
        "outcome": outcome,
        "speech_start_unix_ns": listener.speech_start_ns,
        "eos_unix_ns": eos,
        "speech_ms": round((eos - (listener.speech_start_ns or eos)) / 1e6, 1),
        "first_tts_chunk_ms": first.get("first_ms"),
        "tts_ready_ms": first.get("ready_ms"),
        "tts_audio_s": sum(seconds) if seconds else None,
        "clips": clips,
        "heard": heard,
        "agent_text": agent_text,
        "timeline": timeline,
        "queue_ms": QUEUE_MS,
        "dtx": listener.dtx,
    }


@app.delete("/rooms/{room_id}")
async def leave(room_id: str) -> dict[str, str]:
    listener = rooms.pop(room_id, None)
    if listener is None:
        raise HTTPException(404, "unknown room")
    if listener.feeder is not None:
        listener.feeder.cancel()
    await listener.room.disconnect()
    return {"status": "left"}
