"use client";

import { useEffect, useState } from "react";

import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { PresenceOverview } from "@/components/custom/presence-overview";
import { PresenceSettingsPanel } from "@/components/custom/presence-settings";
import { usePresence } from "@/components/custom/presence/frame";
import { formatWhen } from "@/components/custom/presence/format";
import { api, type PresenceSettings } from "@/lib/api";

export default function Page() {
  const { presenceId, detail, summary, reload } = usePresence();
  const settings = summary?.settings;
  return (
    <div className="space-y-8">
      <section className="space-y-2">
        <h2 className="text-base font-medium">Profile</h2>
        <PresenceOverview presence={detail.presence} onUpdated={() => reload()} />
      </section>
      <section className="space-y-2">
        <h2 className="text-base font-medium">Deployed configuration</h2>
        <p className="text-muted-foreground text-sm">
          {settings
            ? `Deployed by ${settings.created_by || "—"} · frozen ${formatWhen(settings.frozen_at)}`
            : "No deployed row."}
        </p>
        {summary?.prompt_shas ? (
          <ul className="font-mono text-xs">
            {Object.entries(summary.prompt_shas).map(([name, sha]) => (
              <li key={name}>
                {name} {sha}
              </li>
            ))}
          </ul>
        ) : null}
        <p className="text-muted-foreground text-sm">
          Backend {summary?.runtime?.backend_version || "—"} · graph {summary?.onboarding?.graph_version ?? "—"} · desk{" "}
          {summary?.build || "—"}
        </p>
      </section>
      <section className="space-y-2">
        <h2 className="text-base font-medium">Settings history</h2>
        <p className="text-muted-foreground text-sm">
          Frozen rows are past deploys. The active row is what a new session uses.
        </p>
        <PresenceSettingsPanel presenceId={presenceId} />
        <SettingsDiff presenceId={presenceId} />
      </section>
    </div>
  );
}

function SettingsDiff({ presenceId }: { presenceId: string }) {
  const [rows, setRows] = useState<PresenceSettings[]>([]);
  const [left, setLeft] = useState("");
  const [right, setRight] = useState("");

  useEffect(() => {
    api.listPresenceSettings(presenceId).then((listed) => {
      setRows(listed);
      setLeft(listed[0]?.id ?? "");
      setRight(listed[1]?.id ?? listed[0]?.id ?? "");
    }).catch(() => setRows([]));
  }, [presenceId]);

  const a = rows.find((row) => row.id === left);
  const b = rows.find((row) => row.id === right);
  const diff = a && b ? lineDiff(JSON.stringify(a.document, null, 2), JSON.stringify(b.document, null, 2)) : [];

  if (rows.length < 2) {
    return null;
  }

  return (
    <div className="space-y-2">
      <h3 className="text-sm font-medium">Diff</h3>
      <div className="flex flex-wrap gap-2">
        <Select value={left} onValueChange={setLeft}>
          <SelectTrigger className="w-56">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {rows.map((row) => (
              <SelectItem key={row.id} value={row.id}>
                {row.id.slice(0, 8)}
                {row.active ? " active" : ""}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select value={right} onValueChange={setRight}>
          <SelectTrigger className="w-56">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {rows.map((row) => (
              <SelectItem key={row.id} value={row.id}>
                {row.id.slice(0, 8)}
                {row.active ? " active" : ""}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <pre className="bg-muted max-h-80 overflow-auto rounded-md p-3 text-xs">
        {diff.length === 0 ? "No differences." : diff.join("\n")}
      </pre>
    </div>
  );
}

function lineDiff(left: string, right: string): string[] {
  const a = left.split("\n");
  const b = right.split("\n");
  const out: string[] = [];
  const n = Math.max(a.length, b.length);
  for (let i = 0; i < n; i += 1) {
    if (a[i] === b[i]) {
      continue;
    }
    if (a[i] !== undefined) {
      out.push(`- ${a[i]}`);
    }
    if (b[i] !== undefined) {
      out.push(`+ ${b[i]}`);
    }
  }
  return out;
}
