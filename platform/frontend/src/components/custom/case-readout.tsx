"use client";

import { useEffect, useState } from "react";

import { ChevronRight } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { api, type CaseDefinition, type EvalCaseLink, type SessionDocument } from "@/lib/api";
import {
  placeCaseReadout,
  readJudgeGrades,
  readSessionTurns,
  type CaseReadoutModel,
  type JudgeCopy,
  type PlacedJudge,
} from "@/lib/case-readout";
import { cn } from "@/lib/utils";

export function CaseReadout({
  runId,
  packId,
  caseId,
  sessionId,
}: {
  runId: string;
  packId: string;
  caseId: string;
  sessionId: string;
}) {
  const [model, setModel] = useState<CaseReadoutModel | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    let cancelled = false;
    Promise.all([api.packCase(packId, caseId), api.session(sessionId), api.evalCases(sessionId)])
      .then(([definition, session, links]) => {
        if (cancelled) {
          return;
        }
        setError(null);
        setModel(readoutModel(runId, caseId, definition, session, links));
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : String(err));
        }
      });
    return () => {
      cancelled = true;
    };
  }, [runId, packId, caseId, sessionId, attempt]);

  if (error) {
    return (
      <div className="space-y-2">
        <p className="text-destructive text-sm">{error}</p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            setError(null);
            setModel(null);
            setAttempt((current) => current + 1);
          }}
        >
          Retry
        </Button>
      </div>
    );
  }
  if (model === null) {
    return <p className="text-muted-foreground text-sm">Loading case…</p>;
  }

  const description = model.description.trim();
  return (
    <div className="space-y-4">
      <div className="space-y-1">
        <h2 className="text-base font-medium">{model.heading}</h2>
        {description !== "" ? <p className="text-sm">{description}</p> : null}
      </div>
      <ol className="space-y-4">
        {model.turns.map((turn) => (
          <li key={turn.turnId} className="space-y-2">
            <div className="space-y-1">
              <p className="text-muted-foreground text-xs">User</p>
              <p className="text-sm whitespace-pre-wrap">{turn.user}</p>
            </div>
            <div className="space-y-1">
              <p className="text-muted-foreground flex items-center gap-2 text-xs">
                Kodama
                {turn.failed ? <Badge variant="destructive">fail</Badge> : null}
              </p>
              <p className="text-sm whitespace-pre-wrap">{replyText(turn.reply)}</p>
            </div>
            {turn.judges.length > 0 ? (
              <ul className="space-y-2">
                {turn.judges.map((judge) => (
                  <li key={judge.id}>
                    <JudgeBlock judge={judge} />
                  </li>
                ))}
              </ul>
            ) : null}
          </li>
        ))}
      </ol>
      {model.trailing.length > 0 ? (
        <ul className="space-y-2">
          {model.trailing.map((judge) => (
            <li key={judge.id}>
              {judge.unmatchedLabel !== "" ? (
                <p className="text-muted-foreground mb-1 text-xs">{judge.unmatchedLabel}</p>
              ) : null}
              <JudgeBlock judge={judge} />
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}

function JudgeBlock({ judge }: { judge: PlacedJudge }) {
  const [open, setOpen] = useState(judge.expanded);
  const score = judge.scale !== "" && judge.scale !== "boolean" && judge.value != null;
  return (
    <div className="border-l pl-3">
      <button
        type="button"
        className="hover:bg-muted/50 flex w-full items-center gap-2 rounded-md px-1 py-1 text-left text-sm"
        aria-expanded={open}
        onClick={() => setOpen((current) => !current)}
      >
        <ChevronRight className={cn("size-3 shrink-0", open ? "rotate-90" : "")} />
        {judge.passed ? null : <Badge variant="destructive">fail</Badge>}
        {judge.soft ? <span className="text-muted-foreground">soft</span> : null}
        <span>{judge.label}</span>
      </button>
      {open ? (
        <div className="mt-1 space-y-1 pl-5 text-sm">
          {judge.description !== "" ? <p>{judge.description}</p> : null}
          {judge.prompt.trim() !== "" ? <p className="whitespace-pre-wrap">{judge.prompt}</p> : null}
          <p className="flex items-center gap-2">
            <Badge variant={judge.passed ? "success" : "destructive"}>{judge.passed ? "pass" : "fail"}</Badge>
            {score ? (
              <span className="font-mono text-xs">
                {String(judge.value)} {judge.scale}
              </span>
            ) : null}
          </p>
          {judge.reasoning !== "" ? <p className="whitespace-pre-wrap">{judge.reasoning}</p> : null}
        </div>
      ) : null}
    </div>
  );
}

function readoutModel(
  runId: string,
  caseId: string,
  definition: CaseDefinition,
  session: SessionDocument,
  links: EvalCaseLink[],
): CaseReadoutModel {
  return placeCaseReadout({
    caseId,
    title: caseTitle(definition.title),
    description: caseDescription(definition.description, caseId),
    turns: readSessionTurns(session.turns),
    grades: readJudgeGrades(requireEvalCase(links, runId, caseId).grades),
    graders: judgeCopies(definition.graders),
  });
}

function requireEvalCase(links: EvalCaseLink[], runId: string, caseId: string): EvalCaseLink {
  const hits = links.filter((link) => link.run_id === runId && link.case_id === caseId);
  const link = hits[0];
  if (hits.length !== 1 || !link) {
    throw new Error(`eval case ${caseId} on run ${runId}: found ${hits.length}`);
  }
  return link;
}

function caseTitle(title: unknown): string {
  if (title == null) {
    return "";
  }
  if (typeof title !== "string") {
    throw new Error("case title is not a string");
  }
  return title;
}

function caseDescription(description: unknown, caseId: string): string {
  if (typeof description !== "string") {
    throw new Error(`case ${caseId} description is not a string`);
  }
  return description;
}

function judgeCopies(graders: CaseDefinition["graders"]): JudgeCopy[] {
  return graders.flatMap((grader) => {
    if (!grader.judge) {
      return [];
    }
    if (typeof grader.description !== "string") {
      throw new Error(`grader ${grader.id} description is not a string`);
    }
    if (typeof grader.judge.prompt !== "string") {
      throw new Error(`grader ${grader.id} judge prompt is not a string`);
    }
    return [{ id: grader.id, description: grader.description, prompt: grader.judge.prompt }];
  });
}

function replyText(reply: string): string {
  if (reply.trim() === "") {
    return "no reply";
  }
  return reply;
}
