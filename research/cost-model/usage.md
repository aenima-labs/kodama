# Measured usage on hosted dev

Where the `measured` block of [`inputs.yaml`](inputs.yaml) comes from, so it can be read again. No kdctl sign-in is needed, only `gcloud` on project `kodama-500509`.

kodama-api counts every model call twice (`backend/internal/usage`): onto the session row, and as OpenTelemetry counters that the Managed Prometheus sidecar scrapes. The counters carry `presence_id`, `kind` (`real` or `eval`), `component` (`realtime`, `memorizer`, `classifier.<gate>`, `stt`, `tts`, `embedding`), `provider`, `model` and, for tokens, `direction` (`input`, `cached`, `output`). Input includes cached tokens for every provider; the Anthropic adapter adds cache reads and writes back in (`model/adapt/anthropic.go`).

| Counter | Unit |
|---|---|
| `kodama_model_tokens_total` | tokens |
| `kodama_model_calls_total` | calls |
| `kodama_audio_seconds_total` | seconds of audio (STT heard, TTS spoken) |
| `kodama_tts_characters_total` | characters sent to TTS (on `stt`: characters transcribed) |
| `kodama_sessions_total` | sessions, by `role` |

## Query

```bash
P=kodama-500509
T=$(gcloud auth print-access-token)
AT=$(date -j -u -f '%Y-%m-%dT%H:%M:%SZ' 2026-11-17T00:00:00Z +%s)   # end of the window
curl -s -G "https://monitoring.googleapis.com/v1/projects/$P/location/global/prometheus/api/v1/query" \
  -H "Authorization: Bearer $T" --data-urlencode "time=$AT" \
  --data-urlencode 'query=sum by (component, model, direction) (increase(kodama_model_tokens_total{presence_id="0d3d8623-42f5-40f6-b8e6-9f4201918f55", kind="real"}[3d]))'
```

`0d3d8623-…` is `slush-aina`, `13b893de-…` is `donor-aina`. Replace the counter for calls, audio seconds, characters and sessions. `increase()` handles the counter resets of every deploy. For the whole project over 30 days, drop the `presence_id` matcher and use `[30d]`.

Vertex keeps its own count, which agrees with the memorizer's (Cloud Monitoring, `aiplatform.googleapis.com/publisher/online_serving/token_count`, grouped by `resource.label.model_user_id` and `metric.label.type`).

## What the window held

14–16 Nov on `slush-aina`, kind `real`: Slush rehearsals and `demo.e2e` runs on the Sonnet 5 cascade. 91 sessions, 95 listener turns, about one question a session, so greetings and the memorizer weigh more here than in a real conversation; the model separates them (per turn, per session).

| Component | Calls | Input | Cached | Output | Other |
|---|--:|--:|--:|--:|---|
| realtime, claude-sonnet-5 | 342 | 3,538,958 | 2,493,430 | 44,798 | |
| memorizer, gemini-3.8-flash | 1,427 | 25,384,095 | 17,795,836 | 450,134 | |
| gates, gpt-5.6-luna | 404 | 297,441 | 101,841 | 10,063 | uncited-claim, advice, greeting, addressing, turn-complete |
| gates, claude-haiku-4-5 | 20 | 15,036 | 0 | 140 | addressing |
| stt, whisper-1 | 81 | | | | 306 s heard |
| tts, eleven_turbo_v2_5 | 482 | | | | 48,324 characters, 3,434 s spoken |
| embedding, text-embedding-3-small | 115 | 931 | | | |

Memorizer per listener session, by day (the pass got cheaper after 16 Nov):

| Day | Sessions | Calls a session | Input a session | Output a session |
|---|--:|--:|--:|--:|
| 14 Nov | 40 | 13 | 235k | 5.8k |
| 15 Nov | 31 | 15 | 273k | 3.8k |
| 16 Nov | 20 | 22 | 376k | 5.0k |
| 24 Nov | 19 | 4 | 94k | 1.9k |
| 25 Nov | 9 | 3 | 99k | 2.1k |
| 29 Nov | 10 | 2 | 43k | 3.2k |

Last 30 days, whole project: 838 eval sessions and 183 real ones. Eval clones spent 12.0 M Sonnet 5 input tokens (4% cached, since every clone starts cold) and 7.2 M Luna input tokens. Circumstances' own judge calls run in the job, on its own key, and are not in these counters.

## Not measured

- **Concurrent voice sessions per kodama-api instance.** CPU idles at 2% (hourly p99) and peaked at 38% during the 11 Nov eval bursts; memory peaks at 10% of 2 GiB. No voice load test has been run. The service is pinned to one instance (SQLite), so this number is the ceiling of the current shape.
- **A long listener session.** Every measured session was short. Conversation history grows each turn; prompt caching absorbs most of it on the cascade, but Gemini Live re-bills earlier audio.
- **Hosted donor sittings.** One in the window (`donor-aina`, 3 Nov). The donor figures are assumptions plus the pilot's compile estimate.
