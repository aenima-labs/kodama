"""Monthly check: what the providers billed against what the cost model expects.

For one calendar month, every provider gets three numbers side by side:

- billed: what the provider charged. Read through its API where we hold a
  credential, otherwise copied by hand from its dashboard into
  checks/<month>.yaml;
- expected: what kodama-api metered that month (Managed Prometheus), priced
  at the list prices in inputs.yaml, plus the plans and fixed lines the cost
  model assumes;
- the difference, flagged when it is larger than the tolerance in inputs.yaml.

Run from the repo root, after `gcloud auth login`:

    uv run python research/cost-model/check.py --month 2026-11           # print the report
    uv run python research/cost-model/check.py --month 2026-11 --write   # also write checks/2026-11.md

Nothing is written anywhere else. Keys are read from Secret Manager into
memory and never printed. See README.md for what each provider needs.
"""

from __future__ import annotations

import argparse
import calendar
import datetime as dt
import json
import os
import re
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from collections import defaultdict
from dataclasses import dataclass, field
from pathlib import Path
from zoneinfo import ZoneInfo

import yaml

sys.path.insert(0, str(Path(__file__).resolve().parent))
import costs  # noqa: E402  (the cost model: prices, fixed lines, formatting)

HERE = Path(__file__).resolve().parent
CHECKS = HERE / "checks"
CFG = costs.IN["check"]
P = costs.P
PROJECT = CFG["gcp_project"]
UA = "kodama-cost-check/1.0"

# Where to read each bill by hand when no API is set up.
DASHBOARDS = {
    "anthropic": "https://platform.claude.com/cost (Cost, the month, group by model)",
    "openai": "https://platform.openai.com/usage (Usage, the month, Cost tab)",
    "gcp": "https://console.cloud.google.com/billing → Reports, the month, group by service",
    "elevenlabs": "https://elevenlabs.io/app/subscription (plan) and its Usage page (characters)",
    "livekit": "https://cloud.livekit.io → project → Billing → Statements, the month (plan, WebRTC participant minutes, downstream GB, total)",
    "apple": "https://developer.apple.com/account (membership; $99 a year)",
    "workspace": "https://admin.google.com → Billing (the month's invoice)",
}


# ------------------------------------------------------------------ the month
@dataclass
class Month:
    key: str                 # "2026-11"
    start: dt.datetime
    end: dt.datetime         # exclusive: the first instant of the next month

    @classmethod
    def parse(cls, key: str) -> "Month":
        y, m = (int(x) for x in key.split("-"))
        start = dt.datetime(y, m, 1, tzinfo=dt.timezone.utc)
        days = calendar.monthrange(y, m)[1]
        return cls(key, start, start + dt.timedelta(days=days))

    @property
    def days(self) -> int:
        return (self.end - self.start).days

    @property
    def label(self) -> str:
        return self.start.strftime("%B %Y")

    @property
    def last_day(self) -> dt.date:
        return (self.end - dt.timedelta(days=1)).date()

    def iso(self, t: dt.datetime) -> str:
        return t.strftime("%Y-%m-%dT%H:%M:%SZ")


def previous_month(today: dt.date | None = None) -> str:
    today = today or dt.date.today()
    first = today.replace(day=1)
    return (first - dt.timedelta(days=1)).strftime("%Y-%m")


# ------------------------------------------------------------------ HTTP and secrets
class Unavailable(Exception):
    """A source could not be read; the message says why and what would fix it."""


def http_json(url: str, *, headers: dict | None = None, data: dict | None = None, timeout: int = 60) -> dict:
    body = json.dumps(data).encode() if data is not None else None
    req = urllib.request.Request(url, data=body, headers={"User-Agent": UA, **(headers or {})})
    if body is not None:
        req.add_header("Content-Type", "application/json")
    for wait in (20, 40, None):   # per-minute quotas (Managed Prometheus) and brief outages pass
        try:
            with urllib.request.urlopen(req, timeout=timeout) as r:
                return json.loads(r.read())
        except urllib.error.HTTPError as e:
            if e.code in (429, 503) and wait:
                retry = e.headers.get("Retry-After", "")
                time.sleep(int(retry) if retry.isdigit() and int(retry) <= 120 else wait)
                continue
            detail = e.read()[:300].decode(errors="replace")
            detail = " ".join(re.sub(r"\b(sk|xi)[-_][\w*-]{6,}", "[key]", detail).split())   # providers echo a masked key
            raise Unavailable(f"HTTP {e.code} from {urllib.parse.urlsplit(url).netloc}: {detail}") from None
        except urllib.error.URLError as e:
            raise Unavailable(f"{urllib.parse.urlsplit(url).netloc} unreachable: {e.reason}") from None
    raise AssertionError("unreachable")


_token: str | None = None


def gcloud_token() -> str:
    global _token
    if _token is None:
        r = subprocess.run(["gcloud", "auth", "print-access-token"], capture_output=True, text=True)
        if r.returncode != 0:
            raise Unavailable("gcloud has no valid credentials: run `gcloud auth login`")
        _token = r.stdout.strip()
    return _token


def secret(env: str, name: str) -> str:
    """A key from the environment, the macOS keychain (service `name`), or
    Secret Manager (secret `name`), in that order. Never printed."""
    if os.environ.get(env):
        return os.environ[env]
    if sys.platform == "darwin":
        r = subprocess.run(["security", "find-generic-password", "-s", name, "-w"], capture_output=True, text=True)
        if r.returncode == 0 and r.stdout.strip():
            if len(r.stdout.strip()) == 128:
                print(f"warning: keychain item {name} is 128 characters, where the `security -w` prompt cuts a "
                      "paste off; if the provider rejects it, store it again with -U -w \"$(pbpaste)\"", file=sys.stderr)
            return r.stdout.strip()
    r = subprocess.run(["gcloud", "secrets", "versions", "access", "latest", f"--secret={name}",
                        f"--project={PROJECT}"], capture_output=True, text=True)
    if r.returncode != 0:
        why = "not found" if "NOT_FOUND" in r.stderr else "not readable"
        raise Unavailable(f"no key: {env} is unset, and {name} is in neither the keychain nor Secret Manager ({why})")
    return r.stdout.strip()


# ------------------------------------------------------------------ metered usage
PROM = f"https://monitoring.googleapis.com/v1/projects/{PROJECT}/location/global/prometheus/api/v1/query"
SERIES = ("kind", "component", "provider", "model")


def prom(expr: str, at: dt.datetime) -> list[dict]:
    q = urllib.parse.urlencode({"query": expr, "time": int(at.timestamp())})
    out = http_json(f"{PROM}?{q}", headers={"Authorization": f"Bearer {gcloud_token()}"})
    if out.get("status") != "success":
        raise Unavailable(f"Prometheus: {out.get('error', out)}")
    return out["data"]["result"]


