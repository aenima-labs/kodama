FROM python:3.13-slim

ARG CIRCUMSTANCES_VERSION=0.1.0

RUN useradd --create-home --uid 10001 runner
WORKDIR /app

COPY pyproject.toml /app/
COPY src /app/src
COPY packs /packs

# Install the tagged release from its public repo, the same one pyproject.toml pins.
RUN pip install --no-cache-dir \
      "circumstances @ https://github.com/aenima-labs/circumstances/archive/refs/tags/v${CIRCUMSTANCES_VERSION}.tar.gz" \
      /app

USER runner
ENV CIRCUMSTANCES_RESULTS=/tmp/circumstances-results
ENTRYPOINT ["kodama-circumstances-provider"]

