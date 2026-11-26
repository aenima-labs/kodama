#!/usr/bin/env python3
"""Generate one interview sitting from an episode card with a local Ollama model.

    uv run python research/aina-pilot/scripts/gen_sitting.py CARD.yaml OUT.md --model gemma4:e4b

The sitting is written in PARTS segments of about WORDS/PARTS words each, because
a small model stops far short of 2,500 words when asked for them in one reply.
Each segment sees the card, the canon brief, the transcript so far and the facts
it must bring in. A JSON file next to OUT.md records model, seconds and tokens.
"""
import argparse, json, pathlib, re, sys, time, urllib.request

import yaml

HERE = pathlib.Path(__file__).resolve().parent
STARTER = HERE.parents[2] / "data/memorome-starter/donor-aina/raw/transcripts"
OLLAMA = "http://localhost:11434/api/chat"

SYSTEM = """You write one sitting of a recorded life-story interview with Aina Kaarnisto, a fictional \
73-year-old Finnish mill owner. An interviewer asks short questions; Aina tells one episode of her life.

{canon}

RULES
1. Write only transcript paragraphs, each starting with **Interviewer:** or **Aina:**, separated by a blank line. \
No headings, no stage directions, no notes, no summary.
2. The interviewer's questions are one or two short sentences. Aina's answers carry the sitting: mostly 40 to 120 words each.
3. Aina states every fact you are asked to bring in, herself, with exactly the dates, numbers, names and places given. \
A sentence given in quotation marks as something Aina says must appear word for word.
4. Fill the rest with what the scene was like: what she saw, heard, smelled, did with her hands, what she thought then \
and what she thinks now. Do not introduce any new named person, any new date or year, any new number or amount, or any new \
named place that is not in the card or the canon. Unnamed people are fine.
5. Never contradict the canon. Do not let Aina explain why she chose Kaisa and not Mikko, what she thinks of Kaisa's partner, \
or how Elias died.
6. Keep her voice: short plain sentences, concrete things, dry humour, no sentimentality.

Here is how an earlier sitting sounds:

{example}
"""

def chat(model, messages, think, num_predict, temperature, num_ctx):
    body = {"model": model, "stream": False, "messages": messages, "think": think,
            "options": {"temperature": temperature, "num_ctx": num_ctx, "num_predict": num_predict}}
    req = urllib.request.Request(OLLAMA, json.dumps(body).encode(), {"Content-Type": "application/json"})
    t = time.time()
    r = json.loads(urllib.request.urlopen(req, timeout=1800).read())
    return r["message"]["content"], {"seconds": round(time.time() - t, 1), "prompt_tokens": r.get("prompt_eval_count", 0),
                                      "output_tokens": r.get("eval_count", 0), "done_reason": r.get("done_reason")}

def clean(text):
    """Keep only speaker paragraphs; a small model sometimes adds a heading or a closing note."""
    out = []
    for para in re.split(r"\n\s*\n", text.strip()):
        para = " ".join(para.split())
        para = re.sub(r"^\*\*(Interviewer|Aina)\*\*:", r"**\1:**", para)
        if re.match(r"^\*\*(Interviewer|Aina):\*\* \S", para):
            out.append(para)
    return out

def header(card):
    return (f"# Interview session {card['sitting']} — {card['title']}\n\n"
            f"- **Presence:** aina-full (Aina Kaarnisto) — synthetic demo presence\n"
            f"- **Mode:** donation, generated sitting {card['sitting']}, one episode ({card['id']})\n"
            f"- **Date:** {card['date']}\n"
            f"- **Place:** {card['place']}\n\n---\n\n")

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("card"); ap.add_argument("out")
    ap.add_argument("--model", default="gemma4:e4b")
    ap.add_argument("--think", default="off", choices=["on", "off"])
    ap.add_argument("--parts", type=int, default=4)
    ap.add_argument("--words", type=int, default=2500)
    ap.add_argument("--temperature", type=float, default=0.8)
    ap.add_argument("--num-ctx", type=int, default=16384)
    a = ap.parse_args()

    card = yaml.safe_load(open(a.card))
    canon = (HERE / "canon_brief.md").read_text()
    example = (STARTER / "session-aina-l3-5.md").read_text().split("---\n", 1)[1].strip()
    example = "\n\n".join(example.split("\n\n")[:14])
    system = SYSTEM.format(canon=canon, example=example)

    facts = card["facts"]
    per = -(-len(facts) // a.parts)
    groups = [facts[i:i + per] for i in range(0, len(facts), per)]
    part_words = a.words // len(groups)
    episode = (f"EPISODE CARD {card['id']} — {card['title']}\nWho: {', '.join(card['who'])}\nWhen: {card['when']}\n"
               f"Where: {card['where']}\nWhat happened: {' '.join(card['what'].split())}\n"
               f"The sitting is recorded on {card['date']} at {card['place']}.")
    paras, calls = [], []
    for i, group in enumerate(groups):
        last = i == len(groups) - 1
        bring = "\n".join(f"- {f['text']}" for f in group)
        so_far = "\n\n".join(paras) if paras else "(nothing yet: begin with the interviewer's first question)"
        task = (f"{episode}\n\nTRANSCRIPT SO FAR\n\n{so_far}\n\n"
                f"WRITE PART {i + 1} OF {len(groups)}: the next {part_words} words or so, six to eight exchanges, "
                f"continuing straight on from the transcript so far without repeating it. "
                f"In this part Aina must bring in these facts:\n{bring}\n\n"
                + ("This is the last part. End on a short plain answer from Aina, the way she stops when she has said enough. "
                   "No thanks, no goodbye, no summary." if last else
                   "Do not end the interview: stop after an answer from Aina, mid-conversation.")
                + " Start with **Interviewer:**.")
        text, meta = chat(a.model, [{"role": "system", "content": system}, {"role": "user", "content": task}],
                          a.think == "on", int(part_words * 2.2), a.temperature, a.num_ctx)
        got = clean(text)
        meta["words"] = sum(len(p.split()) for p in got)
        calls.append(meta)
        paras.extend(got)
        print(f"  part {i + 1}/{len(groups)}: {meta['words']} words, {meta['seconds']}s, "
              f"prompt {meta['prompt_tokens']} out {meta['output_tokens']} ({meta['done_reason']})", file=sys.stderr)

    out = pathlib.Path(a.out)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(header(card) + "\n\n".join(paras) + "\n")
    words = sum(len(p.split()) for p in paras)
    meta = {"card": card["id"], "model": a.model, "think": a.think, "parts": len(groups), "num_ctx": a.num_ctx,
            "temperature": a.temperature, "words": words, "seconds": round(sum(c["seconds"] for c in calls), 1),
            "prompt_tokens": sum(c["prompt_tokens"] for c in calls), "output_tokens": sum(c["output_tokens"] for c in calls),
            "max_prompt_tokens": max(c["prompt_tokens"] for c in calls), "calls": calls}
    out.with_suffix(".json").write_text(json.dumps(meta, indent=1) + "\n")
    print(f"{out.name}: {words} words in {meta['seconds']}s", file=sys.stderr)

if __name__ == "__main__":
    main()
