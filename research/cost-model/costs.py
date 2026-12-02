"""Kodama cost model: fixed and marginal costs of a presence.

Reads inputs.yaml (prices, measured usage, assumptions) and prints the tables
in docs/07-cost-model.md. Run from the repo root:

    uv run python research/cost-model/costs.py            # all tables
    uv run python research/cost-model/costs.py --section hosted

Every number traces to inputs.yaml. Change an assumption there, not here.
"""

from __future__ import annotations

import argparse
import math
from dataclasses import dataclass
from pathlib import Path

import yaml

HERE = Path(__file__).resolve().parent
IN = yaml.safe_load((HERE / "inputs.yaml").read_text())
P = IN["prices"]
M = IN["measured"]
TURN = IN["turn"]
HOURS_PER_MONTH = 730
SECONDS_PER_MONTH = HOURS_PER_MONTH * 3600


def tok(model: str, uncached: float, cached: float, output: float, *, writes: bool = False) -> float:
    """USD for one call or a sum of calls. `writes` prices uncached input as
    Anthropic 5-minute cache writes (Kodama marks the system prompt, tools and
    last message for caching, so the new tail of every call is written)."""
    p = P["tokens"][model]
    inp = p.get("write", p["input"]) if writes else p["input"]
    return (uncached * inp + cached * p["cached"] + output * p["output"]) / 1e6


# ------------------------------------------------------------------ per call
CALL_INPUT = M["sonnet"]["input"] / M["sonnet"]["calls"]
CALL_CACHED_SHARE = M["sonnet"]["cached"] / M["sonnet"]["input"]
CALL_OUTPUT = M["sonnet"]["output"] / M["sonnet"]["calls"]
# Claude 4.7+ tokenizers count ~30% more tokens than OpenAI's and Google's for
# the same text (Anthropic pricing page). The measured shape is Sonnet 5's.
def tokenizer_factor(model: str) -> float:
    return 1.0 if model.startswith(("claude-sonnet-5", "claude-haiku-5")) else 1 / 1.3


def reply_call_usd(model: str) -> float:
    f = tokenizer_factor(model)
    inp = CALL_INPUT * f
    cached = inp * CALL_CACHED_SHARE
    return tok(model, inp - cached, cached, CALL_OUTPUT * f, writes=model.startswith("claude"))


def classifiers_per_turn() -> float:
    total = sum(
        tok(m, u["input"] - u["cached"], u["cached"], u["output"]) for m, u in M["classifiers"].items()
    )
    return total / M["listener_turns"]


def memorizer_per_session(model: str = "gemini-3.8-flash", input_tokens: float | None = None) -> float:
    n = TURN["memorizer_session_input"] if input_tokens is None else input_tokens
    c = n * TURN["memorizer_session_cached_share"]
    return tok(model, n - c, c, TURN["memorizer_session_output"])


def stt_per_turn(engine: str = "whisper-1") -> float:
    return TURN["listener_speech_s"] / 60 * P["stt"][engine]["per_minute"]


def tts_usd(chars: float, engine: str = "eleven_turbo_v2_5") -> float:
    return chars / 1000 * P["tts"][engine]["per_1k_chars"]


def livekit_per_minute() -> float:
    return 2 * P["livekit_cloud"]["webrtc_minute_overage"]


SECONDS_PER_TURN = (TURN["listener_speech_s"] + TURN["wait_s"] + TURN["pause_s"]
                    + TURN["answer_chars"] / TURN["chars_per_audio_second"])
TURNS_PER_MINUTE = 60 / SECONDS_PER_TURN
EMBED_PER_TURN = tok("text-embedding-3-small", M["embedding"]["input"] / M["listener_turns"], 0, 0)


@dataclass
class Engine:
    name: str
    answer: dict          # component -> USD per answer turn
    session: dict         # component -> USD per session (greeting, memorizer)
    note: str = ""
    tts: str = "eleven_turbo_v2_5"   # which TTS bills the answer["TTS"] line (plans apply to ElevenLabs)

    @property
    def answer_usd(self) -> float:
        return sum(self.answer.values())

    @property
    def session_usd(self) -> float:
        return sum(self.session.values())

    def minute_usd(self) -> float:
        return self.answer_usd * TURNS_PER_MINUTE + livekit_per_minute()

    def session_total(self, minutes: float) -> float:
        return self.session_usd + minutes * self.minute_usd()


def cascade(name: str, model: str, *, tts: str = "eleven_turbo_v2_5", stt: str = "whisper-1",
            memorizer: str = "gemini-3.8-flash", note: str = "") -> Engine:
    call = reply_call_usd(model)
    return Engine(
        name,
        answer={
            "reply model": call * TURN["answer_calls"],
            "gates": classifiers_per_turn(),
            "STT": stt_per_turn(stt),
            "TTS": tts_usd(TURN["answer_chars"], tts),
            "embeddings": EMBED_PER_TURN,
        },
        session={
            "greeting": call * TURN["greeting_calls"] + tts_usd(TURN["greeting_chars"], tts),
            "memorizer": memorizer_per_session(memorizer),
        },
        note=note,
        tts=tts,
    )


