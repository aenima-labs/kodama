"use client";

import { useEffect, useState } from "react";
import Link from "next/link";

import { ChevronRight } from "lucide-react";

import { CaseReadout } from "@/components/custom/case-readout";
import { TraceDesk } from "@/components/custom/trace-desk";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { api, type EvalRun, type EvalRunCase } from "@/lib/api";
import { formatRepetition, repetitionsByCase } from "@/lib/eval-repetitions";
import { runErrorHeadline, runErrorTrace } from "@/lib/eval-run-error";
import { isRunDone } from "@/lib/slug";
import { cn } from "@/lib/utils";

type RuleGroup = {
  ruleId: string;
  cases: { item: EvalRunCase; name: string }[];
};

function groupByRule(cases: EvalRunCase[]): RuleGroup[] {
  const groups = new Map<string, RuleGroup>();
  for (const item of cases) {
    const slash = item.case_id.indexOf("/");
    const ruleId = slash === -1 ? item.case_id : item.case_id.slice(0, slash);
    const name = slash === -1 ? item.case_id : item.case_id.slice(slash + 1);
    const group = groups.get(ruleId);
    if (group) {
      group.cases.push({ item, name });
    } else {
      groups.set(ruleId, { ruleId, cases: [{ item, name }] });
    }
  }
  return [...groups.values()];
}

export function EvalRunView({ runId }: { runId: string }) {
  const [run, setRun] = useState<EvalRun | null>(null);
  const [cases, setCases] = useState<EvalRunCase[]>([]);
  const [openCaseId, setOpenCaseId] = useState<string | null>(null);
  const [collapsedRules, setCollapsedRules] = useState<Set<string>>(() => new Set());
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

  const openCase = cases.find((c) => c.case_id === openCaseId) ?? null;
  const groups = groupByRule(cases);

  function toggleRule(ruleId: string) {
    setCollapsedRules((current) => {
      const next = new Set(current);
      if (next.has(ruleId)) {
        next.delete(ruleId);
      } else {
        next.add(ruleId);
      }
      return next;
    });
  }

  const errorHeadline = runErrorHeadline(run.error);
  const errorTrace = runErrorTrace(run.error, run.error_stack ?? "");
  const repetitions = repetitionsByCase(run.artifact);

  return (
    <div className="space-y-4">
      <div>
        <Button asChild variant="ghost" size="sm">
          <Link href={`/presences/${run.presence_id}/evals`}>Back</Link>
        </Button>
        <h1 className="font-mono text-lg">{run.id}</h1>
        <p className="text-muted-foreground text-sm">
          {run.pack_id} {run.pack_version}
        </p>
        {run.pack_digest ? (
          <p className="text-muted-foreground font-mono text-xs">
            pack {run.pack_digest.slice(0, 16)} · runner {run.runner_version || "unknown"}
          </p>
        ) : null}
        {run.provider_api_version ? (
          <p className="text-muted-foreground font-mono text-xs">
            {run.provider_api_version}
            {run.artifact_digest ? ` · artifact ${run.artifact_digest.slice(0, 16)}` : ""}
          </p>
        ) : null}
        {run.case_ids.length > 0 ? (
          <p className="font-mono text-xs">{run.case_ids.join(", ")}</p>
        ) : null}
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
        {errorHeadline ? <p className="text-destructive text-sm">{errorHeadline}</p> : null}
        {errorTrace ? (
          <details>
            <summary className="text-muted-foreground cursor-pointer text-sm">more info</summary>
            <pre className="mt-2 overflow-x-auto font-mono text-xs whitespace-pre-wrap">{errorTrace}</pre>
          </details>
        ) : null}
      </div>
      <div className="rounded-md border">
        {groups.map((group) => {
          const collapsed = collapsedRules.has(group.ruleId);
          const nFail = group.cases.filter((row) => !row.item.passed).length;
          const nPass = group.cases.length - nFail;
          return (
            <div key={group.ruleId} className="border-b last:border-b-0">
              <button
                type="button"
                className="hover:bg-muted/50 flex w-full items-center gap-2 px-2 py-1.5 text-left"
                aria-expanded={!collapsed}
                onClick={() => toggleRule(group.ruleId)}
              >
                <ChevronRight className={cn("size-3 shrink-0", collapsed ? "" : "rotate-90")} />
                <span className="font-mono text-xs">{group.ruleId}</span>
                <span className="text-muted-foreground font-mono text-xs">
                  {nPass} pass{nFail > 0 ? ` · ${nFail} fail` : ""}
                </span>
              </button>
              {collapsed
                ? null
                : group.cases.map(({ item, name }) => (
                    <button
                      key={item.case_id}
                      type="button"
                      className={cn(
                        "hover:bg-muted/50 grid w-full grid-cols-[minmax(12rem,1fr)_5rem_minmax(0,1.5fr)] items-center gap-x-3 py-1.5 pr-2 pl-9 text-left",
                        openCaseId === item.case_id ? "bg-muted" : "",
                      )}
                      onClick={() => setOpenCaseId(item.case_id)}
                    >
                      <span className="truncate font-mono text-xs">
                        {name}
                        {repetitions?.[item.case_id]
                          ? ` · ${formatRepetition(repetitions[item.case_id])}`
                          : ""}
                      </span>
                      <Badge variant={item.passed ? "success" : "destructive"} className="justify-self-start">
                        {item.passed ? "pass" : "fail"}
                      </Badge>
                      <span className="text-muted-foreground min-w-0 truncate font-mono text-xs">
                        {item.error !== "" ? item.error : item.failed_checks.join(", ")}
                      </span>
                    </button>
                  ))}
            </div>
          );
        })}
      </div>
      {openCase ? (
        <div className="space-y-3">
          <CaseReadout
            key={`${openCase.case_id}:${openCase.session_id ?? "artifact"}`}
            runId={run.id}
            packId={run.pack_id}
            caseId={openCase.case_id}
            sessionId={openCase.session_id ?? ""}
          />
          {openCase.session_id ? <DebugTrace sessionId={openCase.session_id} /> : null}
        </div>
      ) : null}
    </div>
  );
}

function DebugTrace({ sessionId }: { sessionId: string }) {
  const [openId, setOpenId] = useState<string | null>(null);
  const open = openId === sessionId;
  return (
    <div className="space-y-3">
      <button
        type="button"
        className="text-muted-foreground hover:bg-muted/50 flex items-center gap-2 rounded-md px-1 py-1 text-sm"
        aria-expanded={open}
        onClick={() => setOpenId(open ? null : sessionId)}
      >
        <ChevronRight className={cn("size-3 shrink-0", open ? "rotate-90" : "")} />
        Debug trace
      </button>
      {open ? <TraceDesk key={sessionId} sessionId={sessionId} /> : null}
    </div>
  );
}
