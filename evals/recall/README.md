# Recall evaluation (recall placement, docs/12-cognition.md §4.1)

Runs the async-recall pack against a local Kodama once per recall condition
and summarises the sealed bundles. The pack and its memorome are fictional and
come from the paper "Stale but on Time" (`aenima-labs/science`, folder `experiments/stale-but-on-time`).

| File | What it is |
|---|---|
| `build_pack.py` | Ports the paper's pack and memorome to `evals/packs/kodama-async-recall` and `data/memorome-starter/donor-tessaly` |
| `docker-compose.yml`, `config/local.yaml` | A stack for this evaluation only: own project, volumes and host port (18080); every model local |
| `run.py` | One Circumstances run and one sealed bundle per condition |
| `analyze.py` | Pass rates per condition and case class, with case-level bootstrap intervals |
| `voice_pack.py` | Renders the voice variant `evals/packs/kodama-async-recall-voice` (generated, not committed) |
| `listener/` | The listener bot of a voice run: joins the LiveKit room and speaks |

## Conditions

Each is a recall placement, the `models.recall` block on the fixture
presence (`docs/12-cognition.md` §4). The condition names are the study's.

| Condition | `recall` (mode) | `recall.tool` | What the reply gets |
|---|---|---|---|
| `a-tool` (shipped behaviour) | `tool` | on | the memorome tools; nothing recalled for it |
| `b-backthought` | `background` | off | the newest finished background result; never waits |
| `c-blocking` | `wait` | off | recall on the listener's latest words, waited for |
| `d-blocking-backthought` | `both` | off | both of the above |
| `e-backthought-tool` | `background` | on | the background result and the memorome tools |
| `a2-tool-bringup` (eval only) | `tool` | on | `a-tool` with one more sentence in the role file (`friend_bringup.py`) |

A background job starts when Kodama's own reply exists as text, a scripted
lead-in reply included. So the final utterance reads the job of the lead-in
reply, one utterance old, when it has finished.

`--wait-level N` and `--background-level N` set `recall.wait_level` and
`recall.background_level` (default 0, the fused search). A level the backend
does not provide gives the turn no pages and records the error.

Every condition also sets `memorizer_jobs=off`: no session of a trial is
handed to the memorizer, so no memorizer call shares the local model with the
next trial, and the trial's memorome stays as it was cloned.

## Run

Needs Docker and a local Ollama with `gemma4:e4b` and `nomic-embed-text`.

```bash
docker compose -p kodama-recall -f evals/recall/docker-compose.yml up -d --build
cd evals
uv run python recall/build_pack.py --paper ../../papers/science   # only to regenerate
uv run python recall/run.py --out /path/to/results
uv run python recall/analyze.py /path/to/results
docker compose -p kodama-recall -f recall/docker-compose.yml down -v
```

## How a trial runs

1. The plugin clones `donor-tessaly` into a fresh eval presence with the
   condition's settings document and waits until every page of the clone is
   embedded (`GET /v1/eval/trials/{slug}/index`).
2. It posts the case's two-utterance lead-in as one `scripted` turn. Kodama
   saves both utterances, adds them to the model's history and, in a
   background mode, starts the recall job of the lead-in reply, but calls no
   model.
3. It waits `lead_in_gap_s`: the time it takes to say the final utterance at
   210 words a minute. In a text session the next message would otherwise
   arrive within milliseconds of the lead-in.
4. It sends the final utterance and records the reply, the tool calls and the
   turn's recall record: the pages recall returned and the pages working
   memory carried, the waiting recall and its time, which background job's
   result was read and how many utterances old it was, whether a job was
   still running, and the time of each step on the reply path.

## Grading

Recall cases keep the paper's `key-fact` text check, applied to what the
listener was told. The model's ungated draft is recorded as an observation and
is not graded. Abstention cases pass when the model called `abstain`.
`analyze.py` also reports, without grading on it, how often the listener got an
abstention by any route: the tool, the gate's limit sentence, or no speech.

## Voice run

The same conditions, spoken. Each trial is a LiveKit voice session: a listener
bot joins the room, keeps a microphone track open and plays the final
utterance; Kodama hears it through its VAD (900 ms end silence), Whisper
`base.en`, and the end-of-turn check, answers, and renders the reply with
Piper. Nothing on Kodama's side is simulated.

What differs from the text run:

- The final utterance is a Piper rendering (`en_US-lessac-medium`) in the
  pack's `audio/` folder; Kodama gets only what Whisper makes of it.
- The lead-in line is what Whisper heard of its rendering, and
  `lead_in_gap_s` is the playback length of Kodama's scripted lead-in reply
  plus a 0.2 s turn gap.
- One trial per case.
- Per trial, besides the text run's records: what Whisper heard, the time from
  the end of speech to the first and to the last chunk of reply audio (a
  client plays the reply once all chunks are in, so the latter is the silence
  the listener hears), the reply's playback length, Kodama's span durations
  for the turn, and Kodama's own turn record from the trace
  (`kodama.turn.record`), which adds `server.first_audio_ms`: from the moment
  the VAD handed the utterance over to the first reply audio.

The bot does not tell Kodama that it queues audio clips (`listen.mode` with
`tts: "queue"`), so Kodama sends it each reply as one clip and plays no
fillers, as for an older client. Speculation stays as the deployment sets it.

The bot publishes its microphone without Opus DTX, so silence is sent as a
continuous stream. Kodama's VAD counts end silence in received frames and has
no timer; with DTX on (`--dtx`, as a LiveKit client with default publish
options sends) silence arrives only as sparse comfort-noise packets and the
900 ms end-silence wait stretched to about 5.6 s in a smoke trial.

Synthetic speech is clearer than a person, so transcription errors here are a
lower bound. Whisper and Piper run on the CPU in the dev stack's audio sidecar
(`infra/docker-compose.yml`, host port 9001), which must be up.

```bash
docker compose -p kodama-recall -f evals/recall/docker-compose.yml --profile voice up -d --build
cd evals
uv run python recall/voice_pack.py --audio http://127.0.0.1:9001
uv run python recall/run.py --voice --out /path/to/results-voice
uv run python recall/analyze.py /path/to/results-voice
```

### On-time correctness

For a voice run `analyze.py` also scores speed and correctness together, and
writes `on_time_curve.csv`.

- **Time to answer:** from the end of the listener's speech to the moment the
  answer starts being spoken. For a recall case that is the first key string
  of the case; for an abstention case it is the start of the reply. Kodama
  plays a reply as one audio, so the key string is placed inside it in
  proportion to its character offset, which is an estimate.
- **On time to H seconds:** a trial scores 1 when its correct answer starts at
  once, falling linearly to 0 at H; a wrong, late or unspoken answer scores 0.
  The mean is the area under the curve "share of trials whose correct answer
  has started by time t", up to H. H is 10 s and 5 s.
- **Dead air:** silence beyond 1 s before the reply and between its parts.
- **Why the clock runs to the answer:** an early filler would shorten the time
  to the first sound without telling the listener anything.

`on_time_curve.csv` holds the curve itself for recall cases, in steps of 0.5 s
up to 20 s, so it can be read at any horizon.
