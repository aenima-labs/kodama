"use client";

import { useEffect, useState } from "react";
import Link from "next/link";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { api, type EvalRun, type EvalRunCase } from "@/lib/api";
import { isRunDone } from "@/lib/slug";

export function EvalRunView({
  presenceId,
  runId,
}: {
  presenceId: string;
  runId: string;
}) {
  const [run, setRun] = useState<EvalRun | null>(null);
  const [cases, setCases] = useState<EvalRunCase[]>([]);
  const [openCase, setOpenCase] = useState<EvalRunCase | null>(null);
  const [error, setError] = useState<Error | null>(null);
  const [canceling, setCanceling] = useState(false);

  useEffect(() => {
    let cancelled = false;
    async function load() {
      try {
        const page = await api.run(runId);
        if (cancelled) {
          return;
        }
        setRun(page.run);
        setCases(page.cases);
        if (isRunDone(page.run.status)) {
          clearInterval(timer);
        }
      } catch (err: unknown) {
        if (!cancelled) {
          setError(err instanceof Error ? err : new Error(String(err)));
        }
      }
    }
    load();
    const timer = setInterval(load, 3000);
    return () => {
      cancelled = true;
      clearInterval(timer);
    };
  }, [runId]);

  if (error) {
    throw error;
  }

  async function open(caseId: string) {
    const c = await api.runCase(runId, caseId);
    setOpenCase(c);
  }

  async function cancel() {
    setCanceling(true);
    try {
      const updated = await api.cancelRun(runId);
      setRun(updated);
    } catch (err: unknown) {
      setCanceling(false);
      throw err instanceof Error ? err : new Error(String(err));
    }
  }

  if (run === null) {
    return <p className="text-muted-foreground text-sm">Loading run…</p>;
  }

  return (
    <div className="space-y-4">
      <div>
        <Button asChild variant="ghost" size="sm">
          <Link href={`/presences/${presenceId}`}>Back</Link>
        </Button>
        <h1 className="font-mono text-lg">{run.id}</h1>
        <p className="text-muted-foreground text-sm">
          {run.pack_id} {run.pack_version}
        </p>
        <div className="flex items-center gap-2">
          <Badge variant="outline">{run.status}</Badge>
          <span className="font-mono text-xs">
            {cases.length}/{run.n_cases || cases.length}
          </span>
          {cases.length > 0 ? (
            <span className="text-muted-foreground font-mono text-xs">
              {run.n_pass} pass
              {cases.length - run.n_pass > 0 ? ` · ${cases.length - run.n_pass} fail` : ""}
            </span>
          ) : null}
          {!isRunDone(run.status) ? (
            <Button size="sm" variant="outline" onClick={cancel} disabled={canceling}>
              Cancel
            </Button>
          ) : null}
        </div>
        {run.error ? <p className="text-destructive text-sm">{run.error}</p> : null}
      </div>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Case</TableHead>
            <TableHead>Result</TableHead>
            <TableHead>Trace</TableHead>
            <TableHead>Failed checks</TableHead>
            <TableHead>s</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {cases.map((c) => (
            <TableRow key={c.case_id} className="cursor-pointer" onClick={() => open(c.case_id)}>
              <TableCell className="font-mono text-xs">{c.case_id}</TableCell>
              <TableCell>
                <Badge variant={c.passed ? "secondary" : "destructive"}>
                  {c.passed ? "pass" : "fail"}
                </Badge>
              </TableCell>
              <TableCell>
                {c.session_id ? (
                  <Link
                    href={`/traces/${c.session_id}`}
                    className="font-mono text-xs underline"
                    onClick={(event) => event.stopPropagation()}
                  >
                    Trace
                  </Link>
                ) : null}
              </TableCell>
              <TableCell className="font-mono text-xs">{c.failed_checks.join(", ")}</TableCell>
              <TableCell className="font-mono text-xs">{c.elapsed_sec.toFixed(1)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {openCase ? (
        <pre className="bg-muted max-h-[32rem] overflow-auto rounded-lg p-4 text-xs">
          {JSON.stringify(
            { transcript: openCase.transcript, grades: openCase.grades, error: openCase.error },
            null,
            2,
          )}
        </pre>
      ) : null}
    </div>
  );
}