def live(turns_per_session: float) -> Engine:
    """Gemini 3.8 Live: one model hears, thinks and speaks. Measured on 4-turn
    sessions; Vertex re-bills the session context every turn, so the audio of
    earlier turns is charged again as input until compression caps it."""
    g = P["gemini_live"]
    per_turn_in = M["gemini_live"]["input"] / M["gemini_live"]["turns"]
    per_turn_out = M["gemini_live"]["output"] / M["gemini_live"]["turns"]
    audio_in = TURN["listener_speech_s"] * g["audio_tokens_per_second"]
    base = ((per_turn_in - audio_in) * g["text_input"] + audio_in * g["audio_input"]
            + per_turn_out * g["audio_output"]) / 1e6
    # Average re-billed history: half the session's earlier turns, audio in + out.
    history = (turns_per_session - 1) / 2 * (audio_in + per_turn_out) * g["audio_input"] / 1e6
    return Engine(
        f"Gemini 3.8 Live ({turns_per_session:.0f}-turn session)",
        answer={"Live model": base + history, "gates": classifiers_per_turn(), "embeddings": EMBED_PER_TURN},
        session={"greeting": base, "memorizer": memorizer_per_session()},
        note="us-central1 only: listener and donor content leaves the EU",
        tts="none",
    )


def hosted_engines() -> list[Engine]:
    typical_turns = IN["profiles"]["typical"]["minutes_per_session"] * TURNS_PER_MINUTE
    return [
        cascade("Cascade, Claude Sonnet 5 (today)", "claude-sonnet-5"),
        cascade("Cascade, Gemini 3.8 Flash (2027 price)", "gemini-3.8-flash"),
        cascade("Cascade, GPT-5.6 Luna", "gpt-5.6-luna"),
        cascade("Cascade, Claude Haiku 5.5", "claude-haiku-5-5"),
        live(typical_turns),
    ]


def eu_engines() -> list[Engine]:
    """Tier 1 (same providers, EU endpoints) and tier 2 (open models from an
    EU company). TTS stays at ElevenLabs list price: its EU residency is an
    Enterprise contract with no public price."""
    return [
        cascade("Sonnet 5 on Vertex EU", "claude-sonnet-5-eu", memorizer="gemini-3.8-flash-eu"),
        cascade("Gemini 3.8 Flash on Vertex EU", "gemini-3.8-flash-eu", memorizer="gemini-3.8-flash-eu"),
        cascade("GLM-5.3-Flash, Mistral EU", "glm-5.3-flash-mistral-eu", stt="voxtral-realtime-mistral-eu",
                memorizer="glm-5.3-flash-mistral-eu"),
        cascade("Mistral Small 4, Mistral EU", "mistral-small-4-mistral-eu", stt="voxtral-realtime-mistral-eu",
                memorizer="glm-5.3-flash-mistral-eu"),
    ]


# ------------------------------------------------------------------ fixed
def gcp_fixed() -> dict[str, float]:
    g = P["gcp_europe_west1"]
    vcpu, gib = 2 + 1, 2 + 0.25   # kodama-api 2 vCPU / 2 GiB + GMP collector sidecar 1 vCPU / 256 MiB
    run = (max(0, vcpu * SECONDS_PER_MONTH - g["run_free_vcpu_seconds"]) * g["run_vcpu_second"]
           + max(0, gib * SECONDS_PER_MONTH - g["run_free_gib_seconds"]) * g["run_gib_second"])
    return {
        "kodama-api (Cloud Run, 1 always-on instance, 3 vCPU incl. metrics sidecar)": run,
        "web apps (2 global HTTPS load balancers, 4 forwarding rules)": g["lb_first5_rules_hour"] * HOURS_PER_MONTH,
        "catalog (Cloud SQL db-f1-micro, 10 GB)": g["sql_f1_micro_month"] + 10 * g["sql_ssd_gib_month"],
        "platform + eval catalog (Cloud Run, scale to zero)": 5.0,
        "Artifact Registry (15.7 GiB)": 15.7 * g["artifact_registry_gib_month"],
        "Secret Manager, Prometheus, logging, storage": 5.0,
    }


def saas_fixed(livekit: str = "build", elevenlabs: str = "creator") -> dict[str, float]:
    return {
        f"LiveKit Cloud ({livekit})": P["livekit_cloud"]["plans"][livekit]["monthly"],
        f"ElevenLabs ({elevenlabs})": P["elevenlabs_plans"][elevenlabs]["monthly"],
        "Apple Developer Program": P["other_monthly"]["apple_developer"],
        "Google Workspace (2 users, EUR at ~1.05)": 2 * P["other_monthly"]["workspace_user_eur"] * 1.05,
    }


def evals_30d() -> float:
    return sum(tok(m, u["input"] - u["cached"], u["cached"], u["output"], writes=m.startswith("claude"))
               for m, u in M["evals_30d"].items())


# ------------------------------------------------------------------ output
def usd(x: float) -> str:
    if x == 0:
        return "0"
    if x < 0.0001:
        return "<$0.0001"
    if x < 0.01:
        return f"${x:.4f}"
    if x < 1:
        return f"${x:.3f}"
    if x < 100:
        return f"${x:,.2f}"
    return f"${x:,.0f}"


