"use client";

import Link from "next/link";

import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { FILLER_LEVELS, GROUPS, fillerAfterMs, providerOf } from "@/components/custom/settings/describe";
import type {
  FillerSettings,
  LlmSettings,
  ModelChoice,
  ModelOptions,
  PromptListing,
  ProviderOption,
  SettingsDocument,
  StageOptions,
} from "@/lib/api";

type Item = { value: string; label: string; disabled?: boolean };

// Radix Select cannot hold "" as an item value; this stands in for "unset".
const UNSET = "__unset__";

function Choice({
  id,
  label,
  value,
  items,
  onChange,
  disabled,
  hint,
}: {
  id: string;
  label: string;
  value: string;
  items: Item[];
  onChange: (value: string) => void;
  disabled?: boolean;
  hint?: React.ReactNode;
}) {
  const known = items.some((i) => i.value === (value || UNSET));
  const current = items.find((i) => i.value === (value || UNSET));
  return (
    <div className="grid min-w-0 gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      <Select
        value={value || UNSET}
        onValueChange={(v) => onChange(v === UNSET ? "" : v)}
        disabled={disabled}
      >
        <SelectTrigger id={id} className="w-full min-w-0" title={current?.label}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {known ? null : (
            <SelectItem value={value || UNSET} disabled>
              {value || "—"} (not in catalog)
            </SelectItem>
          )}
          {items.map((i) => (
            <SelectItem key={i.value} value={i.value} disabled={i.disabled}>
              {i.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      {hint ? <p className="text-muted-foreground text-xs">{hint}</p> : null}
    </div>
  );
}

function NumberField({
  id,
  label,
  value,
  onChange,
  placeholder,
  min,
  max,
  step,
  disabled,
  hint,
}: {
  id: string;
  label: string;
  value: number | undefined;
  onChange: (value: number | undefined) => void;
  placeholder?: string;
  min?: number;
  max?: number;
  step?: number;
  disabled?: boolean;
  hint?: React.ReactNode;
}) {
  return (
    <div className="grid gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      <Input
        id={id}
        type="number"
        inputMode="decimal"
        value={value === undefined || value === 0 ? "" : value}
        placeholder={placeholder ?? "default"}
        min={min}
        max={max}
        step={step}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value === "" ? undefined : Number(e.target.value))}
      />
      {hint ? <p className="text-muted-foreground text-xs">{hint}</p> : null}
    </div>
  );
}

function providerItems(stage: StageOptions | undefined): Item[] {
  return (stage?.providers ?? []).map((p) => ({
    value: p.id,
    label: p.available ? p.label : `${p.label} (unavailable)`,
    disabled: !p.available,
  }));
}

function choiceItems(list: ModelChoice[] | undefined): Item[] {
  return (list ?? []).map((m) => ({ value: m.id, label: m.label }));
}

/** Warns about the selected provider when it can't run here or is out of credit. */
function ProviderHint({ provider }: { provider?: ProviderOption }) {
  if (!provider) {
    return null;
  }
  if (!provider.available) {
    return (
      <span className="text-warning">
        Not usable on this deployment: its API key is missing or its service is not running.
      </span>
    );
  }
  if (provider.billing === "exhausted") {
    return (
      <span className="text-destructive">Out of credit{provider.billing_detail ? `: ${provider.billing_detail}` : ""}.</span>
    );
  }
  return null;
}

function Slot({
  title,
  description,
  children,
}: {
  title: string;
  description: string;
  children: React.ReactNode;
}) {
  return (
    <Card size="sm">
      <CardHeader>
        <CardTitle>{title}</CardTitle>
        <CardDescription>{description}</CardDescription>
      </CardHeader>
      <CardContent className="grid gap-3">{children}</CardContent>
    </Card>
  );
}

function LlmSlot({
  id,
  title,
  description,
  stage,
  value,
  onChange,
  disabled,
}: {
  id: string;
  title: string;
  description: string;
  stage: StageOptions | undefined;
  value: LlmSettings;
  onChange: (value: LlmSettings) => void;
  disabled: boolean;
}) {
  const provider = providerOf(stage, value.provider);
  const model = provider?.models?.find((m) => m.id === value.model);
  const adaptive = model?.thinking_mode === "adaptive" || model?.thinking_mode === "both";
  const extended = model?.thinking_mode === "extended" || model?.thinking_mode === "both";

  const thinkingItems: Item[] = [
    { value: UNSET, label: model?.thinking_default ? "Model default (on)" : "Off" },
    ...(adaptive ? [{ value: "adaptive", label: "Adaptive — model decides how long to think" }] : []),
    ...(extended ? [{ value: "extended", label: "Extended — fixed thinking budget" }] : []),
  ];

  return (
    <Slot title={title} description={description}>
      <div className="grid gap-3 sm:grid-cols-2">
        <Choice
          id={`${id}-provider`}
          label="Provider"
          value={value.provider ?? ""}
          items={providerItems(stage)}
          disabled={disabled}
          hint={<ProviderHint provider={provider} />}
          onChange={(next) => {
            const p = providerOf(stage, next);
            onChange({ provider: next, model: p?.default_model || p?.models?.[0]?.id || "" });
          }}
        />
        <Choice
          id={`${id}-model`}
          label="Model"
          value={value.model ?? ""}
          items={choiceItems(provider?.models)}
          disabled={disabled || !provider}
          onChange={(next) => {
            const m = provider?.models?.find((c) => c.id === next);
            const keeps = (mode?: string) =>
              mode === "adaptive"
                ? m?.thinking_mode === "adaptive" || m?.thinking_mode === "both"
                : m?.thinking_mode === "extended" || m?.thinking_mode === "both";
            const thinking = value.thinking_mode && keeps(value.thinking_mode) ? value.thinking_mode : "";
            onChange({
              ...value,
              model: next,
              thinking_mode: thinking,
              thinking_effort: thinking === "adaptive" ? value.thinking_effort : "",
              thinking_budget: thinking === "extended" ? value.thinking_budget : 0,
              temperature: m?.fixed_temperature ? 0 : value.temperature,
            });
          }}
        />
      </div>

      {model?.thinking_mode ? (
        <div className="grid gap-3 sm:grid-cols-2">
          <Choice
            id={`${id}-thinking`}
            label="Reasoning"
            value={value.thinking_mode ?? ""}
            items={thinkingItems}
            disabled={disabled}
            onChange={(next) =>
              onChange({
                ...value,
                thinking_mode: next as LlmSettings["thinking_mode"],
                thinking_effort: next === "adaptive" ? value.thinking_effort || "medium" : "",
                thinking_budget: next === "extended" ? value.thinking_budget || 2048 : 0,
              })
            }
          />
          {value.thinking_mode === "adaptive" ? (
            <Choice
              id={`${id}-effort`}
              label="Effort"
              value={value.thinking_effort ?? ""}
              items={(model.effort_levels ?? []).map((e) => ({ value: e, label: e }))}
              disabled={disabled}
              onChange={(next) => onChange({ ...value, thinking_effort: next })}
            />
          ) : null}
          {value.thinking_mode === "extended" ? (
            <NumberField
              id={`${id}-budget`}
              label="Thinking budget (tokens)"
              value={value.thinking_budget}
              min={1024}
              step={512}
              disabled={disabled}
              hint="Must stay below max output tokens."
              onChange={(next) => onChange({ ...value, thinking_budget: next ?? 0 })}
            />
          ) : null}
        </div>
      ) : null}

      <details className="group text-sm">
        <summary className="text-muted-foreground cursor-pointer select-none">Sampling</summary>
        <div className="mt-3 grid gap-3 sm:grid-cols-3">
          <NumberField
            id={`${id}-temperature`}
            label="Temperature"
            value={value.temperature}
            min={0}
            max={2}
            step={0.1}
            disabled={disabled || model?.fixed_temperature}
            placeholder={model?.fixed_temperature ? "fixed by model" : "default"}
            onChange={(next) => onChange({ ...value, temperature: next ?? 0 })}
          />
          <NumberField
            id={`${id}-max-tokens`}
            label="Max output tokens"
            value={value.max_tokens}
            min={1}
            max={model?.max_output_tokens}
            step={256}
            disabled={disabled}
            onChange={(next) => onChange({ ...value, max_tokens: next ?? 0 })}
          />
          <NumberField
            id={`${id}-top-p`}
            label="Top P"
            value={value.top_p}
            min={0}
            max={1}
            step={0.05}
            disabled={disabled}
            onChange={(next) => onChange({ ...value, top_p: next ?? 0 })}
          />
        </div>
      </details>
    </Slot>
  );
}

const PROMPTS: { key: keyof SettingsDocument["prompts"]; label: string; description: string }[] = [
  { key: "friend", label: "Friend", description: "How Kodama talks with listeners" },
  { key: "interviewer", label: "Interviewer", description: "How Kodama interviews the donor" },
  { key: "schema_default", label: "Schema", description: "How memories are filed in the memorome" },
  { key: "recall_reader", label: "Recall reader", description: "How recall level 2 picks the pages a reply needs" },
];

/**
 * The full settings document as forms: one card per pipeline slot, each
 * offering only what the deployment's model catalog says exists.
 */
export function ModelEditor({
  doc,
  onChange,
  options,
  prompts,
  disabled,
}: {
  doc: SettingsDocument;
  onChange: (doc: SettingsDocument) => void;
  options: ModelOptions | null;
  prompts: PromptListing[];
  disabled: boolean;
}) {
  const m = doc.models;
  const setModels = (patch: Partial<SettingsDocument["models"]>) => onChange({ ...doc, models: { ...m, ...patch } });
  const stt = providerOf(options?.stt, m.stt?.provider);
  const tts = providerOf(options?.tts, m.tts?.provider);
  const fallbackDefault = options?.tts_fallback_default || "off";

  return (
    <div className="grid gap-4 xl:grid-cols-2">
      <Slot title={GROUPS.stt} description="Turns what people say into text.">
        <div className="grid gap-3 sm:grid-cols-2">
          <Choice
            id="stt-provider"
            label="Provider"
            value={m.stt?.provider ?? ""}
            items={providerItems(options?.stt)}
            disabled={disabled}
            hint={<ProviderHint provider={stt} />}
            onChange={(next) => {
              const p = providerOf(options?.stt, next);
              setModels({ stt: { ...m.stt, provider: next, model: p?.default_model || p?.models?.[0]?.id || "" } });
            }}
          />
          <Choice
            id="stt-model"
            label="Model"
            value={m.stt?.model ?? ""}
            items={choiceItems(stt?.models)}
            disabled={disabled || !stt}
            onChange={(next) => setModels({ stt: { ...m.stt, model: next } })}
          />
        </div>
        <div className="grid gap-1.5 sm:max-w-[50%] sm:pr-1.5">
          <Label htmlFor="stt-language">Language</Label>
          <Input
            id="stt-language"
            value={m.stt?.language ?? ""}
            placeholder="auto"
            disabled={disabled}
            onChange={(e) => setModels({ stt: { ...m.stt, language: e.target.value.trim() } })}
          />
          <p className="text-muted-foreground text-xs">Two-letter code such as en or fi.</p>
        </div>
      </Slot>

      <LlmSlot
        id="realtime"
        title={GROUPS.realtime}
        description="The model Kodama converses with, live. Favor speed."
        stage={options?.llm}
        value={m.realtime ?? {}}
        disabled={disabled}
        onChange={(realtime) => setModels({ realtime })}
      />

      <Slot title={GROUPS.tts} description="Kodama's voice.">
        <div className="grid gap-3 sm:grid-cols-2">
          <Choice
            id="tts-provider"
            label="Provider"
            value={m.tts?.provider ?? ""}
            items={providerItems(options?.tts)}
            disabled={disabled}
            hint={<ProviderHint provider={tts} />}
            onChange={(next) => {
              const p = providerOf(options?.tts, next);
              setModels({
                tts: {
                  ...m.tts,
                  provider: next,
                  model: p?.default_model || p?.models?.[0]?.id || "",
                  voice: p?.default_voice || p?.voices?.[0]?.id || "",
                },
              });
            }}
          />
          {(tts?.models ?? []).length > 0 ? (
            <Choice
              id="tts-model"
              label="Model"
              value={m.tts?.model ?? ""}
              items={choiceItems(tts?.models)}
              disabled={disabled}
              onChange={(next) => setModels({ tts: { ...m.tts, model: next } })}
            />
          ) : null}
          <Choice
            id="tts-voice"
            label="Voice"
            value={m.tts?.voice ?? ""}
            items={choiceItems(tts?.voices)}
            disabled={disabled || !tts}
            onChange={(next) => setModels({ tts: { ...m.tts, voice: next } })}
          />
          <Choice
            id="tts-fallback"
            label="If the voice provider fails"
            value={m.tts?.fallback_provider ?? ""}
            items={[
              { value: UNSET, label: `Deployment default (${fallbackDefault})` },
              { value: "off", label: "Stay silent and report it" },
              { value: "openai", label: "Fall back to OpenAI TTS" },
            ]}
            disabled={disabled}
            onChange={(next) => setModels({ tts: { ...m.tts, fallback_provider: next } })}
          />
        </div>
      </Slot>

      <LlmSlot
        id="memorizer"
        title={GROUPS.memorizer}
        description="Writes conversations into the memorome after a session. Favor quality."
        stage={options?.memorizer}
        value={m.memorizer ?? {}}
        disabled={disabled}
        onChange={(memorizer) => setModels({ memorizer })}
      />

      <LlmSlot
        id="recall_reader"
        title={GROUPS.recall_reader}
        description="Recall level 2: picks the pages a reply needs from the search's best twelve. Runs inside the reply's wait when recall.wait_level is 2. Favor speed."
        stage={options?.recall_reader}
        value={m.recall_reader ?? {}}
        disabled={disabled}
        onChange={(recall_reader) => setModels({ recall_reader })}
      />

      <Slot title={GROUPS.vad} description="When Kodama decides the speaker has finished.">
        <div className="grid gap-3 sm:grid-cols-2">
          <NumberField
            id="vad-silence"
            label="End-of-turn silence (ms)"
            value={m.vad?.end_silence_frames ? m.vad.end_silence_frames * 20 : undefined}
            placeholder={`${(options?.vad.end_silence_frames_default ?? 0) * 20} (default)`}
            min={200}
            step={20}
            disabled={disabled}
            hint="Longer waits for slow speakers; shorter replies faster."
            onChange={(ms) => setModels({ vad: { ...m.vad, end_silence_frames: ms ? Math.round(ms / 20) : 0 } })}
          />
          <NumberField
            id="vad-threshold"
            label="Speech threshold"
            value={m.vad?.speech_threshold}
            placeholder={`${options?.vad.speech_threshold_default ?? ""} (default)`}
            min={0}
            step={50}
            disabled={disabled}
            hint="Higher ignores more background noise."
            onChange={(next) => setModels({ vad: { ...m.vad, speech_threshold: next ?? 0 } })}
          />
        </div>
      </Slot>

      <Slot title={GROUPS.fillers} description="What Kodama says while an answer is prepared.">
        <div className="grid gap-3 sm:grid-cols-2">
          <Choice
            id="fillers-level"
            label="Level"
            value={m.fillers?.level ?? ""}
            items={[
              {
                value: UNSET,
                label: `Deployment default (${options?.fillers?.level_default ?? "normal"})`,
              },
              ...FILLER_LEVELS.map((l) => ({ value: l.value, label: l.label })),
            ]}
            disabled={disabled}
            hint={
              options?.fillers && !options.fillers.enabled
                ? "Fillers are switched off for this whole deployment (voice.fillers)."
                : "Short phrases such as “Hmm.” or “Let me look into that.”, never saved as a turn."
            }
            onChange={(next) => setModels({ fillers: { ...m.fillers, level: next as FillerSettings["level"] } })}
          />
          <NumberField
            id="fillers-after"
            label="First filler after (ms)"
            value={m.fillers?.after_ms}
            placeholder={`${fillerAfterMs(m.fillers?.level, options)} (level default)`}
            min={0}
            max={10000}
            step={100}
            disabled={disabled || m.fillers?.level === "off"}
            hint="Counted from when the listener stops speaking."
            onChange={(next) => setModels({ fillers: { ...m.fillers, after_ms: next ?? 0 } })}
          />
        </div>
      </Slot>

      <Slot title={GROUPS.prompts} description="Which version of each system prompt this presence uses.">
        <div className="grid gap-3 sm:grid-cols-2">
          {PROMPTS.map(({ key, label, description }) => {
            const versions = prompts.find((p) => p.name === key)?.versions ?? [];
            const latest = Math.max(0, ...versions);
            return (
              <Choice
                key={key}
                id={`prompt-${key}`}
                label={label}
                value={doc.prompts[key] ? String(doc.prompts[key]) : ""}
                items={versions.map((v) => ({ value: String(v), label: v === latest ? `v${v} (latest)` : `v${v}` }))}
                disabled={disabled || versions.length === 0}
                hint={description}
                onChange={(next) => onChange({ ...doc, prompts: { ...doc.prompts, [key]: Number(next) } })}
              />
            );
          })}
        </div>
        <Link href="/prompts" className="text-muted-foreground text-xs hover:underline">
          Edit prompts →
        </Link>
      </Slot>
    </div>
  );
}
