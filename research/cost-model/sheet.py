"""Build the cost sheet: research/cost-model/kodama-costs.xlsx.

A spreadsheet version of costs.py with every input editable and every result a
formula, plus margins against the INSEAD deck's prices. The workbook was
imported into the "Kodama Presence Economics" Sheet
(https://claude.ai/artifact/2F8J9cweQFuaYcapMEP44z, linked from
docs/07-cost-model.md). After the import, the Sheet got through its connector:
dropdowns on Inputs!B37 and Units C, D, F and O; a checkbox on Inputs!B10;
saved defaults on every input; and four charts on Summary that read the Charts
sheet. A rebuild imports as new sheets, so change the live Sheet in place
unless you start a new one. Checked against costs.py at 1, 10 and 100
presences (all 39 totals equal, with --fx 1.05).

    uv run --with openpyxl python research/cost-model/sheet.py [--fx 1.05] [--out PATH]

`--fx 1.05` writes the exchange rate costs.py uses, to check the sheet against it.
"""

from __future__ import annotations

import argparse
from pathlib import Path

import yaml
from openpyxl import Workbook
from openpyxl.styles import Alignment, Font, PatternFill
from openpyxl.workbook.defined_name import DefinedName

HERE = Path(__file__).resolve().parent
IN = yaml.safe_load((HERE / "inputs.yaml").read_text())
P = IN["prices"]

EUR0 = '"€"#,##0;[Red]-"€"#,##0'
EUR2 = '"€"#,##0.00;[Red]-"€"#,##0.00'
USD2 = '"$"#,##0.00'
USD4 = '"$"#,##0.0000'
USD6 = '"$"#,##0.000000'
PCT0 = "0%;[Red]-0%"
PCT1 = "0.0%"
INT = "#,##0"
DEC1 = "#,##0.0"
DEC2 = "#,##0.00"

BLUE = Font(color="1D4ED8")
BOLD = Font(bold=True)
TITLE = Font(bold=True, size=14)
SECTION = Font(bold=True, size=11)
INPUT_FILL = PatternFill("solid", fgColor="EEF4FB")
HEAD_FILL = PatternFill("solid", fgColor="F3F3F3")
WRAP = Alignment(wrap_text=True, vertical="top")

GRID = [1, 2, 3, 5, 7, 10, 15, 20, 30, 50, 75, 100, 150, 200, 300, 500, 750, 1000, 1500, 2000]
YEARS = [2027, 2028, 2029, 2030, 2031]

# (short label, setup, reply model, memorizer model, STT $/min name, TTS kind, TTS $/1k name, free chars,
#  GPU kind, machines, box key, where it runs)
OPTIONS = [
    ("Sonnet 5 (today)", 2, "claude-sonnet-5", "gemini-3.8-flash (2027)", "WhisperMin", "ElevenLabs plan", None, 0,
     None, 0, None, "Anthropic, Google (global), OpenAI, ElevenLabs, LiveKit Cloud"),
    ("Gemini 3.8 Flash", 2, "gemini-3.8-flash (2027)", "gemini-3.8-flash (2027)", "WhisperMin", "ElevenLabs plan", None, 0,
     None, 0, None, "Google (global), OpenAI, ElevenLabs, LiveKit Cloud"),
    ("Haiku 5.5", 2, "claude-haiku-5-5", "gemini-3.8-flash (2027)", "WhisperMin", "ElevenLabs plan", None, 0,
     None, 0, None, "Anthropic, Google, OpenAI, ElevenLabs, LiveKit Cloud"),
    ("GLM-5.3-Flash via OpenRouter", 2, "glm-5.3-flash (OpenRouter)", "gemini-3.8-flash (2027)", "WhisperMin",
     "ElevenLabs plan", None, 0, None, 0, None, "OpenRouter and its provider, Google, OpenAI, ElevenLabs"),
    ("Haiku 5.5 + OpenAI TTS", 2, "claude-haiku-5-5", "gemini-3.8-flash (2027)", "WhisperMin", "per use",
     "OpenAiTts1k", 0, None, 0, None, "Anthropic, Google, OpenAI, LiveKit Cloud"),
    ("Open models on Vertex", 3, "gpt-oss-120b (Vertex)", "deepseek-v4.1-flash (Vertex)", "GoogleSttMin", "per use",
     "ChirpTts1k", "ChirpFree", None, 0, None, "Google only; models on global or US endpoints"),
    ("Own GPU, scale to zero (RTX PRO 6000)", 3, "on our GPU", "deepseek-v4.1-flash (Vertex)", None, "own hardware",
     None, 0, "rtx", 1, None, "Our GPU in europe-west4; memorizer on Vertex"),
    ("Own GPU, scale to zero (L4)", 3, "on our GPU", "deepseek-v4.1-flash (Vertex)", None, "own hardware", None, 0,
     "l4", 1, None, "Our GPU in europe-west1; a ~30B model at most"),
    ("Own GPU, always on", 3, "on our GPU", "deepseek-v4.1-flash (Vertex)", None, "own hardware", None, 0,
     "gce", 1, None, "Our GPU on Compute Engine, 1-year commitment"),
    ("Own GPU, always on, two machines", 3, "on our GPU", "deepseek-v4.1-flash (Vertex)", None, "own hardware", None, 0,
     "gce", 2, None, "Two machines, for redundancy"),
    ("Mac Studio at home", 1, "on the box", "on the box", None, "own hardware", None, 0,
     None, 0, "mac-studio-m5-ultra-96", "Nothing leaves the house"),
    ("GX10 (DGX Spark class) at home", 1, "on the box", "on the box", None, "own hardware", None, 0,
     None, 0, "dgx-spark-gx10", "Nothing leaves the house"),
    ("Strix Halo at home", 1, "on the box", "on the box", None, "own hardware", None, 0,
     None, 0, "strix-halo-128", "Nothing leaves the house; ~20 s to start an answer"),
]
# The options the summary charts show.
CHART_OPTIONS = ["Sonnet 5 (today)", "Haiku 5.5 + OpenAI TTS", "Open models on Vertex",
                 "Own GPU, scale to zero (RTX PRO 6000)", "Own GPU, always on", "GX10 (DGX Spark class) at home"]
SHORT = {"Sonnet 5 (today)": "Sonnet 5 (today)", "Haiku 5.5 + OpenAI TTS": "Haiku 5.5 + OpenAI TTS",
         "Open models on Vertex": "Vertex open models", "Own GPU, scale to zero (RTX PRO 6000)": "Own GPU, scale to zero",
         "Own GPU, always on": "Own GPU, always on", "GX10 (DGX Spark class) at home": "GX10 at home"}
# Pairs for "from how many presences is A cheaper than B".
PAIRS = [
    ("Own GPU, scale to zero (RTX PRO 6000)", "Sonnet 5 (today)"),
    ("Own GPU, always on", "Sonnet 5 (today)"),
    ("Own GPU, always on", "Own GPU, scale to zero (RTX PRO 6000)"),
    ("Own GPU, always on", "Open models on Vertex"),
    ("Own GPU, scale to zero (RTX PRO 6000)", "Haiku 5.5 + OpenAI TTS"),
    ("Own GPU, scale to zero (L4)", "Haiku 5.5 + OpenAI TTS"),
    ("Open models on Vertex", "Sonnet 5 (today)"),
    ("GX10 (DGX Spark class) at home", "Sonnet 5 (today)"),
]