@dataclass
class Use:
    """One (kind, component, provider, model) series summed over the month."""
    kind: str
    component: str
    provider: str
    model: str
    input: float = 0       # includes cached, for every provider
    cached: float = 0
    output: float = 0
    calls: float = 0
    audio_s: float = 0
    chars: float = 0

    @property
    def uncached(self) -> float:
        return max(0.0, self.input - self.cached)


@dataclass
class Metered:
    uses: list[Use]
    sessions: dict[tuple[str, str], float]          # (kind, role) -> sessions closed
    session_minutes: dict[tuple[str, str], float]   # (kind, role) -> connected minutes


def metered(month: Month) -> Metered:
    rng = f"[{month.days}d]"
    by = ", ".join(SERIES)
    uses: dict[tuple, Use] = {}

    def use(m: dict) -> Use:
        k = tuple(m.get(s, "") for s in SERIES)
        return uses.setdefault(k, Use(*k))

    for r in prom(f"sum by ({by}, direction) (increase(kodama_model_tokens_total{rng}))", month.end):
        setattr(use(r["metric"]), r["metric"]["direction"], float(r["value"][1]))
    for name, attr in (("kodama_model_calls_total", "calls"), ("kodama_audio_seconds_total", "audio_s"),
                       ("kodama_tts_characters_total", "chars")):
        for r in prom(f"sum by ({by}) (increase({name}{rng}))", month.end):
            setattr(use(r["metric"]), attr, float(r["value"][1]))
    sessions = {(r["metric"].get("kind", ""), r["metric"].get("role", "")): float(r["value"][1])
                for r in prom(f"sum by (kind, role) (increase(kodama_sessions_total{rng}))", month.end)}
    minutes = {(r["metric"].get("kind", ""), r["metric"].get("role", "")): float(r["value"][1]) / 60
               for r in prom(f"sum by (kind, role) (increase(kodama_session_active_seconds_sum{rng}))", month.end)}
    return Metered([u for u in uses.values() if u.calls or u.input or u.output or u.chars or u.audio_s],
                   sessions, minutes)


def metered_days(month: Month, provider: str) -> dict[tuple[str, str], dict[str, float]]:
    """(day, model) -> calls, input, cached and output for one provider, a
    UTC day at a time, to set against a bill that has daily token counts."""
    out: dict[tuple[str, str], dict[str, float]] = defaultdict(lambda: defaultdict(float))
    day = dt.timedelta(days=1)
    for name, by in (("kodama_model_tokens_total", "model, direction"), ("kodama_model_calls_total", "model")):
        q = urllib.parse.urlencode({"query": f'sum by ({by}) (increase({name}{{provider="{provider}"}}[1d]))',
                                    "start": int((month.start + day).timestamp()),
                                    "end": int(month.end.timestamp()), "step": "86400"})
        res = http_json(f"{PROM}_range?{q}", headers={"Authorization": f"Bearer {gcloud_token()}"})
        if res.get("status") != "success":
            raise Unavailable(f"Prometheus: {res.get('error', res)}")
        for r in res["data"]["result"]:
            field_ = r["metric"].get("direction", "calls")
            for ts, v in r["values"]:
                d = (dt.datetime.fromtimestamp(float(ts), dt.timezone.utc) - day).date().isoformat()
                out[(d, r["metric"].get("model", ""))][field_] += float(v)
    return {k: dict(v) for k, v in out.items()}


# ------------------------------------------------------------------ pricing what was metered
def price_key(model: str, day: dt.date) -> str:
    """The prices.tokens key for a counter's model name on a day."""
    model = CFG["aliases"].get(model, model)
    for step in CFG["dated_prices"].get(model, []):
        if day <= step["until"]:
            return step["key"]
    return model


def billed_by(provider: str) -> str | None:
    """Which bill a counter's provider lands on: a key of `bill_of_provider`,
    "local" for models on our own machines, None when it is not mapped."""
    return CFG["bill_of_provider"].get(provider)


@dataclass
class Priced:
    use: Use
    bill: str | None
    usd: float
    how: str                  # the price applied, or why there is none
    unpriced: bool = False
    low: float | None = None  # the least it can be, when the counters leave a price open

    @property
    def least(self) -> float:
        return self.usd if self.low is None else self.low


def price(u: Use, day: dt.date) -> Priced:
    bill = billed_by(u.provider)
    if bill is None:
        return Priced(u, None, 0.0, f"provider {u.provider!r} is not in check.bill_of_provider", unpriced=True)
    if bill == "local":
        return Priced(u, bill, 0.0, "runs on our machine, not billed")
    if u.provider == "gemini-live":
        g = P["gemini_live"]
        m = costs.M["gemini_live"]
        # The counter does not split audio from text. Use the measured share of
        # listener audio in a Live turn's prompt, as costs.live() does; the bill's
        # SKUs say how far off that is.
        audio = min(1.0, costs.TURN["listener_speech_s"] * g["audio_tokens_per_second"] / (m["input"] / m["turns"]))
        usd = (u.input * (audio * g["audio_input"] + (1 - audio) * g["text_input"]) + u.output * g["audio_output"]) / 1e6
        return Priced(u, bill, usd, f"Live: {audio:.0%} of input as audio, output as audio")
    if u.component == "stt" or u.model in P["stt"]:
        p = P["stt"].get(CFG["aliases"].get(u.model, u.model))
        if p:
            return Priced(u, bill, u.audio_s / 60 * p["per_minute"], f"${p['per_minute']}/min")
    if u.component == "tts" or u.model in P["tts"]:
        p = P["tts"].get(CFG["aliases"].get(u.model, u.model))
        if p:
            return Priced(u, bill, u.chars / 1000 * p["per_1k_chars"], f"${p['per_1k_chars']}/1k chars")
    key = price_key(u.model, day)
    p = P["tokens"].get(key)
    if p is None:
        return Priced(u, bill, 0.0, f"no price for {u.model!r} in inputs.yaml", unpriced=True)
    usd = (u.uncached * p["input"] + u.cached * p["cached"] + u.output * p["output"]) / 1e6
    # The counter's uncached input includes cache writes, which cost more.
    # Kodama marks its Anthropic prompts for caching (costs.py prices the
    # uncached tail as 5-minute writes) and OpenAI caches GPT-5.6 prompts on its
    # own, but a prompt that is never read again, or one sent before caching
    # worked, is plain input. So it is a range: all plain input to all writes.
    # The bill's token counts say where in it the month fell. Kodama's Anthropic
    # classifiers mark nothing for caching.
    if "write" in p and not (u.provider == "anthropic" and u.component.startswith("classifier.")):
        hi = usd + u.uncached * (p["write"] - p["input"]) / 1e6
        return Priced(u, bill, hi, key + " (uncached as plain input to cache writes)", low=usd)
    return Priced(u, bill, usd, key)


