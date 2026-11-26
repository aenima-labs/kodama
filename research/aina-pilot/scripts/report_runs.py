#!/usr/bin/env python3
"""Print a markdown table of the passes in one or more runs.jsonl files.

    report_runs.py runs/NAME/runs.jsonl [...]

When a file was compiled more than once, the last pass is shown and the
earlier ones are counted in the "tries" column.
"""
import collections, json, pathlib, sys

def main():
    for path in sys.argv[1:]:
        by_file = collections.OrderedDict()
        for line in pathlib.Path(path).read_text().splitlines():
            r = json.loads(line)
            by_file.setdefault(r["session_id"], []).append(r)
        print(f"\n**{pathlib.Path(path).parent.name}**\n")
        print("| file | words | status | tries | seconds | model calls | tokens in | tokens out | largest prompt | tool calls | tool errors | pages new | pages updated |")
        print("|---|--:|---|--:|--:|--:|--:|--:|--:|--:|--:|--:|--:|")
        tot = collections.Counter()
        for sid, rs in by_file.items():
            r = rs[-1]
            tools = r.get("tool_calls") or []
            errs = sum(1 for t in tools if t.get("error"))
            status = r["status"] + (" (limit)" if r.get("hit_limit") else "")
            row = [sid, r["transcript_words"], status, len(rs), round(r["seconds"]), r["model_calls"], r["input_tokens"],
                   r["output_tokens"], r["max_prompt_tokens"], len(tools), errs,
                   len(r.get("pages_created") or []), len(r.get("pages_updated") or [])]
            print("| " + " | ".join(str(x) for x in row) + " |")
            for k, v in zip(["words", "seconds", "calls", "in", "out", "tools", "errs", "new", "upd"],
                            [row[1], row[4], row[5], row[6], row[7], row[9], row[10], row[11], row[12]]):
                tot[k] += v
            tot["all_seconds"] += sum(round(x["seconds"]) for x in rs)
        print(f"| **total** | {tot['words']} | | | {tot['seconds']} | {tot['calls']} | {tot['in']} | {tot['out']} | | {tot['tools']} | {tot['errs']} | {tot['new']} | {tot['upd']} |")
        if tot["all_seconds"] != tot["seconds"]:
            print(f"\nAll tries together: {tot['all_seconds']} s.")

if __name__ == "__main__":
    main()
