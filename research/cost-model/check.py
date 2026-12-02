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
import subprocess
import sys
import urllib.error
import urllib.parse
import urllib.request
from collections import defaultdict
from dataclasses import dataclass, field
from pathlib import Path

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
    "livekit": "https://cloud.livekit.io → project → Billing (plan, connection minutes, amount)",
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
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            return json.loads(r.read())
    except urllib.error.HTTPError as e:
        detail = e.read()[:300].decode(errors="replace")
        raise Unavailable(f"HTTP {e.code} from {urllib.parse.urlsplit(url).netloc}: {detail}") from None
    except urllib.error.URLError as e:
        raise Unavailable(f"{urllib.parse.urlsplit(url).netloc} unreachable: {e.reason}") from None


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
    # Anthropic: the counter's uncached input includes cache writes. Kodama marks
    # its prompts for caching, so outside the gates the uncached tail is priced as
    # 5-minute cache writes, as costs.py does.
    writes = u.provider == "anthropic" and not u.component.startswith("classifier.") and "write" in p
    inp = p["write"] if writes else p["input"]
    usd = (u.uncached * inp + u.cached * p["cached"] + u.output * p["output"]) / 1e6
    return Priced(u, bill, usd, key + (" (uncached as cache writes)" if writes else ""))


# ------------------------------------------------------------------ bills
@dataclass
class Bill:
    usd: float | None = None
    native: tuple[float, str] | None = None     # (amount, currency) as billed
    lines: dict[str, float] = field(default_factory=dict)   # label -> USD
    facts: dict[str, object] = field(default_factory=dict)  # plan, characters, minutes, ...
    source: str = ""
    error: str = ""            # why the API was not read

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


def anthropic_bill(month: Month) -> Bill:
    key = secret("ANTHROPIC_ADMIN_KEY", CFG["secrets"]["anthropic_admin"])
    h = {"x-api-key": key, "anthropic-version": "2026-10-21",
         "anthropic-beta": "analytics-usage-cost-2026-08-24"}
    names = {}
    after = None
    while True:   # API key names, so the bill can be split by key
        q = {"limit": 100, **({"after_id": after} if after else {})}
        page = http_json("https://api.anthropic.com/v1/organizations/api_keys?" + urllib.parse.urlencode(q), headers=h)
        names.update({k["id"]: k.get("name") or k["id"] for k in page.get("data", [])})
        if not page.get("has_more"):
            break
        after = page.get("last_id")
    rows, nxt = [], None
    while True:
        q = [("starting_at", month.iso(month.start)), ("ending_at", month.iso(month.end)),
             ("group_by[]", "model"), ("group_by[]", "api_key_id"), ("limit", 1000)]
        if nxt:
            q.append(("page", nxt))
        page = http_json("https://api.anthropic.com/v1/organizations/analytics/cost?" + urllib.parse.urlencode(q),
                         headers=h)
        rows += page.get("data", [])
        if not page.get("has_more"):
            break
        nxt = page["next_page"]
    lines: dict[str, float] = defaultdict(float)
    listed = 0.0
    for r in rows:
        g, c = r["group"], r["cost"]
        label = f"{names.get(g.get('api_key_id'), g.get('api_key_id') or 'no key (Console, Workbench)')} · {g.get('model') or 'other'}"
        lines[label] += float(c["amount"]) / 100
        listed += float(c.get("list_amount") or c["amount"]) / 100
    total = sum(lines.values())
    return Bill(total, (total, "USD"), dict(lines), {"list price": listed},
                f"API: Anthropic cost analytics ({page.get('data_refreshed_at') or 'no refresh time'})")


def openai_bill(month: Month) -> Bill:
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
    lines: dict[str, float] = defaultdict(float)
    nxt = None
    while True:
        q = [("start_time", int(month.start.timestamp())), ("end_time", int(month.end.timestamp())),
             ("bucket_width", "1d"), ("group_by", "project_id"), ("group_by", "line_item"), ("limit", 31)]
        if nxt:
            q.append(("page", nxt))
        page = http_json("https://api.openai.com/v1/organization/costs?" + urllib.parse.urlencode(q), headers=h)
        for bucket in page.get("data", []):
            for r in bucket.get("results", []):
                amt = r.get("amount") or {}
                if (amt.get("currency") or "usd").lower() != "usd":
                    raise Unavailable(f"OpenAI billed in {amt.get('currency')}; only USD is handled")
                label = f"{projects.get(r.get('project_id'), r.get('project_id') or 'no project')} · {r.get('line_item') or 'other'}"
                lines[label] += float(amt.get("value") or 0)
        if not page.get("has_more"):
            break
        nxt = page["next_page"]
    total = sum(lines.values())
    return Bill(total, (total, "USD"), dict(lines), {}, "API: OpenAI organization costs")


