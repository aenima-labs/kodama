import assert from "node:assert/strict";
import test from "node:test";

import { toObservations } from "./to-observations";
import type { SessionDocument, SessionTracesDocument, SpanDump } from "./types";

function span(partial: Partial<SpanDump> & Pick<SpanDump, "name" | "span_id">): SpanDump {
  return {
    parent_span_id: "",
    start_unix_nano: "0",
    end_unix_nano: "1",
    attributes: {},
    ...partial,
  };
}

function session(): SessionDocument {
  return {
    session_id: "sess",
    presence_id: "p",
    presence_slug: "elias",
    kind: "listener",
    role: "listener",
    text_mode: true,
    created_at: "",
    ended_at: "",
    status: "ended",
    turns: [
      {
        turn_id: "t1",
        index: 0,
        user: "How did he meet Aino?",
        reply: "That was never a subject they spoke about.",
        events: [
          {
            type: "tool.result",
            t_ms: 1,
            span_id: "gen",
            name: "memorome_search",
            call_id: "c1",
            args: null,
            result: { results: [{ path: "compiled/events/meeting-aino.md" }] },
            text: "",
            accepted: null,
            drop_reason: "",
            payload: null,
          },
        ],
      },
    ],
  };
}

function traces(spans: SpanDump[]): SessionTracesDocument {
  return {
    session_id: "sess",
    traces: [{ turn_id: "t1", trace_id: "tr", spans }],
  };
}

test("children follow start order and the classifier parents to the guardrail", () => {
  const forest = toObservations(
    session(),
    traces([
      span({
        name: "kodama.classifier.uncited-claim",
        span_id: "class",
        parent_span_id: "guard",
        start_unix_nano: "30",
        end_unix_nano: "40",
        attributes: { "kodama.operation": "classifier" },
      }),
      span({
        name: "kodama.guardrail.output",
        span_id: "guard",
        parent_span_id: "turn",
        start_unix_nano: "10",
        end_unix_nano: "50",
        attributes: { "kodama.operation": "guardrail" },
      }),
      span({
        name: "generate_content",
        span_id: "gen",
        parent_span_id: "turn",
        start_unix_nano: "60",
        end_unix_nano: "70",
        attributes: { "gen_ai.operation.name": "chat" },
      }),
      span({
        name: "kodama.turn",
        span_id: "turn",
        parent_span_id: "sess-span",
        start_unix_nano: "5",
        end_unix_nano: "80",
        attributes: { "kodama.operation": "turn", turn_id: "t1" },
      }),
      span({
        name: "kodama.session",
        span_id: "sess-span",
        parent_span_id: "",
        start_unix_nano: "1",
        end_unix_nano: "90",
        attributes: { "kodama.operation": "session" },
      }),
    ]),
  );
  const root = forest.roots[0];
  assert.equal(root?.name, "kodama.session");
  assert.equal(root?.parent_observation_id, null);
  const turn = root?.children[0];
  assert.equal(turn?.id, "turn");
  assert.equal(turn?.parent_observation_id, "sess-span");
  assert.equal(turn?.parent_span_id, "sess-span");
  assert.deepEqual(
    turn?.children.map((child) => child.id),
    ["guard", "gen"],
  );
  assert.equal(turn?.children[0]?.children[0]?.id, "class");
  assert.equal(turn?.children[0]?.children[0]?.parent_observation_id, "guard");
  assert.equal(turn?.turn_user, "How did he meet Aino?");
  assert.equal(turn?.children[1]?.turn_reply, "");
  assert.equal(turn?.children[1]?.output, null);
});

test("an llm.request event does not replace span input", () => {
  const forest = toObservations(
    {
      ...session(),
      turns: [
        {
          ...session().turns[0]!,
          events: [
            {
              type: "llm.request",
              t_ms: 1,
              span_id: "gen",
              name: "",
              call_id: "",
              args: null,
              result: null,
              text: "",
              accepted: null,
              drop_reason: "",
              payload: { prompts: [{ name: "from-event" }] },
            },
          ],
        },
      ],
    },
    traces([
      span({
        name: "generate_content",
        span_id: "gen",
        parent_span_id: "turn",
        input: { prompts: [{ name: "from-span" }], messages: [], tools: [] },
        output: { text: "ok" },
      }),
      span({
        name: "kodama.turn",
        span_id: "turn",
        parent_span_id: "sess-span",
        attributes: { "kodama.operation": "turn", turn_id: "t1" },
      }),
      span({ name: "kodama.session", span_id: "sess-span" }),
    ]),
  );
  const gen = forest.roots[0]?.children[0]?.children[0];
  assert.equal(gen?.name, "generate_content");
  assert.deepEqual(gen?.input, { prompts: [{ name: "from-span" }], messages: [], tools: [] });
  assert.deepEqual(gen?.output, { text: "ok" });
});

test("an llm.text event does not replace span output", () => {
  const forest = toObservations(
    {
      ...session(),
      turns: [
        {
          ...session().turns[0]!,
          events: [
            {
              type: "llm.text",
              t_ms: 2,
              span_id: "gen",
              name: "",
              call_id: "",
              args: null,
              result: null,
              text: "from the event",
              accepted: true,
              drop_reason: "",
              payload: null,
            },
          ],
        },
      ],
    },
    traces([
      span({
        name: "generate_content",
        span_id: "gen",
        parent_span_id: "turn",
        output: { text: "from the span", function_calls: [{ name: "memorome_search" }] },
      }),
      span({
        name: "kodama.turn",
        span_id: "turn",
        parent_span_id: "sess-span",
        attributes: { "kodama.operation": "turn", turn_id: "t1" },
      }),
      span({ name: "kodama.session", span_id: "sess-span" }),
    ]),
  );
  const gen = forest.roots[0]?.children[0]?.children[0];
  assert.deepEqual(gen?.output, {
    text: "from the span",
    function_calls: [{ name: "memorome_search" }],
  });
});

test("a span with an empty parent that is not the session throws", () => {
  assert.throws(
    () =>
      toObservations(
        session(),
        traces([
          span({ name: "kodama.session", span_id: "sess-span" }),
          span({ name: "kodama.turn", span_id: "turn", parent_span_id: "" }),
        ]),
      ),
    /kodama.turn turn has no parent/,
  );
});

test("a turn whose session span is missing throws", () => {
  assert.throws(
    () =>
      toObservations(
        session(),
        traces([
          span({
            name: "kodama.turn",
            span_id: "turn",
            parent_span_id: "missing-session",
          }),
        ]),
      ),
    /parent missing-session is not in the document/,
  );
});
