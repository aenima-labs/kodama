"use client";

import Link from "next/link";
import { useEffect, useState } from "react";

import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { api, type SessionListItem } from "@/lib/api";
import { usePresence } from "@/components/custom/presence/frame";
import { formatDuration, formatTokens, formatWhen } from "@/components/custom/presence/format";

export default function Page() {
  const { presenceId } = usePresence();
  const [rows, setRows] = useState<SessionListItem[] | null>(null);
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    api
      .listSessions(presenceId)
      .then(setRows)
      .catch((err: unknown) => setError(err instanceof Error ? err : new Error(String(err))));
  }, [presenceId]);

  if (error) {
    throw error;
  }

  return (
    <div className="space-y-4">
      <h2 className="text-base font-medium">Sessions</h2>
      {rows === null ? (
        <p className="text-muted-foreground text-sm">Loading sessions…</p>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>When</TableHead>
              <TableHead>Role</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Time</TableHead>
              <TableHead>Turns</TableHead>
              <TableHead>Tokens</TableHead>
              <TableHead>Client</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.length === 0 ? (
              <TableRow>
                <TableCell colSpan={7} className="text-muted-foreground">
                  No real sessions yet.
                </TableCell>
              </TableRow>
            ) : (
              rows.map((row) => (
                <TableRow key={row.session_id}>
                  <TableCell>
                    <Link href={`/traces/${row.session_id}`} className="hover:underline">
                      {formatWhen(row.created_at)}
                    </Link>
                  </TableCell>
                  <TableCell>{row.role || "—"}</TableCell>
                  <TableCell>{row.status}</TableCell>
                  <TableCell>{formatDuration(row.active_seconds)}</TableCell>
                  <TableCell>{row.user_turns || row.turn_count}</TableCell>
                  <TableCell>{formatTokens(row.input_tokens + row.output_tokens)}</TableCell>
                  <TableCell className="font-mono text-xs">{row.client_version || "—"}</TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      )}
    </div>
  );
}
