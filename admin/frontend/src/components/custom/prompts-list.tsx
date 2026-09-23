"use client";

import { useEffect, useState } from "react";
import Link from "next/link";

import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { api, type PromptListing } from "@/lib/api";

export function PromptsList() {
  const [prompts, setPrompts] = useState<PromptListing[] | null>(null);
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    api
      .listPrompts()
      .then((doc) => setPrompts(doc.prompts ?? []))
      .catch((err: unknown) => setError(err instanceof Error ? err : new Error(String(err))));
  }, []);

  if (error) {
    throw error;
  }
  if (prompts === null) {
    return <p className="text-muted-foreground text-sm">Loading prompts…</p>;
  }

  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-lg font-semibold">Prompts</h1>
        <p className="text-muted-foreground text-sm">
          Version templates here, then deploy a version onto a presence.
        </p>
      </div>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Name</TableHead>
            <TableHead>Latest</TableHead>
            <TableHead>Versions</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {prompts.map((row) => {
            const latest = row.versions.at(-1);
            return (
              <TableRow key={row.name}>
                <TableCell>
                  <Link className="font-mono underline" href={`/prompts/${row.name}`}>
                    {row.name}
                  </Link>
                </TableCell>
                <TableCell className="font-mono">{latest ?? "—"}</TableCell>
                <TableCell className="font-mono text-muted-foreground">
                  {row.versions.join(", ")}
                </TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </div>
  );
}
