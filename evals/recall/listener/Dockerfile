FROM python:3.12-slim
WORKDIR /app
RUN pip install --no-cache-dir \
    livekit==1.1.9 \
    numpy==2.2.6 \
    fastapi==0.115.12 \
    uvicorn==0.34.2
COPY bot.py clips.py /app/
EXPOSE 8090
CMD ["uvicorn", "bot:app", "--host", "0.0.0.0", "--port", "8090"]
