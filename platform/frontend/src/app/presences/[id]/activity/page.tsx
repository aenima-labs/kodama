"use client";

import { useEffect, useState } from "react";

import { api, type ActivityEvent } from "@/lib/api";
import { usePresence } from "@/components/custom/presence/frame";
import { formatWhen } from "@/components/custom/presence/format";

export default function Page() {
  const { presenceId, summary } = usePresence();
  const [events, setEvents] = useState<ActivityEvent[]>(summary?.activity ?? []);
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    api
      .activity(presenceId)
      .then((doc) => setEvents(doc.events ?? []))
      .catch((err: unknown) => setError(err instanceof Error ? err : new Error(String(err))));
  }, [presenceId]);

  if (error) {
    throw error;
  }

  return (
    <div className="space-y-3">
      <h2 className="text-base font-medium">Activity</h2>
      <ul className="space-y-2 text-sm">
        {events.length === 0 ? <li className="text-muted-foreground">No events yet.</li> : null}
        {events.map((event, i) => (
          <li key={`${event.at}-${event.kind}-${i}`}>
            <span className="text-muted-foreground">{formatWhen(event.at)}</span> {event.summary}
            {event.actor ? <span className="text-muted-foreground"> · {event.actor}</span> : null}
          </li>
        ))}
      </ul>
    </div>
  );
}
