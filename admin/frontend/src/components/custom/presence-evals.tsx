"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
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
import { api, type EvalRun, type PresenceSettings } from "@/lib/api";
import { isRunComparable } from "@/lib/slug";

export function PresenceEvals({
  presenceId,
  runs,
  onStarted,
}: {
  presenceId: string;
  runs: EvalRun[];
  onStarted: (run: EvalRun) => void;
}) {
  const router = useRouter();
  const [packs, setPacks] = useState<string[]>([]);
  const [runner, setRunner] = useState("");
  const [packId, setPackId] = useState("");
  const [settingsId, setSettingsId] = useState("");
  const [settingsRows, setSettingsRows] = useState<PresenceSettings[]>([]);
  const [notes, setNotes] = useState("");
  const [selected, setSelected] = useState<string[]>([]);

  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    api
      .packs()
      .then((res) => {
        setPacks(res.packs);
        setRunner(res.runner);
        setPackId((current) => current || res.packs[0] || "");
      })
      .catch((err: unknown) => setError(err instanceof Error ? err : new Error(String(err))));
  }, []);

  useEffect(() => {
    api
      .listPresenceSettings(presenceId)
      .then((listed) => {
        setSettingsRows(listed);
        const active = listed.find((r) => r.active);
        setSettingsId((current) => current || active?.id || listed[0]?.id || "");
      })
      .catch((err: unknown) => setError(err instanceof Error ? err : new Error(String(err))));
  }, [presenceId]);

  if (error) {
    throw error;
  }

  async function start() {
    const run = await api.startRun(presenceId, {
      pack_id: packId,
      case_ids: [],
      notes,
      settings_id: settingsId || undefined,
    });
    onStarted(run);
    router.push(`/presences/${presenceId}/runs/${run.id}`);
  }

  function toggle(id: string) {
    setSelected((curr) => (curr.includes(id) ? curr.filter((x) => x !== id) : [...curr, id]));
  }

  const compareHref =
    selected.length === 2
      ? `/presences/${presenceId}/compare?a=${encodeURIComponent(selected[0])}&b=${encodeURIComponent(selected[1])}`
      : null;

  return (
    <div className="space-y-4">
      <p className="text-muted-foreground text-sm">Runner: {runner || "…"}</p>
      <div className="flex max-w-md flex-col gap-3">
        <div className="space-y-2">
          <Label>Pack</Label>
          <Select value={packId} onValueChange={setPackId} disabled={packs.length === 0}>
            <SelectTrigger>
              <SelectValue placeholder="Select pack" />
            </SelectTrigger>
            <SelectContent>
              {packs.map((p) => (
                <SelectItem key={p} value={p}>
                  {p}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="space-y-2">
          <Label>Settings</Label>
          <Select value={settingsId} onValueChange={setSettingsId} disabled={settingsRows.length === 0}>
            <SelectTrigger>
              <SelectValue placeholder="Select settings" />
            </SelectTrigger>
            <SelectContent>
              {settingsRows.map((row) => (
                <SelectItem key={row.id} value={row.id}>
                  {row.id.slice(0, 8)}
                  {row.active ? " (active)" : row.frozen_at ? " (frozen)" : " (draft)"}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="space-y-2">
          <Label htmlFor="run-notes">Notes</Label>
          <Input id="run-notes" value={notes} onChange={(e) => setNotes(e.target.value)} />
        </div>
        <Button type="button" onClick={start} disabled={packId === ""}>
          Start run
        </Button>
      </div>
      {compareHref ? (
        <Button asChild variant="outline">
          <Link href={compareHref}>Compare selected</Link>
        </Button>
      ) : (
        <p className="text-muted-foreground text-sm">Select two runs to compare.</p>
      )}
      {runs.length === 0 ? (
        <p className="text-muted-foreground text-sm">No eval runs yet.</p>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead />
              <TableHead>Run</TableHead>
              <TableHead>Pack</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Pass</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {runs.map((run) => (
              <TableRow key={run.id}>
                <TableCell>
                  <input
                    type="checkbox"
                    checked={selected.includes(run.id)}
                    onChange={() => toggle(run.id)}
                    disabled={!isRunComparable(run.status) || (selected.length === 2 && !selected.includes(run.id))}
                  />
                </TableCell>
                <TableCell className="font-mono text-xs">
                  <Link href={`/presences/${presenceId}/runs/${run.id}`} className="hover:underline">
                    {run.id.slice(0, 8)}
                  </Link>
                </TableCell>
                <TableCell className="font-mono text-xs">
                  {run.pack_id}
                  {run.pack_version ? ` ${run.pack_version}` : ""}
                </TableCell>
                <TableCell>
                  <Badge variant="outline">{run.status}</Badge>
                </TableCell>
                <TableCell className="text-right font-mono text-xs">
                  {run.n_pass}/{run.n_cases}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </div>
  );
}
