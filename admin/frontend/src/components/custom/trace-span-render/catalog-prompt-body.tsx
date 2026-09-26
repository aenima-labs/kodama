"use client";

import { use } from "react";

import { api } from "@/lib/api";

type PromptLoad = { ok: true; body: string } | { ok: false; error: string };

const cache = new Map<string, Promise<PromptLoad>>();

function loadPrompt(name: string, version: number): Promise<PromptLoad> {
  const key = `${name}@${version}`;
  const hit = cache.get(key);
  if (hit) {
    return hit;
  }
  const pending = api.getPrompt(name, version).then(
    (row) => ({ ok: true as const, body: row.body }),
    (err: unknown) => ({
      ok: false as const,
      error: err instanceof Error ? err.message : String(err),
    }),
  );
  cache.set(key, pending);
  return pending;
}

export function CatalogPromptBody({ name, version }: { name: string; version: number }) {
  const result = use(loadPrompt(name, version));
  if (!result.ok) {
    return <p className="text-destructive text-xs">{result.error}</p>;
  }
  return <p className="mb-0 whitespace-pre-wrap">{result.body}</p>;
}