# ------------------------------------------------------------------ bills
@dataclass
class Bill:
    usd: float | None = None
    native: tuple[float, str] | None = None     # (amount, currency) as billed
    lines: dict[str, float] = field(default_factory=dict)   # label -> USD
    facts: dict[str, object] = field(default_factory=dict)  # plan, characters, minutes, ...
    source: str = ""
    error: str = ""            # why the API was not read
    other: dict[str, float] = field(default_factory=dict)   # lines on the account not counted as Kodama's, not in usd
    tokens: dict[tuple[str, str], dict[str, float]] = field(default_factory=dict)  # (day, model) -> counts and usd

    @property
    def missing(self) -> bool:
        return self.usd is None


def by_hand(entry: dict | None, eur_usd: float) -> Bill | None:
    """A bill copied from a dashboard into checks/<month>.yaml."""
    if not entry or entry.get("amount") is None:
        return None
    cur = entry.get("currency", "USD").upper()
    rate = {"USD": 1.0, "EUR": eur_usd}.get(cur)
    if rate is None:
        raise SystemExit(f"checks yaml: currency {cur} has no rate; use USD or EUR")
    lines = {k: v * rate for k, v in (entry.get("lines") or {}).items()}
    facts = {k: v for k, v in entry.items() if k not in ("amount", "currency", "lines", "read_on", "source")}
    src = f"by hand: {entry.get('source', 'dashboard')}, read {entry.get('read_on', '?')}"
    return Bill(entry["amount"] * rate, (entry["amount"], cur), lines, facts, src)


ANTHROPIC = "https://api.anthropic.com/v1/organizations"


def bare_model(model: str) -> str:
    """claude-haiku-4-5-20251001 -> claude-haiku-4-5 and gpt-4.1-mini-2025-04-14
    -> gpt-4.1-mini, the names the counters use."""
    return re.sub(r"-(\d{8}|\d{4}-\d{2}-\d{2})$", "", model or "")


def anthropic_bill(month: Month) -> Bill:
    """The month's cost by API key and model, and the tokens per day and model,
    from the Usage and Cost Analytics API. Lines on keys outside
    `check.accounts.anthropic_workspaces` are listed apart and not compared."""
    key = secret("ANTHROPIC_ADMIN_KEY", CFG["secrets"]["anthropic_admin"])
    h = {"x-api-key": key, "anthropic-version": "2026-10-21",
         "anthropic-beta": "analytics-usage-cost-2026-08-24"}

    def listing(path: str) -> list[dict]:
        out, after = [], None
        while True:
            q = {"limit": 100, **({"after_id": after} if after else {})}
            page = http_json(f"{ANTHROPIC}/{path}?" + urllib.parse.urlencode(q), headers=h)
            out += page.get("data", [])
            if not page.get("has_more"):
                return out
            after = page.get("last_id")

    def analytics(what: str, groups: list[str]) -> tuple[list[dict], str]:
        rows, nxt = [], None
        while True:
            q = [("starting_at", month.iso(month.start)), ("ending_at", month.iso(month.end)),
                 ("time_bucket_width", "1d"), ("limit", 1000)] + [("group_by[]", g) for g in groups]
            if nxt:
                q.append(("page", nxt))
            page = http_json(f"{ANTHROPIC}/analytics/{what}?" + urllib.parse.urlencode(q), headers=h)
            rows += page.get("data", [])
            if not page.get("has_more"):
                return rows, page.get("data_refreshed_at") or "no refresh time"
            nxt = page["next_page"]

    spaces = {w["id"]: w.get("name") or w["id"] for w in listing("workspaces")}
    keys = {k["id"]: (k.get("name") or k["id"], spaces.get((k.get("scope") or {}).get("workspace_id"), "Default"))
            for k in listing("api_keys")}
    ours_ws = set(CFG["accounts"]["anthropic_workspaces"])

    def ours(key_id: str | None) -> bool:
        return not ours_ws or (key_id in keys and keys[key_id][1] in ours_ws)

    def label(g: dict) -> str:
        k = g.get("api_key_id")
        name = f"{keys[k][0]} ({keys[k][1]})" if k in keys else (k or "no key: Console, Claude Code")
        return f"{name} · {g.get('model') or 'other'}"

    lines: dict[str, float] = defaultdict(float)
    other: dict[str, float] = defaultdict(float)
    tokens: dict[tuple[str, str], dict[str, float]] = defaultdict(lambda: defaultdict(float))
    listed = 0.0
    rows, refreshed = analytics("cost", ["model", "api_key_id"])
    for r in rows:
        g, amount = r["group"], float(r["cost"]["amount"]) / 100
        if not ours(g.get("api_key_id")):
            other[label(g)] += amount
            continue
        lines[label(g)] += amount
        listed += float(r["cost"].get("list_amount") or r["cost"]["amount"]) / 100
        tokens[(r["starting_at"][:10], bare_model(g.get("model")))]["usd"] += amount
    for r in analytics("usage", ["model", "api_key_id"])[0]:
        g, u = r["group"], r.get("usage") or {}
        if not ours(g.get("api_key_id")):
            continue
        t = tokens[(r["starting_at"][:10], bare_model(g.get("model")))]
        t["requests"] += u.get("requests") or 0
        t["uncached"] += u.get("uncached_input_tokens") or 0
        t["writes"] += sum((u.get("cache_creation") or {}).values())
        t["reads"] += u.get("cache_read_input_tokens") or 0
        t["output"] += u.get("output_tokens") or 0
    total = sum(lines.values())
    facts: dict[str, object] = {"list price": listed}
    if other:
        facts["outside the comparison"] = sum(other.values())
    return Bill(total, (total, "USD"), dict(lines), facts, f"API: Anthropic cost analytics ({refreshed})",
                other=dict(other), tokens={k: dict(v) for k, v in tokens.items()})