def table(head: list[str], rows: list[list[str]]) -> str:
    out = ["| " + " | ".join(head) + " |", "|" + "|".join("---" if i == 0 else "--:" for i in range(len(head))) + "|"]
    out += ["| " + " | ".join(r) + " |" for r in rows]
    return "\n".join(out)


def section_measured() -> None:
    print("### Measured per call (slush-aina, 14-16 Nov)\n")
    print(table(["", "value"], [
        ["Sonnet 5 input per call", f"{CALL_INPUT:,.0f} tokens ({CALL_CACHED_SHARE:.0%} cached)"],
        ["Sonnet 5 output per call", f"{CALL_OUTPUT:,.0f} tokens"],
        ["Calls per answer", f"{TURN['answer_calls']}"],
        ["Sonnet 5 USD per call", usd(reply_call_usd('claude-sonnet-5'))],
        ["Gates per listener turn", usd(classifiers_per_turn())],
        ["Memorizer per listener session, measured range",
         ", ".join(f"{d}: {v['input'] / v['sessions'] / 1000:,.0f}k in" for d, v in M["memorizer_per_session_by_day"].items())],
    ]))
    print()


def section_hosted() -> None:
    engines = hosted_engines()
    print("### Per answer turn, by component\n")
    comps = ["reply model", "Live model", "gates", "STT", "TTS", "embeddings"]
    rows = []
    for c in comps:
        if not any(c in e.answer for e in engines):
            continue
        rows.append([c] + [usd(e.answer[c]) if c in e.answer else "—" for e in engines])
    rows.append(["**answer turn**"] + [f"**{usd(e.answer_usd)}**" for e in engines])
    rows.append(["LiveKit per minute"] + [usd(livekit_per_minute()) for _ in engines])
    rows.append(["**per conversation minute**"] + [f"**{usd(e.minute_usd())}**" for e in engines])
    rows.append(["greeting (per session)"] + [usd(e.session["greeting"]) for e in engines])
    rows.append(["memorizer (per session)"] + [usd(e.session["memorizer"]) for e in engines])
    rows.append(["**10-minute session**"] + [f"**{usd(e.session_total(10))}**" for e in engines])
    print(table(["USD"] + [e.name for e in engines], rows))
    print(f"\n{TURNS_PER_MINUTE:.2f} answer turns a minute ({SECONDS_PER_TURN:.0f} s a turn).\n")

    print("### Per presence and month, listeners only\n")
    rows = []
    for pname, prof in IN["profiles"].items():
        minutes = prof["sessions"] * prof["minutes_per_session"]
        rows.append([f"{pname}: {prof['sessions']} sessions, {minutes} min"]
                    + [usd(prof["sessions"] * e.session_total(prof["minutes_per_session"])) for e in engines])
    print(table(["profile"] + [e.name for e in engines], rows))
    print()


def donor_build(model: str = "claude-sonnet-5") -> dict[str, float]:
    d = IN["donor"]
    speech_min = d["minutes_per_sitting"] * d["donor_speech_share"]
    call = reply_call_usd(model)
    c = d["compile_input"] * d["compile_cached_share"]
    per = {
        "interviewer model": d["interviewer_turns"] * TURN["answer_calls"] * call,
        "STT (donor speech)": speech_min * P["stt"]["whisper-1"]["per_minute"],
        "TTS (questions)": tts_usd(d["interviewer_turns"] * d["interviewer_chars"]),
        "memorizer compile": tok("gemini-3.8-flash", d["compile_input"] - c, c, d["compile_output"]),
        "LiveKit": d["minutes_per_sitting"] * livekit_per_minute(),
    }
    return per


def section_donor() -> None:
    d = IN["donor"]
    per = donor_build()
    rows = [[k, usd(v), usd(v * d["sittings"])] for k, v in per.items()]
    rows.append(["**total**", f"**{usd(sum(per.values()))}**", f"**{usd(sum(per.values()) * d['sittings'])}**"])
    print(f"### Building a presence: {d['sittings']} sittings of {d['minutes_per_sitting']} min (Sonnet 5 cascade)\n")
    print(table(["", "per sitting", f"{d['sittings']} sittings"], rows))
    print()


def section_fixed() -> None:
    gcp, saas = gcp_fixed(), saas_fixed()
    rows = [[k, usd(v)] for k, v in gcp.items()]
    rows.append(["**GCP, one environment**", f"**{usd(sum(gcp.values()))}**"])
    rows += [[k, usd(v)] for k, v in saas.items()]
    rows.append(["Evals on hosted models (last 30 days, realtime calls only)", usd(evals_30d())])
    total = sum(gcp.values()) + sum(saas.values()) + evals_30d()
    rows.append(["**Fixed, per month**", f"**{usd(total)}**"])
    print("### Fixed platform cost per month (hosted dev as deployed)\n")
    print(table(["", "USD a month"], rows))
    print()


SCALES = [10, 100, 1_000, 10_000]


