FROM python:3.11-slim

WORKDIR /app

RUN apt-get update && apt-get install -y --no-install-recommends \
    wget \
    && rm -rf /var/lib/apt/lists/*

# Install piper-tts Python wrapper + FastAPI
RUN pip install --no-cache-dir \
    piper-tts==1.2.0 \
    fastapi==0.111.0 \
    uvicorn[standard]==0.30.0

# Download the default voice on build
ARG PIPER_VOICE=en_US-lessac-medium
ENV PIPER_VOICE=${PIPER_VOICE}
RUN python -c "from piper.download import ensure_voice_exists, find_voice; \
    import piper.download as dl; \
    import os; \
    os.makedirs('/app/models', exist_ok=True); \
    ensure_voice_exists('${PIPER_VOICE}', ['/app/models'], '/app/models', dl.get_voices())" \
    || echo "Voice download deferred to runtime"

COPY server.py /app/server.py

EXPOSE 9002

CMD ["uvicorn", "server:app", "--host", "0.0.0.0", "--port", "9002"]
