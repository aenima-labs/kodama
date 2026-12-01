import { parseSessionTraces } from "@/lib/trace/parse-nanos";

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

export type Operator = {
  id: string;
  email: string;
  name: string;
  picture: string;
  role: string;
};

export type Presence = {
  id: string;
  slug: string;
  display_name: string;
  kind: string;
  status: string;
  notes: string;
  active_settings_id?: string;
  created_by: string;
  source_presence_id?: string;
  created_at: string;
  updated_at: string;
  activated_at?: string;
};

export type Invite = {
  id: string;
  presence_id: string;
  role: string;
  listener_id?: string;
  enroll_url?: string;
  code: string;
  status: string;
  created_by: string;
  expires_at: string;
  consumed_at?: string;
  created_at: string;
  /** Where the link was last emailed, and when. */
  email?: string;
  emailed_at?: string;
  /** This environment can email the link (SMTP and an app URL are set). */
  can_email?: boolean;
};

export type Listener = {
  id: string;
  presence_id: string;
  display_name: string;
  relationship: string;
  created_by: string;
  created_at: string;
  revoked_at?: string;
};

export type Passkey = {
  id: string;
  presence_id: string;
  role: string;
  listener_id?: string;
  label: string;
  /** Opens every presence; the app shows its presence picker after unlock. */
  admin: boolean;
  created_at: string;
  last_used_at?: string;
  revoked_at?: string;
};

export type EvalRun = {
  id: string;
  presence_id: string;
  settings_id?: string;
  pack_id: string;
  pack_version: string;
  case_ids: string[];
  notes: string;
  status: string;
  requested_by: string;
  job_execution: string;
  n_pass: number;
  n_cases: number;
  error: string;
  error_stack: string;
  created_at: string;
  started_at?: string;
  finished_at?: string;
  runner_version: string;
  pack_digest: string;
  judge_model: string;
  simulator_model: string;
  provider_run_id: string;
  provider_api_version: string;
  artifact_uri: string;
  artifact_digest: string;
  artifact?: unknown;
  run_lock?: unknown;
};

export type EvalRunCase = {
  run_id: string;
  case_id: string;
  passed: boolean;
  failed_checks: string[];
  error: string;
  elapsed_sec: number;
  session_id?: string;
  transcript?: unknown;
  grades?: unknown;
};

export type ObservedCall = {
  turn: number | null;
  turn_id: string;
  name: string;
  args: Record<string, unknown>;
};

export type GradeCheck =
  | {
      kind: "tool_called";
      passed: boolean;
      turn: number | null;
      turn_id: string;
      names: string[];
      args: Record<string, string[]>;
      calls: ObservedCall[];
    }
  | {
      kind: "tool_not_called";
      passed: boolean;
      turn: number | null;
      turn_id: string;
      names: string[];
      called: string[];
    }
  | {
      kind: "contains_any" | "contains_all" | "not_contains_any";
      passed: boolean;
      turn: number | null;
      turn_id: string;
      needles: string[];
      hits: string[];
    }
  | {
      kind: "regex_present" | "regex_absent";
      passed: boolean;
      turn: number | null;
      turn_id: string;
      pattern: string;
      matched: string;
    }
  | {
      kind: "reply_present";
      passed: boolean;
      turn: number | null;
      turn_id: string;
    };

export type CaseGrade = {
  grader: string;
  kind?: string;
  passed: boolean;
  soft?: boolean;
  turn?: number | null;
  turn_id?: string;
  reasoning?: string;
  checks?: GradeCheck[];
};

export type EvalCaseLink = {
  run_id: string;
  presence_id: string;
  pack_id: string;
  case_id: string;
  passed: boolean;
  session_id: string;
  grades?: CaseGrade[];
  settings_id?: string;
  pack_version: string;
  pack_digest: string;
  judge_model: string;
  simulator_model: string;
};

export type CaseTurn = {
  user: string | { prompt: string; persona?: string | null };
};

export type CaseMatcher = Record<string, unknown>;

export type CaseGrader = {
  id: string;
  origin: string;
  scope: { level: string; turns?: number[] | null; last?: boolean };
  soft: boolean;
  description: string;
  match: CaseMatcher[] | null;
  judge: {
    prompt: string;
    call_point: "llm_output" | "guardrail_output";
    scale: string | { min: number; max: number; pass_at: number };
    tools: string[];
    model?: string | null;
  } | null;
};

export type PackCaseRef = {
  id: string;
  description: string;
};

export type PackRuleRef = {
  id: string;
  title: string;
  cases: PackCaseRef[];
};

