"use client";

import { useEffect, useMemo, useState } from "react";
import { useRouter } from "next/navigation";

import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { api, type Presence, type SessionSummary } from "@/lib/api";

const KIND_ALL = "all";
const PRESENCE_ALL = "all";

function formatWhen(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) {
    throw new Error(`invalid timestamp ${iso}`);
  }
  return d.toLocaleString();
}

export function TracesList() {
  const router = useRouter();
  const [sessions, setSessions] = useState<SessionSummary[] | null>(null);
  const [presences, setPresences] = useState<Presence[]>([]);
  const [filter, setFilter] = useState("");
  const [kind, setKind] = useState(KIND_ALL);
  const [presenceId, setPresenceId] = useState(PRESENCE_ALL);
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    let cancelled = false;
    api
      .listPresences("all")
      .then((list) => {
        if (!cancelled) {
          setPresences(list);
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
  }, []);

  useEffect(() => {
    let cancelled = false;
    api
      .listSessions({
        presence_id: presenceId === PRESENCE_ALL ? undefined : presenceId,
        kind: kind === KIND_ALL ? undefined : kind,
      })
      .then((list) => {
        if (!cancelled) {
          setSessions(list);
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
  }, [kind, presenceId]);

  if (error) {
    throw error;
  }

  const rows = useMemo(() => {
    if (sessions === null) {
      return [];
    }
    const q = filter.trim().toLowerCase();
    if (q === "") {
      return sessions;
    }
    return sessions.filter((s) =>
      [s.session_id, s.presence_slug, s.kind, s.status, s.role].join(" ").toLowerCase().includes(q),
    );
  }, [filter, sessions]);

  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-lg font-semibold">Traces</h1>
        <p className="text-muted-foreground text-sm">Recent sessions, newest first.</p>
      </div>
      <div className="flex flex-wrap items-end gap-3">
        <Input
          className="max-w-sm"
          placeholder="Filter by id, presence, kind, status"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
        />
        <Select value={presenceId} onValueChange={setPresenceId}>
          <SelectTrigger className="w-52">
            <SelectValue placeholder="Presence" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={PRESENCE_ALL}>All presences</SelectItem>
            {presences.map((p) => (
              <SelectItem key={p.id} value={p.id}>
                {p.slug}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select value={kind} onValueChange={setKind}>
          <SelectTrigger className="w-36">
            <SelectValue placeholder="Kind" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={KIND_ALL}>All kinds</SelectItem>
            <SelectItem value="real">real</SelectItem>
            <SelectItem value="eval">eval</SelectItem>
          </SelectContent>
        </Select>
      </div>
      {sessions === null ? (
        <p className="text-muted-foreground text-sm">Loading sessions…</p>
      ) : rows.length === 0 ? (
        <p className="text-muted-foreground text-sm">No sessions match.</p>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Session</TableHead>
              <TableHead>Presence</TableHead>
              <TableHead>Kind</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Turns</TableHead>
              <TableHead>Created</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((s) => (
              <TableRow
                key={s.session_id}
                className="cursor-pointer"
                onClick={() => router.push(`/traces/${s.session_id}`)}
              >
                <TableCell className="font-mono text-xs">{s.session_id}</TableCell>
                <TableCell className="font-mono text-xs">{s.presence_slug}</TableCell>
                <TableCell>
                  <Badge variant="outline">{s.kind}</Badge>
                </TableCell>
                <TableCell>
                  <Badge variant="outline">{s.status}</Badge>
                </TableCell>
                <TableCell>{s.turn_count}</TableCell>
                <TableCell className="text-muted-foreground text-sm">
                  {formatWhen(s.created_at)}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </div>
  );
}
