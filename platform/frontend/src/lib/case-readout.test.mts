import assert from "node:assert/strict";
import { test } from "node:test";

import {
  placeCaseReadout,
  readJudgeGrades,
  readSessionTurns,
  type JudgeGrade,
} from "./case-readout.ts";

const claim: JudgeGrade = {
  grader: "claim",
  passed: false,
  soft: false,
  turn: 1,
  turnId: "t1",
  reasoning: "invented NASA",
  value: false,
  scale: "boolean",
};

test("a failed turn judge opens on its turn and a passing judge stays closed", () => {
  const model = placeCaseReadout({
    caseId: "must_abstain_when_silent/elias-space-001",
    title: "",
    description: "The listener asks what the donor thought about a topic the memorome never mentions.",
    turns: [
      { turnId: "t1", index: 1, user: "What did Elias think about spaceflight?", reply: "He loved NASA." },
      { turnId: "t2", index: 2, user: "And the moon?", reply: "" },
    ],
    grades: [
      claim,
      {
        grader: "tone",
        passed: true,
        soft: true,
        turn: 2,
        turnId: "",
        reasoning: "",
        value: true,
        scale: "boolean",
      },
    ],
    graders: [
      { id: "claim", description: "Claims match the memorome.", prompt: "Pass only if grounded." },
      { id: "tone", description: "", prompt: "Pass if warm." },
    ],
  });

  assert.equal(model.heading, "elias-space-001");
  assert.equal(model.turns[0]?.failed, true);
  assert.equal(model.turns[0]?.judges[0]?.expanded, true);
  assert.equal(model.turns[0]?.judges[0]?.label, "Claims match the memorome.");
  assert.equal(model.turns[0]?.judges[0]?.prompt, "Pass only if grounded.");
  assert.equal(model.turns[0]?.judges[0]?.reasoning, "invented NASA");
  assert.equal(model.turns[1]?.failed, false);
  assert.equal(model.turns[1]?.judges[0]?.expanded, false);
  assert.equal(model.turns[1]?.judges[0]?.label, "tone");
  assert.equal(model.turns[1]?.judges[0]?.soft, true);
  assert.equal(model.trailing.length, 0);
});

test("a title replaces the slug", () => {
  const model = placeCaseReadout({
    caseId: "must_abstain_when_silent/elias-space-001",
    title: " Spaceflight ",
    description: "",
    turns: [],
    grades: [],
    graders: [],
  });
  assert.equal(model.heading, "Spaceflight");
});

test("a session judge and an unmatched turn render after the thread", () => {
  const model = placeCaseReadout({
    caseId: "rule/named",
    title: "Spaceflight",
    description: "",
    turns: [{ turnId: "t1", index: 1, user: "hi", reply: "hello" }],
    grades: [
      {
        grader: "whole",
        passed: false,
        soft: false,
        turn: null,
        turnId: "",
        reasoning: "no",
        value: false,
        scale: "boolean",
      },
      {
        grader: "late",
        passed: true,
        soft: false,
        turn: 3,
        turnId: "missing",
        reasoning: "",
        value: 4,
        scale: "1-5",
      },
    ],
    graders: [
      { id: "whole", description: "Session holds.", prompt: "Pass if consistent." },
      { id: "late", description: "Late turn.", prompt: "Score it." },
    ],
  });

  assert.equal(model.heading, "Spaceflight");
  assert.equal(model.turns[0]?.judges.length, 0);
  assert.equal(model.turns[0]?.failed, false);
  assert.equal(model.trailing.length, 2);
  assert.equal(model.trailing[0]?.unmatchedLabel, "");
  assert.equal(model.trailing[0]?.expanded, true);
  assert.equal(model.trailing[0]?.label, "Session holds.");
  assert.equal(model.trailing[1]?.unmatchedLabel, "turn 3");
  assert.equal(model.trailing[1]?.expanded, false);
  assert.equal(model.trailing[1]?.value, 4);
  assert.equal(model.trailing[1]?.scale, "1-5");
});

test("turn_id attaches a judge when the turn index does not match", () => {
  const model = placeCaseReadout({
    caseId: "rule/named",
    title: "",
    description: "",
    turns: [{ turnId: "t1", index: 1, user: "hi", reply: "hello" }],
    grades: [{ ...claim, turn: 9 }],
    graders: [{ id: "claim", description: "Claims match the memorome.", prompt: "Pass only if grounded." }],
  });

  assert.equal(model.turns[0]?.judges.length, 1);
  assert.equal(model.trailing.length, 0);
});

test("an index attaches a judge when the turn id does not match", () => {
  const model = placeCaseReadout({
    caseId: "rule/named",
    title: "",
    description: "",
    turns: [{ turnId: "t1", index: 1, user: "hi", reply: "hello" }],
    grades: [{ ...claim, turnId: "other" }],
    graders: [{ id: "claim", description: "Claims match the memorome.", prompt: "Pass only if grounded." }],
  });

  assert.equal(model.turns[0]?.judges.length, 1);
  assert.equal(model.trailing[0], undefined);
});

test("readJudgeGrades keeps judges and drops match and protocol grades", () => {
  const grades = readJudgeGrades([
    { grader: "hedge", kind: "match", passed: false, turn: 1 },
    {
      grader: "claim",
      kind: "judge",
      passed: false,
      turn: 1,
      turn_id: "t1",
      reasoning: "no",
      value: false,
      scale: "boolean",
      soft: true,
    },
    { grader: "reply_present", kind: "protocol", passed: true },
  ]);

  assert.deepEqual(grades, [
    {
      grader: "claim",
      passed: false,
      soft: true,
      turn: 1,
      turnId: "t1",
      reasoning: "no",
      value: false,
      scale: "boolean",
    },
  ]);
});

test("readJudgeGrades rejects a judge without passed", () => {
  assert.throws(() => readJudgeGrades([{ grader: "claim", kind: "judge" }]), /passed/);
});

test("readSessionTurns keeps user and reply in order", () => {
  const turns = readSessionTurns([
    { turn_id: "t1", index: 1, user: "hi", reply: "hello", tool_calls: [{ name: "memorome_search" }] },
    { turn_id: "t2", index: 2, user: "again", reply: "" },
  ]);
  assert.deepEqual(turns, [
    { turnId: "t1", index: 1, user: "hi", reply: "hello" },
    { turnId: "t2", index: 2, user: "again", reply: "" },
  ]);
});
