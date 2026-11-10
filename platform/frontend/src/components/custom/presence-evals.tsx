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
import { api, type EvalRun, type PackIndex, type Presence, type PresenceSettings } from "@/lib/api";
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
  const [index, setIndex] = useState<PackIndex | null>(null);
  const [indexError, setIndexError] = useState("");
  const [ruleIds, setRuleIds] = useState<string[]>([]);
  const [caseIds, setCaseIds] = useState<string[]>([]);
  const [runs, setRuns] = useState<EvalRun[]>([]);
  const [selected, setSelected] = useState<string[]>([]);
  const [sensitiveApproved, setSensitiveApproved] = useState(false);
  const [error, setError] = useState<Error | null>(null);
  const [trackedPackId, setTrackedPackId] = useState(packId);
  if (trackedPackId !== packId) {
    setTrackedPackId(packId);
    setIndex(null);
    setIndexError("");
    setRuleIds([]);
    setCaseIds([]);
  }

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

  useEffect(() => {
    if (packId === "") {
      return;
    }
    let cancelled = false;
    api
      .packIndex(packId)
      .then((doc) => {
        if (!cancelled) {
          setIndex(doc);
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setIndexError(err instanceof Error ? err.message : String(err));
        }
      });
    return () => {
      cancelled = true;
    };
  }, [packId]);

  if (error) {
    throw error;
  }

  const deployed = settingsRows.some((row) => row.active);
  const settingsReady = loadedPresenceId === presenceId;
  const canStart =
    settingsReady &&
    deployed &&
    packId !== "" &&
    index !== null &&
    settingsId !== "" &&
    sensitiveApproved;

  async function start() {
    if (!canStart) {
      return;
    }
    const run = await api.startRun({
      presence_id: presenceId,
      pack_id: packId,
      pack_version: index?.version,
      pack_digest: index?.digest,
      case_ids: filterCaseIds(index, ruleIds, caseIds),
      notes,
      settings_id: settingsId,
      allow_sensitive_data: sensitiveApproved,
    });
    router.push(`/presences/${presenceId}/evals/runs/${run.id}`);
  }

  function toggleRule(ruleId: string) {
    setRuleIds((current) => {
      if (current.includes(ruleId)) {
        setCaseIds((picked) => picked.filter((id) => !id.startsWith(`${ruleId}/`)));
        return current.filter((id) => id !== ruleId);
      }
      return [...current, ruleId];
    });
  }

  function toggleCase(ruleId: string, caseId: string) {
    setRuleIds((current) => (current.includes(ruleId) ? current : [...current, ruleId]));
    setCaseIds((current) =>
      current.includes(caseId) ? current.filter((id) => id !== caseId) : [...current, caseId],
    );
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
      <label className="flex items-start gap-2 text-sm">
        <input
          type="checkbox"
          checked={sensitiveApproved}
          onChange={(event) => setSensitiveApproved(event.target.checked)}
        />
        <span>
          I approve sending this presence&apos;s test data to the configured subject,
          simulator, and judge providers under the displayed retention policy.
        </span>
      </label>
      <PackFilter
        index={index}
        indexError={indexError}
        packId={packId}
        ruleIds={ruleIds}
        caseIds={caseIds}
        onToggleRule={toggleRule}
        onToggleCase={toggleCase}
      />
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
              <TableHead>Cases</TableHead>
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
                <TableCell className="max-w-48 truncate font-mono text-xs" title={run.case_ids.join(", ")}>
                  {run.case_ids.length === 0 ? "all" : run.case_ids.join(", ")}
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

function filterCaseIds(index: PackIndex | null, ruleIds: string[], caseIds: string[]): string[] {
  if (index === null || ruleIds.length === 0) {
    return [];
  }
  const chosen: string[] = [];
  for (const rule of index.rules) {
    if (!ruleIds.includes(rule.id)) {
      continue;
    }
    const picked = rule.cases.filter((item) => caseIds.includes(item.id));
    if (picked.length === 0) {
      chosen.push(...rule.cases.map((item) => item.id));
    } else {
      chosen.push(...picked.map((item) => item.id));
    }
  }
  return chosen;
}

function PackFilter({
  index,
  indexError,
  packId,
  ruleIds,
  caseIds,
  onToggleRule,
  onToggleCase,
}: {
  index: PackIndex | null;
  indexError: string;
  packId: string;
  ruleIds: string[];
  caseIds: string[];
  onToggleRule: (ruleId: string) => void;
  onToggleCase: (ruleId: string, caseId: string) => void;
}) {
  const chosen = filterCaseIds(index, ruleIds, caseIds);
  return (
    <div className="space-y-2">
      <Label>Rules</Label>
      {indexError ? <p className="text-destructive text-sm">{indexError}</p> : null}
      {index === null && indexError === "" && packId !== "" ? (
        <p className="text-muted-foreground text-sm">Loading cases…</p>
      ) : null}
      {index ? (
        <ul className="max-h-64 space-y-2 overflow-y-auto text-sm">
          {index.rules.map((rule) => (
            <li key={rule.id}>
              <label className="flex items-start gap-2">
                <input
                  type="checkbox"
                  checked={ruleIds.includes(rule.id)}
                  onChange={() => onToggleRule(rule.id)}
                />
                <span>
                  <span className="font-mono">{rule.id}</span>
                  {rule.title ? <span className="text-muted-foreground"> {rule.title}</span> : null}
                </span>
              </label>
              {ruleIds.includes(rule.id) ? (
                <ul className="mt-1 space-y-1 border-l pl-5">
                  {rule.cases.map((item) => (
                    <li key={item.id}>
                      <label className="flex items-start gap-2">
                        <input
                          type="checkbox"
                          checked={caseIds.includes(item.id)}
                          onChange={() => onToggleCase(rule.id, item.id)}
                        />
                        <span className="font-mono">{item.id.slice(rule.id.length + 1)}</span>
                      </label>
                    </li>
                  ))}
                </ul>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
      <p className="text-muted-foreground text-xs">
        {chosen.length === 0
          ? "No rule selected. The run includes every case in the pack."
          : `${chosen.length} cases`}
      </p>
    </div>
  );
}