def peak_concurrent(presences: int, profile: str = "typical") -> float:
    """Conversations at once in the evening peak hour, which carries
    `peak_hour_share` of a day's minutes (assumed)."""
    prof = IN["profiles"][profile]
    day_minutes = presences * prof["sessions"] * prof["minutes_per_session"] / 30
    return day_minutes * IN["load"]["peak_hour_share"] / 60


def livekit_plan(minutes: float) -> tuple[str, float]:
    """Cheapest plan for `minutes` conversation minutes (two participants)."""
    pm = 2 * minutes
    best = None
    for name, p in P["livekit_cloud"]["plans"].items():
        if p["overage"] is None and pm > p["webrtc_minutes"]:
            continue   # Build has no overage
        cost = p["monthly"] + max(0, pm - p["webrtc_minutes"]) * (p["overage"] or 0)
        if best is None or cost < best[1]:
            best = (name, cost)
    return best


def elevenlabs_plan(chars: float) -> tuple[str, float]:
    """Cheapest plan that covers `chars`; past Scale, the per-character price."""
    for name, p in P["elevenlabs_plans"].items():
        if name == "source":
            continue
        if chars <= p["chars"]:
            return name, p["monthly"]
    return "business+", tts_usd(chars)


def section_scale(engine_name: str = "Cascade, Claude Sonnet 5 (today)") -> None:
    e = next(x for x in hosted_engines() if x.name == engine_name)
    prof = IN["profiles"]["typical"]
    gcp = sum(gcp_fixed().values())
    rows = []
    for n in SCALES:
        minutes = n * prof["sessions"] * prof["minutes_per_session"]
        turns = minutes * TURNS_PER_MINUTE
        chars = turns * TURN["answer_chars"] + n * prof["sessions"] * TURN["greeting_chars"]
        lk_name, lk = livekit_plan(minutes)
        el_name, el = elevenlabs_plan(chars)
        # Usage cost without TTS and LiveKit, which the plans above cover.
        usage = n * prof["sessions"] * e.session_total(prof["minutes_per_session"])
        usage -= turns * e.answer.get("TTS", 0) + n * prof["sessions"] * tts_usd(TURN["greeting_chars"])
        usage -= minutes * livekit_per_minute()
        other = sum(v for k, v in saas_fixed().items() if not k.startswith(("LiveKit", "ElevenLabs"))) + evals_30d()
        conc = peak_concurrent(n)
        total = gcp + lk + el + other + usage
        rows.append([f"{n:,}", f"{minutes:,}", f"{conc:,.1f}", usd(gcp), f"{usd(lk)} ({lk_name})",
                     f"{usd(el)} ({el_name})", usd(other), usd(usage), f"**{usd(total)}**", usd(total / n)])
    print(f"### Scale, typical presences on {e.name}\n")
    print(table(["presences", "minutes", "peak at once", "GCP", "LiveKit", "ElevenLabs", "other fixed",
                 "models (usage)", "total a month", "per presence"], rows))
    print("\nGCP stays one instance in this table; whether it holds the peak is unmeasured.\n")


# ------------------------------------------------------------------ self-hosted
SH = IN.get("selfhost", {})


def busy_seconds_per_turn(gpu: dict) -> float:
    """GPU time one answer turn keeps a generation slot busy: per call, the
    uncached tail of the prompt is prefilled and the reply decoded."""
    uncached = CALL_INPUT / 1.3 * (1 - CALL_CACHED_SHARE)   # open-model tokenizer, measured cache share
    out = CALL_OUTPUT / 1.3
    per_call = uncached / gpu["prefill_tps"] + out / gpu["decode_tps_per_stream"]
    return TURN["answer_calls"] * per_call


def conversations_per_replica(gpu: dict) -> float:
    """Conversations at once one replica carries: its generation slots divided
    by the share of a turn each conversation keeps a slot busy."""
    duty = busy_seconds_per_turn(gpu) / SECONDS_PER_TURN
    return gpu["streams"] / duty


def presences_per_conversation(profile: str = "typical") -> float:
    return 1 / peak_concurrent(1, profile)


def replaced_usage_per_presence(engine: Engine, profile: str = "typical") -> float:
    """Hosted usage a self-hosted stack replaces: every model, STT and TTS
    call. LiveKit stays either way."""
    prof = IN["profiles"][profile]
    minutes = prof["sessions"] * prof["minutes_per_session"]
    return prof["sessions"] * engine.session_total(prof["minutes_per_session"]) - minutes * livekit_per_minute()


def selfhost_memorizer_per_presence(profile: str = "typical") -> float:
    """A self-hosted stack still sends the memorizer to an EU API: the compile
    needs a 100-300B MoE, more than one 96 GB card holds next to the reply model."""
    return IN["profiles"][profile]["sessions"] * memorizer_per_session(SH["memorizer_model"])


def replicas_needed(n: int, conv_per_replica: float, minimum: int, profile: str = "typical") -> int:
    return max(minimum, math.ceil(peak_concurrent(n, profile) / conv_per_replica))


def selfhost_month(n: int, opt: dict, profile: str = "typical") -> dict[str, float]:
    replicas = replicas_needed(n, conversations_per_replica(opt), SH["min_replicas"], profile)
    return {"replicas": replicas, "GPU": replicas * opt["usd_hour"] * HOURS_PER_MONTH,
            "memorizer API": n * selfhost_memorizer_per_presence(profile)}