def openai_bill(month: Month) -> Bill:
    """The month's cost by project and line item, and the tokens per day and
    model, from the organization costs and usage endpoints. Projects outside
    `check.accounts.openai_projects` (when it names any) are listed apart and
    not compared."""
    key = secret("OPENAI_ADMIN_KEY", CFG["secrets"]["openai_admin"])
    h = {"Authorization": f"Bearer {key}"}
    projects, after = {}, None
    while True:
        q = {"limit": 100, **({"after": after} if after else {})}
        page = http_json("https://api.openai.com/v1/organization/projects?" + urllib.parse.urlencode(q), headers=h)
        projects.update({p["id"]: p.get("name") or p["id"] for p in page.get("data", [])})
        if not page.get("has_more"):
            break
        after = page.get("last_id")
    ours_p = set(CFG["accounts"]["openai_projects"])

    def project(r: dict) -> str:
        return projects.get(r.get("project_id"), r.get("project_id") or "no project")

    def buckets(path: str, groups: list[str]):
        nxt = None
        while True:
            q = [("start_time", int(month.start.timestamp())), ("end_time", int(month.end.timestamp())),
                 ("bucket_width", "1d"), ("limit", 31)] + [("group_by", g) for g in groups]
            if nxt:
                q.append(("page", nxt))
            page = http_json(f"https://api.openai.com/v1/organization/{path}?" + urllib.parse.urlencode(q), headers=h)
            for b in page.get("data", []):
                day = dt.datetime.fromtimestamp(b["start_time"], dt.timezone.utc).date().isoformat()
                for r in b.get("results", []):
                    yield day, r
            if not page.get("has_more"):
                return
            nxt = page["next_page"]

    lines: dict[str, float] = defaultdict(float)
    other: dict[str, float] = defaultdict(float)
    usd_by: dict[tuple[str, str], float] = defaultdict(float)
    for day, r in buckets("costs", ["project_id", "line_item"]):
        amt = r.get("amount") or {}
        if (amt.get("currency") or "usd").lower() != "usd":
            raise Unavailable(f"OpenAI billed in {amt.get('currency')}; only USD is handled")
        proj, item, value = project(r), r.get("line_item") or "other", float(amt.get("value") or 0)
        if ours_p and proj not in ours_p:
            other[f"{proj} · {item}"] += value
            continue
        lines[f"{proj} · {item}"] += value
        usd_by[(day, bare_model(item.split(",")[0].strip()))] += value   # "gpt-5.6-luna, cached input"
    tokens: dict[tuple[str, str], dict[str, float]] = defaultdict(lambda: defaultdict(float))
    for path in ("usage/completions", "usage/embeddings"):
        for day, r in buckets(path, ["project_id", "model"]):
            if ours_p and project(r) not in ours_p:
                continue
            t = tokens[(day, bare_model(r.get("model")))]
            inp, reads = r.get("input_tokens") or 0, r.get("input_cached_tokens") or 0
            writes = r.get("input_cache_write_tokens") or 0
            t["requests"] += r.get("num_model_requests") or 0
            t["uncached"] += r.get("input_uncached_tokens", inp - reads - writes) or 0
            t["writes"] += writes
            t["reads"] += reads
            t["output"] += r.get("output_tokens") or 0
    for k, v in usd_by.items():
        if k in tokens:   # transcription is billed by the minute and has no tokens
            tokens[k]["usd"] = v
    total = sum(lines.values())
    facts = {"outside the comparison": sum(other.values())} if other else {}
    return Bill(total, (total, "USD"), dict(lines), facts, "API: OpenAI organization costs and usage",
                other=dict(other), tokens={k: dict(v) for k, v in tokens.items()})


def bigquery(project: str, sql: str) -> list[dict[str, str]]:
    out = http_json(f"https://bigquery.googleapis.com/bigquery/v2/projects/{project}/queries",
                    headers={"Authorization": f"Bearer {gcloud_token()}"},
                    data={"query": sql, "useLegacySql": False, "timeoutMs": 60000})
    if not out.get("jobComplete"):
        raise Unavailable("BigQuery did not finish within 60 s")
    names = [f["name"] for f in out["schema"]["fields"]]
    return [dict(zip(names, (c["v"] for c in r["f"]))) for r in out.get("rows", [])]


def gcp_bill(month: Month) -> Bill:
    table = os.environ.get("KODAMA_BILLING_EXPORT") or CFG["gcp_billing_export"]
    if not table:
        raise Unavailable("no Cloud Billing export to BigQuery is configured (check.gcp_billing_export)")
    project = table.split(".")[0]
    invoice = f"invoice.month = '{month.start:%Y%m}'"
    try:
        seen = bigquery(project, f"SELECT MIN(usage_start_time) AS since, MAX(usage_end_time) AS until "
                                 f"FROM `{table}` WHERE {invoice} AND cost_type = 'regular'")   # tax and rounding rows span the month
    except Unavailable as e:
        if "Not found: Table" in str(e):
            raise Unavailable(f"{table} does not exist yet: the export's first load lands hours after it is "
                              "turned on") from None
        raise
    # An invoice month runs on Pacific time. Rows arrive hourly, hours late; a new
    # export backfills from the start of the month before it, at its own pace, so a
    # partial table is not the bill.
    pacific = ZoneInfo("America/Los_Angeles")
    starts = dt.datetime(month.start.year, month.start.month, 1, tzinfo=pacific)
    ends = dt.datetime(month.end.year, month.end.month, 1, tzinfo=pacific)
    utc = dt.timezone.utc

    def at(field: str) -> dt.datetime | None:
        v = seen[0].get(field) if seen else None
        return dt.datetime.fromtimestamp(float(v), utc) if v else None

    since, until = at("since"), at("until")
    grace = dt.timedelta(hours=3)
    if since is None or until is None or since > starts + grace or until < ends - grace:
        held = f"usage from {since:%Y-%m-%d %H:%M} to {until:%Y-%m-%d %H:%M} UTC" if since and until else "no usage"
        raise Unavailable(f"the export holds {held} for the {month.start:%B} invoice, which runs from "
                          f"{starts.astimezone(utc):%Y-%m-%d %H:%M} to {ends.astimezone(utc):%Y-%m-%d %H:%M} UTC: "
                          "the export started later, or its load or backfill has not caught up")
    rows = bigquery(project, f"""
        SELECT project.id AS project, service.description AS service,
               SUM(cost) + SUM(IFNULL((SELECT SUM(c.amount) FROM UNNEST(credits) c), 0)) AS net,
               SUM(cost / currency_conversion_rate)
                 + SUM(IFNULL((SELECT SUM(c.amount) FROM UNNEST(credits) c), 0) / currency_conversion_rate) AS net_usd,
               ANY_VALUE(currency) AS currency
        FROM `{table}`
        WHERE {invoice}
        GROUP BY project, service""")
    lines: dict[str, float] = defaultdict(float)
    other: dict[str, float] = defaultdict(float)
    native, currency = 0.0, ""
    for r in rows:
        if r["project"] != PROJECT:   # other projects on the billing account; no project: tax, rounding
            other[f"{r['project'] or 'no project'} · {r['service']}"] += float(r["net_usd"])
            continue
        lines[r["service"]] += float(r["net_usd"])
        native += float(r["net"])
        currency = r["currency"]
    total = sum(lines.values())
    facts: dict[str, object] = {"invoice month (Pacific time), UTC": f"{starts.astimezone(utc):%Y-%m-%d %H:%M} to "
                                                                       f"{ends.astimezone(utc):%Y-%m-%d %H:%M}",
                                "export holds usage, UTC": f"{since:%Y-%m-%d %H:%M} to {until:%Y-%m-%d %H:%M}"}
    if other:
        facts["outside the comparison"] = sum(other.values())
    return Bill(total, (native, currency or "?"), dict(lines), facts, f"API: billing export {table}",
                other={k: v for k, v in other.items() if abs(v) >= 0.005})


