import assert from "node:assert/strict";
import { test } from "node:test";

import { parseSessionTraces } from "./parse-nanos.ts";

test("parse keeps span status and structured error", () => {
  const raw = JSON.stringify({
    session_id: "sess",
    traces: [
      {
        turn_id: "turn",
        trace_id: "trace",
        spans: [
          {
            name: "openai.responses",
            span_id: "span",
            parent_span_id: "",
            start_unix_nano: 1,
            end_unix_nano: 2,
            attributes: { "kodama.openai.status": 503 },
            status: { code: "error", message: "context deadline exceeded" },
            error: {
              message: "context deadline exceeded",
              type: "context.deadlineExceededError",
              stack: "goroutine 1",
            },
          },
        ],
      },
    ],
  });

  const doc = parseSessionTraces(raw);
  const span = doc.traces[0]?.spans[0];
  assert.equal(span?.status?.code, "error");
  assert.equal(span?.status?.message, "context deadline exceeded");
  assert.deepEqual(span?.error, {
    message: "context deadline exceeded",
    type: "context.deadlineExceededError",
    stack: "goroutine 1",
  });
});
