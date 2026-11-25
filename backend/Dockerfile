FROM golang:1.26.10-alpine AS builder

# opus-dev + gcc + musl-dev are required for CGO (pion/opus + go-sqlite3).
# sqlite-dev provides the headers needed by go-sqlite3.
RUN apk add --no-cache opus-dev gcc musl-dev sqlite-dev

WORKDIR /src
# Build context is the repo root (kodama/); backend/ contains Go source.
COPY backend/go.mod backend/go.sum ./
RUN go mod download

COPY backend/ .
# -tags sqlite_fts5 enables FTS5 full-text search in the embedded SQLite.
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_TIME=
RUN go build -tags sqlite_fts5 -trimpath \
    -ldflags "-X github.com/aenimalabs/kodama/internal/buildinfo.Version=${VERSION} -X github.com/aenimalabs/kodama/internal/buildinfo.Commit=${COMMIT} -X github.com/aenimalabs/kodama/internal/buildinfo.Time=${BUILD_TIME}" \
    -o /bin/kodama ./cmd/kodama

# ---- Litestream download stage ----------------------------------------------
# TARGETARCH is set automatically by buildx to match --platform (e.g. amd64,
# arm64). Using it directly avoids silently installing the wrong-architecture
# binary — `curl | tar` succeeds regardless of the binary's actual machine
# code, so a naive try/fallback can't detect an architecture mismatch.
FROM alpine:3.20 AS litestream
RUN apk add --no-cache curl
ARG LITESTREAM_VERSION=v0.3.13
ARG TARGETARCH
RUN curl -fsSL \
    "https://github.com/benbjohnson/litestream/releases/download/${LITESTREAM_VERSION}/litestream-${LITESTREAM_VERSION}-linux-${TARGETARCH}.tar.gz" \
    | tar -xz -C /usr/local/bin litestream

# ---- Runtime image ----------------------------------------------------------
FROM alpine:3.20

RUN apk add --no-cache opus ca-certificates sqlite-libs

# Config files (base.yaml, gcp.yaml, etc.) are read from /config at runtime.
COPY config/ /config/

# Onboarding graph/instrument/module YAML (see onboarding.DefaultRoot's doc
# comment in backend/internal/onboarding/definition.go — it deliberately
# reads from disk, not go:embed, since onboarding/ lives one level above the
# Go module). Missing this made every deploy since the onboarding graph
# landed fail its Cloud Run startup probe: agent.Run treats a failed
# onboarding.Load as fatal and the whole process exits before ever binding
# the HTTP port.
COPY onboarding/ /onboarding/

# Elias (and future) git-shipped memorome fixtures. Seeded by
# PUT /v1/eval/fixtures/{slug}; same disk pattern as onboarding/.
COPY data/memorome-starter/ /memorome-starter/

COPY --from=builder      /bin/kodama          /kodama
COPY --from=litestream   /usr/local/bin/litestream /usr/local/bin/litestream
COPY backend/litestream.yml /etc/litestream.yml
COPY backend/entrypoint.sh  /entrypoint.sh
RUN chmod +x /entrypoint.sh

# /data holds the live SQLite DB file.
# /memoromes is the GCS FUSE volume mount point (memorome markdown + media).
RUN mkdir -p /data /memoromes

ENTRYPOINT ["/entrypoint.sh"]
