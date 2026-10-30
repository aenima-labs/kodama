import { archNode, fmt, num, str } from "./data";
import { defineTreeSlide } from "./treeSlide";

export const voice = defineTreeSlide({
  id: "voice-turn",
  eyebrow: "How · Thinking and speaking",
  title: "Most of the thinking happens before anyone speaks",
  caption: `Hosted medians over ${num("latency_sample_n")} voice turns (docs/09-latency.md). Of the backthoughts, only the memorizer exists yet.`,
  notes: `The architecture, in two halves. When someone speaks, one turn runs in real time: a speech model turns the voice into text, a fast reasoning model answers, and a voice model speaks. On the hosted stack the median turn is ${fmt(num("total_p50_ms"))} ms end to end, measured over ${num("latency_sample_n")} turns. The reasoning model can be fast because its context is prepared in advance: a small briefing rebuilt every turn, the next slide. While no one speaks, background processes we call backthoughts are meant to keep preparing it: what happened, what is true, what it brings to mind, what is missing, what must not be said, what is in play. They are designed, not built, so the column is dashed. The memorizer, which compiles what was said into linked pages, is the one that exists, as a prototype. Three of them walk the memory graph.`,
  facts: [
    "hosted_stt_model",
    "hosted_llm_model",
    "hosted_tts_model",
    "stt_p50_ms",
    "llm_p50_ms",
    "tts_p50_ms",
    "total_p50_ms",
    "latency_sample_n",
    "backthoughts",
  ],
  left: {
    heading: "When someone speaks",
    tagline: `One turn, in real time: ${fmt(num("total_p50_ms"))} ms median.`,
    flow: true,
    rows: [
      { title: "Speech to text", sub: "A speech model hears the question.", code: `${str("hosted_stt_model")} · ${fmt(num("stt_p50_ms"))} ms` },
      { title: "A fast reasoning model", sub: "Answers from a context prepared in advance.", code: `${str("hosted_llm_model")} · ${fmt(num("llm_p50_ms"))} ms` },
      { title: "Text to speech", sub: "A voice model speaks the answer.", code: `${str("hosted_tts_model")} · ${fmt(num("tts_p50_ms"))} ms` },
    ],
  },
  right: {
    heading: "While no one speaks",
    tagline: "Backthoughts prepare that context.",
    frame: "planned",
    rows: [
      { title: "What happened" },
      { title: "What is true" },
      { title: "What it brings to mind", tags: ["Graph"] },
      { title: "What is missing", tags: ["Graph"] },
      { title: "What must not be said" },
      { title: "What is in play" },
      { title: "The memorizer", tags: ["Graph"], maturity: archNode("pipeline").maturity },
    ],
  },
});
