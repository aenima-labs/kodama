FROM python:3.11-slim

WORKDIR /app

# Install system deps for faster-whisper
RUN apt-get update && apt-get install -y --no-install-recommends \
    wget ffmpeg \
    && rm -rf /var/lib/apt/lists/*

# Install faster-whisper + FastAPI
RUN pip install --no-cache-dir \
    faster-whisper==1.1.1 \
    fastapi==0.111.0 \
    uvicorn[standard]==0.30.0 \
    python-multipart==0.0.9 \
    requests

COPY server.py /app/server.py

EXPOSE 9001

CMD ["uvicorn", "server:app", "--host", "0.0.0.0", "--port", "9001"]
