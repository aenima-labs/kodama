# Kodama infrastructure

| Path | What is there |
|---|---|
| [`docker-compose.yml`](docker-compose.yml) | The laptop stack. Start it with `uv run inv dev.up` |
| [`audio/`](audio/) | Local speech: Whisper for listening, Piper or Higgs for speaking |
| [`embedder/`](embedder/) | Local embeddings: bge-m3 on llama.cpp |
| [`livekit/`](livekit/) | Development settings for the LiveKit server |
| [`ollama/`](ollama/) | Loads the local language model before first use |
| [`prometheus.yml`](prometheus.yml) | Metrics collection on the laptop |
| [`terraform/`](terraform/) | The hosted setup on Google Cloud, with DNS on AWS |

[Laptop stack](../docs/23-operations.md#laptop-stack) has the steps to run it, and [hosting on Google Cloud](../docs/10-gcp-setup.md) covers the cloud. The Terraform names Ænima Labs' own project and domains, so change those before you use it.

Test the audio server, with the models mocked:

```bash
cd infra/audio && pip install -r requirements-test.txt && python -m pytest test_server.py
```