def elevenlabs_bill(month: Month) -> Bill:
    key = secret("ELEVENLABS_API_KEY", CFG["secrets"]["elevenlabs"])
    h = {"xi-api-key": key}
    sub = http_json("https://api.elevenlabs.io/v1/user/subscription", headers=h)
    # character_count and character_limit are credits, for the period that ends
    # at next_character_count_reset_unix (not the calendar month).
    reset = sub.get("next_character_count_reset_unix")
    facts: dict[str, object] = {
        "plan": sub.get("tier"), "billing period": sub.get("billing_period"), "status": sub.get("status"),
        "credit limit a period": sub.get("character_limit"), "credits this period": sub.get("character_count"),
        "period ends": dt.datetime.fromtimestamp(reset, dt.timezone.utc).date().isoformat() if reset else "?",
        "overage allowed": "no: calls fail past the limit" if sub.get("max_credit_limit_extension") == 0 else "yes",
    }
    over = sub.get("current_overage") or {}
    if over.get("amount") not in (None, "", "0", "0.00"):
        facts["overage this period"] = f"{over.get('amount')} {over.get('currency', '')}".strip()
    for metric, label in (("tts_characters", "characters in the month"), ("credits", "credits in the month")):
        try:
            # A cumulative series is a running total by day: its last value is the month's.
            q = {"start_unix": int(month.start.timestamp() * 1000), "end_unix": int(month.end.timestamp() * 1000) - 1,
                 "aggregation_interval": "cumulative", "metric": metric, "breakdown_type": "none"}
            u = http_json("https://api.elevenlabs.io/v1/usage/character-stats?" + urllib.parse.urlencode(q), headers=h)
            facts[label] = int(sum(v[-1] for v in u.get("usage", {}).values() if v))
        except Unavailable as e:
            facts[label] = f"not read ({e})"
    annual = "annual" in str(sub.get("billing_period"))   # monthly_period, annual_period
    per = 12 if annual else 1
    note = " (annual plan: a twelfth of the yearly charge)" if annual else ""
    # Past invoices are not in the API, but the next one is: the plan's charge
    # with tax and discounts, a period ahead. A month without a plan change
    # costs the same.
    inv = sub.get("next_invoice") or {}
    if inv.get("amount_due_cents") is not None and str(sub.get("currency", "usd")).lower() == "usd":
        due = inv["amount_due_cents"] / 100
        when = dt.datetime.fromtimestamp(inv["next_payment_attempt_unix"], dt.timezone.utc).date().isoformat() \
            if inv.get("next_payment_attempt_unix") else "?"
        facts["next invoice"] = f"${due:,.2f} on {when}; tax {inv.get('tax_cents') or 0} ¢, " \
                                f"discounts: {len(inv.get('discounts') or [])}"
        if sub.get("open_invoices"):
            facts["unpaid invoices"] = len(sub["open_invoices"])
        if sub.get("pending_change"):
            facts["pending plan change"] = json.dumps(sub["pending_change"])[:120]
        return Bill(due / per, (due, "USD"), {f"{sub.get('tier')} plan, next invoice{note}": due / per}, facts,
                    "API: ElevenLabs subscription, its next invoice (past invoices are not in the API)")
    plan = P["elevenlabs_plans"].get(str(sub.get("tier", "")).lower())
    if plan is None:
        return Bill(None, None, {}, facts, "API: ElevenLabs subscription",
                    f"no next invoice, and plan {sub.get('tier')!r} has no price in inputs.yaml; "
                    "copy the invoice into the month's yaml")
    return Bill(plan["monthly"], (plan["monthly"] * per, "USD"), {f"{sub.get('tier')} plan{note}": plan["monthly"]},
                facts, "API: ElevenLabs subscription (no next invoice; plan price from inputs.yaml)")


def livekit_bill(month: Month) -> Bill:
    # The Analytics API serves the Scale plan and above, and only the last
    # seven days, so a past month's bill is read from the dashboard.
    raise Unavailable("LiveKit's Analytics API needs the Scale plan and covers 7 days; read the dashboard")


OPTIONAL = {"apple", "workspace"}   # fixed contracts, entered when an invoice changes

FETCH = {"anthropic": anthropic_bill, "openai": openai_bill, "gcp": gcp_bill,
         "elevenlabs": elevenlabs_bill, "livekit": livekit_bill}


def bills(month: Month, hand: dict, eur_usd: float, offline: bool) -> dict[str, Bill]:
    out: dict[str, Bill] = {}
    for name in DASHBOARDS:
        manual = by_hand(hand.get(name), eur_usd)
        api_error = ""
        if name in FETCH and not offline and manual is None:
            try:
                out[name] = FETCH[name](month)
                continue
            except Unavailable as e:
                api_error = str(e)
        if manual is not None:
            out[name] = manual
        else:
            out[name] = Bill(error=api_error or "not read")
    return out


# ------------------------------------------------------------------ expectations
@dataclass
class Row:
    name: str
    bill: str                      # key into bills()
    expected: float
    basis: str                     # what `expected` is made of
    billed: float | None = None
    part: str | None = None        # a line of a bill (GCP's Vertex AI) or None for the whole bill
    detail: list[str] = field(default_factory=list)
    optional: bool = False         # a fixed contract: compared when its invoice is entered
    low: float | None = None       # `expected` is then the top of a range from `low`

    @property
    def least(self) -> float:
        return self.expected if self.low is None else self.low

    def gap(self) -> float:
        """Billed beyond the expected range: positive over, negative under, 0 within."""
        if self.billed is None:
            return 0.0
        if self.billed > self.expected:
            return self.billed - self.expected
        return min(0.0, self.billed - self.least)

    def verdict(self) -> str:
        if self.billed is None:
            return "not entered" if self.optional else "no bill"
        tol = max(CFG["tolerance"]["usd"], CFG["tolerance"]["share"] * abs(self.expected))
        if abs(self.gap()) <= tol:
            return "ok"
        return "over" if self.gap() > 0 else "under"


def gcp_platform_expected(state: str, sessions: float) -> tuple[float, str]:
    """GCP apart from Vertex AI: the platform as deployed, or scaled to zero
    with kodama-api up for the month's actual sessions (costs.platform_zero's
    formula with measured sessions in place of a profile)."""
    if state != "zero":
        return sum(costs.gcp_fixed().values()), "platform as deployed (costs.gcp_fixed)"
    z, g = costs.ST["platform_zero"], P["gcp_europe_west1"]
    secs = costs.up_hours(sessions, costs.session_window(z["start_min"])) * 3600
    run = (max(0, z["vcpu"] * secs - g["run_free_vcpu_seconds"]) * g["run_vcpu_second"]
           + max(0, z["gib"] * secs - g["run_free_gib_seconds"]) * g["run_gib_second"])
    idle = sum(float(v) for v in z["idle"].values())
    return idle + run, f"platform scaled to zero: idle lines + kodama-api up {secs / 3600:,.0f} h for {sessions:,.0f} sessions"


