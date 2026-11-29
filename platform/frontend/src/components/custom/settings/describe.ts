import type { FillerLevel, ModelOptions, ProviderOption, SettingsDocument, StageOptions } from "@/lib/api";

/** One setting as an operator reads it: which part of the pipeline, what, and its value in words. */
export type Field = { key: string; group: string; label: string; value: string };

export type Change = { key: string; group: string; label: string; from: string; to: string };

export const GROUPS = {
  stt: "Listening",
  realtime: "Thinking",
  tts: "Speaking",
  memorizer: "Memorizer",
  recall_reader: "Recall reader",
  vad: "Turn-taking",
  fillers: "Fillers",
  prompts: "Prompts",
} as const;

/**
 * The filler levels as the agent plays them (harness fillerStyleFor). The
 * normal wait is the deployment's voice.filler_after_ms, so it comes from
 * the options when they are loaded.
 */
export const FILLER_LEVELS: { value: FillerLevel; label: string; afterMs: number }[] = [
  { value: "off", label: "Off — silence until the answer", afterMs: 0 },
  { value: "light", label: "Light — one phrase, after 2.5 s", afterMs: 2500 },
  { value: "normal", label: "Normal — up to two, the first after 1.5 s", afterMs: 1500 },
  { value: "heavy", label: "Heavy — up to three, the first after 1 s", afterMs: 1000 },
];

/** The wait before the first filler at level ("" is the default level). */
export function fillerAfterMs(level: string | undefined, options: ModelOptions | null): number {
  const name = level || options?.fillers?.level_default || "normal";
  if (name === "normal") {
    return options?.fillers?.after_ms_default ?? 1500;
  }
  return FILLER_LEVELS.find((l) => l.value === name)?.afterMs ?? 0;
}

/** "Claude Sonnet 5 — default, balanced" → "Claude Sonnet 5". */
export function shortLabel(label: string): string {
  return label.split(" — ")[0] ?? label;
}

export function providerOf(stage: StageOptions | undefined, id?: string): ProviderOption | undefined {
  return stage?.providers.find((p) => p.id === id);
}

function labelOf(list: { id: string; label: string }[] | undefined, id?: string): string {
  if (!id) {
    return "default";
  }
  const hit = list?.find((m) => m.id === id);
  return hit ? shortLabel(hit.label) : id;
}

function num(value: number | undefined, unit = ""): string {
  return value === undefined || value === 0 ? "default" : `${value}${unit}`;
}

function llmFields(
  key: "realtime" | "memorizer" | "recall_reader",
  stage: StageOptions | undefined,
  s: SettingsDocument["models"]["realtime"],
): Field[] {
  const group = GROUPS[key];
  const provider = providerOf(stage, s.provider);
  const thinking =
    s.thinking_mode === "adaptive"
      ? `adaptive, ${s.thinking_effort || "default"} effort`
      : s.thinking_mode === "extended"
        ? `extended, ${s.thinking_budget ?? 0} token budget`
        : "model default";
  return [
    { key: `${key}.provider`, group, label: "Provider", value: provider ? provider.label : s.provider || "default" },
    { key: `${key}.model`, group, label: "Model", value: labelOf(provider?.models, s.model) },
    { key: `${key}.thinking`, group, label: "Reasoning", value: thinking },
    { key: `${key}.temperature`, group, label: "Temperature", value: num(s.temperature) },
    { key: `${key}.max_tokens`, group, label: "Max output tokens", value: num(s.max_tokens) },
    { key: `${key}.top_p`, group, label: "Top P", value: num(s.top_p) },
  ];
}

/** Every setting in a document, labelled with the catalog's names where it has them. */
export function describe(doc: SettingsDocument, options: ModelOptions | null): Field[] {
  const m = doc.models;
  const stt = providerOf(options?.stt, m.stt?.provider);
  const tts = providerOf(options?.tts, m.tts?.provider);
  const fallback = m.tts?.fallback_provider;
  return [
    { key: "stt.provider", group: GROUPS.stt, label: "Provider", value: stt?.label ?? (m.stt?.provider || "default") },
    { key: "stt.model", group: GROUPS.stt, label: "Model", value: labelOf(stt?.models, m.stt?.model) },
    { key: "stt.language", group: GROUPS.stt, label: "Language", value: m.stt?.language || "auto" },
    ...llmFields("realtime", options?.llm, m.realtime ?? {}),
    { key: "tts.provider", group: GROUPS.tts, label: "Provider", value: tts?.label ?? (m.tts?.provider || "default") },
    { key: "tts.model", group: GROUPS.tts, label: "Model", value: labelOf(tts?.models, m.tts?.model) },
    { key: "tts.voice", group: GROUPS.tts, label: "Voice", value: labelOf(tts?.voices, m.tts?.voice) },
    {
      key: "tts.fallback",
      group: GROUPS.tts,
      label: "Fallback voice",
      value: !fallback ? "deployment default" : fallback === "off" ? "off" : fallback,
    },
    ...llmFields("memorizer", options?.memorizer, m.memorizer ?? {}),
    ...llmFields("recall_reader", options?.recall_reader, m.recall_reader ?? {}),
    {
      key: "vad.end_silence",
      group: GROUPS.vad,
      label: "End-of-turn silence",
      value: m.vad?.end_silence_frames ? `${m.vad.end_silence_frames * 20} ms` : "default",
    },
    { key: "vad.threshold", group: GROUPS.vad, label: "Speech threshold", value: num(m.vad?.speech_threshold) },
    { key: "fillers.level", group: GROUPS.fillers, label: "Level", value: m.fillers?.level || "default" },
    {
      key: "fillers.after",
      group: GROUPS.fillers,
      label: "First filler after",
      value: m.fillers?.after_ms ? `${m.fillers.after_ms} ms` : "level default",
    },
    { key: "prompts.friend", group: GROUPS.prompts, label: "Friend", value: `v${doc.prompts.friend}` },
    { key: "prompts.interviewer", group: GROUPS.prompts, label: "Interviewer", value: `v${doc.prompts.interviewer}` },
    { key: "prompts.schema_default", group: GROUPS.prompts, label: "Schema", value: `v${doc.prompts.schema_default}` },
    {
      key: "prompts.recall_reader",
      group: GROUPS.prompts,
      label: "Recall reader",
      value: doc.prompts.recall_reader ? `v${doc.prompts.recall_reader}` : "latest when saved",
    },
  ];
}

/** What would change going from one document to another, in words. */
export function changes(from: SettingsDocument, to: SettingsDocument, options: ModelOptions | null): Change[] {
  const before = new Map(describe(from, options).map((f) => [f.key, f.value]));
  return describe(to, options)
    .filter((f) => before.get(f.key) !== f.value)
    .map((f) => ({ key: f.key, group: f.group, label: f.label, from: before.get(f.key) ?? "—", to: f.value }));
}

/** The one-line headline of a document: which model listens, thinks, speaks. */
export function headline(doc: SettingsDocument, options: ModelOptions | null): { group: string; value: string }[] {
  const byKey = new Map(describe(doc, options).map((f) => [f.key, f.value]));
  return [
    { group: GROUPS.stt, value: byKey.get("stt.model") ?? "—" },
    { group: GROUPS.realtime, value: byKey.get("realtime.model") ?? "—" },
    { group: GROUPS.tts, value: `${byKey.get("tts.voice") ?? "—"} · ${byKey.get("tts.provider") ?? ""}` },
    { group: GROUPS.memorizer, value: byKey.get("memorizer.model") ?? "—" },
  ];
}