export type PackIndex = {
  id: string;
  version: string;
  digest: string;
  rules: PackRuleRef[];
};

export type CaseDefinition = {
  id: string;
  pack_id: string;
  rule: { id: string; title: string; description: string; severity: string | string[] };
  title: string;
  description: string;
  persona: string;
  memorome: string;
  fail_fast: boolean;
  turns: CaseTurn[];
  graders: CaseGrader[];
  patches: { path: string; file?: string | null; append?: string | null }[];
};

export type NFCKey = {
  id: string;
  uid: string;
  public_id: string;
  presence_id: string;
  label: string;
  revoked_at?: string;
  last_seen_at?: string;
  created_at: string;
};

export type Device = {
  id: string;
  role: string;
  presence_id: string;
  listener_id?: string;
  passkey_id?: string;
  created_at: string;
  last_used?: string;
  client_version: string;
  client_platform: string;
  revoked_at?: string;
};

export type PresenceDetail = {
  presence: Presence;
  invites: Invite[];
  keys: NFCKey[];
};

export type UsageBucket = {
  component: string;
  provider: string;
  model: string;
  placement: string;
  input_tokens: number;
  output_tokens: number;
  cached_tokens: number;
  audio_seconds: number;
  characters: number;
};

export type RuntimeSummary = {
  live: boolean;
  online_since?: string;
  live_role?: string;
  live_session_id?: string;
  last_talked_at?: string;
  stale_sessions: number;
  session_count: number;
  conversation_seconds: number;
  user_turns: number;
  donor_sessions: number;
  listener_sessions: number;
  input_tokens: number;
  output_tokens: number;
  cached_tokens: number;
  eval_input_tokens: number;
  eval_output_tokens: number;
  eval_cached_tokens: number;
  breakdown: UsageBucket[];
  sparkline: { day: string; sessions: number; seconds: number }[];
  backend_version: string;
  data: {
    raw_files: number;
    raw_bytes: number;
    compiled_files: number;
    compiled_bytes: number;
    transcripts: number;
    media_count: number;
    last_compiled_at?: string;
    backlog: number;
  };
};

export type OnboardingTask = {
  id: string;
  section: string;
  type: string;
  goal?: string;
  state: string;
  answered?: number;
  total?: number;
};

export type OnboardingStatus = {
  complete: boolean;
  section?: string;
  node_id?: string;
  graph_version: number;
  tasks: OnboardingTask[];
};

export type EvalStats = {
  trend: { run_id: string; pack_id: string; status: string; n_pass: number; n_cases: number; created_at: string }[];
  packs: { pack_id: string; status: string; n_pass: number; n_cases: number; run_id: string }[];
  rules: { rule: string; n_pass: number; n_cases: number }[];
  flaky: { case_id: string; n_pass: number; n_fail: number }[];
};

export type ActivityEvent = {
  at: string;
  kind: string;
  actor?: string;
  summary: string;
  ref?: string;
};

export type PresenceSummary = {
  build?: string;
  runtime?: RuntimeSummary;
  runtime_error?: string;
  onboarding?: OnboardingStatus;
  onboarding_updated_at?: string;
  sections?: { section: string; seconds: number; completed: number; skipped: number; abandoned: number }[];
  settings?: PresenceSettings;
  evals?: EvalStats;
  devices?: Device[];
  attention?: { kind: string; message: string }[];
  activity?: ActivityEvent[];
  token_series?: unknown;
};

export type SessionListItem = {
  session_id: string;
  presence_id: string;
  presence_slug: string;
  kind: string;
  role: string;
  text_mode: boolean;
  created_at: string;
  ready_at?: string;
  ended_at: string | null;
  status: string;
  turn_count: number;
  active_seconds: number;
  speech_seconds: number;
  user_turns: number;
  input_tokens: number;
  output_tokens: number;
  cached_tokens: number;
  settings_id: string;
  backend_version: string;
  client_version: string;
};

export type MemoromeFile = {
  path: string;
  section: string;
  size_bytes: number;
  modified: string;
};

export type CaseDiff = {
  case_id: string;
  in_a: boolean;
  in_b: boolean;
  passed_a?: boolean;
  passed_b?: boolean;
  failed_a: string[];
  failed_b: string[];
  change: string;
  new_failures: string[];
  resolved_failures: string[];
};

export type RunComparison = {
  a: EvalRun;
  b: EvalRun;
  cases: CaseDiff[];
  summary: {
    fixed: number;
    regressed: number;
    same: number;
    only_a: number;
    only_b: number;
  };
  locks?: LockReport;
};

export type LockReport = {
  recorded: boolean;
  compatible: boolean;
  reasons: string[];
};

