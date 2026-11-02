"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { CheckCircle2, CircleAlert, X } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { ConfirmButton } from "@/components/custom/presence/access";
import { formatRelative, formatWhen } from "@/components/custom/presence/format";
import { changes, headline, type Change } from "@/components/custom/settings/describe";
import { ModelEditor } from "@/components/custom/settings/model-editor";
import { api, type ModelOptions, type PresenceSettings, type PromptListing, type SettingsDocument } from "@/lib/api";

type Notice =
  | { kind: "deployed"; version: number; at: Date; changed: Change[] }
  | { kind: "deploy-failed"; version: number; id: string; message: string; live: boolean }
  | { kind: "saved"; version: number }
  | { kind: "error"; message: string };

type RowState = "live" | "draft" | "frozen";

function stateOf(row: PresenceSettings): RowState {
  if (row.active) {
    return "live";
  }
  return row.frozen_at ? "frozen" : "draft";
}

function StateBadge({ state }: { state: RowState }) {
  switch (state) {
    case "live":
      return <Badge variant="success">live</Badge>;
    case "draft":
      return <Badge variant="warning">draft</Badge>;
    case "frozen":
      return <Badge variant="outline">past</Badge>;
  }
}

function message(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

/**
 * Versioned model and prompt settings for a presence. Each version is a whole
 * settings document. A draft is edited in forms; deploying freezes it, makes
 * it live and tells Kodama: running sessions switch models and turn-taking at
 * once, prompt versions apply from the next session.
 */
export function PresenceConfiguration({ presenceId, onDeployed }: { presenceId: string; onDeployed: () => void }) {
  const [rows, setRows] = useState<PresenceSettings[] | null>(null);
  const [options, setOptions] = useState<ModelOptions | null>(null);
  const [prompts, setPrompts] = useState<PromptListing[]>([]);
  const [selectedId, setSelectedId] = useState("");
  const [edited, setEdited] = useState<SettingsDocument | null>(null);
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<Notice | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const noticeRef = useRef<HTMLDivElement>(null);

  // The banner sits above the versions; bring it into view, since whoever
  // pressed Save or Deploy is looking at the bar at the bottom.
  useEffect(() => {
    noticeRef.current?.scrollIntoView({ behavior: "smooth", block: "nearest" });
  }, [notice]);

  const load = useCallback(async () => {
    const listed = await api.listPresenceSettings(presenceId);
    setRows(listed);
    return listed;
  }, [presenceId]);

  useEffect(() => {
    let cancelled = false;
    // The model catalog probes provider billing and can take a few seconds;
    // versions render without it and pick up provider names when it lands.
    api
      .modelOptions()
      .then((opts) => {
        if (!cancelled) {
          setOptions(opts);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setLoadError(`model catalog: ${message(err)}`);
        }
      });
    Promise.all([api.listPresenceSettings(presenceId), api.listPrompts()])
      .then(([listed, promptDoc]) => {
        if (cancelled) {
          return;
        }
        setRows(listed);
        setPrompts(promptDoc.prompts ?? []);
        const pick = listed.find((r) => stateOf(r) === "draft") ?? listed.find((r) => r.active) ?? listed[0];
        setSelectedId(pick?.id ?? "");
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setLoadError(message(err));
        }
      });
    return () => {
      cancelled = true;
    };
  }, [presenceId]);

  const version = useMemo(() => {
    const out = new Map<string, number>();
    rows?.forEach((r, i) => out.set(r.id, rows.length - i));
    return out;
  }, [rows]);

  if (loadError) {
    return <p className="text-destructive text-sm">Could not load settings: {loadError}</p>;
  }
  if (rows === null) {
    return <p className="text-muted-foreground text-sm">Loading settings…</p>;
  }

  const live = rows.find((r) => r.active) ?? null;
  const selected = rows.find((r) => r.id === selectedId) ?? null;
  const state = selected ? stateOf(selected) : null;
  const doc = edited ?? selected?.document ?? null;
  const dirty = edited !== null && JSON.stringify(edited) !== JSON.stringify(selected?.document);
  const pending = selected && doc && live && selected.id !== live.id ? changes(live.document, doc, options) : [];
  const draft = rows.find((r) => stateOf(r) === "draft");

  function select(id: string) {
    setSelectedId(id);
    setEdited(null);
    setConfirming(false);
  }

  async function act(fn: () => Promise<void>) {
    setBusy(true);
    setNotice(null);
    try {
      await fn();
    } catch (err) {
      setNotice({ kind: "error", message: message(err) });
    } finally {
      setBusy(false);
    }
  }

  const newDraft = (fromId?: string) =>
    act(async () => {
      const row = await api.createPresenceSettings(presenceId, fromId ? { clone_id: fromId } : {});
      await load();
      select(row.id);
    });

  const save = () =>
    act(async () => {
      if (!selected || !edited) {
        return;
      }
      await api.patchPresenceSettings(presenceId, selected.id, edited);
      await load();
      setEdited(null);
      setNotice({ kind: "saved", version: version.get(selected.id) ?? 0 });
    });

  const deploy = (target: PresenceSettings) =>
    act(async () => {
      const n = version.get(target.id) ?? 0;
      const before = live?.document ?? null;
      let after = target.document;
      if (target.id === selected?.id && dirty && edited) {
        after = (await api.patchPresenceSettings(presenceId, target.id, edited)).document;
        setEdited(null);
      }
      try {
        await api.deployPresenceSettings(presenceId, target.id);
      } catch (err) {
        const listed = await load();
        setNotice({
          kind: "deploy-failed",
          version: n,
          id: target.id,
          message: message(err),
          live: listed.some((r) => r.id === target.id && r.active),
        });
        return;
      } finally {
        setConfirming(false);
      }
      await load();
      setNotice({ kind: "deployed", version: n, at: new Date(), changed: before ? changes(before, after, options) : [] });
      onDeployed();
    });

  const remove = (id: string) =>
    act(async () => {
      await api.deletePresenceSettings(presenceId, id);
      const listed = await load();
      select(listed.find((r) => r.active)?.id ?? listed[0]?.id ?? "");
    });

  return (
    <div className="space-y-4">
      {live ? <LiveStrip row={live} version={version.get(live.id) ?? 0} options={options} /> : null}
      {notice ? (
        <div ref={noticeRef} className="scroll-mt-4">
          <NoticeBanner
            notice={notice}
            busy={busy}
            onDismiss={() => setNotice(null)}
            onRetry={(id) => {
              const row = rows.find((r) => r.id === id);
              if (row) {
                void deploy(row);
              }
            }}
          />
        </div>
      ) : null}

      <div className="grid items-start gap-4 lg:grid-cols-[15rem_minmax(0,1fr)]">
        <aside className="space-y-2">
          <Button
            type="button"
            size="sm"
            className="w-full"
            variant={draft ? "outline" : "default"}
            disabled={busy}
            onClick={() => (draft ? select(draft.id) : void newDraft(live?.id))}
          >
            {draft ? `Continue draft v${version.get(draft.id)}` : "New draft from live"}
          </Button>
          <ol className="space-y-1">
            {rows.map((row) => (
              <li key={row.id}>
                <button
                  type="button"
                  onClick={() => select(row.id)}
                  className={`hover:bg-muted/60 w-full rounded-md border px-3 py-2 text-left text-sm ${
                    row.id === selectedId ? "border-ring bg-muted/50" : "border-transparent"
                  }`}
                >
                  <span className="flex items-center justify-between gap-2">
                    <span className="font-medium">v{version.get(row.id)}</span>
                    <StateBadge state={stateOf(row)} />
                  </span>
                  <span className="text-muted-foreground block truncate text-xs">
                    {row.frozen_at ? `frozen ${formatRelative(row.frozen_at)}` : `created ${formatRelative(row.created_at)}`}
                    {row.created_by ? ` · ${row.created_by}` : ""}
                  </span>
                </button>
              </li>
            ))}
          </ol>
          {rows.length === 0 ? <p className="text-muted-foreground text-sm">No versions yet.</p> : null}
        </aside>

        {selected && doc && state ? (
          <div className="space-y-4">
            <StateIntro
              state={state}
              version={version.get(selected.id) ?? 0}
              row={selected}
              busy={busy}
              onClone={() => void newDraft(selected.id)}
              onRedeploy={() => setConfirming(true)}
            />

            <ModelEditor
              doc={doc}
              options={options}
              prompts={prompts}
              disabled={state !== "draft" || busy || options === null}
              onChange={(next) => {
                setEdited(next);
                setConfirming(false);
              }}
            />

            {state !== "live" && live ? <ChangeList changed={pending} /> : null}

            <details className="text-sm">
              <summary className="text-muted-foreground cursor-pointer select-none">Raw document</summary>
              <pre className="bg-muted mt-2 max-h-80 overflow-auto rounded-md p-3 text-xs">
                {JSON.stringify(doc, null, 2)}
              </pre>
            </details>

            {state === "draft" || confirming ? (
              <div className="bg-card/95 sticky bottom-0 z-10 -mx-1 rounded-lg border p-3 shadow-lg backdrop-blur">
                {confirming ? (
                  <div className="flex flex-wrap items-center gap-3">
                    <p className="min-w-0 flex-1 text-sm">
                      {state === "live" ? "Send" : "Make"} v{version.get(selected.id)} {state === "live" ? "to Kodama again" : "live"}?{" "}
                      <span className="text-muted-foreground">
                        {pending.length === 0
                          ? "It matches what is live now."
                          : `${pending.length} ${pending.length === 1 ? "change" : "changes"} from live, listed above.`}{" "}
                        Running sessions switch models right away; prompts apply from the next session.
                      </span>
                    </p>
                    <Button type="button" size="sm" disabled={busy} onClick={() => void deploy(selected)}>
                      {busy ? "Deploying…" : "Deploy now"}
                    </Button>
                    <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={() => setConfirming(false)}>
                      Cancel
                    </Button>
                  </div>
                ) : (
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-muted-foreground mr-auto text-sm">
                      {dirty ? "Unsaved changes" : `Draft v${version.get(selected.id)} · all changes saved`}
                    </span>
                    {dirty ? (
                      <Button type="button" size="sm" variant="ghost" disabled={busy} onClick={() => setEdited(null)}>
                        Discard
                      </Button>
                    ) : (
                      <ConfirmButton confirm="Delete this draft?" onConfirm={() => void remove(selected.id)} disabled={busy}>
                        Delete draft
                      </ConfirmButton>
                    )}
                    <Button type="button" size="sm" variant="outline" disabled={busy || !dirty} onClick={() => void save()}>
                      Save draft
                    </Button>
                    <Button type="button" size="sm" disabled={busy} onClick={() => setConfirming(true)}>
                      {dirty ? "Save and deploy…" : "Deploy…"}
                    </Button>
                  </div>
                )}
              </div>
            ) : null}
          </div>
        ) : null}
      </div>
    </div>
  );
}