def section_eu() -> None:
    engines = eu_engines()
    print("### Pinned to the EU, per answer turn and per presence\n")
    rows = []
    for c in ["reply model", "gates", "STT", "TTS"]:
        rows.append([c] + [usd(e.answer[c]) for e in engines])
    rows.append(["**answer turn**"] + [f"**{usd(e.answer_usd)}**" for e in engines])
    rows.append(["memorizer (per session)"] + [usd(e.session["memorizer"]) for e in engines])
    prof = IN["profiles"]["typical"]
    rows.append(["**typical presence, a month**"]
                + [f"**{usd(prof['sessions'] * e.session_total(prof['minutes_per_session']))}**" for e in engines])
    print(table(["USD"] + [e.name for e in engines], rows))
    print("\nTTS at ElevenLabs list price in every column; EU residency there is an Enterprise contract.\n")


def section_selfhost() -> None:
    sonnet, flash = (next(e for e in hosted_engines() if e.name.startswith(k))
                     for k in ("Cascade, Claude Sonnet 5", "Cascade, Gemini 3.8 Flash"))
    glm = eu_engines()[2]
    print("### Own GPUs in a cloud: one replica (gpt-oss-120b class, STT, TTS, gates on one RTX PRO 6000)\n")
    rows = []
    for key, opt in SH["options"].items():
        conv = conversations_per_replica(opt)
        fixed = SH["min_replicas"] * opt["usd_hour"] * HOURS_PER_MONTH
        be = [fixed / (replaced_usage_per_presence(e) - selfhost_memorizer_per_presence()) for e in (sonnet, flash, glm)]
        rows.append([opt["label"], usd(opt["usd_hour"] * HOURS_PER_MONTH), f"{conv:.0f}",
                     f"{conv * presences_per_conversation():,.0f}"] + [f"{x:,.0f}" for x in be])
    print(table(["machine", "one, a month", "conversations at once", "typical presences at peak",
                 f"break-even vs Sonnet 5 ({SH['min_replicas']} replicas)", "vs Flash 2027", "vs GLM-5.3-Flash, Mistral EU"], rows))
    print(f"\nGPU busy {busy_seconds_per_turn(SH['options']['gcp-g4-rtx-pro-6000']):.1f} s of a "
          f"{SECONDS_PER_TURN:.0f} s answer turn. Memorizer on {SH['memorizer_model']}: "
          f"{usd(memorizer_per_session(SH['memorizer_model']))} a session.\n")


def box_month_eur(box: dict) -> float:
    """Hardware ex VAT over `months` (the owning company reclaims VAT), plus
    electricity."""
    L = IN["local"]
    return ((box["eur"] + box["extras_eur"]) / (1 + L["vat"]) / L["months"]
            + box["kwh_year"] * L["eur_per_kwh"] / 12)


def first_audio_s(box: dict) -> float:
    """Seconds from the end of a question to the start of the spoken answer on
    one stream, with the presence's prefix already cached: every call prefills
    its uncached tail, and all but the last also generate their full output."""
    tail = CALL_INPUT / 1.3 * (1 - CALL_CACHED_SHARE)
    out = CALL_OUTPUT / 1.3
    return TURN["answer_calls"] * tail / box["prefill_tps"] + (TURN["answer_calls"] - 1) * out / box["tg_single"]


def section_local() -> None:
    L = IN["local"]
    eur_usd = SH["eur_usd"]
    sonnet = next(e for e in hosted_engines() if e.name.startswith("Cascade, Claude Sonnet 5"))
    hosted = replaced_usage_per_presence(sonnet)
    print(f"### A machine we buy: {L['months']} months, ex VAT, electricity at €{L['eur_per_kwh']:.2f}/kWh\n")
    rows = []
    for key, box in L["boxes"].items():
        month = box_month_eur(box)
        conv = conversations_per_replica(box)
        carry = conv * presences_per_conversation()
        rows.append([box["label"], f"€{box['eur'] + box['extras_eur']:,} incl. VAT", f"€{month:,.0f}",
                     f"{box['cold_25k_ttft_s']} s", f"{conv:.0f}", f"{carry:,.0f}",
                     f"€{month / carry:,.2f}" if carry >= 1 else "—",
                     f"{month * eur_usd / (hosted - selfhost_memorizer_per_presence()):,.0f}",
                     f"{month * eur_usd / (replaced_usage_per_presence(eu_engines()[2]) - selfhost_memorizer_per_presence()):,.0f}"])
    print(table(["machine", "bought for", "a month", "first word, cold 25k prompt", "conversations at once",
                 "typical presences it carries", "per presence when full", "hosted Sonnet 5 presences it equals",
                 "Mistral EU presences it equals"], rows))
    print(f"\nA family's own box serves one presence, so its whole monthly cost is that presence's: "
          f"compare with ${hosted:.2f} a month of hosted usage on Sonnet 5.\n")