def expectations(month: Month, priced: list[Priced], met: Metered, state: str) -> list[Row]:
    per_bill: dict[str, float] = defaultdict(float)
    least: dict[str, float] = defaultdict(float)
    for p in priced:
        if p.bill:
            per_bill[p.bill] += p.usd
            least[p.bill] += p.least
    rows = [
        Row("Anthropic", "anthropic", per_bill["anthropic"],
            "metered tokens × list price; uncached input from plain input to cache writes",
            low=least["anthropic"] if least["anthropic"] < per_bill["anthropic"] else None),
        Row("OpenAI", "openai", per_bill["openai"],
            "metered tokens, audio and characters × list price; uncached input from plain input to cache writes",
            low=least["openai"] if least["openai"] < per_bill["openai"] else None),
        Row("GCP: Vertex AI", "gcp", per_bill["vertex"], "metered Gemini tokens × list price", part="Vertex AI"),
    ]
    plat, basis = gcp_platform_expected(state, sum(met.sessions.values()))
    rows.append(Row("GCP: everything else", "gcp", plat, basis, part="*rest"))

    el_plan = CFG["elevenlabs_plan"]
    el = P["elevenlabs_plans"][el_plan]
    el_chars = sum(p.use.chars for p in priced if p.bill == "elevenlabs")
    el_over = max(0.0, el_chars - el["chars"]) * P["tts"]["eleven_turbo_v2_5"]["per_1k_chars"] / 1000
    rows.append(Row("ElevenLabs", "elevenlabs", el["monthly"] + el_over,
                    f"{el_plan} plan ${el['monthly']}" + (f" + overage ${el_over:.2f}" if el_over else ""),
                    detail=[f"metered: {el_chars:,.0f} characters of the plan's {el['chars']:,}"]))

    lk_plan = CFG["livekit_plan"]
    lk = P["livekit_cloud"]["plans"][lk_plan]
    # Connected minutes, or the audio spoken and heard when that is more: until
    # kodama#237 the session histogram misses all but the last heartbeat's seconds.
    connected = sum(met.session_minutes.values())
    spoken = sum(p.use.audio_s for p in priced if p.use.component in ("stt", "tts")) / 60
    minutes = max(connected, spoken)
    participant_min = 2 * minutes   # listener or donor + Kodama's agent
    lk_over = max(0.0, participant_min - lk["webrtc_minutes"]) * (lk["overage"] or 0)
    rows.append(Row("LiveKit Cloud", "livekit", lk["monthly"] + lk_over,
                    f"{lk_plan} plan ${lk['monthly']}" + (f" + overage ${lk_over:.2f}" if lk_over else ""),
                    detail=[f"metered: {connected:,.0f} connected minutes, {spoken:,.0f} minutes of speech; "
                            f"at least {participant_min:,.0f} participant minutes of the plan's {lk['webrtc_minutes']:,}"]))
    rows.append(Row("Apple Developer Program", "apple", P["other_monthly"]["apple_developer"],
                    "$99 a year, monthly share", optional=True))
    rows.append(Row("Google Workspace", "workspace", 2 * P["other_monthly"]["workspace_user_eur"] * CFG["eur_usd"],
                    "2 users × Business Starter list price", optional=True))
    return rows


def settle(rows: list[Row], got: dict[str, Bill]) -> None:
    """Fill in `billed` from the bills, splitting GCP into Vertex AI and the rest."""
    for r in rows:
        b = got[r.bill]
        if b.missing:
            continue
        if r.part is None:
            r.billed = b.usd
        elif r.part == "*rest":
            vertex = b.lines.get("Vertex AI")
            r.billed = b.usd - vertex if vertex is not None else None
        else:
            r.billed = b.lines.get(r.part)
    # A GCP bill read by hand with no per-service lines: compare the total.
    g = got["gcp"]
    if not g.missing and "Vertex AI" not in g.lines:
        parts = [r for r in rows if r.bill == "gcp"]
        total = Row("GCP (total; no per-service lines)", "gcp", sum(r.expected for r in parts),
                    " + ".join(r.basis for r in parts), billed=g.usd)
        i = rows.index(parts[0])
        rows[i:i + len(parts)] = [total]


# ------------------------------------------------------------------ report
def table(head: list[str], rows: list[list[str]], numeric: set[int]) -> str:
    """A markdown table; columns in `numeric` are right-aligned."""
    out = ["| " + " | ".join(head) + " |",
           "|" + "|".join("--:" if i in numeric else "---" for i in range(len(head))) + "|"]
    out += ["| " + " | ".join(str(c) for c in r) + " |" for r in rows]
    return "\n".join(out)


def usd(x: float | None) -> str:
    if x is None:
        return "—"
    return "−" + costs.usd(-x) if x < 0 else costs.usd(x)


def fact(v: object) -> str:
    return f"{v:,}" if isinstance(v, int) else f"{v:,.2f}" if isinstance(v, float) else str(v)


def elevenlabs_findings(b: Bill, priced: list[Priced]) -> str:
    """ElevenLabs' own character count against the metered one, and what the
    plan's credit limit covers at the month's credits per character."""
    chars, credits = b.facts.get("characters in the month"), b.facts.get("credits in the month")
    if not isinstance(chars, int):
        return ""
    metered_chars = sum(p.use.chars for p in priced if p.bill == "elevenlabs")
    out = [f"\nElevenLabs counted {chars:,} characters; kodama-api metered {metered_chars:,.0f}"
           + (f" ({(metered_chars - chars) / chars:+.1%})." if chars else ".")]
    limit = b.facts.get("credit limit a period")
    if isinstance(credits, int) and credits and chars and isinstance(limit, int):
        per = credits / chars
        assumed = P["elevenlabs_plans"][CFG["elevenlabs_plan"]]["chars"]
        out.append(f"They took {credits:,} credits, {per:.2f} a character. The plan's {limit:,} credits a period "
                   f"cover about {limit / per:,.0f} characters at that rate; `inputs.yaml` assumes {assumed:,}.")
    return " ".join(out)


def signed(x: float) -> str:
    return ("+" if x >= 0 else "−") + usd(abs(x))


def span(lo: float, hi: float) -> str:
    return usd(hi) if hi - lo < 0.005 else f"{usd(lo)}–{usd(hi)}"


def difference(r: Row) -> str:
    if r.billed is None:
        return "—"
    if r.low is not None and r.gap() == 0:
        return "within"
    return signed(r.gap())


