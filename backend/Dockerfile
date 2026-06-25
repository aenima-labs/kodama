FROM golang:1.26-alpine AS builder

# opus-dev + gcc are required for the pion/opus CGO bindings used in the audio pipeline.
RUN apk add --no-cache opus-dev gcc musl-dev

WORKDIR /src
COPY go.mod go.sum ./
COPY internal/adk-upstream ./internal/adk-upstream
RUN go mod download

COPY . .
RUN go build -trimpath -o /bin/kodama ./cmd/kodama

FROM alpine:3.20
RUN apk add --no-cache opus ca-certificates

COPY --from=builder /bin/kodama /kodama

ENTRYPOINT ["/kodama"]
