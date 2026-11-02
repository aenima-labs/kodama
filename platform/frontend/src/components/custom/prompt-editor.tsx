"use client";

import { useEffect, useState } from "react";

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
import { api, type PromptListing, type PromptVersion } from "@/lib/api";

export function PromptEditor({ name }: { name: string }) {
  const [listing, setListing] = useState<PromptListing | null>(null);
  const [selected, setSelected] = useState<string>("");
  const [current, setCurrent] = useState<PromptVersion | null>(null);
  const [body, setBody] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    let cancelled = false;
    api
      .listPrompts()
      .then((doc) => {
        if (cancelled) {
          return;
        }
        const row = (doc.prompts ?? []).find((p) => p.name === name);
        if (!row) {
          throw new Error(`unknown prompt ${name}`);
        }
        setListing(row);
        const latest = row.versions.at(-1);
        if (latest !== undefined) {
          setSelected(String(latest));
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
  }, [name]);

  useEffect(() => {
    if (selected === "") {
      return;
    }
    const version = Number(selected);
    let cancelled = false;
    api
      .getPrompt(name, version)
      .then((p) => {
        if (cancelled) {
          return;
        }
        setCurrent(p);
        setBody(p.body);
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err : new Error(String(err)));
        }
      });
    return () => {
      cancelled = true;
    };
  }, [name, selected]);

  if (error) {
    throw error;
  }
  if (listing === null || current === null) {
    return <p className="text-muted-foreground text-sm">Loading {name}…</p>;
  }

  async function save() {
    setSaving(true);
    try {
      const saved = await api.savePrompt(name, body);
      const doc = await api.listPrompts();
      const row = (doc.prompts ?? []).find((p) => p.name === name);
      if (row) {
        setListing(row);
      }
      setCurrent(saved);
      setSelected(String(saved.version));
      setBody(saved.body);
    } finally {
      setSaving(false);
    }
  }

  return (
    <div className="space-y-4">
      <div>
        <h1 className="font-mono text-lg font-semibold">{name}</h1>
        <p className="text-muted-foreground text-sm">
          Saving creates a new version only when the body changed.
        </p>
      </div>
      <div className="max-w-xs space-y-2">
        <Label>Version</Label>
        <Select value={selected} onValueChange={setSelected}>
          <SelectTrigger>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {listing.versions.map((v) => (
              <SelectItem key={v} value={String(v)}>
                {v}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className="space-y-2">
        <Label htmlFor="prompt-body">Body</Label>
        <Textarea
          id="prompt-body"
          className="min-h-96 font-mono text-sm"
          value={body}
          onChange={(e) => setBody(e.target.value)}
        />
      </div>
      <Button onClick={() => void save()} disabled={saving || body === current.body}>
        Save
      </Button>
    </div>
  );
}
