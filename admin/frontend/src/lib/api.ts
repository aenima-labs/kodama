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
  created_at: string;
  updated_at: string;
};

export type Invite = {
  id: string;
  presence_id: string;
  role: string;
  code: string;
  status: string;
  created_by: string;
  expires_at: string;
  consumed_at?: string;
  created_at: string;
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
  created_at: string;
  started_at?: string;
  finished_at?: string;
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

export type EvalCaseLink = {
  run_id: string;
  presence_id: string;
  pack_id: string;
  case_id: string;
  passed: boolean;
  session_id: string;
};

export type PresenceDetail = {
  presence: Presence;
  invites: Invite[];
  keys: unknown[];
  eval_runs: EvalRun[];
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
};

export type PacksResponse = {
  packs: string[];
  runner: string;
};

export type SessionSummary = {
  session_id: string;
  presence_id: string;
  presence_slug: string;
  kind: string;
  role: string;
  text_mode: boolean;
  created_at: string;
  ended_at: string | null;
  status: string;
  turn_count: number;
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

export type ListSessionsFilter = {
  presence_id?: string;
  kind?: string;
  limit?: number;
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

export type SettingsDocument = {
  models: Record<string, unknown>;
  prompts: {
    friend: number;
    interviewer: number;
    schema_default: number;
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
  mintInvite: (presenceId: string, role: string) =>
    request<Invite>("POST", `/v1/admin/presences/${presenceId}/invites`, { role }),
  packs: () => request<PacksResponse>("GET", "/v1/admin/packs"),
  startRun: (presenceId: string, body: { pack_id: string; case_ids: string[]; notes: string; settings_id?: string }) =>
    request<EvalRun>("POST", `/v1/admin/presences/${presenceId}/eval-runs`, body),
  cancelRun: (runId: string) => request<EvalRun>("POST", `/v1/admin/eval-runs/${runId}/cancel`),
  run: (runId: string) =>
    request<{ run: EvalRun; cases: EvalRunCase[] }>("GET", `/v1/admin/eval-runs/${runId}`),
  runCase: (runId: string, caseId: string) =>
    request<EvalRunCase>("GET", `/v1/admin/eval-runs/${runId}/cases/${encodeURIComponent(caseId)}`),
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
  listSessions: async (filter: ListSessionsFilter = {}) => {
    const doc = await request<{ sessions: SessionSummary[] }>(
      "GET",
      `/v1/admin/sessions${queryString({
        presence_id: filter.presence_id,
        kind: filter.kind,
        limit: filter.limit,
      })}`,
    );
    if (!doc || !Array.isArray(doc.sessions)) {
      throw new Error("GET /v1/admin/sessions: sessions is missing");
    }
    return doc.sessions;
  },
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
  deletePresenceSettings: (id: string, settingsId: string) =>
    request<void>("DELETE", `/v1/admin/presences/${id}/settings/${settingsId}`),
};