def common_fixed(n: int, profile: str = "typical") -> float:
    """What every tier pays: GCP platform, LiveKit, Apple, Workspace, evals."""
    prof = IN["profiles"][profile]
    minutes = n * prof["sessions"] * prof["minutes_per_session"]
    other = sum(v for k, v in saas_fixed().items() if not k.startswith(("LiveKit", "ElevenLabs")))
    return sum(gcp_fixed().values()) + livekit_plan(minutes)[1] + other + evals_30d()


def hosted_tier_month(n: int, e: Engine, profile: str = "typical") -> float:
    prof = IN["profiles"][profile]
    sessions = n * prof["sessions"]
    minutes = sessions * prof["minutes_per_session"]
    turns = minutes * TURNS_PER_MINUTE
    chars = turns * TURN["answer_chars"] + sessions * TURN["greeting_chars"]
    usage = sessions * e.session_total(prof["minutes_per_session"])
    usage -= turns * e.answer["TTS"] + sessions * tts_usd(TURN["greeting_chars"]) + minutes * livekit_per_minute()
    return common_fixed(n, profile) + elevenlabs_plan(chars)[1] + usage


def section_tiers() -> None:
    sonnet = hosted_engines()[0]
    flash_eu, glm_eu = eu_engines()[1], eu_engines()[2]
    eur = SH["eur_usd"]
    boxes = IN["local"]["boxes"]
    office = boxes["rtx-pro-6000-maxq-2"]
    family = boxes["mac-studio-m5-ultra-96"]
    cols = [10, 100, 1_000, 10_000]
    rows = []

    def row(label, f):
        vals = [f(n) for n in cols]
        rows.append([label] + [f"{usd(v)} ({usd(v / n)})" for v, n in zip(vals, cols)])

    row("0. Today: Sonnet 5, ElevenLabs, US providers", lambda n: hosted_tier_month(n, sonnet))
    row("1. Gemini 3.8 Flash on Vertex EU", lambda n: hosted_tier_month(n, flash_eu))
    row("2. GLM-5.3-Flash from Mistral EU", lambda n: hosted_tier_month(n, glm_eu))
    for key in ("hetzner-gex63", "nebius-rtx-pro-6000", "gcp-g4-rtx-pro-6000"):
        opt = SH["options"][key]
        row(f"3. Own GPUs: {opt['label'].split(',')[0]}, {SH['min_replicas']}+ replicas",
            lambda n, opt=opt: common_fixed(n) + sum(v for k, v in selfhost_month(n, opt).items() if k != "replicas"))
    conv_office = conversations_per_replica(office)
    row("4. Our machine: 2x RTX PRO 6000 Max-Q, owned, pairs as needed",
        lambda n: common_fixed(n) + replicas_needed(n, conv_office, 1) * box_month_eur(office) * eur
        + n * selfhost_memorizer_per_presence())
    row("4. A Mac Studio M5 Ultra in every family's home",
        lambda n: common_fixed(n) + n * box_month_eur(family) * eur)
    print("### Every tier, typical presences: a month in total (per presence)\n")
    print(table(["tier"] + [f"{n:,} presences" for n in cols], rows))
    print("\nAll tiers carry the same platform cost (GCP, LiveKit, Apple, Workspace, evals). Tiers 3 and 4 run "
          "STT and TTS on their own GPUs and send the memorizer to Mistral EU. Engineering time is not priced.\n")


# ------------------------------------------------------------------ three setups at 1, 10, 100
ST = IN.get("setups", {})


def month_volume(n: int, profile: str = "typical") -> tuple[float, float, float, float]:
    """Sessions, conversation minutes, answer turns and spoken characters a month."""
    prof = IN["profiles"][profile]
    sessions = n * prof["sessions"]
    minutes = sessions * prof["minutes_per_session"]
    turns = minutes * TURNS_PER_MINUTE
    chars = turns * TURN["answer_chars"] + sessions * TURN["greeting_chars"]
    return sessions, minutes, turns, chars


def up_hours(sessions: float, window_min: float) -> float:
    """Hours a month that an instance which scales to zero is up. Each session
    keeps it up for `window_min` (start, conversation, idle tail). Sessions
    arrive at random within the active hours, so overlapping windows count once."""
    span = 30 * ST["active_hours_per_day"]
    return span * (1 - math.exp(-sessions * window_min / 60 / span))


def session_window(start_min: float, profile: str = "typical") -> float:
    return start_min + IN["profiles"][profile]["minutes_per_session"] + ST["idle_tail_min"]


def other_monthly() -> dict[str, float]:
    o = P["other_monthly"]
    return {"Apple Developer Program": o["apple_developer"],
            "Google Workspace (2 users)": 2 * o["workspace_user_eur"] * SH["eur_usd"]}


def platform_zero(n: int, *, voice: bool = True) -> dict[str, float]:
    """GCP once kodama-api scales to zero and the web apps lose their load
    balancers. kodama-api is billed only while up; `voice=False` is a control
    plane that carries no conversations (the home boxes)."""
    z = ST["platform_zero"]
    g = P["gcp_europe_west1"]
    out = {k: float(v) for k, v in z["idle"].items()}
    sessions = month_volume(n)[0] if voice else 0
    secs = up_hours(sessions, session_window(z["start_min"])) * 3600
    out["kodama-api while up"] = (
        max(0, z["vcpu"] * secs - g["run_free_vcpu_seconds"]) * g["run_vcpu_second"]
        + max(0, z["gib"] * secs - g["run_free_gib_seconds"]) * g["run_gib_second"])
    return out


