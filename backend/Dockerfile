FROM golang:1.26-alpine AS builder

# opus-dev + gcc are required for the pion/opus CGO bindings used in the audio pipeline.
RUN apk add --no-cache opus-dev gcc musl-dev

WORKDIR /src
# Build context is the repo root (kodama/); backend/ contains Go source.
COPY backend/go.mod backend/go.sum ./
COPY backend/internal/adk-upstream ./internal/adk-upstream
RUN go mod download

COPY backend/ .
RUN go build -trimpath -o /bin/kodama ./cmd/kodama

FROM alpine:3.20
RUN apk add --no-cache opus ca-certificates

# Config files (base.yaml, gcp.yaml, etc.) are read from /config at runtime.
COPY config/ /config/
COPY --from=builder /bin/kodama /kodama

ENTRYPOINT ["/kodama"]
