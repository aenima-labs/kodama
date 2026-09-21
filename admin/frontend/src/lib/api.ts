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
  transcript?: unknown;
  grades?: unknown;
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

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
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
    return undefined as T;
  }
  const text = await res.text();
  if (text === "") {
    return undefined as T;
  }
  return JSON.parse(text) as T;
}

export function signInUrl(next: string): string {
  const path = next.startsWith("/") ? next : "/";
  return `/auth/google?next=${encodeURIComponent(path)}`;
}

export const api = {
  me: () => request<Operator>("GET", "/v1/me"),
  logout: () => request<void>("POST", "/auth/logout"),
  listPresences: () => request<Presence[]>("GET", "/v1/admin/presences"),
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
  startRun: (presenceId: string, body: { pack_id: string; case_ids: string[]; notes: string }) =>
    request<EvalRun>("POST", `/v1/admin/presences/${presenceId}/eval-runs`, body),
  run: (runId: string) =>
    request<{ run: EvalRun; cases: EvalRunCase[] }>("GET", `/v1/admin/eval-runs/${runId}`),
  runCase: (runId: string, caseId: string) =>
    request<EvalRunCase>("GET", `/v1/admin/eval-runs/${runId}/cases/${encodeURIComponent(caseId)}`),
  compare: (a: string, b: string) =>
    request<RunComparison>(
      "GET",
      `/v1/admin/eval-runs/compare?a=${encodeURIComponent(a)}&b=${encodeURIComponent(b)}`,
    ),
};
