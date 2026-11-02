import type { ObservationType } from "./types";

const GENERATION_OPS = new Set([
  "generate_content",
  "generate",
  "chat",
  "completion",
  "text_completion",
]);

export function strAttr(attrs: Record<string, unknown>, key: string): string {
  const value = attrs[key];
  return typeof value === "string" ? value : "";
}

export function boolAttr(attrs: Record<string, unknown>, key: string): boolean | null {
  const value = attrs[key];
  if (typeof value === "boolean") {
    return value;
  }
  if (value === "true") {
    return true;
  }
  if (value === "false") {
    return false;
  }
  return null;
}

export function intAttr(attrs: Record<string, unknown>, key: string): number | null {
  const value = attrs[key];
  if (typeof value === "number" && Number.isInteger(value)) {
    return value;
  }
  if (typeof value === "string" && /^-?\d+$/.test(value)) {
    const n = Number(value);
    return Number.isSafeInteger(n) ? n : null;
  }
  return null;
}

export function classify(name: string, attrs: Record<string, unknown>): ObservationType {
  const genOp = strAttr(attrs, "gen_ai.operation.name");
  if (GENERATION_OPS.has(genOp)) {
    return "GENERATION";
  }
  if (genOp === "invoke_agent" || genOp === "create_agent") {
    return "AGENT";
  }
  if (genOp === "execute_tool") {
    return "TOOL";
  }

  const kodamaOp = strAttr(attrs, "kodama.operation");
  if (kodamaOp === "tool") {
    return "TOOL";
  }
  if (kodamaOp === "guardrail" || name.startsWith("kodama.guardrail.")) {
    return "GUARDRAIL";
  }
  if (kodamaOp === "classifier" || name.startsWith("kodama.classifier.")) {
    return "CLASSIFIER";
  }
  if (kodamaOp === "stt" || name === "kodama.stt") {
    return "STT";
  }
  if (kodamaOp === "tts" || name === "kodama.tts") {
    return "TTS";
  }
  return "SPAN";
}
