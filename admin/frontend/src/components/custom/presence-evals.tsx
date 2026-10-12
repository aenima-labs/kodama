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
import { api, type EvalRun, type Presence, type PresenceSettings } from "@/lib/api";
import { isRunComparable } from "@/lib/slug";

export function PresenceJobForm({
  presenceId,
  packs,
  packId,
  onPackId,
}: {
  presenceId: string;
  packs: string[];
  packId: string;
  onPackId: (id: string) => void;
}) {
  const router = useRouter();
  const [settingsId, setSettingsId] = useState("");
  const [settingsRows, setSettingsRows] = useState<PresenceSettings[]>([]);
  const [loadedPresenceId, setLoadedPresenceId] = useState<string | null>(null);
  const [notes, setNotes] = useState("");
  const [runs, setRuns] = useState<EvalRun[]>([]);
  const [selected, setSelected] = useState<string[]>([]);
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    let cancelled = false;
    Promise.all([api.listPresenceSettings(presenceId), api.listRuns(presenceId)])
      .then(([listed, listedRuns]) => {
        if (cancelled) {
          return;
        }
        setSettingsRows(listed);
        const active = listed.find((row) => row.active);
        setSettingsId(active?.id || "");
        setRuns(listedRuns);
        setLoadedPresenceId(presenceId);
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

  if (error) {
    throw error;
  }

  const deployed = settingsRows.some((row) => row.active);
  const settingsReady = loadedPresenceId === presenceId;
  const canStart = settingsReady && deployed && packId !== "" && settingsId !== "";

  async function start() {
    if (!canStart) {
      return;
    }
    const run = await api.startRun({
      presence_id: presenceId,
      pack_id: packId,
      case_ids: [],
      notes,
      settings_id: settingsId,
    });
    router.push(`/presences/${presenceId}/evals/runs/${run.id}`);
  }

  function toggle(id: string) {
    setSelected((curr) => (curr.includes(id) ? curr.filter((x) => x !== id) : [...curr, id]));
  }

  const left = selected[0];
  const right = selected[1];
  const compareHref =
    selected.length === 2 && left && right
      ? `/presences/${presenceId}/evals/compare?a=${encodeURIComponent(left)}&b=${encodeURIComponent(right)}`
      : null;

  return (
    <>
      <div className="flex max-w-md flex-col gap-3">
      <div className="space-y-2">
        <Label>Pack</Label>
        <Select value={packId} onValueChange={onPackId} disabled={packs.length === 0}>
          <SelectTrigger>
            <SelectValue placeholder="Select pack" />
          </SelectTrigger>
          <SelectContent>
            {packs.map((pack) => (
              <SelectItem key={pack} value={pack}>
                {pack}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className="space-y-2">
        <Label>Settings</Label>
        <Select
          value={settingsId || undefined}
          onValueChange={setSettingsId}
          disabled={settingsRows.length === 0}
        >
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
      {settingsReady && !deployed ? (
        <p className="text-muted-foreground text-sm">
          Deploy settings before starting a run.{" "}
          <Link href={`/presences/${presenceId}/settings`} className="hover:underline">
            Settings
          </Link>
        </p>
      ) : null}
      <Button type="button" onClick={start} disabled={!canStart}>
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
                    disabled={
                      !isRunComparable(run.status) ||
                      (selected.length === 2 && !selected.includes(run.id))
                    }
                  />
                </TableCell>
                <TableCell className="font-mono text-xs">
                  <Link
                    href={`/presences/${presenceId}/evals/runs/${run.id}`}
                    className="hover:underline"
                  >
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
    </>
  );
}

export function EvaluationsDesk({ presenceId }: { presenceId: string }) {
  const router = useRouter();
  const [presences, setPresences] = useState<Presence[]>([]);
  const [packs, setPacks] = useState<string[]>([]);
  const [runner, setRunner] = useState("");
  const [packId, setPackId] = useState("");
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    api
      .listPresences()
      .then(setPresences)
      .catch((err: unknown) => setError(err instanceof Error ? err : new Error(String(err))));
  }, []);

  useEffect(() => {
    if (presenceId !== "") {
      router.replace(`/presences/${presenceId}/evals`);
      return;
    }
    const first = presences[0];
    if (first) {
      router.replace(`/presences/${first.id}/evals`);
    }
  }, [presenceId, presences, router]);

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

  if (error) {
    throw error;
  }

  function selectPresence(id: string) {
    router.replace(`/evaluations?presence=${encodeURIComponent(id)}`);
  }

  return (
    <div className="space-y-4">
      <h1 className="text-lg font-semibold">Evaluations</h1>
      <p className="text-muted-foreground text-sm">Runner: {runner || "…"}</p>
      <div className="flex max-w-md flex-col gap-3">
        <div className="space-y-2">
          <Label>Presence</Label>
          <Select
            value={presenceId || undefined}
            onValueChange={selectPresence}
            disabled={presences.length === 0}
          >
            <SelectTrigger>
              <SelectValue placeholder="Select presence" />
            </SelectTrigger>
            <SelectContent>
              {presences.map((presence) => (
                <SelectItem key={presence.id} value={presence.id}>
                  {presence.display_name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </div>
      {presenceId !== "" ? (
        <PresenceJobForm
          key={presenceId}
          presenceId={presenceId}
          packs={packs}
          packId={packId}
          onPackId={setPackId}
        />
      ) : null}
    </div>
  );
}
