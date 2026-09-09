#!/usr/bin/env bash
# Ollama model warmup script.
# Run this once after `ollama serve` is started to ensure the default model
# is loaded and the first inference request isn't cold.
#
# Usage:
#   bash infra/ollama/warmup.sh
#   bash infra/ollama/warmup.sh gemma4:12b

set -euo pipefail

MODEL="${1:-gemma4:e4b}"
OLLAMA_URL="${OLLAMA_URL:-http://localhost:11434}"

echo "Warming up model: $MODEL at $OLLAMA_URL"

# Pull the model if not already present
ollama pull "$MODEL"

# Send a minimal completion to load weights into GPU memory
curl -s -X POST "$OLLAMA_URL/api/chat" \
  -H "Content-Type: application/json" \
  -d "{\"model\": \"$MODEL\", \"messages\": [{\"role\": \"user\", \"content\": \"hi\"}], \"stream\": false}" \
  | python3 -c "import sys, json; r = json.load(sys.stdin); print('warmup ok:', r['message']['content'][:40])"

echo "Model $MODEL is warm."