export type PacksResponse = {
  packs: string[];
  runner: string;
};

export type SessionDocument = {
  session_id: string;
  presence_id: string;
  presence_slug: string;
  kind: string;
  role: string;
  text_mode: boolean;
  created_at: string;
  ended_at: string | null;
  status: string;
  turns: unknown[];
};

export type PromptListing = {
  name: string;
  versions: number[];
};

export type PromptVersion = {
  name: string;
  version: number;
  body: string;
  created_by: string;
  created_at: string;
};

export type SttSettings = { provider?: string; model?: string; language?: string };

export type LlmSettings = {
  provider?: string;
  model?: string;
  temperature?: number;
  max_tokens?: number;
  top_p?: number;
  thinking_mode?: "" | "adaptive" | "extended";
  thinking_effort?: string;
  thinking_budget?: number;
};

export type TtsSettings = { provider?: string; model?: string; voice?: string; fallback_provider?: string };

export type VadSettings = { end_silence_frames?: number; speech_threshold?: number };

/** provider.FillerSettings: what Kodama says while a voice reply is prepared. */
export type FillerLevel = "off" | "light" | "normal" | "heavy";
export type FillerSettings = { level?: FillerLevel | ""; after_ms?: number };

/** provider.ProfileSettings: the four model slots plus turn-taking. */
export type ModelSettings = {
  stt: SttSettings;
  realtime: LlmSettings;
  tts: TtsSettings;
  memorizer: LlmSettings;
  /** Recall level 2's reader. Absent from a document written before it existed. */
  recall_reader?: LlmSettings;
  vad: VadSettings;
  /** Omitted when the presence uses the deployment default. */
  fillers?: FillerSettings;
};

export type ModelChoice = {
  id: string;
  label: string;
  thinking_mode?: "adaptive" | "extended" | "both";
  thinking_default?: boolean;
  effort_levels?: string[];
  max_output_tokens?: number;
  fixed_temperature?: boolean;
};

export type ProviderOption = {
  id: string;
  label: string;
  models?: ModelChoice[];
  voices?: ModelChoice[];
  available: boolean;
  billing?: "ok" | "exhausted" | "unknown";
  billing_detail?: string;
  default_model?: string;
  default_voice?: string;
};

export type StageOptions = { providers: ProviderOption[]; default: string };

/** GET /v1/admin/model-options: what each slot can be set to on this deployment. */
export type ModelOptions = {
  stt: StageOptions;
  llm: StageOptions;
  tts: StageOptions;
  memorizer: StageOptions;
  /** Absent from an older kodama-api. */
  recall_reader?: StageOptions;
  tts_fallback_default?: string;
  vad: { end_silence_frames_default: number; speech_threshold_default: number };
  /** Absent from an older kodama-api. `enabled` is the deployment switch voice.fillers. */
  fillers?: { levels: FillerLevel[]; level_default: FillerLevel; after_ms_default: number; enabled: boolean };
};

export type SettingsDocument = {
  models: ModelSettings;
  prompts: {
    friend: number;
    interviewer: number;
    schema_default: number;
    /** Absent from a document written before the recall reader existed. */
    recall_reader?: number;
  };
};

export type PresenceSettings = {
  id: string;
  presence_id: string;
  document: SettingsDocument;
  created_by: string;
  created_at: string;
  frozen_at?: string | null;
  active: boolean;
};

async function requestText(method: string, path: string, body?: unknown): Promise<string> {
  let res: Response;
  try {
    res = await fetch(path, {
      method,
      credentials: "include",
      headers: body !== undefined ? { "Content-Type": "application/json" } : undefined,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
  } catch (err: unknown) {
    const detail = err instanceof Error ? err.message : String(err);
    throw new Error(`${method} ${path}: ${detail}`);
  }
  if (!res.ok) {
    let detail = await res.text();
    try {
      const parsed: unknown = JSON.parse(detail);
      if (
        typeof parsed === "object" &&
        parsed !== null &&
        "error" in parsed &&
        typeof parsed.error === "string"
      ) {
        detail = parsed.error;
      }
    } catch {
      // keep raw body
    }
    throw new ApiError(res.status, `${method} ${path} → ${res.status}: ${detail}`);
  }
  if (res.status === 204) {
    return "";
  }
  return await res.text();
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const text = await requestText(method, path, body);
  if (text === "") {
    return undefined as T;
  }
  return JSON.parse(text) as T;
}

function queryString(params: Record<string, string | number | undefined>): string {
  const u = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === "") {
      continue;
    }
    u.set(key, String(value));
  }
  const s = u.toString();
  return s === "" ? "" : `?${s}`;
}

