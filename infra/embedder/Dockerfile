# Kodama's local embedder: bge-m3 (Q8_0 GGUF, 1024-d, MIT) on llama.cpp's server, CPU only.
#
# Both the runtime (image index digest, arm64 and amd64) and the weights (SHA-256) are pinned,
# so every build fetches the same bytes. Hosted calls the same model on OpenRouter; the vectors
# were measured to mix with these (research/embedding-spike/OPENROUTER.md on the spike branch).
#
# Serves OpenAI-style POST /v1/embeddings on :8081 (clear of the backend's :8080) and
# GET /health. The response's "model" field is the --alias below.
FROM ghcr.io/ggml-org/llama.cpp@sha256:535b0b2eb8e184668698ebe8204f86ed5e57825965fc5b81b9992c556822e6b9

ADD --chmod=0444 \
    --checksum=sha256:aa473d51f451a22f0fcf39ba3330c14bed38a385712b1113440f69df4047a173 \
    https://huggingface.co/ggml-org/bge-m3-Q8_0-GGUF/resolve/9eba04c5d75ba5a1595e45de734d36bef4e5cb98/bge-m3-q8_0.gguf \
    /models/bge-m3-q8_0.gguf

EXPOSE 8081
# The upstream image's health check asks :8080, so it is replaced.
HEALTHCHECK CMD ["curl", "-f", "http://localhost:8081/health"]

# Two threads, matching the CPUs compose gives it; vectors do not depend on the thread count.
# --parallel 1 with ctx = batch = ubatch: one input of up to 2048 tokens at a time. A longer
# input is rejected with HTTP 500, not truncated, so callers cap their input.
CMD ["--model", "/models/bge-m3-q8_0.gguf", "--alias", "bge-m3-q8_0@aa473d51", \
     "--embeddings", "--host", "0.0.0.0", "--port", "8081", \
     "--threads", "2", "--threads-batch", "2", "--parallel", "1", \
     "--ctx-size", "2048", "--batch-size", "2048", "--ubatch-size", "2048", \
     "--load-mode", "none", "--cache-ram", "0"]
