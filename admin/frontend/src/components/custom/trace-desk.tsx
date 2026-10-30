"use client";

import { useEffect, useState } from "react";

import { TraceView } from "@/components/custom/trace-view";
import { api, type EvalCaseLink, type SessionDocument } from "@/lib/api";
import { readGuardEvents } from "@/lib/guard-events";
import { toObservations } from "@/lib/trace/to-observations";
import type { Forest, SessionTracesDocument } from "@/lib/trace/types";

export function TraceDesk({ sessionId }: { sessionId: string }) {
  const [session, setSession] = useState<SessionDocument | null>(null);
  const [traces, setTraces] = useState<SessionTracesDocument | null>(null);
  const [evalCases, setEvalCases] = useState<EvalCaseLink[] | null>(null);
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    let cancelled = false;
    Promise.all([api.session(sessionId), api.sessionTraces(sessionId), api.evalCases(sessionId)])
      .then(([nextSession, nextTraces, nextCases]) => {
        if (cancelled) {
          return;
        }
        if (typeof nextSession.session_id !== "string") {
          throw new Error("session document is missing session_id");
        }
        setSession(nextSession);
        setTraces(nextTraces);
        setEvalCases(nextCases);
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err : new Error(String(err)));
        }
      });
    return () => {
      cancelled = true;
    };
  }, [sessionId]);

  if (error) {
    throw error;
  }
  if (session === null || traces === null || evalCases === null) {
    return <p className="text-muted-foreground text-sm">Loading session…</p>;
  }

  const forest: Forest = toObservations(session, traces);
  return (
    <TraceView
      sessionId={session.session_id}
      presenceSlug={session.presence_slug}
      evalCases={evalCases}
      guardEvents={readGuardEvents(session.turns)}
      forest={forest}
    />
  );
}
