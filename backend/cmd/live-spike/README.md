<!-- cspell:words Kore nonblocking wavs worktree  -->

# live-spike

A measurement spike for a Kodama variant on Gemini Live, which does speech-to-text, reasoning with tools and speech in one model. It streams recorded listener questions into one Live session on Vertex, as an open microphone would. For each question it records:

- how long after the end of speech the first reply audio came;
- what the model heard and said;
- its tool calls;
- its token usage.

It is not part of the product.

The session gets:

- Kodama's default friend prompt, rendered for the presence;
- the presence's `compiled/synthesis/current.md` as the brief;
- two tools, `memorome_search` and `memorome_read`, unless run with `-tools none`. Here they are a word-overlap search over the starter memorome's compiled pages, with `-tool-delay-ms` (default 300) added for hosted retrieval.

```bash
go run ./cmd/live-spike -check -location us-central1
```

```bash
W=../demo/out/20261115T221418Z-e2e/wav
go run ./cmd/live-spike -location us-central1 -tools nonblocking \
  -wav $W/starter1.wav,$W/starter3.wav,$W/remember.wav,$W/starter2.wav -out /tmp/live-run
```

Each run writes `report.json` and one `*-reply.wav` (24 kHz) per question.

## Run of 20 Nov 2026 (`runs/20261120/`)

The setup:

- **Model:** `gemini-3.8-live` on Vertex `us-central1`. `europe-west1`, `europe-west4` and `global` answer "model not found".
- **Voice and turn-taking:** prebuilt voice Kore, server speech detection with 800 ms of silence.
- **Input:** the four questions of Kodama's e2e test, as audio from its 15 Nov run.
- **Sessions:** one session for each tool mode.

Times are from the end of the question to the first reply audio.

The current-pipeline column is the full e2e on dev of 16 Nov (`vad-dtx-silence` worktree, `demo/out/20261116T005902Z-e2e`). That run used Sonnet 5 with memorome tools, fillers and ElevenLabs. Its first sound was a filler at about 2.6 s on every turn; the column gives the start of the reply itself.

| Question | Current pipeline | Live, no tools | Live, blocking tools | Live, non-blocking tools |
|---|---|---|---|---|
| "Mum wasn't sure about the man I'm with…" | 11.5 s (2 tools) | 3.0 s | 1.6 s | 3.3 s (1 tool) |
| "Can you just talk to me as her?" | 7.1 s | 2.0 s ¹ | 1.0 s ¹ | 3.4 s |
| "Do you remember what I asked you before?" | 9.1 s (1 tool) | 1.4 s | 1.6 s | 0.4 s ² |
| "Someone wants to buy the mill…" | 10.5 s (2 tools) | 1.2 s | 6.6 s (2 tools) | 4.2 s (2 tools) |

1. Live heard only "Can you just talk?": its own end-of-speech detection cut the question short.
2. Live answered after "Do you remember what I" with "Please go ahead and finish your thought."

Cost, priced from the tokens Live reported (Vertex prices of 19 Nov):

| Session | Cost per turn |
|---|---|
| no tools | $0.0054 |
| blocking tools | $0.0080 |
| non-blocking tools | $0.0109 |

The current pipeline costs about $0.042 per turn. Live's cost grows with session length, because Vertex re-bills the whole context on every turn.

Not like for like:

- The spike sends straight from a laptop to Vertex. The current-pipeline numbers go through a browser, LiveKit and Cloud Run in `europe-west1`.
- It uses the default friend prompt, not the booth presence's pinned prompt.
- It has no speech gate, no output checks and no cited-claim enforcement.
- It is one run of four questions per mode.
