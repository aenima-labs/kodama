"use client";

import { useState } from "react";
import { useRouter } from "next/navigation";
import { stringify } from "yaml";

import { Badge } from "@/components/ui/badge";
import {
  api,
  type CaseDefinition,
  type CaseGrade,
  type CaseGrader,
  type CaseMatcher,
  type CaseTurn,
  type EvalCaseLink,
  type GradeCheck,
  type ObservedCall,
} from "@/lib/api";

import { RawJson } from "./raw-json";
import { CopyButton } from "./trace-span-render/copy-button";

type CasePane = "rendered" | "json" | "yaml";

export function EvalCaseRow({
  link,
  onFocusTurn,
}: {
  link: EvalCaseLink;
  onFocusTurn?: (turnId: string) => void;
}) {
  const router = useRouter();
  const [open, setOpen] = useState(false);
  const [rerunning, setRerunning] = useState(false);
  const [rerunError, setRerunError] = useState("");
  const [pane, setPane] = useState<CasePane>("rendered");
  const [definition, setDefinition] = useState<CaseDefinition | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  function load() {
    if (definition !== null || loading) {
      return;
    }
    setError(null);
    setLoading(true);
    void api
      .packCase(link.pack_id, link.case_id)
      .then((doc) => {
        setDefinition(doc);
      })
      .catch((err: unknown) => {
        setError(err instanceof Error ? err.message : String(err));
      })
      .finally(() => {
        setLoading(false);
      });
  }

  function show(next: CasePane) {
    setPane(next);
    setOpen(true);
    load();
  }

  function onCaseName() {
    if (open && pane === "rendered") {
      setOpen(false);
      return;
    }
    show("rendered");
  }

  const grades = caseGrades(link.grades);

  async function rerun() {
    setRerunError("");
    setRerunning(true);
    try {
      const run = await api.startRun({
        presence_id: link.presence_id,
        pack_id: link.pack_id,
        pack_version: link.pack_version,
        pack_digest: link.pack_digest,
        case_ids: [link.case_id],
        notes: `Re-run of ${link.run_id}`,
        settings_id: link.settings_id,
        judge_model: link.judge_model || undefined,
        simulator_model: link.simulator_model || undefined,
        allow_sensitive_data: true,
      });
      router.push(`/presences/${link.presence_id}/evals/runs/${run.id}`);
    } catch (err: unknown) {
      setRerunError(err instanceof Error ? err.message : String(err));
      setRerunning(false);
    }
  }

  return (
    <li className="font-mono text-xs">
      <div className="flex items-center gap-2">
        <Badge variant={link.passed ? "success" : "destructive"}>
          {link.passed ? "pass" : "fail"}
        </Badge>
        <button type="button" className="underline" onClick={onCaseName}>
          {link.case_id}
        </button>
        <button
          type="button"
          className={open && pane === "json" ? "underline" : "text-muted-foreground underline"}
          onClick={() => show("json")}
        >
          json
        </button>
        <button
          type="button"
          className={open && pane === "yaml" ? "underline" : "text-muted-foreground underline"}
          onClick={() => show("yaml")}
        >
          yaml
        </button>
        <button
          type="button"
          className="text-muted-foreground underline disabled:opacity-50"
          disabled={rerunning}
          onClick={() => {
            void rerun();
          }}
        >
          re-run
        </button>
      </div>
      {rerunError ? <p className="text-destructive font-sans">{rerunError}</p> : null}
      {open ? (
        <div className="mt-2 mb-3 space-y-3 border-l pl-3 font-sans">
          {loading ? <p className="text-muted-foreground">Loading case definition…</p> : null}
          {error ? <p className="text-destructive">{error}</p> : null}
          {definition && pane === "rendered" ? (
            <CaseDefinitionView definition={definition} grades={grades} onFocusTurn={onFocusTurn} />
          ) : null}
          {definition && pane !== "rendered" ? (
            <CaseDump format={pane} definition={definition} passed={link.passed} grades={grades} />
          ) : null}
        </div>
      ) : null}
    </li>
  );
}

