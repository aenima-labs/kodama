"use client";

import { useCallback, useEffect, useState } from "react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { api, type PresenceSettings, type PromptListing, type SettingsDocument } from "@/lib/api";

const NAMES = ["friend", "interviewer", "schema_default"] as const;

function statusLabel(row: PresenceSettings): string {
  if (row.active) {
    return "active";
  }
  if (row.frozen_at) {
    return "frozen";
  }
  return "draft";
}

function emptyDocument(): SettingsDocument {
  return {
    models: {},
    prompts: { friend: 1, interviewer: 1, schema_default: 1 },
  };
}

export function PresenceSettingsPanel({ presenceId }: { presenceId: string }) {
  const [rows, setRows] = useState<PresenceSettings[] | null>(null);
  const [available, setAvailable] = useState<PromptListing[]>([]);
  const [selectedId, setSelectedId] = useState<string>("");
  const [modelsText, setModelsText] = useState("{}");
  const [prompts, setPrompts] = useState<SettingsDocument["prompts"]>(emptyDocument().prompts);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<Error | null>(null);
  const [message, setMessage] = useState("");

  const refresh = useCallback(async () => {
    const [listed, promptDoc] = await Promise.all([
      api.listPresenceSettings(presenceId),
      api.listPrompts(),
    ]);
    setRows(listed);
    setAvailable(promptDoc.prompts ?? []);
    return listed;
  }, [presenceId]);

  useEffect(() => {
    let cancelled = false;
    Promise.all([api.listPresenceSettings(presenceId), api.listPrompts()])
      .then(([listed, promptDoc]) => {
        if (cancelled) {
          return;
        }
        setRows(listed);
        setAvailable(promptDoc.prompts ?? []);
        const pick = listed.find((r) => r.active) ?? listed[0];
        if (pick) {
          setSelectedId(pick.id);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err : new Error(String(err)));
        }
      });
    return () => {
      cancelled = true;
    };
  }, [presenceId]);

  const selected = rows?.find((r) => r.id === selectedId) ?? null;
  const draftKey =
    rows === null
      ? null
      : selected
        ? `${selected.id}:${JSON.stringify(selected.document ?? {})}`
        : "";
  const [syncedDraft, setSyncedDraft] = useState<string | null>(null);
  if (draftKey !== null && syncedDraft !== draftKey) {
    setSyncedDraft(draftKey);
    if (!selected) {
      setModelsText("{}");
      setPrompts(emptyDocument().prompts);
    } else {
      setModelsText(JSON.stringify(selected.document?.models ?? {}, null, 2));
      setPrompts({
        friend: selected.document?.prompts?.friend ?? 1,
        interviewer: selected.document?.prompts?.interviewer ?? 1,
        schema_default: selected.document?.prompts?.schema_default ?? 1,
      });
    }
  }

  if (error) {
    throw error;
  }
  if (rows === null) {
    return <p className="text-muted-foreground text-sm">Loading settings…</p>;
  }

  const mutable = selected !== null && selected.frozen_at == null && !selected.active;

  async function run(fn: () => Promise<void>) {
    setBusy(true);
    setMessage("");
    try {
      await fn();
      const listed = await refresh();
      setRows(listed);
    } catch (err: unknown) {
      setMessage(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  }

  function parsedDocument(): SettingsDocument {
    const models = JSON.parse(modelsText) as Record<string, unknown>;
    return { models, prompts };
  }

  return (
    <div className="space-y-4">
      <p className="text-muted-foreground text-sm">
        A settings row is the complete runtime document: models plus prompt
        versions. Drafts can be edited. Deploy freezes the row and makes it
        active. Eval use also freezes without changing the active row.
      </p>
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          variant="outline"
          disabled={busy}
          onClick={() =>
            void run(async () => {
              const row = await api.createPresenceSettings(presenceId, {});
              setSelectedId(row.id);
            })
          }
        >
          New draft
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={busy || selected === null}
          onClick={() =>
            void run(async () => {
              if (selected === null) {
                return;
              }
              const row = await api.createPresenceSettings(presenceId, { clone_id: selected.id });
              setSelectedId(row.id);
            })
          }
        >
          Clone selected
        </Button>
      </div>
      {rows.length === 0 ? (
        <p className="text-muted-foreground text-sm">No settings rows yet.</p>
      ) : (
        <ul className="space-y-1">
          {rows.map((row) => (
            <li key={row.id}>
              <button
                type="button"
                className={`flex w-full items-center justify-between rounded-md border px-3 py-2 text-left text-sm ${
                  row.id === selectedId ? "border-ring bg-muted/50" : "border-transparent"
                }`}
                onClick={() => setSelectedId(row.id)}
              >
                <span className="font-mono text-xs">{row.id.slice(0, 8)}</span>
                <Badge variant="outline">{statusLabel(row)}</Badge>
              </button>
            </li>
          ))}
        </ul>
      )}
      {selected ? (
        <div className="max-w-xl space-y-4">
          {NAMES.map((name) => {
            const versions = available.find((p) => p.name === name)?.versions ?? [];
            return (
              <div key={name} className="space-y-2">
                <Label className="font-mono">{name}</Label>
                <Select
                  value={String(prompts[name])}
                  onValueChange={(value) =>
                    setPrompts((curr) => ({ ...curr, [name]: Number(value) }))
                  }
                  disabled={!mutable || versions.length === 0}
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {versions.map((v) => (
                      <SelectItem key={v} value={String(v)}>
                        {v}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            );
          })}
          <div className="space-y-2">
            <Label htmlFor="models-json">models</Label>
            <Textarea
              id="models-json"
              className="min-h-40 font-mono text-xs"
              value={modelsText}
              onChange={(e) => setModelsText(e.target.value)}
              disabled={!mutable}
            />
          </div>
          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              disabled={busy || !mutable}
              onClick={() =>
                void run(async () => {
                  await api.patchPresenceSettings(presenceId, selected.id, parsedDocument());
                })
              }
            >
              Save draft
            </Button>
            <Button
              type="button"
              disabled={busy}
              onClick={() =>
                void run(async () => {
                  await api.deployPresenceSettings(presenceId, selected.id);
                })
              }
            >
              Deploy
            </Button>
            <Button
              type="button"
              variant="outline"
              disabled={busy || !mutable}
              onClick={() =>
                void run(async () => {
                  await api.deletePresenceSettings(presenceId, selected.id);
                  setSelectedId("");
                })
              }
            >
              Delete draft
            </Button>
          </div>
        </div>
      ) : null}
      {message ? <p className="text-destructive text-sm">{message}</p> : null}
    </div>
  );
}