function LiveStrip({ row, version, options }: { row: PresenceSettings; version: number; options: ModelOptions | null }) {
  return (
    <Card size="sm">
      <CardHeader>
        <CardTitle className="flex flex-wrap items-center gap-2">
          Live now: v{version} <Badge variant="success">live</Badge>
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-2">
        <dl className="grid gap-x-6 gap-y-1 text-sm sm:grid-cols-2 xl:grid-cols-4">
          {headline(row.document, options).map((h) => (
            <div key={h.group} className="min-w-0">
              <dt className="text-muted-foreground text-xs">{h.group}</dt>
              <dd className="truncate">{h.value}</dd>
            </div>
          ))}
        </dl>
        <p className="text-muted-foreground text-xs">
          Deployed {row.frozen_at ? `${formatRelative(row.frozen_at)} (${formatWhen(row.frozen_at)})` : "—"}
          {row.created_by ? ` · created by ${row.created_by}` : ""}
        </p>
      </CardContent>
    </Card>
  );
}

function StateIntro({
  state,
  version,
  row,
  busy,
  onClone,
  onRedeploy,
}: {
  state: RowState;
  version: number;
  row: PresenceSettings;
  busy: boolean;
  onClone: () => void;
  onRedeploy: () => void;
}) {
  const text =
    state === "live"
      ? `v${version} is what Kodama uses now. Versions that went live can't be edited; start a draft from it to change something.`
      : state === "frozen"
        ? `v${version} was deployed before or used by an eval, so it is read-only. You can make it live again or start a draft from it.`
        : `v${version} is a draft. Change anything below, then save it or deploy it.`;
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-lg border px-3 py-2">
      <StateBadge state={state} />
      <p className="text-muted-foreground min-w-[16rem] flex-1 text-sm">{text}</p>
      {state !== "draft" ? (
        <Button type="button" size="sm" variant="outline" disabled={busy} onClick={onClone}>
          Start a draft from v{version}
        </Button>
      ) : null}
      {state === "frozen" ? (
        <Button type="button" size="sm" variant="outline" disabled={busy} onClick={onRedeploy}>
          Make v{version} live again…
        </Button>
      ) : null}
      {state === "live" ? (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={busy}
          title="Sends this version to Kodama again, for when a deploy did not get through"
          onClick={onRedeploy}
        >
          Redeploy…
        </Button>
      ) : null}
      <span className="sr-only">created {formatWhen(row.created_at)}</span>
    </div>
  );
}

