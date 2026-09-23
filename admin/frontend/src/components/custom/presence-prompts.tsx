"use client";

import { useEffect, useMemo, useState } from "react";

import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { api, type PresencePromptPin, type PromptListing } from "@/lib/api";

const NAMES = ["friend", "interviewer", "schema_default"] as const;

function latestOf(row: PromptListing | undefined): number | undefined {
  return row?.versions.at(-1);
}

function pinOf(pins: PresencePromptPin[], name: string): number | undefined {
  return pins.find((p) => p.name === name)?.version;
}

export function PresencePrompts({ presenceId }: { presenceId: string }) {
  const [available, setAvailable] = useState<PromptListing[] | null>(null);
  const [pins, setPins] = useState<PresencePromptPin[]>([]);
  const [selected, setSelected] = useState<Record<string, string>>({});
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    let cancelled = false;
    api
      .presencePrompts(presenceId)
      .then((doc) => {
        if (cancelled) {
          return;
        }
        const listed = doc.available ?? [];
        const current = doc.pins ?? [];
        setAvailable(listed);
        setPins(current);
        const next: Record<string, string> = {};
        for (const name of NAMES) {
          const row = listed.find((p) => p.name === name);
          const version = pinOf(current, name) ?? latestOf(row);
          if (version !== undefined) {
            next[name] = String(version);
          }
        }
        setSelected(next);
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

  const dirty = useMemo(() => {
    return NAMES.some((name) => {
      const want = Number(selected[name]);
      const have = pinOf(pins, name);
      return Number.isFinite(want) && want !== have;
    });
  }, [pins, selected]);

  if (error) {
    throw error;
  }
  if (available === null) {
    return <p className="text-muted-foreground text-sm">Loading prompts…</p>;
  }

  async function deploy() {
    const pinsToSend: Record<string, number> = {};
    for (const name of NAMES) {
      const version = Number(selected[name]);
      if (!Number.isFinite(version) || version < 1) {
        continue;
      }
      pinsToSend[name] = version;
    }
    setSaving(true);
    try {
      const doc = await api.deployPresencePrompts(presenceId, pinsToSend);
      setPins(doc.pins ?? []);
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className="max-w-md space-y-4">
      <p className="text-muted-foreground text-sm">
        Pin a catalog version onto this presence. The next session reads the
        markdown files written on deploy.
      </p>
      {NAMES.map((name) => {
        const row = available.find((p) => p.name === name);
        const versions = row?.versions ?? [];
        const pin = pinOf(pins, name);
        return (
          <div key={name} className="space-y-2">
            <Label className="font-mono">
              {name}
              {pin !== undefined ? (
                <span className="text-muted-foreground font-sans font-normal">
                  {" "}
                  (pinned {pin})
                </span>
              ) : null}
            </Label>
            <Select
              value={selected[name] ?? ""}
              onValueChange={(value) =>
                setSelected((curr) => ({ ...curr, [name]: value }))
              }
              disabled={versions.length === 0}
            >
              <SelectTrigger>
                <SelectValue placeholder="No versions" />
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
      <Button onClick={() => void deploy()} disabled={saving || !dirty}>
        Deploy
      </Button>
    </div>
  );
}
