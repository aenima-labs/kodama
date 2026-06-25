FROM python:3.11-slim

WORKDIR /app

RUN apt-get update && apt-get install -y --no-install-recommends \
    wget ffmpeg \
    && rm -rf /var/lib/apt/lists/*

# Install STT + TTS dependencies
RUN pip install --no-cache-dir \
    faster-whisper==1.1.1 \
    piper-tts==1.2.0 \
    fastapi==0.111.0 \
    uvicorn[standard]==0.30.0 \
    python-multipart==0.0.9 \
    requests

# Download the default Piper voice at build time so cold starts are fast.
ARG PIPER_VOICE=en_US-lessac-medium
ENV PIPER_VOICE=${PIPER_VOICE}

RUN python -c "\
from piper.download import ensure_voice_exists, get_voices; \
import os; \
os.makedirs('/app/models', exist_ok=True); \
ensure_voice_exists('${PIPER_VOICE}', ['/app/models'], '/app/models', get_voices('/app/models'))" \
    || echo "Piper voice download deferred to runtime"

COPY server.py /app/server.py

EXPOSE 9001

# Whisper model download happens at first request (cached in whisper_models volume).
ENV WHISPER_MODEL=base.en
ENV WHISPER_LANGUAGE=en
ENV TTS_ENGINE=piper

CMD ["uvicorn", "server:app", "--host", "0.0.0.0", "--port", "9001"]