def platform_month(n: int, state: str = "zero", *, voice: bool = True) -> float:
    """Control plane every setup needs, GCP plus Apple and Workspace. `today`
    is hosted dev as deployed; `zero` is the scaled-to-zero target."""
    gcp = sum(gcp_fixed().values()) if state == "today" else sum(platform_zero(n, voice=voice).values())
    return gcp + sum(other_monthly().values())


def third_party_month(n: int, e: Engine, state: str = "zero") -> dict[str, float]:
    """Setup 2 (and 3a): hosted kodama-api, models and speech bought per use."""
    sessions, minutes, turns, chars = month_volume(n)
    mps = IN["profiles"]["typical"]["minutes_per_session"]
    usage = sessions * e.session_total(mps) - minutes * livekit_per_minute()
    lines = {"platform": platform_month(n, state), "LiveKit Cloud plan": livekit_plan(minutes)[1]}
    if e.tts == "eleven_turbo_v2_5":
        usage -= turns * e.answer["TTS"] + sessions * tts_usd(TURN["greeting_chars"])
        lines["ElevenLabs plan"] = elevenlabs_plan(chars)[1]
    elif "free_chars_month" in P["tts"].get(e.tts, {}):
        usage -= tts_usd(min(chars, P["tts"][e.tts]["free_chars_month"]), e.tts)
    lines["models and speech, per use"] = usage
    return lines


def own_gpu_month(n: int, gpu_usd_hour: float, hours: float, state: str = "zero") -> dict[str, float]:
    """Setup 3b/3c: our own GPU runs the reply model, gates, STT and TTS; the
    memorizer goes to an open model on Vertex (its compile needs a bigger model
    than the card holds next to the reply model)."""
    sessions, minutes, _, _ = month_volume(n)
    return {"platform": platform_month(n, state), "LiveKit Cloud plan": livekit_plan(minutes)[1],
            "GPU": gpu_usd_hour * hours,
            "memorizer": sessions * memorizer_per_session(ST["own_memorizer_model"])}


def local_month(n: int, box: dict) -> dict[str, float]:
    """Setup 1: one box per family, no multitenancy; a control plane that
    carries no conversations, and a relay for listeners outside the home."""
    return {"platform (control plane only)": platform_month(n, "zero", voice=False),
            "relay and remote support": ST["local"]["relay_usd_month"],
            "boxes": n * box_month_eur(box) * SH["eur_usd"]}


def run_gpu_hour(kind: str) -> float:
    """A Cloud Run GPU instance an hour: the GPU plus the CPU and memory it must have."""
    g = P["gcp_europe_west1"]
    r = g["run_gpu"][kind]
    return r["usd_hour"] + 3600 * (r["vcpu"] * g["run_vcpu_second"] + r["gib"] * g["run_gib_second"])


def vertex_open_engine() -> Engine:
    v = ST["vertex_open"]
    return cascade(v["label"], v["reply_model"], stt=v["stt"], tts=v["tts"], memorizer=v["memorizer_model"])


def setup_rows() -> list[tuple[str, str, callable]]:
    """(setup, option, n -> dict of monthly lines), every option priced."""
    rows = []
    engines = {e.name: e for e in hosted_engines()}
    third = ST["third_party"]
    for label, model, tts in [(o["label"], o["model"], o.get("tts", "eleven_turbo_v2_5")) for o in third]:
        e = cascade(label, model, tts=tts)
        rows.append(("2", label, lambda n, e=e: third_party_month(n, e)))
    ve = vertex_open_engine()
    rows.append(("3", ve.name, lambda n, e=ve: third_party_month(n, e)))
    sessions_window = session_window(ST["gpu_start_min"])
    for g in ST["gpus"]:
        if g["mode"] == "scale_to_zero":
            rows.append(("3", g["label"], lambda n, g=g: own_gpu_month(
                n, run_gpu_hour(g["run_gpu"]), up_hours(month_volume(n)[0], sessions_window))))
        else:
            rows.append(("3", g["label"], lambda n, g=g: own_gpu_month(
                n, g["usd_hour"], g["replicas"] * HOURS_PER_MONTH)))
    for key in ST["local"]["boxes"]:
        box = IN["local"]["boxes"][key]
        rows.append(("1", box["label"], lambda n, box=box: local_month(n, box)))
    return rows


SETUP_SCALES = [1, 10, 100]
SETUP_NAMES = {
    "1": "1. A box in each family's home",
    "2": "2. Hosted, models from third parties",
    "3": "3. Hosted, only models we run (Vertex at most)",
}


def cell(lines: dict[str, float], n: int) -> str:
    t = sum(lines.values())
    return f"{usd(t)} ({usd(t / n)})"


