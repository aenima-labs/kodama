"use client";

import { useEffect, useState } from "react";

import { Badge } from "@/components/ui/badge";
import { api, type OnboardingStatus } from "@/lib/api";
import { usePresence } from "@/components/custom/presence/frame";
import { formatWhen } from "@/components/custom/presence/format";

export default function Page() {
  const { presenceId, summary } = usePresence();
  const [status, setStatus] = useState<OnboardingStatus | null>(summary?.onboarding ?? null);
  const [facts, setFacts] = useState<{ key: string; value: string; source: string; recorded_at: string }[]>([]);
  const [visits, setVisits] = useState<{ section: string; node_id: string; entered_at: string; exited_at?: string; outcome: string }[]>([]);
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    Promise.all([api.onboarding(presenceId), api.onboardingFacts(presenceId), api.onboardingVisits(presenceId)])
      .then(([next, factDoc, visitDoc]) => {
        setStatus(next);
        setFacts(factDoc.facts ?? []);
        setVisits(visitDoc.visits ?? []);
      })
      .catch((err: unknown) => setError(err instanceof Error ? err : new Error(String(err))));
  }, [presenceId]);

  if (error) {
    throw error;
  }

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-base font-medium">Onboarding</h2>
        <p className="text-muted-foreground text-sm">
          Graph {status?.graph_version ?? "—"} · {status?.complete ? "complete" : status?.section || "not started"} ·{" "}
          {status?.node_id || "—"}
        </p>
      </div>
      <ul className="space-y-1 text-sm">
        {(status?.tasks ?? []).map((task) => (
          <li key={task.id} className="flex items-center gap-2">
            <Badge variant="outline">{task.state}</Badge>
            <span>{task.section}</span>
            <span className="font-mono text-xs">{task.id}</span>
            {task.total ? (
              <span className="text-muted-foreground">
                {task.answered ?? 0}/{task.total}
              </span>
            ) : null}
          </li>
        ))}
      </ul>
      <div>
        <h3 className="text-sm font-medium">Time per section</h3>
        <ul className="text-sm">
          {(summary?.sections ?? []).map((section) => (
            <li key={section.section}>
              {section.section}: {section.seconds}s · done {section.completed} · skipped {section.skipped} · abandoned{" "}
              {section.abandoned}
            </li>
          ))}
        </ul>
      </div>
      <div>
        <h3 className="text-sm font-medium">Facts</h3>
        <ul className="text-sm">
          {facts.map((fact) => (
            <li key={fact.key}>
              <span className="font-mono text-xs">{fact.key}</span> {fact.value}{" "}
              <span className="text-muted-foreground">
                {fact.source} {formatWhen(fact.recorded_at)}
              </span>
            </li>
          ))}
        </ul>
      </div>
      <div>
        <h3 className="text-sm font-medium">Visits</h3>
        <ul className="text-sm">
          {visits.map((visit, i) => (
            <li key={`${visit.node_id}-${i}`}>
              {visit.section}/{visit.node_id} {visit.outcome || "open"} {formatWhen(visit.entered_at)}
            </li>
          ))}
        </ul>
      </div>
    </div>
  );
}