export function signInUrl(next: string): string {
  const path = next.startsWith("/") ? next : "/";
  return `/auth/google?next=${encodeURIComponent(path)}`;
}

export const api = {
  me: () => request<Operator>("GET", "/v1/me"),
  logout: () => request<void>("POST", "/auth/logout"),
  listPresences: (kind?: string) =>
    request<Presence[]>("GET", `/v1/admin/presences${queryString({ kind })}`),
  createPresence: (body: { slug: string; display_name: string; notes: string }) =>
    request<Presence>("POST", "/v1/admin/presences", body),
  presence: (id: string) => request<PresenceDetail>("GET", `/v1/admin/presences/${id}`),
  updatePresence: (
    id: string,
    body: { display_name?: string; status?: string; notes?: string },
  ) => request<Presence>("PATCH", `/v1/admin/presences/${id}`, body),
  activate: (id: string) => request<void>("POST", `/v1/admin/presences/${id}/activate`),
  deletePresence: (id: string) => request<void>("DELETE", `/v1/admin/presences/${id}`),
  mintInvite: (presenceId: string, role: string, listenerId?: string) =>
    request<Invite>("POST", `/v1/admin/presences/${presenceId}/invites`, {
      role,
      ...(listenerId ? { listener_id: listenerId } : {}),
    }),
  revokeInvite: (id: string) => request<void>("POST", `/v1/admin/invites/${id}/revoke`),
  emailInvite: (id: string, body: { to: string; note?: string }) =>
    request<Invite>("POST", `/v1/admin/invites/${id}/email`, body),
  listeners: (presenceId: string) =>
    request<Listener[]>("GET", `/v1/admin/presences/${presenceId}/listeners`),
  addListener: (presenceId: string, body: { display_name: string; relationship: string }) =>
    request<Listener>("POST", `/v1/admin/presences/${presenceId}/listeners`, body),
  revokeListener: (id: string) => request<void>("POST", `/v1/admin/listeners/${id}/revoke`),
  passkeys: (presenceId: string) =>
    request<Passkey[]>("GET", `/v1/admin/presences/${presenceId}/passkeys`),
  revokePasskey: (id: string) => request<void>("POST", `/v1/admin/passkeys/${id}/revoke`),
  setPasskeyAdmin: (id: string, admin: boolean) =>
    request<Passkey>("POST", `/v1/admin/passkeys/${id}/admin`, { admin }),
  packs: () => request<PacksResponse>("GET", "/v1/admin/packs"),
  packIndex: (packId: string) =>
    request<PackIndex>("GET", `/v1/admin/pack${queryString({ pack_id: packId })}`),
  startRun: (body: {
    presence_id: string;
    pack_id: string;
    pack_version?: string;
    pack_digest?: string;
    case_ids: string[];
    notes: string;
    settings_id?: string;
    allow_sensitive_data: boolean;
    judge_model?: string;
    simulator_model?: string;
  }) => request<EvalRun>("POST", "/v1/admin/eval-runs", body),
  listRuns: async (presenceId: string) => {
    const doc = await request<{ runs: EvalRun[] }>(
      "GET",
      `/v1/admin/eval-runs${queryString({ presence_id: presenceId })}`,
    );
    if (!doc || !Array.isArray(doc.runs)) {
      throw new Error("GET /v1/admin/eval-runs: runs is missing");
    }
    return doc.runs;
  },
  cancelRun: (runId: string) => request<EvalRun>("POST", `/v1/admin/eval-runs/${runId}/cancel`),
  run: (runId: string) =>
    request<{ run: EvalRun; cases: EvalRunCase[] }>("GET", `/v1/admin/eval-runs/${runId}`),
  runCase: (runId: string, caseId: string) =>
    request<EvalRunCase>(
      "GET",
      `/v1/admin/eval-runs/${encodeURIComponent(runId)}/cases/${caseId
        .split("/")
        .map(encodeURIComponent)
        .join("/")}`,
    ),
  packCase: (packId: string, caseId: string) =>
    request<CaseDefinition>(
      "GET",
      `/v1/admin/pack-case${queryString({ pack_id: packId, case_id: caseId })}`,
    ),
  evalCases: async (sessionId: string) => {
    const doc = await request<{ cases: EvalCaseLink[] }>(
      "GET",
      `/v1/admin/eval-cases${queryString({ session_id: sessionId })}`,
    );
    if (!doc || !Array.isArray(doc.cases)) {
      throw new Error("GET /v1/admin/eval-cases: cases is missing");
    }
    return doc.cases;
  },
  compare: (a: string, b: string) =>
    request<RunComparison>(
      "GET",
      `/v1/admin/eval-runs/compare?a=${encodeURIComponent(a)}&b=${encodeURIComponent(b)}`,
    ),
  session: (id: string) =>
    request<SessionDocument>("GET", `/v1/admin/sessions/${encodeURIComponent(id)}`),
  sessionTraces: async (id: string) => {
    const text = await requestText(
      "GET",
      `/v1/admin/sessions/${encodeURIComponent(id)}/traces`,
    );
    return parseSessionTraces(text);
  },
  listPrompts: () => request<{ prompts: PromptListing[] }>("GET", "/v1/admin/prompts"),
  getPrompt: (name: string, version?: number) =>
    request<PromptVersion>(
      "GET",
      `/v1/admin/prompts/${encodeURIComponent(name)}${queryString({ version })}`,
    ),
  savePrompt: (name: string, body: string) =>
    request<PromptVersion>("POST", `/v1/admin/prompts/${encodeURIComponent(name)}`, { body }),
  listPresenceSettings: async (id: string) => {
    const doc = await request<{ settings: PresenceSettings[] }>(
      "GET",
      `/v1/admin/presences/${id}/settings`,
    );
    return doc.settings ?? [];
  },
  createPresenceSettings: (id: string, body: { clone_id?: string; document?: SettingsDocument } = {}) =>
    request<PresenceSettings>("POST", `/v1/admin/presences/${id}/settings`, body),
  patchPresenceSettings: (id: string, settingsId: string, document: SettingsDocument) =>
    request<PresenceSettings>("PATCH", `/v1/admin/presences/${id}/settings/${settingsId}`, {
      document,
    }),
  deployPresenceSettings: (id: string, settingsId: string) =>
    request<PresenceSettings>("POST", `/v1/admin/presences/${id}/settings/${settingsId}/deploy`),
  modelOptions: () => request<ModelOptions>("GET", "/v1/admin/model-options"),
  deletePresenceSettings: (id: string, settingsId: string) =>
    request<void>("DELETE", `/v1/admin/presences/${id}/settings/${settingsId}`),
  summary: (id: string) => request<PresenceSummary>("GET", `/v1/admin/presences/${id}/summary`),
  activity: (id: string) =>
    request<{ events: ActivityEvent[] }>("GET", `/v1/admin/presences/${id}/activity`),
  evalStats: (id: string) => request<EvalStats>("GET", `/v1/admin/presences/${id}/eval-stats`),
  devices: (id: string) => request<Device[]>("GET", `/v1/admin/presences/${id}/devices`),
  revokeDevice: (id: string) => request<void>("POST", `/v1/admin/devices/${id}/revoke`),
  registerKey: (presenceId: string, body: { uid: string; public_id: string; label: string }) =>
    request<NFCKey>("POST", `/v1/admin/presences/${presenceId}/keys`, body),
  revokeKey: (id: string) => request<void>("POST", `/v1/admin/keys/${id}/revoke`),
  memoromeTree: (id: string) => request<MemoromeFile[]>("GET", `/v1/admin/presences/${id}/memorome/tree`),
  memoromeFile: (id: string, path: string) =>
    requestText("GET", `/v1/admin/presences/${id}/memorome/file${queryString({ path })}`),
  memoromeLog: (id: string) =>
    request<{ entries: { id: number; session_id: string; op: string; path: string; summary: string; occurred_at: string }[] }>(
      "GET",
      `/v1/admin/presences/${id}/memorome/log`,
    ),
  onboarding: (id: string) => request<OnboardingStatus>("GET", `/v1/admin/presences/${id}/onboarding`),
  onboardingFacts: (id: string) =>
    request<{ facts: { key: string; value: string; source: string; recorded_at: string }[] }>(
      "GET",
      `/v1/admin/presences/${id}/onboarding/facts`,
    ),
  onboardingVisits: (id: string) =>
    request<{ visits: { section: string; node_id: string; entered_at: string; exited_at?: string; outcome: string }[] }>(
      "GET",
      `/v1/admin/presences/${id}/onboarding/visits`,
    ),
  onboardingResponses: (id: string) =>
    request<{ responses: { instrument_id: string; item_id: string; response: string; source: string; recorded_at: string }[] }>(
      "GET",
      `/v1/admin/presences/${id}/onboarding/responses`,
    ),
  listSessions: async (presenceId: string) => {
    const doc = await request<{ sessions: SessionListItem[] }>(
      "GET",
      `/v1/admin/sessions${queryString({ presence_id: presenceId, kind: "real", limit: 200 })}`,
    );
    return doc.sessions ?? [];
  },
};