def pair(billed: float, metered: float) -> str:
    return f"{billed:,.0f} / {metered:,.0f}"


TOKEN_BILLS = {"anthropic": "Anthropic", "openai": "OpenAI"}   # bills that count tokens by day and model


def token_check(name: str, b: Bill, met: dict[tuple[str, str], dict[str, float]]) -> str:
    """The bill's tokens on Kodama's keys against kodama-api's counters: by
    model for the month, then the days on which they part."""
    if not b.tokens:
        return ""
    met = {k: v for k, v in met.items() if v.get("input") or v.get("output")}   # not transcription or speech

    def inp(t: dict) -> float:
        return t.get("uncached", 0) + t.get("writes", 0) + t.get("reads", 0)

    def tot(src: dict, model: str, f) -> float:
        return sum(f(v) if callable(f) else v.get(f, 0) for (_, m), v in src.items() if m == model)

    out = [f"## {name}: the bill's tokens against the meter\n",
           "Each cell is billed / metered. The bill counts every request on Kodama's keys, the meter only those "
           "kodama-api made; local runs, evals, probes, judges and experiments on the same keys show as billed "
           "above metered. The counter's input includes cache reads and writes.\n"]
    rows = []
    for m in sorted({m for _, m in b.tokens} | {m for _, m in met}):
        bi, mi = tot(b.tokens, m, inp), tot(met, m, "input")
        rows.append([m, pair(tot(b.tokens, m, "requests"), tot(met, m, "calls")), pair(bi, mi),
                     pair(tot(b.tokens, m, "reads"), tot(met, m, "cached")), f"{tot(b.tokens, m, 'writes'):,.0f}",
                     pair(tot(b.tokens, m, "output"), tot(met, m, "output")), usd(tot(b.tokens, m, "usd")),
                     f"{(bi - mi) / bi:.0%}" if bi else "—"])
    out.append(table(["model", "requests", "input", "cache reads", "cache writes (bill)", "output", "billed",
                      "input not metered"], rows, {1, 2, 3, 4, 5, 6, 7}))
    unc = sum(v.get("uncached", 0) for v in b.tokens.values())
    wr = sum(v.get("writes", 0) for v in b.tokens.values())
    if unc + wr:
        out.append(f"\nCache writes were {wr / (unc + wr):.0%} of the uncached input billed; the expected range "
                   "runs from none to all of it.")
    odd = []
    for d, m in sorted(set(b.tokens) | set(met)):
        bt, mt = b.tokens.get((d, m), {}), met.get((d, m), {})
        bi, mi, br, mr = inp(bt), mt.get("input", 0), bt.get("requests", 0), mt.get("calls", 0)
        if abs(bi - mi) > max(0.05 * max(bi, mi), 20_000) or abs(br - mr) > max(0.05 * max(br, mr), 20):
            odd.append([d, m, pair(br, mr), pair(bi, mi), pair(bt.get("reads", 0), mt.get("cached", 0)),
                        f"{bt.get('writes', 0):,.0f}", usd(bt["usd"]) if "usd" in bt else "—"])
    if odd:
        out.append("\nDays on which they differ by more than 5%:\n")
        out.append(table(["day (UTC)", "model", "requests", "input", "cache reads", "cache writes (bill)", "billed"],
                         odd, {2, 3, 4, 5, 6}))
    else:
        out.append("\nNo day differs by more than 5%.")
    return "\n".join(out) + "\n"


