import assert from "node:assert/strict";
import { test } from "node:test";

import {
  formatRepetitionSummary,
  passAtK,
  passHatK,
  repetitionsByCase,
} from "./eval-repetitions.ts";

test("pass@k and pass^k match the unbiased estimators", () => {
  assert.equal(passAtK(1, 1), 1);
  assert.equal(passAtK(0, 1), 0);
  assert.equal(passHatK(0, 1), 0);
  assert.ok(Math.abs(passAtK(1, 3, 2) - 2 / 3) < 1e-12);
  assert.ok(Math.abs(passHatK(2, 3, 2) - 1 / 3) < 1e-12);
});

test("a circumstances summary exposes repetitions and an unrelated artifact does not", () => {
  const summary = repetitionsByCase({
    results: [
      { case_id: "rule/a", attempt: 1, grades: [{ status: "pass" }] },
      { case_id: "rule/a", attempt: 2, grades: [{ status: "fail" }] },
      { case_id: "rule/a", attempt: 3, grades: [{ status: "pass" }] },
    ],
  });
  assert.deepEqual(summary?.["rule/a"], {
    trials: 3,
    passedTrials: 2,
    k: 3,
    passAtK: 1,
    passHatK: 0,
  });
  assert.match(formatRepetitionSummary({
    results: [{ case_id: "rule/a", attempt: 1, passed: true }],
  }) ?? "", /pass@1 1\.00/);
  assert.equal(repetitionsByCase({ cases: [] }), null);
  assert.equal(repetitionsByCase(null), null);
});
