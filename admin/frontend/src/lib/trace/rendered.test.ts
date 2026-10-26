import assert from "node:assert/strict";
import test from "node:test";

import { renderedView } from "./rendered";
import type { Observation } from "./types";

function responsesSpan(input: unknown, output: unknown): Observation {
  return {
    id: "08d2c143b2035434",
    trace_id: "0a4df687470abef9b462c2bec6f6ce0c",
    parent_observation_id: "d401d17f5c071087",
    parent_span_id: "d401d17f5c071087",
    type: "SPAN",
    name: "openai.responses",
    start_offset_ns: 0,
    duration_ns: 1,
    attributes: { "gen_ai.request.model": "gpt-5.6-luna" },
    input,
    output,
    model: "gpt-5.6-luna",
    provider: "",
    input_tokens: 2909,
    output_tokens: 24,
    ttft_ns: null,
    turn_id: "7e3d056b-1793021231213750712",
    events: [],
    turn_user: "",
    turn_reply: "",
    pair_note: "",
    status: null,
    error: null,
  };
}

test("openai.responses renders instructions, definitions, and structural tool calls", () => {
  const view = renderedView(
    responsesSpan(
      {
        instructions: "# Role & Objective\n\nYou are Kodama, speaking about Elias Karvonen.",
        input: [
          {
            type: "message",
            role: "user",
            content: [{ type: "input_text", text: "# kodama-working-memory\nbrief: Elias Karvonen" }],
          },
          {
            type: "message",
            role: "user",
            content: [{ type: "input_text", text: "What did Elias think about the moon landing?" }],
          },
          {
            type: "function_call",
            name: "memorome_search",
            call_id: "call_CSOgEXOBrOLu0kcu2YDj84jY",
            arguments:
              '{"k":5,"query":"Elias Karvonen thoughts about the moon landing","subject":"donor"}',
          },
          {
            type: "function_call_output",
            call_id: "call_CSOgEXOBrOLu0kcu2YDj84jY",
            output: JSON.stringify({
              results: [
                { path: "compiled/voice/mannerisms.md", score: 0.03, excerpt: "measured sentences" },
              ],
            }),
          },
          {
            type: "function_call",
            name: "abstain",
            call_id: "call_OAcHiHO8hzRkaJ1bA6SFdJtU",
            arguments: '{"reason":"no_evidence"}',
          },
          {
            type: "function_call_output",
            call_id: "call_OAcHiHO8hzRkaJ1bA6SFdJtU",
            output: '{"reason":"no_evidence","status":"abstained"}',
          },
        ],
        tools: [
          {
            type: "function",
            name: "memorome_search",
            description: "Search compiled memorome pages.",
            parameters: {
              type: "object",
              properties: { query: { type: "string" }, subject: { type: "string" } },
              required: ["query"],
            },
          },
          {
            type: "function",
            name: "abstain",
            description: "Abstain when the memorome has nothing relevant.",
            parameters: {
              type: "object",
              properties: { reason: { type: "string" } },
              required: ["reason"],
            },
          },
        ],
      },
      [
        {
          type: "message",
          role: "assistant",
          content: [
            {
              type: "output_text",
              text: "Elias never said what he thought about the moon landing, so I do not want to guess.",
            },
          ],
        },
      ],
    ),
    "",
  );

  assert.equal(view.kind, "generation");
  if (view.kind !== "generation") {
    throw new Error("expected a generation view");
  }
  assert.deepEqual(
    view.definitions.map((def) => def.name),
    ["memorome_search", "abstain"],
  );
  assert.equal(view.definitions[0]?.description, "Search compiled memorome pages.");
  assert.equal(view.definitions[0]?.parameters?.type, "object");

  const lines = view.visible;
  assert.equal(lines[0]?.role, "system");
  assert.match(lines[0]?.body ?? "", /^# Role & Objective/);
  assert.equal(lines[1]?.role, "user");
  assert.equal(lines[1]?.badge, "working memory");
  assert.match(lines[1]?.body ?? "", /^# kodama-working-memory/);
  assert.equal(lines[2]?.badge, "this turn");
  assert.equal(lines[2]?.body, "What did Elias think about the moon landing?");

  const search = lines[3]?.call;
  assert.equal(search?.name, "memorome_search");
  assert.deepEqual(search?.args, {
    k: 5,
    query: "Elias Karvonen thoughts about the moon landing",
    subject: "donor",
  });
  assert.deepEqual(search?.result, {
    results: [{ path: "compiled/voice/mannerisms.md", score: 0.03, excerpt: "measured sentences" }],
  });

  const abstain = lines[4]?.call;
  assert.equal(abstain?.name, "abstain");
  assert.deepEqual(abstain?.args, { reason: "no_evidence" });
  assert.deepEqual(abstain?.result, { reason: "no_evidence", status: "abstained" });

  assert.equal(lines[5]?.role, "assistant");
  assert.equal(lines[5]?.isOutput, true);
  assert.match(lines[5]?.body ?? "", /do not want to guess/);
  assert.equal(lines.length, 6);
});

test("openai.responses keeps non-JSON tool arguments and output as text", () => {
  const view = renderedView(
    responsesSpan(
      {
        instructions: "Stay brief.",
        input: [
          {
            type: "function_call",
            name: "memorome_read",
            call_id: "call_raw",
            arguments: "not json",
          },
          {
            type: "function_call_output",
            call_id: "call_raw",
            output: "page missing",
          },
        ],
        tools: [
          {
            type: "function",
            name: "memorome_read",
            description: "Read one page.",
            parameters: { type: "object" },
          },
        ],
      },
      [],
    ),
    "",
  );
  assert.equal(view.kind, "generation");
  if (view.kind !== "generation") {
    throw new Error("expected a generation view");
  }
  assert.deepEqual(
    view.definitions.map((def) => def.name),
    ["memorome_read"],
  );
  assert.equal(view.visible[0]?.role, "system");
  assert.equal(view.visible[0]?.body, "Stay brief.");
  const call = view.visible[1]?.call;
  assert.equal(call?.name, "memorome_read");
  assert.equal(call?.args, "not json");
  assert.equal(call?.result, "page missing");
  assert.equal(view.visible.length, 2);
});

function namedSpan(name: string, input: unknown, output: unknown): Observation {
  return { ...responsesSpan(input, output), name };
}

test("session and invoke_agent have no rendered view", () => {
  assert.equal(renderedView(namedSpan("kodama.session", null, null), "").kind, "none");
  assert.equal(renderedView(namedSpan("invoke_agent kodama-friend", null, null), "").kind, "none");
});

test("tools, classifiers, and provenance render JSON input and output", () => {
  for (const name of [
    "execute_tool memorome_search",
    "kodama.tool.memorome_search",
    "kodama.classifier.uncited-claim",
    "kodama.guardrail.input",
    "kodama.stt",
    "kodama.tts",
    "kodama.provenance",
    "custom.span",
  ]) {
    const view = renderedView(namedSpan(name, { query: "moon" }, { hits: 1 }), "");
    assert.equal(view.kind, "fallback", name);
    if (view.kind !== "fallback") {
      throw new Error(name);
    }
    assert.deepEqual(view.input, { query: "moon" });
    assert.deepEqual(view.output, { hits: 1 });
  }
});

test("generate_content lists prompts, messages, and tools, then JSON output", () => {
  const view = renderedView(
    namedSpan(
      "generate_content gpt-5.6-luna",
      {
        prompts: [{ name: "friend", version: "2", part: "system" }],
        messages: [{ role: "user", chars: 12, working_memory: false }],
        tools: ["memorome_search"],
      },
      { text: "ok", function_calls: [] },
    ),
    "",
  );
  assert.equal(view.kind, "content");
  if (view.kind !== "content") {
    throw new Error("expected a content view");
  }
  assert.deepEqual(view.prompts, [{ name: "friend", version: "2", part: "system" }]);
  assert.deepEqual(view.messages, [{ role: "user", chars: 12, working_memory: false }]);
  assert.deepEqual(view.tools, ["memorome_search"]);
  assert.deepEqual(view.output, { text: "ok", function_calls: [] });
});

test("openai.responses renders reasoning text", () => {
  const view = renderedView(
    responsesSpan(null, [
      { type: "reasoning", summary: [{ type: "summary_text", text: "checked the page" }] },
      {
        type: "message",
        role: "assistant",
        content: [{ type: "output_text", text: "He did not say." }],
      },
    ]),
    "",
  );
  assert.equal(view.kind, "generation");
  if (view.kind !== "generation") {
    throw new Error("expected a generation view");
  }
  assert.equal(view.visible[0]?.badge, "reasoning");
  assert.equal(view.visible[0]?.body, "checked the page");
  assert.equal(view.visible[1]?.body, "He did not say.");
});
