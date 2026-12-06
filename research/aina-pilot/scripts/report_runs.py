#!/usr/bin/env python3
"""Every pass of a run, and how often a file compiled on the first pass and after retries.

    report_runs.py runs/NAME [...]

Each line of runs/NAME/runs.jsonl is one pass, so a retried file has several.
A pass counts as a success only when it finished and wrote at least one page.
The reasons for a failure: "call timeout" (one Ollama call exceeded its limit),
"pass limit" (the whole pass exceeded its limit), "wrote nothing", or the error.

"refused" counts memorome_write and memorome_append calls the write guard turned down; "bad call" counts calls
that failed for another reason (wrong argument names, a page that does not exist).

"dropped" is the number of tool calls Ollama could not parse and threw away
during the pass, read from the Ollama server log and kept in dropped.json
beside runs.jsonl (the log rotates). A pass can succeed and still have lost
pages that way.
"""
import collections, datetime, json, os, pathlib, re, sys

OLLAMA_LOG = os.environ.get("OLLAMA_LOG", "/opt/homebrew/var/log/ollama.log")

def parse_time(s):
    s = re.sub(r"(\.\d{6})\d+", r"\1", s).replace("Z", "+00:00")
    return datetime.datetime.fromisoformat(s)

def ollama_drops():
    out = []
    try:
        lines = open(OLLAMA_LOG, errors="replace")
    except OSError:
        return out
    for ln in lines:
        if "tool call parsing failed" not in ln:
            continue
        t = parse_time(ln.split()[0].removeprefix("time="))
        m = re.search(r'content="call:(\w+)\{(?:path:<\|\\"\|>([^<]*)<)?', ln)
        out.append((t, m.group(1) if m else "?", (m.group(2) if m else None) or "?"))
    return out

def drops_for(run, passes, log):
    """Per pass index: the dropped calls inside its time span, merged with what was saved before."""
    saved_path = run / "dropped.json"
    saved = json.loads(saved_path.read_text()) if saved_path.exists() else {}
    for r in passes:
        start = parse_time(r["started_at"])
        end = start + datetime.timedelta(seconds=r["seconds"] + 1)
        got = [{"tool": tool, "path": path} for t, tool, path in log if start <= t <= end]
        if len(got) >= len(saved.get(r["started_at"], [])):
            saved[r["started_at"]] = got
    saved_path.write_text(json.dumps(saved, indent=1) + "\n")
    return saved

def guard_refusals(r):
    """Writes the guard refused: a write or append error that is not a malformed call."""
    return [t for t in (r.get("tool_calls") or []) if t.get("error") and t["name"] in ("memorome_write", "memorome_append")
            and not t["error"].startswith("validating root")]


def n_dropped(r, saved):
    """Calls Ollama dropped: the pass's own count when it has one, else what the server log showed."""
    return max(r.get("dropped_tool_calls") or 0, len(saved.get(r["started_at"], [])))


def reason(r):
    wrote = len(r.get("pages_created") or []) + len(r.get("pages_updated") or [])
    err = r.get("error") or ""
    if r.get("hit_limit"):
        return "pass limit"
    if "Client.Timeout" in err:
        return "call timeout"
    if "wrote no page" in err or (r["status"] == "compiled" and not wrote):
        return "wrote nothing"
    if r["status"] != "compiled":
        return err[:80]
    return ""

def main():
    log = ollama_drops()
    for arg in sys.argv[1:]:
        run = pathlib.Path(arg)
        passes = [json.loads(x) for x in (run / "runs.jsonl").read_text().splitlines()]
        dropped = drops_for(run, passes, log)
        files = collections.OrderedDict()
        for r in passes:
            files.setdefault(r["session_id"], []).append(r)
        print(f"\n**{run.name}** (model {passes[0]['model']}, thinking {passes[0].get('think') or 'default'})\n")
        print("| file | words | pass | result | seconds | model calls | tokens in | tokens out | largest prompt | refused | bad call | dropped | pages new | pages updated |")
        print("|---|--:|--:|---|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|")
        for sid, tries in files.items():
            for n, r in enumerate(tries, 1):
                tools = r.get("tool_calls") or []
                row = [sid, r["transcript_words"], n, reason(r) or "ok", round(r["seconds"]), r["model_calls"], r["input_tokens"],
                       r["output_tokens"], r["max_prompt_tokens"], len(guard_refusals(r)),
                       sum(1 for t in tools if t.get("error")) - len(guard_refusals(r)), n_dropped(r, dropped), len(r.get("pages_created") or []), len(r.get("pages_updated") or [])]
                print("| " + " | ".join(str(x) for x in row) + " |")
        first = sum(not reason(t[0]) for t in files.values())
        final = sum(any(not reason(r) for r in t) for t in files.values())
        why = collections.Counter(reason(r) for r in passes if reason(r))
        lossy = sum(1 for r in passes if not reason(r) and n_dropped(r, dropped))
        kinds = collections.Counter(t["error"].split(":")[0][:40] for r in passes for t in guard_refusals(r))
        print(f"\nFiles {len(files)}, passes {len(passes)}. Compiled on the first pass: {first}/{len(files)}; "
              f"after retries: {final}/{len(files)}. Failed passes: {dict(why) or 'none'}. "
              f"Successful passes that still lost dropped calls: {lossy}.")
        print(f"Tool calls {sum(len(r.get('tool_calls') or []) for r in passes)}; refused by the write guard "
              f"{sum(len(guard_refusals(r)) for r in passes)} {dict(kinds) or ''}; dropped by Ollama "
              f"{sum(n_dropped(r, dropped) for r in passes)}.")
        print(f"Time in all passes {sum(r['seconds'] for r in passes):.0f} s; calls {sum(r['model_calls'] for r in passes)}; "
              f"tokens in {sum(r['input_tokens'] for r in passes)}, out {sum(r['output_tokens'] for r in passes)}; "
              f"largest prompt {max(r['max_prompt_tokens'] for r in passes)} of num_ctx {passes[0]['num_ctx'] or 'server default 32768'}.")

if __name__ == "__main__":
    main()