def section_summary() -> None:
    rows = {label: (sid, f) for sid, label, f in setup_rows()}
    out = []
    for label in ST["summary"]:
        sid, f = rows[label]
        out.append([f"{sid}. {label}"] + [cell(f(n), n) for n in SETUP_SCALES])
    out.append(["Platform as deployed today instead (hosted rows)"]
               + [f"+{usd(platform_month(1, 'today') - platform_month(n))}" for n in SETUP_SCALES])
    print("### Three setups, typical presences: a month in total (per presence)\n")
    print(table(["setup and option"] + [f"{n} presence{'s' if n > 1 else ''}" for n in SETUP_SCALES], out))
    print()


def section_platform() -> None:
    print("### Platform: hosted dev as deployed, and scaled to zero (target)\n")
    today = list(gcp_fixed().items())
    idle = list(ST["platform_zero"]["idle"].items())
    up = " / ".join(usd(platform_zero(n)["kodama-api while up"]) for n in SETUP_SCALES)
    rows = [[today[0][0], usd(today[0][1]), f"billed while up: {up}"]]
    rows += [[k, usd(v), f"{usd(z)} ({note.strip()})"] for (k, v), (note, z) in zip(today[1:], idle)]
    rows += [[k, usd(v), usd(v)] for k, v in other_monthly().items()]
    rows.append(["**platform**", f"**{usd(platform_month(1, 'today'))}**",
                 "**" + " / ".join(usd(platform_month(n)) for n in SETUP_SCALES) + "**"])
    print(table(["USD a month", "as deployed, at any size", "scaled to zero, at 1 / 10 / 100 presences"], rows))
    sw = session_window(ST["platform_zero"]["start_min"])
    print(f"\nScaled to zero, each session keeps kodama-api up for {sw:.0f} minutes "
          f"({ST['platform_zero']['vcpu']} vCPU); with overlaps that is "
          + ", ".join(f"{up_hours(month_volume(n)[0], sw):.0f} h a month at {n}" for n in SETUP_SCALES)
          + ". Evals are left out: development, not presences.\n")


def section_setups() -> None:
    rows = setup_rows()
    for sid, name in sorted(SETUP_NAMES.items()):
        print(f"### {name}: a month in total (per presence)\n")
        out = []
        for s, label, f in rows:
            if s != sid:
                continue
            out.append([label] + [cell(f(n), n) for n in SETUP_SCALES])
        print(table(["option"] + [f"{n} presence{'s' if n > 1 else ''}" for n in SETUP_SCALES], out))
        print()
    print("Platform scaled to zero in every row. As deployed today, add "
          + ", ".join(f"{usd(platform_month(1, 'today') - platform_month(n))} at {n}" for n in SETUP_SCALES)
          + " (hosted setups; a home box needs only the control plane).\n")
    # Breakdown of one option per setup at 10 presences
    print("### Where the money goes, 10 presences\n")
    picks = ST["breakdown"]
    out = []
    for s, label, f in rows:
        if label in picks:
            lines = f(10)
            out.append([label, "; ".join(f"{k} {usd(v)}" for k, v in lines.items()), usd(sum(lines.values()))])
    print(table(["option", "lines", "total"], out))
    print()


def section_gpu_hours() -> None:
    sw = session_window(ST["gpu_start_min"])
    print(f"GPU scaled to zero: a {sw:.0f}-minute window per session; up "
          + ", ".join(f"{up_hours(month_volume(n)[0], sw):.0f} h a month at {n}" for n in SETUP_SCALES) + ". "
          + "An instance an hour: " + ", ".join(f"{k} {usd(run_gpu_hour(k))}" for k in P["gcp_europe_west1"]["run_gpu"])
          + ".\n")


def section_boxes() -> None:
    L = IN["local"]
    print(f"### Boxes for one family: {L['months']} months, ex VAT, electricity at €{L['eur_per_kwh']:.2f}/kWh\n")
    rows = []
    for key in ST["local"]["boxes"]:
        b = L["boxes"][key]
        rows.append([b["label"], f"€{b['eur']:,}", f"€{(b['eur'] + b['extras_eur']) / (1 + L['vat']):,.0f}",
                     f"€{box_month_eur(b):,.0f}", f"{usd(box_month_eur(b) * SH['eur_usd'])}",
                     f"{b['prefill_tps']:,} / {b['tg_single']}", f"{first_audio_s(b):.0f} s"])
    print(table(["box", "shop price incl. VAT", "with UPS and backup disk, ex VAT", "a month", "a month, USD",
                 "prompt reading / writing, tokens/s", "first word of an answer (prefix cached)"], rows))
    print(f"\nToday's hosted cascade starts answering 3.6-11.5 s after the question (21-gemini-live.md).\n")


SECTIONS = {
    "measured": section_measured,
    "hosted": section_hosted,
    "donor": section_donor,
    "fixed": section_fixed,
    "scale": section_scale,
    "eu": section_eu,
    "selfhost": section_selfhost,
    "local": section_local,
    "tiers": section_tiers,
    "platform": section_platform,
    "setups": section_setups,
    "gpuhours": section_gpu_hours,
    "boxes": section_boxes,
    "summary": section_summary,
}

if __name__ == "__main__":
    ap = argparse.ArgumentParser()
    ap.add_argument("--section", choices=sorted(SECTIONS), action="append")
    args = ap.parse_args()
    for name in args.section or list(SECTIONS):
        SECTIONS[name]()