MODELS = [  # name, input, cached, cache write (Kodama writes the cache on Claude), output, tokenizer factor, source
    ("claude-sonnet-5", "claude-sonnet-5", 1.0),
    ("claude-haiku-5-5", "claude-haiku-5-5", 1.0),
    ("gemini-3.8-flash (2027)", "gemini-3.8-flash", 1 / 1.3),
    ("gemini-3.8-flash (2026)", "gemini-3.8-flash-2026", 1 / 1.3),
    ("glm-5.3-flash (OpenRouter)", "glm-5.3-flash-openrouter", 1 / 1.3),
    ("gpt-oss-120b (Vertex)", "gpt-oss-120b-vertex", 1 / 1.3),
    ("deepseek-v4.1-flash (Vertex)", "deepseek-v4.1-flash-vertex", 1 / 1.3),
]


class Book:
    def __init__(self) -> None:
        self.wb = Workbook()
        self.names: dict[str, str] = {}

    def name(self, name: str, ws, cell: str) -> None:
        ref = f"'{ws.title}'!${cell[0] if cell[1].isdigit() else cell[:2]}${cell.lstrip('ABCDEFGHIJKLMNOPQRSTUVWXYZ')}"
        col = "".join(ch for ch in cell if ch.isalpha())
        row = "".join(ch for ch in cell if ch.isdigit())
        ref = f"'{ws.title}'!${col}${row}"
        self.wb.defined_names[name] = DefinedName(name, attr_text=ref)
        self.names[name] = ref

    def name_range(self, name: str, ws, col: str, r0: int, r1: int) -> None:
        ref = f"'{ws.title}'!${col}${r0}:${col}${r1}"
        self.wb.defined_names[name] = DefinedName(name, attr_text=ref)


def col_letter(i: int) -> str:
    s = ""
    i += 1
    while i:
        i, r = divmod(i - 1, 26)
        s = chr(65 + r) + s
    return s


def put(ws, cell, value, fmt=None, font=None, fill=None, align=None):
    c = ws[cell]
    c.value = value
    if fmt:
        c.number_format = fmt
    if font:
        c.font = font
    if fill:
        c.fill = fill
    if align:
        c.alignment = align
    return c


def header(ws, row: int, labels: list[str], col0: int = 0) -> None:
    for i, lab in enumerate(labels):
        put(ws, f"{col_letter(col0 + i)}{row}", lab, font=BOLD, fill=HEAD_FILL,
            align=Alignment(wrap_text=True, vertical="bottom"))