def report(month: Month, rows: list[Row], got: dict[str, Bill], priced: list[Priced], met: Metered,
           hand: dict, state: str, days: dict[str, dict[tuple[str, str], dict[str, float]]]) -> tuple[str, int]:
    out: list[str] = []
    w = out.append
    flagged = [r for r in rows if r.verdict() in ("over", "under")]
    missing = [r for r in rows if r.verdict() == "no bill"]
    w(f"# Cost check, {month.label}\n")
    w(f"Bills for {month.start:%-d %b} to {month.last_day:%-d %b %Y} (UTC) against the cost model "
      f"(`research/cost-model/`). Written by `check.py --month {month.key}` on {dt.date.today():%-d %b %Y}. "
      f"A line is flagged when billed and expected differ by more than "
      f"${CFG['tolerance']['usd']} and {CFG['tolerance']['share']:.0%}. "
      f"EUR at {CFG['eur_usd']} USD where a bill was read by hand.\n")

    w("## Summary\n")
    tb = [[r.name, usd(r.billed), span(r.least, r.expected), difference(r), r.verdict(), r.basis] for r in rows]
    with_bill = [r for r in rows if r.billed is not None]
    total = Row("", "", sum(r.expected for r in with_bill), "", billed=sum(r.billed for r in with_bill),
                low=sum(r.least for r in with_bill))
    tb.append(["**with a bill**", f"**{usd(total.billed)}**", f"**{span(total.least, total.expected)}**",
               f"**{difference(total)}**", "", ""])
    w(table(["", "billed", "expected", "difference", "verdict", "expected is"], tb, {1, 2, 3}))
    w("")
    if flagged:
        w("Flagged: " + "; ".join(f"{r.name} ({r.verdict()} by {usd(abs(r.gap()))})" for r in flagged) + ".")
    if missing:
        w("No bill yet: " + ", ".join(r.name for r in missing) + ". The Bills section says where to read each.")
    for key, label in TOKEN_BILLS.items():
        a = got[key]
        if a.tokens and days.get(key):
            billed_in = sum(v.get("uncached", 0) + v.get("writes", 0) + v.get("reads", 0) for v in a.tokens.values())
            metered_in = sum(v.get("input", 0) for v in days[key].values())
            if billed_in and (billed_in - metered_in) / billed_in > CFG["tolerance"]["share"]:
                w(f"{label}: {(billed_in - metered_in) / billed_in:.0%} of the input tokens billed on Kodama's keys "
                  f"were not metered by kodama-api; the {label} token section says which days.")
    w("")

    w("## Plans in use\n")
    el, lk = got["elevenlabs"], got["livekit"]
    plan_rows = [
        ["ElevenLabs", CFG["elevenlabs_plan"], str(el.facts.get("plan", "—")),
         "; ".join(f"{k}: {fact(v)}" for k, v in el.facts.items() if k != "plan") or "—"],
        ["LiveKit Cloud", CFG["livekit_plan"], str(lk.facts.get("plan", "—")),
         "; ".join(f"{k}: {fact(v)}" for k, v in lk.facts.items() if k != "plan") or "—"],
    ]
    w(table(["", "the model assumes", "in use", "facts read"], plan_rows, set()))
    for name, b, key in (("ElevenLabs", el, "elevenlabs_plan"), ("LiveKit", lk, "livekit_plan")):
        plan = str(b.facts.get("plan", "")).lower()
        if plan and plan != CFG[key]:
            w(f"\n**{name} is on {plan}, the model assumes {CFG[key]}.** Set `check.{key}` and the doc's plan lines.")
    for r in rows:
        if r.detail:
            w(f"\n{r.name}, " + "; ".join(r.detail) + ".")
    w(elevenlabs_findings(el, priced))
    w("")

    w("## Metered usage, priced\n")
    w(f"From the counters kodama-api exports to Managed Prometheus (`increase(...[{month.days}d])` at "
      f"{month.iso(month.end)}), every presence, real and eval. Usage outside kodama-api is not here: "
      "Circumstances' judge calls, local development, other projects on the same keys.\n")
    agg: dict[tuple, list] = {}
    for p in priced:
        u = p.use
        k = (p.bill or "local", u.provider, u.model, u.component, u.kind)
        a = agg.setdefault(k, [0, 0, 0, 0, 0, 0, 0.0, p.how, 0.0])
        a[0] += u.calls; a[1] += u.input; a[2] += u.cached; a[3] += u.output
        a[4] += u.audio_s; a[5] += u.chars; a[6] += p.usd; a[8] += p.least
    mrows = []
    for (bill, prov, model, comp, kind), a in sorted(agg.items(), key=lambda kv: (-kv[1][6], kv[0])):
        other = []
        if a[4]:
            other.append(f"{a[4] / 60:,.1f} min audio")
        if a[5]:
            other.append(f"{a[5]:,.0f} chars")
        mrows.append([bill, f"{prov} {model}", comp, kind, f"{a[0]:,.0f}", f"{a[1]:,.0f}", f"{a[2]:,.0f}",
                      f"{a[3]:,.0f}", ", ".join(other), span(a[8], a[6]), a[7]])
    w(table(["bill", "model", "component", "kind", "calls", "input", "cached", "output", "other", "USD",
             "priced as"], mrows, {4, 5, 6, 7, 9}))
    unpriced = sorted({p.use.model for p in priced if p.unpriced})
    if unpriced:
        w(f"\n**No price in inputs.yaml for:** {', '.join(unpriced)}. Add them to `prices` (or `check.aliases`).")
    sess = [[kind, role, f"{n:,.0f}", f"{met.session_minutes.get((kind, role), 0):,.0f}"]
            for (kind, role), n in sorted(met.sessions.items())]
    if sess:
        w("\nSessions closed:\n")
        w(table(["kind", "role", "sessions", "connected minutes"], sess, {2, 3}))
    w("")

    ahead = []
    for model, steps in CFG["dated_prices"].items():
        step = steps[-1]
        if month.last_day > step["until"]:
            continue   # the change is behind us
        uses = [p.use for p in priced if CFG["aliases"].get(p.use.model, p.use.model) == model]
        if not uses:
            continue
        now = sum(price(u, month.last_day).usd for u in uses)
        then = sum(price(u, step["until"] + dt.timedelta(days=1)).usd for u in uses)
        ahead.append(f"- **{model}:** {usd(now)} this month would be {usd(then)} at the price from "
                     f"{step['until'] + dt.timedelta(days=1):%-d %b %Y} ({signed(then - now)}).")
    if ahead:
        w("## Prices that change\n")
        w("\n".join(ahead))
        w("")

    for key, label in TOKEN_BILLS.items():
        tc = token_check(label, got[key], days.get(key, {}))
        if tc:
            w(tc)

    w("## Bills\n")
    for name, b in got.items():
        w(f"**{name}**: " + (f"{usd(b.usd)}" + (f" ({b.native[0]:,.2f} {b.native[1]})" if b.native and b.native[1] != "USD" else "")
                              if not b.missing else "not read") + f". Source: {b.source or '—'}.")
        if b.error and name in FETCH:
            w(f"API not read: {b.error}.")
        if b.missing and name not in OPTIONAL:
            w(f"Read it at {DASHBOARDS[name]} and add `bills.{name}` to `checks/{month.key}.yaml`.")
        if b.lines:
            w("")
            w(table(["line", "USD"], [[k, usd(v)] for k, v in sorted(b.lines.items(), key=lambda kv: -kv[1])], {1}))
        if b.other:
            w("\nOn the same account but not counted as Kodama's, so not compared:\n")
            w(table(["line", "USD"], [[k, usd(v)] for k, v in sorted(b.other.items(), key=lambda kv: -kv[1])], {1}))
        extra = {k: v for k, v in b.facts.items() if name not in ("elevenlabs", "livekit")}
        if extra:
            w("\n" + "; ".join(f"{k}: {usd(v) if isinstance(v, float) else fact(v)}" for k, v in extra.items()) + ".")
        w("")
    if hand.get("notes"):
        w("## Notes\n")
        w(str(hand["notes"]).strip())
        w("")
    w(f"Platform state compared: `{state}`.")
    return "\n".join(out) + "\n", len(flagged)


# ------------------------------------------------------------------ main
def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    ap.add_argument("--month", default=previous_month(), help="YYYY-MM, default the previous month")
    ap.add_argument("--write", action="store_true", help="write checks/<month>.md")
    ap.add_argument("--offline", action="store_true", help="read no provider API, only the bills by hand")
    ap.add_argument("--bills", type=Path, help="the bills read by hand (default checks/<month>.yaml)")
    args = ap.parse_args()
    month = Month.parse(args.month)
    if month.end > dt.datetime.now(dt.timezone.utc):
        print(f"warning: {month.label} is not over; the bills are partial", file=sys.stderr)
    hand_path = args.bills or CHECKS / f"{month.key}.yaml"
    hand = yaml.safe_load(hand_path.read_text()) if hand_path.exists() else {}
    hand = hand or {}
    eur_usd = float(hand.get("eur_usd", CFG["eur_usd"]))
    state = hand.get("platform", CFG["platform_state"])
    try:
        met = metered(month)
    except Unavailable as e:
        raise SystemExit(f"metered usage: {e}")
    priced = [price(u, month.last_day) for u in met.uses]
    got = bills(month, hand.get("bills") or {}, eur_usd, args.offline)
    rows = expectations(month, priced, met, state)
    settle(rows, got)
    days = {}
    for key in TOKEN_BILLS:
        if got[key].tokens:
            try:
                days[key] = metered_days(month, key)
            except Unavailable as e:
                print(f"warning: the meter's {key} days were not read: {e}", file=sys.stderr)
    text, flagged = report(month, rows, got, priced, met, hand, state, days)
    print(text)
    if args.write:
        CHECKS.mkdir(exist_ok=True)
        (CHECKS / f"{month.key}.md").write_text(text)
        print(f"wrote {(CHECKS / f'{month.key}.md').relative_to(HERE.parent.parent)}", file=sys.stderr)
    return 1 if flagged else 0


if __name__ == "__main__":
    sys.exit(main())
