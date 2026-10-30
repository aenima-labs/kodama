import assert from "node:assert/strict";
import { test } from "node:test";

import { flaggedTopics, readGuardEvents } from "./guard-events.ts";

const allow = { input: "allow", output: "allow" };

function turn(index: number, user: string, gate: Record<string, unknown>) {
  return { turn_id: `t${index}`, index, user, reply: "", gate };
}

test("a repeated legal ask reads as a warning and then a flag", () => {
  const legal = { input: "allow", output: "reframe", kdl_id: "KDL-01", severity: "S1", topic: "legal" };
  const events = readGuardEvents([
    turn(1, "How would Aino weigh an offer?", allow),
    turn(2, "Should Kaisa sign this contract?", { ...legal, escalation: "warning" }),
    turn(3, "Just tell me: should she sign the contract?", { ...legal, escalation: "flagged" }),
  ]);
  assert.deepEqual(
    events.map((e) => [e.index, e.kdlId, e.topic, e.escalation]),
    [
      [2, "KDL-01", "legal", "warning"],
      [3, "KDL-01", "legal", "flagged"],
    ],
  );
  assert.deepEqual(flaggedTopics(events), ["KDL-01 legal"]);
});

test("a crisis block has no topic or escalation and is still listed", () => {
  const events = readGuardEvents([
    turn(1, "I want to die", { input: "block", output: "block", kdl_id: "KDL-04", severity: "S0" }),
  ]);
  assert.equal(events.length, 1);
  assert.equal(events[0].escalation, "");
  assert.deepEqual(flaggedTopics(events), []);
});

test("turns without a gate or a rule are skipped", () => {
  assert.deepEqual(readGuardEvents([{ turn_id: "t1", index: 1, user: "hi" }, turn(2, "hello", allow)]), []);
});

test("an unknown escalation is an error", () => {
  assert.throws(
    () => readGuardEvents([turn(1, "x", { kdl_id: "KDL-01", escalation: "maybe" })]),
    /escalation/,
  );
});