function ChangeList({ changed }: { changed: Change[] }) {
  return (
    <Card size="sm">
      <CardHeader>
        <CardTitle>Compared with live</CardTitle>
      </CardHeader>
      <CardContent>
        {changed.length === 0 ? (
          <p className="text-muted-foreground text-sm">Same as what is live now.</p>
        ) : (
          <ul className="divide-y text-sm">
            {changed.map((c) => (
              <li key={c.key} className="grid gap-1 py-1.5 sm:grid-cols-[12rem_1fr]">
                <span className="text-muted-foreground">
                  {c.group} · {c.label}
                </span>
                <span>
                  <span className="text-muted-foreground line-through">{c.from}</span> → <span className="font-medium">{c.to}</span>
                </span>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  );
}

function NoticeBanner({
  notice,
  busy,
  onDismiss,
  onRetry,
}: {
  notice: Notice;
  busy: boolean;
  onDismiss: () => void;
  onRetry: (id: string) => void;
}) {
  const ok = notice.kind === "deployed" || notice.kind === "saved";
  return (
    <div
      role="status"
      aria-live="polite"
      className={`flex items-start gap-3 rounded-lg border p-3 text-sm ${
        ok ? "border-success/40 bg-success/10" : "border-destructive/40 bg-destructive/10"
      }`}
    >
      {ok ? <CheckCircle2 className="text-success mt-0.5 size-4 shrink-0" /> : <CircleAlert className="text-destructive mt-0.5 size-4 shrink-0" />}
      <div className="min-w-0 flex-1 space-y-1">
        {notice.kind === "deployed" ? (
          <>
            <p className="font-medium">
              v{notice.version} is live, deployed at {notice.at.toLocaleTimeString()}.
            </p>
            <p className="text-muted-foreground">
              Kodama confirmed it. Running sessions switch models and turn-taking now; prompt changes apply from
              the next session.
            </p>
            {notice.changed.length > 0 ? (
              <ul className="list-disc pl-4">
                {notice.changed.map((c) => (
                  <li key={c.key}>
                    {c.group} {c.label.toLowerCase()}: {c.from} → {c.to}
                  </li>
                ))}
              </ul>
            ) : (
              <p className="text-muted-foreground">Nothing changed compared with the previous live version.</p>
            )}
          </>
        ) : null}
        {notice.kind === "saved" ? <p className="font-medium">Draft v{notice.version} saved. Nothing is live until you deploy it.</p> : null}
        {notice.kind === "deploy-failed" ? (
          <>
            <p className="font-medium">
              {notice.live
                ? `v${notice.version} is marked live, but Kodama didn't confirm it.`
                : `v${notice.version} was not deployed.`}
            </p>
            <p className="text-muted-foreground">{notice.message}</p>
            {notice.live ? (
              <p className="text-muted-foreground">
                Sessions may keep using the previous settings until Kodama receives this version.
              </p>
            ) : null}
            <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() => onRetry(notice.id)}>
              Try again
            </Button>
          </>
        ) : null}
        {notice.kind === "error" ? <p>{notice.message}</p> : null}
      </div>
      <Button type="button" size="icon-xs" variant="ghost" aria-label="Dismiss" onClick={onDismiss}>
        <X />
      </Button>
    </div>
  );
}