def build(fx: float) -> Book:
    b = Book()
    wb = b.wb
    summary = wb.active
    summary.title = "Summary"
    inputs = wb.create_sheet("Inputs")
    units = wb.create_sheet("Units")
    model = wb.create_sheet("Model")
    margins = wb.create_sheet("Margins")
    times = wb.create_sheet("Timeframes")
    plan = wb.create_sheet("Plan")
    thr = wb.create_sheet("Thresholds")
    charts = wb.create_sheet("Charts")

    # ------------------------------------------------------------ Inputs
    ws = inputs
    ws.column_dimensions["A"].width = 52
    ws.column_dimensions["B"].width = 16
    ws.column_dimensions["C"].width = 16
    ws.column_dimensions["D"].width = 70
    put(ws, "A1", "Inputs: change any blue cell, and every other sheet follows", font=TITLE)
    put(ws, "A2", "Prices as read on 1 Dec 2026 (sources in research/cost-model/inputs.yaml). "
                  "USD for providers, EUR for our prices and hardware. Everything ex VAT.", align=WRAP)
    row = 4
    selfhost = IN["selfhost"]
    pz = IN["setups"]["platform_zero"]
    g = P["gcp_europe_west1"]
    lk = P["livekit_cloud"]["plans"]
    el = P["elevenlabs_plans"]
    loc = IN["local"]
    measured_turn = IN["turn"]
    sec_turn = (measured_turn["listener_speech_s"] + measured_turn["wait_s"] + measured_turn["pause_s"]
                + measured_turn["answer_chars"] / measured_turn["chars_per_audio_second"])
    m = IN["measured"]
    gates = (sum((u["input"] - u["cached"]) * P["tokens"][k]["input"] + u["cached"] * P["tokens"][k]["cached"]
                 + u["output"] * P["tokens"][k]["output"] for k, u in m["classifiers"].items()) / 1e6
             / m["listener_turns"])

    sections = [
        ("Our prices (INSEAD deck v6, 10 Nov 2026)", [
            ("CaptureFee", "Capture fee, at signing", 9999, "€", EUR0,
             "Redline instrument, calibration, four interview sessions, the build"),
            ("AnnualFee", "Annual fee", 999, "€ a year", EUR0, "Flat, independent of usage: storage, support, re-deriving the guide"),
            ("CaptureCost", "Cost of a capture", 4550, "€", EUR0,
             "Interviewer 2,400, method 900, supervision 250, licences 150, build 200, travel 250, reserve 400"),
            ("PartnerFee", "Partner fee", 0.10, "of revenue", PCT0, "Adviser channel, where the law permits"),
            ("AdviserShare", "Donors who come through an adviser", 1.0, "", PCT0,
             "Cash model v2.3 counts the adviser channel only"),
            ("PartnerOnAnnual", "Partner fee also taken on annual fees", True, "yes / no", None,
             "The deck does not say; on is the cautious reading"),
            ("FreeShare", "Presences in their free years after a death", 0.0, "", PCT0,
             "Three years with no annual fee after a death; the costs go on"),
            ("DeckRunCost", "Deck's running cost per presence", 180, "€ a year", EUR0, "For comparison with the model"),
            ("FirstYearShare", "Share of a year a new presence runs and pays in its first year", 0.4, "", PCT0,
             "Fits the deck's revenue line (€156k in 2027)"),
        ]),
        ("Presences", [
            ("MarginN", "A size of your choice, for Margins", 250, "presences", INT, ""),
            ("TimeframeN", "Presences for Timeframes", 10, "presences", INT, ""),
            ("Sessions", "Listener sessions a month, per presence", IN["profiles"]["typical"]["sessions"], "", INT,
             "Assumed typical presence"),
            ("MinPerSession", "Minutes a session", IN["profiles"]["typical"]["minutes_per_session"], "minutes", INT, "Assumed"),
        ]),
        ("Measured usage (hosted dev, slush-aina, 14-16 Nov 2026)", [
            ("TurnsPerMin", "Answer turns a conversation minute", round(60 / sec_turn, 4), "", DEC2,
             "3.8 s question, 3 s wait, ~27 s answer, 5 s pause"),
            ("AnswerChars", "Characters spoken per answer", measured_turn["answer_chars"], "", INT, "Measured"),
            ("GreetingChars", "Characters of a greeting", measured_turn["greeting_chars"], "", INT, "Assumed"),
            ("ListenerSpeech", "Seconds a listener speaks per question", measured_turn["listener_speech_s"], "s", DEC1, "Measured"),
            ("CallInput", "Input tokens per reply-model call", round(m["sonnet"]["input"] / m["sonnet"]["calls"]), "tokens", INT,
             "Measured on Sonnet 5"),
            ("CachedShare", "Of which read from cache", round(m["sonnet"]["cached"] / m["sonnet"]["input"], 4), "", PCT1, "Measured"),
            ("CallOutput", "Output tokens per call", round(m["sonnet"]["output"] / m["sonnet"]["calls"]), "tokens", INT, "Measured"),
            ("AnswerCalls", "Model calls per answer", measured_turn["answer_calls"], "", DEC1, "Tool loop and speculation"),
            ("GreetingCalls", "Model calls per greeting", measured_turn["greeting_calls"], "", DEC1, ""),
            ("GatesPerTurn", "Five gates per answer", round(gates, 6), "USD", USD6, "Measured: GPT-5.6 Luna and Haiku 4.5"),
            ("MemIn", "Memorizer input tokens per session", measured_turn["memorizer_session_input"], "tokens", INT,
             "Measured 43k-376k; central guess"),
            ("MemCached", "Of which cached", measured_turn["memorizer_session_cached_share"], "", PCT0, "Measured"),
            ("MemOut", "Memorizer output tokens per session", measured_turn["memorizer_session_output"], "tokens", INT, "Measured"),
        ]),
        ("Platform (GCP, Apple, Workspace)", [
            ("PlatformMode", "Platform state", "Scaled to zero", "", None,
             "Scaled to zero (target of PR 60) or As deployed (Nov bill: about €169 fixed)"),
            ("PlatformToday", "GCP as deployed", 187.71, "USD a month", USD2, "Always-on kodama-api, load balancers, Cloud SQL, registry"),
            ("IdleFloor", "GCP scaled to zero, nobody talking", round(sum(pz["idle"].values()), 2), "USD a month", USD2,
             "Cloud SQL, platform service, registry, secrets, logs"),
            ("ApiVcpu", "kodama-api vCPU while up", pz["vcpu"], "", DEC2, "2 + metrics collector cut to 0.25"),
            ("ApiGib", "kodama-api memory while up", pz["gib"], "GiB", DEC2, ""),
            ("ApiStartMin", "kodama-api start", pz["start_min"], "minutes", DEC1, "Assumed, with SQLite restore"),
            ("IdleTailMin", "Idle instance lingers after a session", IN["setups"]["idle_tail_min"], "minutes", INT, "Cloud Run"),
            ("ActiveHours", "Hours a day listeners talk", IN["setups"]["active_hours_per_day"], "hours", INT, "Assumed 07-21"),
            ("RunVcpuSec", "Cloud Run vCPU-second", g["run_vcpu_second"], "USD", USD6, "Instance-based, tier 1"),
            ("RunGibSec", "Cloud Run GiB-second", g["run_gib_second"], "USD", USD6, ""),
            ("RunFreeVcpu", "Free vCPU-seconds a month", g["run_free_vcpu_seconds"], "", INT, ""),
            ("RunFreeGib", "Free GiB-seconds a month", g["run_free_gib_seconds"], "", INT, ""),
            ("AppleMonth", "Apple Developer Program", P["other_monthly"]["apple_developer"], "USD a month", USD2, ""),
            ("WorkspaceEur", "Google Workspace, 2 users", 2 * P["other_monthly"]["workspace_user_eur"], "€ a month", EUR2, ""),
            ("RelayMonth", "Relay and support VM for home boxes", IN["setups"]["local"]["relay_usd_month"], "USD a month",
             USD2, "e2-micro + IPv4"),
            ("UsdPerEur", "US dollars per euro", fx, "", "0.00", "Nov 2026 GCP bill: €16.19 for $18.03"),
        ]),
        ("Speech and transport", [
            ("WhisperMin", "OpenAI whisper-1", P["stt"]["whisper-1"]["per_minute"], "USD a minute", USD4, ""),
            ("GoogleSttMin", "Google Speech-to-Text (EU)", P["stt"]["google-stt-v2-eu"]["per_minute"], "USD a minute", USD4, ""),
            ("OpenAiTts1k", "OpenAI tts-1", P["tts"]["openai-tts-1"]["per_1k_chars"], "USD per 1k chars", USD4, ""),
            ("ChirpTts1k", "Google Chirp 3 HD voices", P["tts"]["chirp-3-hd"]["per_1k_chars"], "USD per 1k chars", USD4, ""),
            ("ChirpFree", "Chirp characters free a month", P["tts"]["chirp-3-hd"]["free_chars_month"], "", INT, ""),
            ("ElevenOver1k", "ElevenLabs past the Scale plan", P["tts"]["eleven_turbo_v2_5"]["per_1k_chars"], "USD per 1k chars", USD4, ""),
            ("ElCreatorFee", "ElevenLabs Creator", el["creator"]["monthly"], "USD a month", USD2, ""),
            ("ElCreatorChars", "Creator characters", el["creator"]["chars"], "", INT, ""),
            ("ElProFee", "ElevenLabs Pro", el["pro"]["monthly"], "USD a month", USD2, ""),
            ("ElProChars", "Pro characters", el["pro"]["chars"], "", INT, ""),
            ("ElScaleFee", "ElevenLabs Scale", el["scale"]["monthly"], "USD a month", USD2, ""),
            ("ElScaleChars", "Scale characters", el["scale"]["chars"], "", INT, ""),
            ("LkBuildMin", "LiveKit Build: free participant-minutes", lk["build"]["webrtc_minutes"], "", INT,
             "A conversation minute is two participant-minutes"),
            ("LkShipFee", "LiveKit Ship", lk["ship"]["monthly"], "USD a month", USD2, ""),
            ("LkShipMin", "Ship minutes included", lk["ship"]["webrtc_minutes"], "", INT, ""),
            ("LkShipOver", "Ship overage", lk["ship"]["overage"], "USD a minute", USD4, ""),
            ("LkScaleFee", "LiveKit Scale", lk["scale"]["monthly"], "USD a month", USD2, ""),
            ("LkScaleMin", "Scale minutes included", lk["scale"]["webrtc_minutes"], "", INT, ""),
            ("LkScaleOver", "Scale overage", lk["scale"]["overage"], "USD a minute", USD4, ""),
        ]),
        ("Our own GPUs", [
            ("RtxRunHour", "Cloud Run RTX PRO 6000 (europe-west4)", g["run_gpu"]["rtx-pro-6000"]["usd_hour"], "USD an hour", USD4,
             "Billed while up; plus its CPU and memory below"),
            ("RtxVcpu", "  its vCPU", g["run_gpu"]["rtx-pro-6000"]["vcpu"], "", INT, ""),
            ("RtxGib", "  its memory", g["run_gpu"]["rtx-pro-6000"]["gib"], "GiB", INT, ""),
            ("L4RunHour", "Cloud Run L4 (europe-west1)", g["run_gpu"]["l4"]["usd_hour"], "USD an hour", USD4, ""),
            ("L4Vcpu", "  its vCPU", g["run_gpu"]["l4"]["vcpu"], "", INT, ""),
            ("L4Gib", "  its memory", g["run_gpu"]["l4"]["gib"], "GiB", INT, ""),
            ("GpuStartMin", "GPU start with the model loaded", IN["setups"]["gpu_start_min"], "minutes", DEC1,
             "Assumed; not measured"),
            ("GceCommitHour", "Compute Engine g4-standard-48, 1-year commitment",
             selfhost["options"]["gcp-g4-rtx-pro-6000-cud1"]["usd_hour"], "USD an hour", USD4, ""),
            ("PresencesPerGpu", "Typical presences one RTX PRO 6000 carries", 2830, "", INT, "Estimate from benchmarks"),
        ]),
        ("Home boxes", [
            ("Vat", "VAT reclaimed by the owner", loc["vat"], "", PCT1, "Finland"),
            ("BoxMonths", "Months a box is written off over", loc["months"], "months", INT, ""),
            ("EurPerKwh", "Electricity", loc["eur_per_kwh"], "€ per kWh", EUR2, ""),
        ]),
    ]
    for title, items in sections:
        put(ws, f"A{row}", title, font=SECTION)
        row += 1
        for key, label, value, unit, fmt, note in items:
            put(ws, f"A{row}", label)
            put(ws, f"B{row}", value, fmt=fmt, font=BLUE, fill=INPUT_FILL)
            put(ws, f"C{row}", unit)
            put(ws, f"D{row}", note, align=WRAP)
            b.name(key, ws, f"B{row}")
            row += 1
        row += 1

    # Box table
    put(ws, f"A{row}", "Boxes (Finnish retail incl. VAT, 1 Dec 2026)", font=SECTION)
    row += 1
    header(ws, row, ["Box", "Price", "UPS and backup disk", "kWh a year", "First word of an answer (s, estimate)"])
    ws.column_dimensions["E"].width = 18
    row += 1
    box_rows = {}
    first_word = {"mac-studio-m5-ultra-96": 4, "dgx-spark-gx10": 8, "strix-halo-128": 20}
    for key in IN["setups"]["local"]["boxes"]:
        bx = loc["boxes"][key]
        put(ws, f"A{row}", bx["label"])
        put(ws, f"B{row}", bx["eur"], EUR0, BLUE, INPUT_FILL)
        put(ws, f"C{row}", bx["extras_eur"], EUR0, BLUE, INPUT_FILL)
        put(ws, f"D{row}", bx["kwh_year"], INT, BLUE, INPUT_FILL)
        put(ws, f"E{row}", first_word[key], INT, BLUE, INPUT_FILL)
        box_rows[key] = row
        row += 1
    row += 1

    # Model price table
    put(ws, f"A{row}", "Model prices (USD per million tokens)", font=SECTION)
    row += 1
    header(ws, row, ["Model", "Input", "Cached input", "Cache write", "Output", "Tokens vs Claude"])
    ws.column_dimensions["F"].width = 14
    row += 1
    m0 = row
    for name, key, tokf in MODELS:
        p = P["tokens"][key]
        put(ws, f"A{row}", name)
        put(ws, f"B{row}", p["input"], USD4, BLUE, INPUT_FILL)
        put(ws, f"C{row}", p["cached"], USD4, BLUE, INPUT_FILL)
        put(ws, f"D{row}", p.get("write", p["input"]), USD4, BLUE, INPUT_FILL)
        put(ws, f"E{row}", p["output"], USD4, BLUE, INPUT_FILL)
        put(ws, f"F{row}", round(tokf, 4), PCT0, BLUE, INPUT_FILL)
        row += 1
    m1 = row - 1
    for nm, col in [("ModelNames", "A"), ("ModelIn", "B"), ("ModelCached", "C"), ("ModelWrite", "D"),
                    ("ModelOut", "E"), ("ModelTok", "F")]:
        b.name_range(nm, ws, col, m0, m1)
    put(ws, f"A{row}", "Cache write is the price of uncached input: Kodama writes Claude's cache on every call. "
                       "Other models count ~30% fewer tokens for the same text.", align=WRAP)
    row += 2
    put(ws, f"A{row}", "Plan (deck, new donors a year)", font=SECTION)
    row += 1
    header(ws, row, ["Year"] + [str(y) for y in YEARS])
    row += 1
    put(ws, f"A{row}", "New donors")
    plan_new_row = row
    for i, n in enumerate([15, 80, 250, 600, 1200]):
        put(ws, f"{col_letter(1 + i)}{row}", n, INT, BLUE, INPUT_FILL)
    row += 1
    put(ws, f"A{row}", "Deck's revenue")
    deck_rev_row = row
    for i, v in enumerate([156000, 846000, 2700000, 6600000, 13500000]):
        put(ws, f"{col_letter(1 + i)}{row}", v, EUR0, BLUE, INPUT_FILL)
    row += 1
    put(ws, f"A{row}", "Deck's gross margin")
    deck_gm_row = row
    for i, v in enumerate([0.50, 0.50, 0.51, 0.52, 0.52]):
        put(ws, f"{col_letter(1 + i)}{row}", v, PCT0, BLUE, INPUT_FILL)
    ws.freeze_panes = "B4"

    # ------------------------------------------------------------ Units
    ws = units
    put(ws, "A1", "Unit costs per option (USD)", font=TITLE)
    put(ws, "A2", "What one answer and one session cost, from Inputs. Change an option's models or speech here.", align=WRAP)
    cols = ["Option", "Setup", "Reply model", "Memorizer model", "STT $ a minute", "TTS", "TTS $ per 1k chars",
            "TTS chars free a month", "Reply call $", "Answer $ (no TTS)", "Greeting $ (no TTS)", "Memorizer $ a session",
            "Session $ (no TTS)", "GPU $ an hour", "GPU mode", "Machines", "Box € ex VAT, with extras",
            "Box power € a month", "Box € a month", "Who processes a conversation"]
    header(ws, 4, cols)
    widths = [34, 7, 26, 28, 10, 15, 10, 12, 11, 11, 11, 11, 11, 10, 13, 9, 12, 11, 11, 50]
    for i, w in enumerate(widths):
        ws.column_dimensions[col_letter(i)].width = w
    urow = {}
    for i, (label, setup, reply, mem, stt, tts, ttsp, free, gpu, machines, box, who) in enumerate(OPTIONS):
        r = 5 + i
        urow[label] = r
        put(ws, f"A{r}", label)
        put(ws, f"B{r}", setup, INT, BLUE, INPUT_FILL)
        put(ws, f"C{r}", reply, None, BLUE, INPUT_FILL)
        put(ws, f"D{r}", mem, None, BLUE, INPUT_FILL)
        put(ws, f"E{r}", f"={stt}" if stt else 0, USD4)
        put(ws, f"F{r}", tts, None, BLUE, INPUT_FILL)
        put(ws, f"G{r}", f"={ttsp}" if ttsp else 0, USD4)
        put(ws, f"H{r}", f"={free}" if isinstance(free, str) else free, INT)
        mi = f"MATCH(C{r},ModelNames,0)"
        put(ws, f"I{r}", f"=IFERROR((CallInput*INDEX(ModelTok,{mi})*((1-CachedShare)*INDEX(ModelWrite,{mi})"
                         f"+CachedShare*INDEX(ModelCached,{mi}))+CallOutput*INDEX(ModelTok,{mi})*INDEX(ModelOut,{mi}))/1000000,0)",
            USD6)
        hosted = f"ISNUMBER({mi})"
        put(ws, f"J{r}", f"=IF({hosted},AnswerCalls*I{r}+GatesPerTurn+ListenerSpeech/60*E{r},0)", USD6)
        put(ws, f"K{r}", f"=IF({hosted},GreetingCalls*I{r},0)", USD6)
        mm = f"MATCH(D{r},ModelNames,0)"
        put(ws, f"L{r}", f"=IFERROR((MemIn*(1-MemCached)*INDEX(ModelIn,{mm})+MemIn*MemCached*INDEX(ModelCached,{mm})"
                         f"+MemOut*INDEX(ModelOut,{mm}))/1000000,0)", USD6)
        put(ws, f"M{r}", f"=K{r}+L{r}", USD6)
        if gpu == "rtx":
            put(ws, f"N{r}", "=RtxRunHour+3600*(RtxVcpu*RunVcpuSec+RtxGib*RunGibSec)", USD4)
            put(ws, f"O{r}", "scale to zero", None, BLUE, INPUT_FILL)
        elif gpu == "l4":
            put(ws, f"N{r}", "=L4RunHour+3600*(L4Vcpu*RunVcpuSec+L4Gib*RunGibSec)", USD4)
            put(ws, f"O{r}", "scale to zero", None, BLUE, INPUT_FILL)
        elif gpu == "gce":
            put(ws, f"N{r}", "=GceCommitHour", USD4)
            put(ws, f"O{r}", "always on", None, BLUE, INPUT_FILL)
        else:
            put(ws, f"N{r}", 0, USD4)
            put(ws, f"O{r}", "none")
        put(ws, f"P{r}", machines, INT, BLUE, INPUT_FILL)
        if box:
            br = box_rows[box]
            put(ws, f"Q{r}", f"=(Inputs!$B${br}+Inputs!$C${br})/(1+Vat)", EUR0)
            put(ws, f"R{r}", f"=Inputs!$D${br}*EurPerKwh/12", EUR2)
            put(ws, f"S{r}", f"=Q{r}/BoxMonths+R{r}", EUR2)
        else:
            for c in "QRS":
                put(ws, f"{c}{r}", 0, EUR0)
        put(ws, f"T{r}", who, align=WRAP)
    ws.freeze_panes = "B5"

    # ------------------------------------------------------------ Model
    ws = model
    put(ws, "A1", "Monthly cost by number of presences (EUR, ex VAT)", font=TITLE)
    base_cols = ["Row", "Presences", "Sessions", "Minutes", "Answers", "Characters spoken",
                 "Platform $ (hosted)", "Platform $ (home boxes)", "LiveKit $", "ElevenLabs plan $",
                 "kodama-api hours up", "GPU hours up"]
    opt_labels = [o[0] for o in OPTIONS]
    tot0 = len(base_cols)                  # first option total column index
    per0 = tot0 + len(OPTIONS)             # first per-presence column index
    pair0 = per0 + len(OPTIONS)            # first pair-diff column index
    head = (base_cols + [f"{o}: total €" for o in opt_labels] + [f"{o}: € per presence" for o in opt_labels]
            + [f"{a} minus {b_}" for a, b_ in PAIRS])
    header(ws, 3, head)
    for i in range(len(head)):
        ws.column_dimensions[col_letter(i)].width = 14
    ws.column_dimensions["A"].width = 14
    tot_col = {o: col_letter(tot0 + i) for i, o in enumerate(opt_labels)}
    per_col = {o: col_letter(per0 + i) for i, o in enumerate(opt_labels)}

    rows_spec = [(str(n), n) for n in GRID] + [("Margins size", "=MarginN"), ("Timeframes size", "=TimeframeN")]
    rows_spec += [(f"Plan {y}", f"=Plan!{col_letter(1 + i)}7") for i, y in enumerate(YEARS)]
    mrow = {}
    for i, (label, nval) in enumerate(rows_spec):
        r = 4 + i
        mrow[label] = r
        put(ws, f"A{r}", label, "@")
        put(ws, f"B{r}", nval, INT)
        put(ws, f"C{r}", f"=B{r}*Sessions", INT)
        put(ws, f"D{r}", f"=C{r}*MinPerSession", INT)
        put(ws, f"E{r}", f"=D{r}*TurnsPerMin", INT)
        put(ws, f"F{r}", f"=E{r}*AnswerChars+C{r}*GreetingChars", INT)
        span = "(30*ActiveHours)"
        put(ws, f"K{r}", f"={span}*(1-EXP(-C{r}*(ApiStartMin+MinPerSession+IdleTailMin)/60/{span}))", DEC1)
        put(ws, f"L{r}", f"={span}*(1-EXP(-C{r}*(GpuStartMin+MinPerSession+IdleTailMin)/60/{span}))", DEC1)
        put(ws, f"G{r}", f"=IF(PlatformMode=\"As deployed\",PlatformToday,IdleFloor"
                         f"+MAX(0,ApiVcpu*K{r}*3600-RunFreeVcpu)*RunVcpuSec+MAX(0,ApiGib*K{r}*3600-RunFreeGib)*RunGibSec)"
                         f"+AppleMonth+WorkspaceEur*UsdPerEur", USD2)
        put(ws, f"H{r}", "=IF(PlatformMode=\"As deployed\",PlatformToday,IdleFloor)+AppleMonth+WorkspaceEur*UsdPerEur"
                         "+RelayMonth", USD2)
        put(ws, f"I{r}", f"=MIN(IF(2*D{r}<=LkBuildMin,0,1000000000),LkShipFee+MAX(0,2*D{r}-LkShipMin)*LkShipOver,"
                         f"LkScaleFee+MAX(0,2*D{r}-LkScaleMin)*LkScaleOver)", USD2)
        put(ws, f"J{r}", f"=IF(F{r}<=ElCreatorChars,ElCreatorFee,IF(F{r}<=ElProChars,ElProFee,"
                         f"IF(F{r}<=ElScaleChars,ElScaleFee,F{r}/1000*ElevenOver1k)))", USD2)
        for o in opt_labels:
            u = urow[o]
            U = lambda c: f"Units!${c}${u}"  # noqa: E731
            tts = (f"IF({U('F')}=\"ElevenLabs plan\",J{r},IF({U('F')}=\"per use\","
                   f"MAX(0,F{r}-{U('H')})*{U('G')}/1000,0))")
            gpu = (f"IF({U('O')}=\"scale to zero\",L{r}*{U('N')},IF({U('O')}=\"always on\","
                   f"{U('P')}*{U('N')}*730,0))")
            f = (f"=(IF({U('B')}=1,H{r},G{r}+I{r})+E{r}*{U('J')}+C{r}*{U('M')}+{tts}+{gpu})/UsdPerEur"
                 f"+B{r}*{U('S')}")
            put(ws, f"{tot_col[o]}{r}", f, EUR0)
            put(ws, f"{per_col[o]}{r}", f"=IF(B{r}>0,{tot_col[o]}{r}/B{r},0)", EUR2)
        if label.isdigit():
            for j, (a, b_) in enumerate(PAIRS):
                put(ws, f"{col_letter(pair0 + j)}{r}", f"={tot_col[a]}{r}-{tot_col[b_]}{r}", EUR0)
    g0, g1 = mrow[str(GRID[0])], mrow[str(GRID[-1])]
    ws.freeze_panes = "C4"

    def mref(label: str, col: str) -> str:
        return f"Model!${col}${mrow[label]}"

    # ------------------------------------------------------------ Margins
    ws = margins
    put(ws, "A1", "Margins per presence (EUR)", font=TITLE)
    put(ws, "A2", "Running margin: the annual fee, net of the partner fee, against what a presence costs to run. "
                  "The capture fee pays for the capture.", align=WRAP)
    put(ws, "A4", "Annual fee, net, per presence a month")
    put(ws, "B4", "=AnnualFee/12*(1-FreeShare)*(1-PartnerFee*AdviserShare*IF(PartnerOnAnnual,1,0))", EUR2, BOLD)
    b.name("NetMonthly", ws, "B4")
    put(ws, "A5", "Capture margin per donor")
    put(ws, "B5", "=CaptureFee*(1-PartnerFee*AdviserShare)-CaptureCost", EUR0, BOLD)
    b.name("CaptureMargin", ws, "B5")
    put(ws, "A6", "Deck's running cost per presence a month")
    put(ws, "B6", "=DeckRunCost/12", EUR2, BOLD)
    ws.column_dimensions["A"].width = 38
    for c in "BCDEFG":
        ws.column_dimensions[c].width = 15
    sizes = [("1", "1"), ("10", "10"), ("100", "100"), ("Margins size", None)]

    def size_head(lbl):
        return f"=\"At \"&TEXT(MarginN,\"#,##0\")" if lbl is None else f"At {lbl}"

    r = 8
    blocks = {}
    for title, kind in [("Running cost per presence a month", "cost"), ("Running margin per presence a month", "margin"),
                        ("Running margin, share of the net annual fee", "pct")]:
        put(ws, f"A{r}", title, font=SECTION)
        r += 1
        header(ws, r, ["Option"] + [size_head(l) for _, l in sizes] + (["Times the deck's €15"] if kind == "cost" else []))
        r += 1
        blocks[kind] = r
        for o in opt_labels:
            put(ws, f"A{r}", o)
            for j, (lbl, _) in enumerate(sizes):
                c = col_letter(1 + j)
                cost = mref(lbl, per_col[o])
                if kind == "cost":
                    put(ws, f"{c}{r}", f"={cost}", EUR2)
                elif kind == "margin":
                    put(ws, f"{c}{r}", f"=NetMonthly-{cost}", EUR2)
                else:
                    put(ws, f"{c}{r}", f"=IF(NetMonthly>0,(NetMonthly-{cost})/NetMonthly,0)", PCT0)
            if kind == "cost":
                put(ws, f"F{r}", f"=E{r}/(DeckRunCost/12)", "0.0\"×\"")
            r += 1
        r += 1
    put(ws, f"A{r}", "Over a presence's life, at the size of your choice (€ per presence)", font=SECTION)
    r += 1
    header(ws, r, ["Option", "1 year", "3 years", "5 years", "10 years", "Margin share at 5 years"])
    r += 1
    blocks["life"] = r
    for o in opt_labels:
        u = urow[o]
        put(ws, f"A{r}", o)
        cpp = mref("Margins size", per_col[o])
        for j, y in enumerate([1, 3, 5, 10]):
            rev = f"(CaptureFee+AnnualFee*{y}*(1-FreeShare))"
            partner = f"PartnerFee*AdviserShare*(CaptureFee+IF(PartnerOnAnnual,1,0)*AnnualFee*{y}*(1-FreeShare))"
            run = (f"(12*{y}*({cpp}-Units!$Q${u}/BoxMonths)+Units!$Q${u}*ROUNDUP(12*{y}/BoxMonths,0))")
            put(ws, f"{col_letter(1 + j)}{r}", f"={rev}-{partner}-CaptureCost-{run}", EUR0)
        put(ws, f"F{r}", f"=D{r}/(CaptureFee+AnnualFee*5*(1-FreeShare))", PCT0)
        r += 1
    ws.freeze_panes = "B4"

    # ------------------------------------------------------------ Timeframes
    ws = times
    put(ws, "A1", "Total cost over time (EUR)", font=TITLE)
    put(ws, "A2", "Hosted options pay monthly. A home box is bought up front and again when written off.", align=WRAP)
    ws.column_dimensions["A"].width = 38
    for c in "BCDEF":
        ws.column_dimensions[c].width = 15
    r = 4
    put(ws, f"A{r}", "=\"Total cost at \"&TEXT(TimeframeN,\"#,##0\")&\" presences\"", font=SECTION)
    r += 1
    spans = [("1 month", 1), ("1 year", 12), ("3 years", 36), ("5 years", 60)]
    header(ws, r, ["Option"] + [s for s, _ in spans])
    r += 1
    tf_row0 = r

    def total_over(label, o, months):
        u = urow[o]
        n = f"Model!$B${mrow[label]}"
        tot = mref(label, tot_col[o])
        return (f"({tot}*{months}-{n}*Units!$Q${u}/BoxMonths*{months}"
                f"+{n}*Units!$Q${u}*ROUNDUP({months}/BoxMonths,0))")

    for o in opt_labels:
        put(ws, f"A{r}", o)
        for j, (_, mo) in enumerate(spans):
            put(ws, f"{col_letter(1 + j)}{r}", f"={total_over('Timeframes size', o, mo)}", EUR0)
        r += 1
    r += 1
    put(ws, f"A{r}", "Five-year total cost", font=SECTION)
    r += 1
    header(ws, r, ["Option", "1 presence", "10 presences", "100 presences"])
    r += 1
    for o in opt_labels:
        put(ws, f"A{r}", o)
        for j, lbl in enumerate(["1", "10", "100"]):
            put(ws, f"{col_letter(1 + j)}{r}", f"={total_over(lbl, o, 60)}", EUR0)
        r += 1
    r += 1
    put(ws, f"A{r}", "=\"Five years of \"&TEXT(TimeframeN,\"#,##0\")&\" donors signed at the start\"", font=SECTION)
    r += 1
    header(ws, r, ["Option", "Revenue", "Partner fees", "Capture costs", "Running costs", "Gross margin", "Share"])
    ws.column_dimensions["G"].width = 10
    r += 1
    for o in opt_labels:
        put(ws, f"A{r}", o)
        put(ws, f"B{r}", "=TimeframeN*(CaptureFee+AnnualFee*5*(1-FreeShare))", EUR0)
        put(ws, f"C{r}", "=TimeframeN*PartnerFee*AdviserShare*(CaptureFee+IF(PartnerOnAnnual,1,0)*AnnualFee*5*(1-FreeShare))", EUR0)
        put(ws, f"D{r}", "=TimeframeN*CaptureCost", EUR0)
        put(ws, f"E{r}", f"={total_over('Timeframes size', o, 60)}", EUR0)
        put(ws, f"F{r}", f"=B{r}-C{r}-D{r}-E{r}", EUR0)
        put(ws, f"G{r}", f"=IF(B{r}>0,F{r}/B{r},0)", PCT0)
        r += 1
    ws.freeze_panes = "B4"

    # ------------------------------------------------------------ Plan
    ws = plan
    put(ws, "A1", "The deck's plan, costed per setup (EUR)", font=TITLE)
    put(ws, "A2", "New donors per year from the deck (Inputs). Running costs from the Model at the year's average size.",
        align=WRAP)
    ws.column_dimensions["A"].width = 46
    for i in range(len(YEARS)):
        ws.column_dimensions[col_letter(1 + i)].width = 14
    header(ws, 3, ["Year"] + [str(y) for y in YEARS])
    lines = [
        (4, "New donors", lambda c, i: f"=Inputs!{c}{plan_new_row}", INT),
        (5, "Presences at the start of the year", lambda c, i: "=0" if i == 0 else f"={col_letter(i)}6", INT),
        (6, "Presences at the end of the year", lambda c, i: f"={c}5+{c}4", INT),
        (7, "Average presences running", lambda c, i: f"={c}5+{c}4*FirstYearShare", DEC1),
        (8, "Capture revenue", lambda c, i: f"={c}4*CaptureFee", EUR0),
        (9, "Annual-fee revenue", lambda c, i: f"={c}7*AnnualFee*(1-FreeShare)", EUR0),
        (10, "Revenue", lambda c, i: f"={c}8+{c}9", EUR0),
        (11, "Deck's revenue", lambda c, i: f"=Inputs!{c}{deck_rev_row}", EUR0),
        (12, "Partner fees", lambda c, i: f"=PartnerFee*AdviserShare*({c}8+IF(PartnerOnAnnual,1,0)*{c}9)", EUR0),
        (13, "Capture costs", lambda c, i: f"={c}4*CaptureCost", EUR0),
        (14, "Running costs at the deck's €180 a year", lambda c, i: f"={c}7*DeckRunCost", EUR0),
        (15, "Gross margin at the deck's €180 a year", lambda c, i: f"=IF({c}10>0,({c}10-{c}12-{c}13-{c}14)/{c}10,0)", PCT0),
        (16, "Deck's gross margin", lambda c, i: f"=Inputs!{c}{deck_gm_row}", PCT0),
    ]
    for rr, label, fn, fmt in lines:
        put(ws, f"A{rr}", label, font=BOLD if rr in (10, 15) else None)
        for i in range(len(YEARS)):
            c = col_letter(1 + i)
            put(ws, f"{c}{rr}", fn(c, i), fmt)
    r = 18
    put(ws, f"A{r}", "Running costs a year, by option", font=SECTION)
    r += 1
    header(ws, r, ["Option"] + [str(y) for y in YEARS])
    r += 1
    run_row = {}
    for o in opt_labels:
        put(ws, f"A{r}", o)
        run_row[o] = r
        for i, y in enumerate(YEARS):
            put(ws, f"{col_letter(1 + i)}{r}", f"=12*{mref(f'Plan {y}', tot_col[o])}", EUR0)
        r += 1
    r += 1
    put(ws, f"A{r}", "Gross margin, by option", font=SECTION)
    r += 1
    header(ws, r, ["Option"] + [str(y) for y in YEARS])
    r += 1
    gm_row = {}
    for o in opt_labels:
        put(ws, f"A{r}", o)
        gm_row[o] = r
        for i in range(len(YEARS)):
            c = col_letter(1 + i)
            put(ws, f"{c}{r}", f"=IF({c}$10>0,({c}$10-{c}$12-{c}$13-{c}{run_row[o]})/{c}$10,0)", PCT0)
        r += 1
    ws.freeze_panes = "B4"

    # ------------------------------------------------------------ Thresholds
    ws = thr
    put(ws, "A1", "Thresholds and timings", font=TITLE)
    put(ws, "A2", "Presence counts are read off the Model's grid (1, 2, 3, 5, 7, 10, 15 ... 2,000), so they are the first "
                  "grid size where the statement holds.", align=WRAP)
    ws.column_dimensions["A"].width = 62
    ws.column_dimensions["B"].width = 16
    ws.column_dimensions["C"].width = 60
    grid_n = f"Model!$B${g0}:$B${g1}"
    per_presence_chars = f"(Sessions*MinPerSession*TurnsPerMin*AnswerChars+Sessions*GreetingChars)"
    r = 4
    put(ws, f"A{r}", "Where costs step", font=SECTION)
    r += 1
    header(ws, r, ["", "Presences", "What happens"])
    r += 1
    span = "(30*ActiveHours)"
    steps = [
        ("ElevenLabs: Creator plan full", f"=ElCreatorChars/{per_presence_chars}", "Pro plan, $22 → $99 a month"),
        ("ElevenLabs: Pro plan full", f"=ElProChars/{per_presence_chars}", "Scale plan, $299 a month"),
        ("ElevenLabs: Scale plan full", f"=ElScaleChars/{per_presence_chars}", "Pay per character beyond"),
        ("LiveKit: Build plan full", "=LkBuildMin/(2*Sessions*MinPerSession)", "Ship plan, $50 a month"),
        ("Google TTS: free characters used up", f"=ChirpFree/{per_presence_chars}", "Pay per character beyond"),
        ("Cloud Run: free vCPU-seconds used up (platform scaled to zero)",
         f"=-{span}*LN(1-RunFreeVcpu/(3600*ApiVcpu)/{span})*60/(ApiStartMin+MinPerSession+IdleTailMin)/Sessions",
         "kodama-api starts to cost while up"),
        ("One RTX PRO 6000 full", "=PresencesPerGpu", "A second GPU (not modelled)"),
    ]
    for label, f, note in steps:
        put(ws, f"A{r}", label)
        put(ws, f"B{r}", f, DEC1)
        put(ws, f"C{r}", note)
        r += 1
    r += 1
    put(ws, f"A{r}", "From how many presences one option stays cheaper than another", font=SECTION)
    r += 1
    header(ws, r, ["", "Presences", ""])
    r += 1
    for j, (a, b_) in enumerate(PAIRS):
        dcol = col_letter(pair0 + j)
        rng = f"Model!${dcol}${g0}:${dcol}${g1}"
        last_bad = f"_xlfn.MAXIFS({grid_n},{rng},\">0\")"
        put(ws, f"A{r}", f"{a}, cheaper than {b_}")
        put(ws, f"B{r}", f"=IF({last_bad}=0,\"from 1\",IF({last_bad}>=MAX({grid_n}),\"not up to \"&TEXT(MAX({grid_n}),\"#,##0\"),"
                         f"_xlfn.MINIFS({grid_n},{grid_n},\">\"&{last_bad})))", INT,
            align=Alignment(horizontal="right"))
        r += 1
    r += 1
    put(ws, f"A{r}", "From how many presences the annual fee pays for running a presence", font=SECTION)
    r += 1
    header(ws, r, ["", "Annual fee covers it", "Deck's €180 a year holds"])
    r += 1
    for o in opt_labels:
        pc = per_col[o]
        rng = f"Model!${pc}${g0}:${pc}${g1}"
        put(ws, f"A{r}", o)
        for c, limit in (("B", "NetMonthly"), ("C", "DeckRunCost/12")):
            last_bad = f"_xlfn.MAXIFS({grid_n},{rng},\">\"&{limit})"
            put(ws, f"{c}{r}", f"=IF({last_bad}=0,\"from 1\",IF({last_bad}>=MAX({grid_n}),\"not up to \"&TEXT(MAX({grid_n}),\"#,##0\"),"
                               f"_xlfn.MINIFS({grid_n},{grid_n},\">\"&{last_bad})))", INT, align=Alignment(horizontal="right"))
        r += 1
    r += 1
    put(ws, f"A{r}", "Timings", font=SECTION)
    r += 1
    header(ws, r, ["", "Value", ""])
    r += 1
    timings = [
        ("Hosted cascade: question to first word of the answer", "3.6-11.5 s", "Measured on dev (21-gemini-live.md)"),
        ("Mac Studio M5 Ultra: first word, presence cached", f"=Inputs!E{box_rows['mac-studio-m5-ultra-96']}&\" s\"",
         "Estimate from benchmarks"),
        ("GX10 (DGX Spark class): first word, presence cached", f"=Inputs!E{box_rows['dgx-spark-gx10']}&\" s\"",
         "Estimate from benchmarks"),
        ("Strix Halo: first word, presence cached", f"=Inputs!E{box_rows['strix-halo-128']}&\" s\"", "Too slow for the reply path"),
        ("Our GPU scaled to zero: wake with the model loaded", "=GpuStartMin&\" min (assumed)\"",
         "Not measured; the app must start it when it opens"),
        ("Gemini 3.8 Flash list price doubles", "1 Jan 2027", "Memorizer on Sonnet, Flash, Haiku and GLM options"),
        ("Memorizer a session on Flash, until 31 Dec 2026",
         "=TEXT((MemIn*(1-MemCached)*INDEX(ModelIn,4)+MemIn*MemCached*INDEX(ModelCached,4)+MemOut*INDEX(ModelOut,4))/1000000,\"$0.000\")",
         "Introductory price"),
        ("Memorizer a session on Flash, from 1 Jan 2027",
         "=TEXT((MemIn*(1-MemCached)*INDEX(ModelIn,3)+MemIn*MemCached*INDEX(ModelCached,3)+MemOut*INDEX(ModelOut,3))/1000000,\"$0.000\")",
         "List price"),
        ("Free years after a donor's death", "3 years", "No annual fee; running costs go on"),
        ("Box written off over", "=BoxMonths&\" months\"", "Then bought again"),
    ]
    for label, v, note in timings:
        put(ws, f"A{r}", label)
        put(ws, f"B{r}", v, align=Alignment(horizontal="right"))
        put(ws, f"C{r}", note)
        r += 1
    r += 1
    put(ws, f"A{r}", "What a home box does to our prices", font=SECTION)
    r += 1
    header(ws, r, ["", "Mac Studio", "GX10"])
    r += 1
    mac, gx = urow["Mac Studio at home"], urow["GX10 (DGX Spark class) at home"]
    box_lines = [
        ("Box, ex VAT, with UPS and backup disk", f"=Units!$Q${mac}", f"=Units!$Q${gx}", EUR0),
        ("Capture margin left after buying the box", f"=CaptureMargin-Units!$Q${mac}", f"=CaptureMargin-Units!$Q${gx}", EUR0),
        ("Net annual fee left after the box's write-off and power, a month",
         f"=NetMonthly-Units!$S${mac}", f"=NetMonthly-Units!$S${gx}", EUR2),
        ("Months of net annual fee to pay for the box",
         f"=IF(NetMonthly>Units!$R${mac},Units!$Q${mac}/(NetMonthly-Units!$R${mac}),\"never\")",
         f"=IF(NetMonthly>Units!$R${gx},Units!$Q${gx}/(NetMonthly-Units!$R${gx}),\"never\")", DEC1),
        ("Capture fee that keeps today's capture margin with the box in it",
         f"=(CaptureCost+CaptureMargin+Units!$Q${mac})/(1-PartnerFee*AdviserShare)",
         f"=(CaptureCost+CaptureMargin+Units!$Q${gx})/(1-PartnerFee*AdviserShare)", EUR0),
    ]
    for label, f1, f2, fmt in box_lines:
        put(ws, f"A{r}", label)
        put(ws, f"B{r}", f1, fmt, align=Alignment(horizontal="right"))
        put(ws, f"C{r}", f2, fmt, align=Alignment(horizontal="right"))
        r += 1

    # ------------------------------------------------------------ Charts (feeds)
    ws = charts
    put(ws, "A1", "Chart data (formulas; the charts on Summary read these)", font=SECTION)
    header(ws, 3, ["Presences"] + [SHORT[o] for o in CHART_OPTIONS])
    put(ws, "I2", "Chart titles")
    put(ws, "I3", "Cost per presence a month as presences grow (log scale)")
    for i, n in enumerate(GRID):
        rr = 4 + i
        put(ws, f"A{rr}", f"{n:,}", "@")
        for j, o in enumerate(CHART_OPTIONS):
            put(ws, f"{col_letter(1 + j)}{rr}", f"={mref(str(n), per_col[o])}", EUR2)
    feed1 = (3, 3 + len(GRID))
    r = 6 + len(GRID)
    feed2_top = r
    header(ws, r, ["Option", "10 presences", "100 presences"])
    put(ws, f"I{r}", "Running margin per presence a month")
    for j, o in enumerate(CHART_OPTIONS):
        rr = r + 1 + j
        put(ws, f"A{rr}", SHORT[o])
        for k, lbl in enumerate(["10", "100"]):
            put(ws, f"{col_letter(1 + k)}{rr}", f"=NetMonthly-{mref(lbl, per_col[o])}", EUR2)
    feed2 = (feed2_top, feed2_top + len(CHART_OPTIONS))
    r = feed2[1] + 3
    feed3_top = r
    gm_opts = ["Sonnet 5 (today)", "Open models on Vertex", "Own GPU, scale to zero (RTX PRO 6000)",
               "Own GPU, always on", "GX10 (DGX Spark class) at home"]
    header(ws, r, ["Year"] + [SHORT[o] for o in gm_opts] + ["Deck's plan"])
    put(ws, f"I{r}", "Gross margin a year on the deck's plan")
    for i, y in enumerate(YEARS):
        rr = r + 1 + i
        put(ws, f"A{rr}", str(y), "@")
        c = col_letter(1 + i)
        for j, o in enumerate(gm_opts):
            put(ws, f"{col_letter(1 + j)}{rr}", f"=Plan!{c}{gm_row[o]}", PCT0)
        put(ws, f"{col_letter(1 + len(gm_opts))}{rr}", f"=Plan!{c}16", PCT0)
    feed3 = (feed3_top, feed3_top + len(YEARS))
    r = feed3[1] + 3
    feed4_top = r
    header(ws, r, ["Option", "1 year", "3 years", "5 years"])
    put(ws, f"I{r}", "=\"Total cost at \"&TEXT(TimeframeN,\"#,##0\")&\" presences over 1, 3 and 5 years (log scale)\"")
    for j, o in enumerate(CHART_OPTIONS):
        rr = r + 1 + j
        put(ws, f"A{rr}", SHORT[o])
        for k in range(3):
            put(ws, f"{col_letter(1 + k)}{rr}", f"=Timeframes!{col_letter(2 + k)}{tf_row0 + opt_labels.index(o)}", EUR0)
    feed4 = (feed4_top, feed4_top + len(CHART_OPTIONS))
    for i in range(8):
        ws.column_dimensions[col_letter(i)].width = 16
    ws.column_dimensions["I"].width = 60

    # ------------------------------------------------------------ Summary
    ws = summary
    ws.column_dimensions["A"].width = 36
    for c in "BCDEFG":
        ws.column_dimensions[c].width = 14
    put(ws, "A1", "Kodama: what a presence costs and earns", font=TITLE)
    put(ws, "A2", "Monthly, in euros, ex VAT, for a typical presence (12 sessions of 10 minutes). Change any blue cell on "
                  "Inputs and every figure follows. Write-up: docs/07-cost-model.md.", align=WRAP)
    put(ws, "A4", "Net annual fee per presence a month", font=Font(color="666666"))
    put(ws, "B4", "Capture margin per donor", font=Font(color="666666"))
    put(ws, "C4", "Running margin at 10, today's stack", font=Font(color="666666"))
    put(ws, "D4", "Running margin at 100, today's stack", font=Font(color="666666"))
    put(ws, "E4", "Platform", font=Font(color="666666"))
    for c in "ABCDE":
        ws[f"{c}4"].alignment = Alignment(wrap_text=True, vertical="bottom")
    put(ws, "A5", "=NetMonthly", EUR2, Font(bold=True, size=14))
    put(ws, "B5", "=CaptureMargin", EUR0, Font(bold=True, size=14))
    put(ws, "C5", f"=Margins!C{blocks['margin']}", EUR2, Font(bold=True, size=14))
    put(ws, "D5", f"=Margins!D{blocks['margin']}", EUR2, Font(bold=True, size=14))
    put(ws, "E5", "=PlatformMode", None, Font(bold=True, size=12))
    put(ws, "A7", "Cost and running margin per presence a month", font=SECTION)
    header(ws, 8, ["Option", "Cost at 1", "Cost at 10", "Cost at 100", "Margin at 1", "Margin at 10", "Margin at 100"])
    for i, o in enumerate(opt_labels):
        rr = 9 + i
        put(ws, f"A{rr}", o)
        for k, lbl in enumerate(["1", "10", "100"]):
            put(ws, f"{col_letter(1 + k)}{rr}", f"={mref(lbl, per_col[o])}", EUR2)
            put(ws, f"{col_letter(4 + k)}{rr}", f"=NetMonthly-{mref(lbl, per_col[o])}", EUR2)
    summary_end = 9 + len(opt_labels)
    put(ws, f"A{summary_end + 1}", "Setups: 1 a box in each family's home; 2 hosted, models from third parties; "
                                    "3 hosted, only models we run (Vertex at most). Margin = net annual fee minus running cost.",
        align=WRAP)
    ws.freeze_panes = None

    b.layout = {
        "feed1": feed1, "feed2": feed2, "feed3": feed3, "feed4": feed4, "summary_end": summary_end,
        "mrow": mrow, "per_col": per_col, "tot_col": tot_col, "urow": urow, "blocks": blocks,
        "tf_row0": tf_row0, "gm_row": gm_row, "box_rows": box_rows, "chart_cols": len(CHART_OPTIONS),
        "gm_cols": len(gm_opts) + 1,
    }
    return b


if __name__ == "__main__":
    ap = argparse.ArgumentParser()
    ap.add_argument("--fx", type=float, default=1.11)
    ap.add_argument("--out", default=str(HERE / "kodama-costs.xlsx"))
    args = ap.parse_args()
    book = build(args.fx)
    book.wb.save(args.out)
    print("wrote", args.out)
    print(book.layout["feed1"], book.layout["feed2"], book.layout["feed3"], book.layout["feed4"])
