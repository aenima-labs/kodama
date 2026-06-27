FROM golang:1.26-alpine AS builder

# opus-dev + gcc + musl-dev are required for CGO (pion/opus + go-sqlite3).
# sqlite-dev provides the headers needed by go-sqlite3.
RUN apk add --no-cache opus-dev gcc musl-dev sqlite-dev

WORKDIR /src
# Build context is the repo root (kodama/); backend/ contains Go source.
COPY backend/go.mod backend/go.sum ./
COPY backend/internal/adk-upstream ./internal/adk-upstream
RUN go mod download

COPY backend/ .
# -tags sqlite_fts5 enables FTS5 full-text search in the embedded SQLite.
RUN go build -tags sqlite_fts5 -trimpath -o /bin/kodama ./cmd/kodama

# ---- Litestream download stage ----------------------------------------------
FROM alpine:3.20 AS litestream
RUN apk add --no-cache curl
ARG LITESTREAM_VERSION=v0.3.13
RUN curl -fsSL \
    "https://github.com/benbjohnson/litestream/releases/download/${LITESTREAM_VERSION}/litestream-${LITESTREAM_VERSION}-linux-arm64.tar.gz" \
    | tar -xz -C /usr/local/bin litestream 2>/dev/null || \
    curl -fsSL \
    "https://github.com/benbjohnson/litestream/releases/download/${LITESTREAM_VERSION}/litestream-${LITESTREAM_VERSION}-linux-amd64.tar.gz" \
    | tar -xz -C /usr/local/bin litestream

# ---- Runtime image ----------------------------------------------------------
FROM alpine:3.20

RUN apk add --no-cache opus ca-certificates sqlite-libs

# Config files (base.yaml, gcp.yaml, etc.) are read from /config at runtime.
COPY config/ /config/

COPY --from=builder      /bin/kodama          /kodama
COPY --from=litestream   /usr/local/bin/litestream /usr/local/bin/litestream
COPY backend/litestream.yml /etc/litestream.yml
COPY backend/entrypoint.sh  /entrypoint.sh
RUN chmod +x /entrypoint.sh

# /data holds the live SQLite DB file.
# /wikis is the GCS FUSE volume mount point (wiki markdown + media).
RUN mkdir -p /data /wikis

ENTRYPOINT ["/entrypoint.sh"]