def gcp_bill(month: Month) -> Bill:
    table = os.environ.get("KODAMA_BILLING_EXPORT") or CFG["gcp_billing_export"]
    if not table:
        raise Unavailable("no Cloud Billing export to BigQuery is configured (check.gcp_billing_export)")
    project = table.split(".")[0]
    sql = f"""
        SELECT project.id AS project, service.description AS service,
               SUM(cost) + SUM(IFNULL((SELECT SUM(c.amount) FROM UNNEST(credits) c), 0)) AS net,
               SUM(cost / currency_conversion_rate)
                 + SUM(IFNULL((SELECT SUM(c.amount) FROM UNNEST(credits) c), 0) / currency_conversion_rate) AS net_usd,
               ANY_VALUE(currency) AS currency
        FROM `{table}`
        WHERE invoice.month = '{month.start:%Y%m}'
        GROUP BY project, service"""
    out = http_json(f"https://bigquery.googleapis.com/bigquery/v2/projects/{project}/queries",
                    headers={"Authorization": f"Bearer {gcloud_token()}"},
                    data={"query": sql, "useLegacySql": False, "timeoutMs": 60000})
    if not out.get("jobComplete"):
        raise Unavailable("BigQuery did not finish within 60 s")
    names = [f["name"] for f in out["schema"]["fields"]]
    rows = [dict(zip(names, (c["v"] for c in r["f"]))) for r in out.get("rows", [])]
    lines: dict[str, float] = defaultdict(float)
    native, currency, others = 0.0, "", 0.0
    for r in rows:
        if r["project"] != PROJECT:
            others += float(r["net_usd"])
            continue
        lines[r["service"]] += float(r["net_usd"])
        native += float(r["net"])
        currency = r["currency"]
    total = sum(lines.values())
    facts = {"other projects on the account": others} if others else {}
    return Bill(total, (native, currency or "?"), dict(lines), facts, f"API: billing export {table}")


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
    plan = P["elevenlabs_plans"].get(str(sub.get("tier", "")).lower())
    if plan is None:
        b = Bill(None, None, {}, facts, "API: ElevenLabs subscription",
                 f"plan {sub.get('tier')!r} has no price in inputs.yaml; copy the invoice into the month's yaml")
        return b
    amount = plan["monthly"] * (12 if sub.get("billing_period") == "annual" else 1)
    note = " (annual plan: the monthly price × 12 is billed once a year)" if sub.get("billing_period") == "annual" else ""
    return Bill(plan["monthly"], (amount, "USD"), {f"{sub.get('tier')} plan{note}": plan["monthly"]}, facts,
                "API: ElevenLabs subscription (plan price from inputs.yaml; past invoices are not in the API)")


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

    def verdict(self) -> str:
        if self.billed is None:
            return "not entered" if self.optional else "no bill"
        diff = self.billed - self.expected
        tol = max(CFG["tolerance"]["usd"], CFG["tolerance"]["share"] * abs(self.expected))
        if abs(diff) <= tol:
            return "ok"
        return "over" if diff > 0 else "under"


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
    for p in priced:
        if p.bill:
            per_bill[p.bill] += p.usd
    rows = [
        Row("Anthropic", "anthropic", per_bill["anthropic"], "metered tokens × list price"),
        Row("OpenAI", "openai", per_bill["openai"], "metered tokens, audio and characters × list price"),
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


def report(month: Month, rows: list[Row], got: dict[str, Bill], priced: list[Priced], met: Metered,
           hand: dict, state: str) -> tuple[str, int]:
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
    tb = [[r.name, usd(r.billed), usd(r.expected),
           signed(r.billed - r.expected) if r.billed is not None else "—",
           r.verdict(), r.basis] for r in rows]
    billed_total = sum(r.billed for r in rows if r.billed is not None)
    expected_total = sum(r.expected for r in rows if r.billed is not None)
    tb.append(["**with a bill**", f"**{usd(billed_total)}**", f"**{usd(expected_total)}**",
               f"**{signed(billed_total - expected_total)}**", "", ""])
    w(table(["", "billed", "expected", "difference", "verdict", "expected is"], tb, {1, 2, 3}))
    w("")
    if flagged:
        w("Flagged: " + "; ".join(f"{r.name} ({r.verdict()} by {usd(abs(r.billed - r.expected))})" for r in flagged) + ".")
    if missing:
        w("No bill yet: " + ", ".join(r.name for r in missing) + ". The Bills section says where to read each.")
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
        a = agg.setdefault(k, [0, 0, 0, 0, 0, 0, 0.0, p.how])
        a[0] += u.calls; a[1] += u.input; a[2] += u.cached; a[3] += u.output
        a[4] += u.audio_s; a[5] += u.chars; a[6] += p.usd
    mrows = []
    for (bill, prov, model, comp, kind), a in sorted(agg.items(), key=lambda kv: (-kv[1][6], kv[0])):
        other = []
        if a[4]:
            other.append(f"{a[4] / 60:,.1f} min audio")
        if a[5]:
            other.append(f"{a[5]:,.0f} chars")
        mrows.append([bill, f"{prov} {model}", comp, kind, f"{a[0]:,.0f}", f"{a[1]:,.0f}", f"{a[2]:,.0f}",
                      f"{a[3]:,.0f}", ", ".join(other), usd(a[6]), a[7]])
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
    text, flagged = report(month, rows, got, priced, met, hand, state)
    print(text)
    if args.write:
        CHECKS.mkdir(exist_ok=True)
        (CHECKS / f"{month.key}.md").write_text(text)
        print(f"wrote {(CHECKS / f'{month.key}.md').relative_to(HERE.parent.parent)}", file=sys.stderr)
    return 1 if flagged else 0


if __name__ == "__main__":
    sys.exit(main())