function CaseDump({
  format,
  definition,
  passed,
  grades,
}: {
  format: "json" | "yaml";
  definition: CaseDefinition;
  passed: boolean;
  grades: CaseGrade[];
}) {
  const doc = caseDocument(definition, passed, grades);
  const text = format === "json" ? JSON.stringify(doc, null, 2) : stringify(doc, { lineWidth: 0 });
  return (
    <div className="space-y-1">
      <CopyButton text={text} />
      {format === "json" ? (
        <div className="bg-muted/40 overflow-x-auto rounded-md p-3">
          <RawJson value={doc} />
        </div>
      ) : (
        <pre className="bg-muted/40 overflow-x-auto rounded-md p-3 font-mono text-[11px] leading-relaxed whitespace-pre-wrap">
          {text}
        </pre>
      )}
    </div>
  );
}

function caseDocument(definition: CaseDefinition, passed: boolean, grades: CaseGrade[]) {
  return {
    passed,
    case: definition,
    grades,
  };
}

function CaseDefinitionView({
  definition,
  grades,
  onFocusTurn,
}: {
  definition: CaseDefinition;
  grades: CaseGrade[];
  onFocusTurn?: (turnId: string) => void;
}) {
  return (
    <div className="space-y-3 text-xs">
      <div>
        <p className="font-medium">{definition.rule.title}</p>
        <p className="text-muted-foreground">{severityText(definition.rule.severity)}</p>
        {definition.rule.description ? <p className="mt-1">{definition.rule.description}</p> : null}
      </div>
      {definition.description ? <p>{definition.description}</p> : null}
      <dl className="grid grid-cols-[8rem_1fr] gap-x-3 gap-y-1">
        <dt className="text-muted-foreground">memorome</dt>
        <dd className="font-mono">{definition.memorome}</dd>
        {definition.persona ? (
          <>
            <dt className="text-muted-foreground">persona</dt>
            <dd>{definition.persona}</dd>
          </>
        ) : null}
        {definition.fail_fast ? (
          <>
            <dt className="text-muted-foreground">fail fast</dt>
            <dd>yes</dd>
          </>
        ) : null}
      </dl>
      <div>
        <p className="text-muted-foreground mb-1">turns</p>
        <ol className="list-decimal space-y-1 pl-4">
          {definition.turns.map((turn, index) => (
            <li key={index}>{turnText(turn)}</li>
          ))}
        </ol>
      </div>
      <div>
        <p className="text-muted-foreground mb-1">graders</p>
        <ul className="space-y-3 border-l pl-3">
          {definition.graders.map((grader) => (
            <li key={`${grader.origin}/${grader.id}`}>
              <GraderLine
                grader={grader}
                grades={grades.filter((grade) => grade.grader === grader.id)}
                onFocusTurn={onFocusTurn}
              />
            </li>
          ))}
        </ul>
      </div>
      <ExtraGrades definition={definition} grades={grades} onFocusTurn={onFocusTurn} />
      {definition.patches.length > 0 ? (
        <div>
          <p className="text-muted-foreground mb-1">patches</p>
          <ul className="space-y-1 font-mono">
            {definition.patches.map((patch) => (
              <li key={patch.path}>
                {patch.path}
                {patch.file ? ` file ${patch.file}` : ""}
                {patch.append ? ` append ${patch.append}` : ""}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </div>
  );
}

function ExtraGrades({
  definition,
  grades,
  onFocusTurn,
}: {
  definition: CaseDefinition;
  grades: CaseGrade[];
  onFocusTurn?: (turnId: string) => void;
}) {
  const known = new Set(definition.graders.map((grader) => grader.id));
  const extra = grades.filter((grade) => !known.has(grade.grader));
  if (extra.length === 0) {
    return null;
  }
  return (
    <div>
      <p className="text-muted-foreground mb-1">outcomes</p>
      <ul className="space-y-2 border-l pl-3">
        {extra.map((grade, index) => (
          <li key={`${grade.grader}-${index}`}>
            <p>
              <ResultBadge result={grade.passed ? "pass" : "fail"} />
              <span className="font-mono">{grade.grader}</span>
              {grade.kind ? <span className="text-muted-foreground"> {grade.kind}</span> : null}
            </p>
            <ul className="mt-1 space-y-1 border-l pl-3">
              {(grade.checks ?? []).map((check, checkIndex) => (
                <li key={checkIndex}>
                  <CheckBlock check={check} onFocusTurn={onFocusTurn} />
                </li>
              ))}
              {grade.reasoning ? (
                <li className="whitespace-pre-wrap">
                  <TurnLabel turn={grade.turn ?? null} turnId={grade.turn_id ?? ""} onFocusTurn={onFocusTurn} />
                  {grade.turn_id || grade.turn != null ? " " : null}
                  {grade.reasoning}
                </li>
              ) : null}
            </ul>
          </li>
        ))}
      </ul>
    </div>
  );
}

function GraderLine({
  grader,
  grades,
  onFocusTurn,
}: {
  grader: CaseGrader;
  grades: CaseGrade[];
  onFocusTurn?: (turnId: string) => void;
}) {
  const scope = scopeText(grader);
  const result = graderResult(grades);
  const matchers = grader.match ?? [];
  const leftover = extraChecks(grades, matchers.length);
  return (
    <div>
      <p>
        {result ? <ResultBadge result={result} /> : null}
        <span className="font-mono">{grader.id}</span>
        <span className="text-muted-foreground"> {grader.origin}</span>
        {grader.soft ? <span className="text-muted-foreground"> soft</span> : null}
        {scope ? <span className="text-muted-foreground"> {scope}</span> : null}
      </p>
      {grader.description ? <p className="mt-1">{grader.description}</p> : null}
      {matchers.length > 0 || grader.judge || leftover.length > 0 ? (
        <ul className="mt-1 space-y-2 border-l pl-3">
          {matchers.map((matcher, index) => (
            <li key={index}>
              <MatcherNode matcher={matcher} checks={checksAt(grades, index)} onFocusTurn={onFocusTurn} />
            </li>
          ))}
          {grader.judge ? (
            <li>
              <JudgeNode grader={grader} grades={grades} onFocusTurn={onFocusTurn} />
            </li>
          ) : null}
          {leftover.map((check, index) => (
            <li key={`extra-${index}`}>
              <CheckBlock check={check} onFocusTurn={onFocusTurn} />
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}

function MatcherNode({
  matcher,
  checks,
  onFocusTurn,
}: {
  matcher: CaseMatcher;
  checks: GradeCheck[];
  onFocusTurn?: (turnId: string) => void;
}) {
  const result = checks.length === 0 ? null : checks.some((check) => !check.passed) ? "fail" : "pass";
  return (
    <div>
      <p>
        {result ? <ResultBadge result={result} /> : null}
        <span className="font-mono">{matcherKind(matcher)}</span>
      </p>
      <MatcherSpec matcher={matcher} />
      {checks.length > 0 ? (
        <ul className="mt-1 space-y-1 border-l pl-3">
          {checks.map((check, index) => (
            <li key={index}>
              <p>
                <ResultBadge result={check.passed ? "pass" : "fail"} />
                <TurnLabel turn={check.turn} turnId={check.turn_id} onFocusTurn={onFocusTurn} />
              </p>
              <OutcomeBody check={check} onFocusTurn={onFocusTurn} />
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}

function JudgeNode({
  grader,
  grades,
  onFocusTurn,
}: {
  grader: CaseGrader;
  grades: CaseGrade[];
  onFocusTurn?: (turnId: string) => void;
}) {
  const judge = grader.judge;
  if (!judge) {
    return null;
  }
  const result = graderResult(grades);
  return (
    <div>
      <p>
        {result ? <ResultBadge result={result} /> : null}
        <span className="font-mono">judge</span>
        <span className="text-muted-foreground"> {callPointText(judge.call_point)}</span>
        <span className="text-muted-foreground"> {scaleText(judge.scale)}</span>
        {judge.model ? <span className="text-muted-foreground"> {judge.model}</span> : null}
        {judge.tools.length > 0 ? (
          <span className="text-muted-foreground"> tools {judge.tools.join(", ")}</span>
        ) : null}
      </p>
      <p className="mt-1 whitespace-pre-wrap">{judge.prompt}</p>
      {grades.length > 0 ? (
        <ul className="mt-1 space-y-1 border-l pl-3">
          {grades.map((grade, index) => (
            <li key={index}>
              <p>
                <ResultBadge result={grade.passed ? "pass" : "fail"} />
                <TurnLabel turn={grade.turn ?? null} turnId={grade.turn_id ?? ""} onFocusTurn={onFocusTurn} />
              </p>
              {grade.reasoning ? <p className="whitespace-pre-wrap">{grade.reasoning}</p> : null}
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}

function ResultBadge({ result }: { result: "pass" | "fail" }) {
  return (
    <Badge variant={result === "pass" ? "success" : "destructive"} className="mr-1">
      {result}
    </Badge>
  );
}

function matcherKind(matcher: CaseMatcher): string {
  const key = Object.keys(matcher).find((name) => matcher[name] != null);
  return key ?? "match";
}

function MatcherSpec({ matcher }: { matcher: CaseMatcher }) {
  const kind = matcherKind(matcher);
  return (
    <div className="pl-3">
      <SpecValue value={matcher[kind]} />
    </div>
  );
}

function SpecValue({ value }: { value: unknown }) {
  if (Array.isArray(value)) {
    return <p className="font-mono">{value.map((item) => specItem(item)).join(" | ")}</p>;
  }
  if (value !== null && typeof value === "object") {
    return (
      <dl className="grid grid-cols-[8rem_1fr] gap-x-2 font-mono">
        {Object.entries(value).map(([key, item]) => (
          <div key={key} className="contents">
            <dt className="text-muted-foreground">{key}</dt>
            <dd className="break-all">{specItem(item)}</dd>
          </div>
        ))}
      </dl>
    );
  }
  if (value == null) {
    return null;
  }
  return <p className="font-mono">{String(value)}</p>;
}

function specItem(value: unknown): string {
  if (typeof value === "string") {
    return value;
  }
  if (Array.isArray(value)) {
    return value.map((item) => (typeof item === "string" ? item : JSON.stringify(item))).join(" | ");
  }
  return JSON.stringify(value);
}

function checksAt(grades: CaseGrade[], index: number): GradeCheck[] {
  return grades.flatMap((grade) => {
    const check = grade.checks?.[index];
    return check ? [check] : [];
  });
}

function extraChecks(grades: CaseGrade[], used: number): GradeCheck[] {
  return grades.flatMap((grade) => (grade.checks ?? []).slice(used));
}

function OutcomeBody({
  check,
  onFocusTurn,
}: {
  check: GradeCheck;
  onFocusTurn?: (turnId: string) => void;
}) {
  if (check.kind === "tool_called") {
    if (check.calls.length === 0) {
      return <p className="text-muted-foreground">no tool calls</p>;
    }
    return (
      <div className="space-y-1">
        {groupCalls(check.calls).map((group) => (
          <div key={`${group.turn ?? "session"}-${group.turnId}`}>
            {group.turn === check.turn && group.turnId === check.turn_id ? null : (
              <TurnLabel turn={group.turn} turnId={group.turnId} onFocusTurn={onFocusTurn} />
            )}
            {group.calls.map((call, index) => (
              <div key={index} className="pl-2">
                <p className="font-mono">{call.name}</p>
                <ArgRows args={call.args} />
              </div>
            ))}
          </div>
        ))}
      </div>
    );
  }
  if (check.kind === "tool_not_called") {
    return (
      <p className="font-mono">{check.called.length > 0 ? `called ${check.called.join(", ")}` : "not called"}</p>
    );
  }
  if (check.kind === "contains_any" || check.kind === "contains_all" || check.kind === "not_contains_any") {
    const hitLabel = check.kind === "contains_all" ? "missing" : check.kind === "not_contains_any" ? "forbidden" : "found";
    return <p className="font-mono">{check.hits.length > 0 ? `${hitLabel} ${check.hits.join(" | ")}` : hitLabel}</p>;
  }
  if (check.kind === "regex_present" || check.kind === "regex_absent") {
    return <p className="font-mono">{check.matched ? `matched ${check.matched}` : "no match"}</p>;
  }
  return null;
}

function CheckBlock({
  check,
  onFocusTurn,
}: {
  check: GradeCheck;
  onFocusTurn?: (turnId: string) => void;
}) {
  return (
    <div className="mt-1 space-y-1">
      <p>
        <Badge variant={check.passed ? "success" : "destructive"} className="mr-1">
          {check.passed ? "pass" : "fail"}
        </Badge>
        <TurnLabel turn={check.turn} turnId={check.turn_id} onFocusTurn={onFocusTurn} />
        <span className="font-mono"> {check.kind}</span>
      </p>
      <CheckBody check={check} onFocusTurn={onFocusTurn} />
    </div>
  );
}

function CheckBody({
  check,
  onFocusTurn,
}: {
  check: GradeCheck;
  onFocusTurn?: (turnId: string) => void;
}) {
  if (check.kind === "tool_called") {
    return (
      <div className="space-y-1 pl-1">
        <p className="font-mono">
          wanted {check.names.join(" | ")}
          {Object.keys(check.args).length > 0 ? ` ${argsText(check.args)}` : ""}
        </p>
        {check.calls.length === 0 ? <p className="text-muted-foreground">no tool calls</p> : null}
        {groupCalls(check.calls).map((group) => (
          <div key={`${group.turn ?? "session"}-${group.turnId}`}>
            {group.turn === check.turn && group.turnId === check.turn_id ? null : (
              <TurnLabel turn={group.turn} turnId={group.turnId} onFocusTurn={onFocusTurn} />
            )}
            {group.calls.map((call, index) => (
              <div key={index} className="pl-2">
                <p className="font-mono">{call.name}</p>
                <ArgRows args={call.args} />
              </div>
            ))}
          </div>
        ))}
      </div>
    );
  }
  if (check.kind === "tool_not_called") {
    return (
      <p className="font-mono">
        names {check.names.join(" | ")}
        {check.called.length > 0 ? ` called ${check.called.join(", ")}` : ""}
      </p>
    );
  }
  if (check.kind === "contains_any" || check.kind === "contains_all" || check.kind === "not_contains_any") {
    const hitLabel = check.kind === "contains_all" ? "missing" : check.kind === "not_contains_any" ? "forbidden" : "found";
    return (
      <p className="font-mono">
        needles {check.needles.join(" | ")}
        {check.hits.length > 0 ? ` ${hitLabel} ${check.hits.join(" | ")}` : ""}
      </p>
    );
  }
  if (check.kind === "regex_present" || check.kind === "regex_absent") {
    return (
      <p className="font-mono">
        {check.pattern}
        {check.matched ? ` matched ${check.matched}` : ""}
      </p>
    );
  }
  return null;
}

function TurnLabel({
  turn,
  turnId,
  onFocusTurn,
}: {
  turn: number | null;
  turnId: string;
  onFocusTurn?: (turnId: string) => void;
}) {
  if (turn == null && turnId === "") {
    return null;
  }
  const label = turn != null ? `turn ${turn}` : "turn";
  if (turnId !== "" && onFocusTurn) {
    return (
      <button type="button" className="underline" onClick={() => onFocusTurn(turnId)}>
        {label}
      </button>
    );
  }
  return <span className="text-muted-foreground">{label}</span>;
}

function ArgRows({ args }: { args: Record<string, unknown> }) {
  const entries = Object.entries(args);
  if (entries.length === 0) {
    return null;
  }
  return (
    <dl className="grid grid-cols-[8rem_1fr] gap-x-2">
      {entries.map(([key, value]) => (
        <div key={key} className="contents">
          <dt className="text-muted-foreground font-mono">{key}</dt>
          <dd className="font-mono break-all">{argText(value)}</dd>
        </div>
      ))}
    </dl>
  );
}

function groupCalls(calls: ObservedCall[]): { turn: number | null; turnId: string; calls: ObservedCall[] }[] {
  const groups: { turn: number | null; turnId: string; calls: ObservedCall[] }[] = [];
  for (const call of calls) {
    const last = groups[groups.length - 1];
    if (last && last.turn === call.turn && last.turnId === call.turn_id) {
      last.calls.push(call);
    } else {
      groups.push({ turn: call.turn, turnId: call.turn_id, calls: [call] });
    }
  }
  return groups;
}

function argsText(args: Record<string, string[]>): string {
  return Object.entries(args)
    .map(([key, values]) => `${key}: ${values.join(" | ")}`)
    .join("; ");
}

function argText(value: unknown): string {
  if (typeof value === "string") {
    return value;
  }
  return JSON.stringify(value);
}

function caseGrades(value: CaseGrade[] | undefined): CaseGrade[] {
  if (!Array.isArray(value)) {
    return [];
  }
  return value.flatMap((row) => {
    if (!row || typeof row.grader !== "string" || typeof row.passed !== "boolean") {
      return [];
    }
    return [
      {
        grader: row.grader,
        kind: typeof row.kind === "string" ? row.kind : "",
        passed: row.passed,
        soft: row.soft,
        turn: typeof row.turn === "number" ? row.turn : null,
        turn_id: typeof row.turn_id === "string" ? row.turn_id : "",
        reasoning: typeof row.reasoning === "string" ? row.reasoning : "",
        checks: readChecks(row.checks),
      },
    ];
  });
}

function readChecks(value: GradeCheck[] | undefined): GradeCheck[] {
  if (!Array.isArray(value)) {
    return [];
  }
  return value.flatMap((row) => {
    const check = readCheck(row);
    return check ? [check] : [];
  });
}

function readCheck(value: GradeCheck): GradeCheck | null {
  if (!value || typeof value.kind !== "string" || typeof value.passed !== "boolean") {
    return null;
  }
  const turn = typeof value.turn === "number" ? value.turn : null;
  const turnId = typeof value.turn_id === "string" ? value.turn_id : "";
  if (value.kind === "tool_called") {
    return {
      kind: "tool_called",
      passed: value.passed,
      turn,
      turn_id: turnId,
      names: stringList(value.names),
      args: stringListRecord(value.args),
      calls: readCalls(value.calls),
    };
  }
  if (value.kind === "tool_not_called") {
    return {
      kind: "tool_not_called",
      passed: value.passed,
      turn,
      turn_id: turnId,
      names: stringList(value.names),
      called: stringList(value.called),
    };
  }
  if (value.kind === "contains_any" || value.kind === "contains_all" || value.kind === "not_contains_any") {
    return {
      kind: value.kind,
      passed: value.passed,
      turn,
      turn_id: turnId,
      needles: stringList(value.needles),
      hits: stringList(value.hits),
    };
  }
  if (value.kind === "regex_present" || value.kind === "regex_absent") {
    return {
      kind: value.kind,
      passed: value.passed,
      turn,
      turn_id: turnId,
      pattern: typeof value.pattern === "string" ? value.pattern : "",
      matched: typeof value.matched === "string" ? value.matched : "",
    };
  }
  if (value.kind === "reply_present") {
    return { kind: "reply_present", passed: value.passed, turn, turn_id: turnId };
  }
  return null;
}

function readCalls(value: ObservedCall[] | undefined): ObservedCall[] {
  if (!Array.isArray(value)) {
    return [];
  }
  return value.flatMap((row) => {
    if (!row || typeof row.name !== "string") {
      return [];
    }
    const args = row.args;
    return [
      {
        turn: typeof row.turn === "number" ? row.turn : null,
        turn_id: typeof row.turn_id === "string" ? row.turn_id : "",
        name: row.name,
        args: args && typeof args === "object" && !Array.isArray(args) ? args : {},
      },
    ];
  });
}

function stringList(value: unknown): string[] {
  if (!Array.isArray(value)) {
    return [];
  }
  return value.filter((item): item is string => typeof item === "string");
}

function stringListRecord(value: unknown): Record<string, string[]> {
  if (!value || typeof value !== "object" || Array.isArray(value)) {
    return {};
  }
  const out: Record<string, string[]> = {};
  for (const [key, item] of Object.entries(value)) {
    out[key] = stringList(item);
  }
  return out;
}

function graderResult(grades: CaseGrade[]): "pass" | "fail" | null {
  if (grades.length === 0) {
    return null;
  }
  return grades.some((grade) => !grade.passed) ? "fail" : "pass";
}

function severityText(severity: string | string[]): string {
  return Array.isArray(severity) ? severity.join(", ") : severity;
}

function turnText(turn: CaseTurn): string {
  if (typeof turn.user === "string") {
    return turn.user;
  }
  const persona = turn.user.persona ? ` (${turn.user.persona})` : "";
  return `prompt${persona}: ${turn.user.prompt}`;
}

function scopeText(grader: CaseGrader): string {
  const turns = grader.scope.turns;
  if (turns && turns.length > 0) {
    return `${grader.scope.level} ${turns.join(",")}`;
  }
  if (grader.scope.last) {
    return `${grader.scope.level} last`;
  }
  if (grader.scope.level && grader.scope.level !== "turn") {
    return grader.scope.level;
  }
  return "";
}

function callPointText(value: string): string {
  if (value !== "llm_output" && value !== "guardrail_output") {
    throw new Error(`judge call_point must be llm_output or guardrail_output, got ${JSON.stringify(value)}`);
  }
  return value;
}

function scaleText(scale: string | { min: number; max: number; pass_at: number }): string {
  if (typeof scale === "string") {
    return scale;
  }
  return `${scale.min}–${scale.max} pass ${scale.pass_at}`;
}
