FROM python:3.13-slim

ARG CIRCUMSTANCES_VERSION=0.1.0

RUN useradd --create-home --uid 10001 runner
WORKDIR /app

COPY pyproject.toml /app/
COPY src /app/src
COPY packs /packs

RUN pip install --no-cache-dir "circumstances==${CIRCUMSTANCES_VERSION}" /app

USER runner
ENV CIRCUMSTANCES_RESULTS=/tmp/circumstances-results
ENTRYPOINT ["kodama-circumstances-provider"]

