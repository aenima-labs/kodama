"use client";

import { ShieldAlert } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { flaggedTopics, guardLabel, type GuardEvent } from "@/lib/guard-events";
import { cn } from "@/lib/utils";

const WARNING = "border-amber-500/40 bg-amber-500/10 text-amber-700 dark:text-amber-400";

export function GuardStrip({
  events,
  onFocusTurn,
}: {
  events: GuardEvent[];
  onFocusTurn: (turnId: string) => void;
}) {
  if (events.length === 0) {
    return null;
  }
  const flagged = flaggedTopics(events);
  return (
    <div className="mt-2 space-y-1">
      <p className="flex items-center gap-2 text-xs">
        <ShieldAlert className={cn("size-3.5", flagged.length > 0 ? "text-destructive" : "text-amber-600")} />
        {flagged.length > 0 ? (
          <span className="text-destructive font-medium">Flagged for review: {flagged.join(", ")}</span>
        ) : (
          <span className="text-muted-foreground">Guardrails fired, no flag</span>
        )}
      </p>
      <ol className="space-y-0.5">
        {events.map((event) => (
          <li key={event.turnId}>
            <button
              type="button"
              className="hover:bg-muted/50 flex w-full min-w-0 items-center gap-2 rounded px-1 text-left text-xs"
              onClick={() => onFocusTurn(event.turnId)}
            >
              <span className="text-muted-foreground w-12 shrink-0 font-mono">turn {event.index}</span>
              <GuardBadge event={event} />
              <span className="truncate">{event.user}</span>
            </button>
          </li>
        ))}
      </ol>
    </div>
  );
}

export function GuardBadge({ event }: { event: Pick<GuardEvent, "kdlId" | "topic" | "escalation" | "output"> }) {
  const label = guardLabel({ ...event, turnId: "", index: 0, user: "", severity: "" });
  if (event.escalation === "flagged") {
    return <Badge variant="destructive">{label} · flagged</Badge>;
  }
  if (event.escalation === "warning") {
    return <Badge className={WARNING}>{label} · warning</Badge>;
  }
  return <Badge variant="outline">{label} · {event.output}</Badge>;
}
