import assert from "node:assert/strict";
import { test } from "node:test";

import { runErrorHeadline, runErrorTrace, spanErrorStack } from "./eval-run-error.ts";

const legacy = [
  "RuntimeError: openai: call failed: context deadline exceeded",
  "Traceback (most recent call last):",
  '  File "/app/src/gears/platform_run.py", line 168, in execute',
].join("\n");

test("headline is the first line of a stored traceback", () => {
  assert.equal(
    runErrorHeadline(legacy),
    "RuntimeError: openai: call failed: context deadline exceeded",
  );
  assert.equal(runErrorHeadline(""), "");
});

test("more info uses error_stack, then a legacy traceback, and hides when both are empty", () => {
  assert.equal(runErrorTrace("RuntimeError: boom", "Traceback: full"), "Traceback: full");
  assert.match(runErrorTrace(legacy, ""), /Traceback \(most recent call last\)/);
  assert.equal(runErrorTrace(legacy, "").includes("RuntimeError:"), false);
  assert.equal(runErrorTrace("RuntimeError: boom", ""), "");
  assert.equal(runErrorTrace("", "  "), "");
});

test("span error stack is copied only when the field is a string", () => {
  assert.equal(spanErrorStack({ message: "deadline", stack: "goroutine 1" }), "goroutine 1");
  assert.equal(spanErrorStack({ message: "deadline" }), "");
  assert.equal(spanErrorStack("deadline"), "");
  assert.equal(spanErrorStack(null), "");
});
