"use client";

import Link from "next/link";

import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { inviteState } from "@/components/custom/presence/access";
import { usePresence } from "@/components/custom/presence/frame";
import { formatBytes, formatDuration, formatTokens, formatWhen } from "@/components/custom/presence/format";
import { Sparkline } from "@/components/custom/presence/sparkline";

function Widget({
  title,
  href,
  children,
}: {
  title: string;
  href: string;
  children: React.ReactNode;
}) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>
          <Link href={href} className="hover:underline">
            {title}
          </Link>
        </CardTitle>
      </CardHeader>
      <CardContent className="text-sm">{children}</CardContent>
    </Card>
  );
}

export function PresenceOverviewGrid() {
  const { presenceId, detail, summary, summaryError } = usePresence();
  const base = `/presences/${presenceId}`;
  const runtime = summary?.runtime;
  const settings = summary?.settings;
  const models = settings?.document.models;
  const attention = summary?.attention ?? [];

  return (
    <div className="space-y-4">
      {summaryError ? (
        <p className="text-sm text-warning">Runtime summary unavailable: {summaryError}</p>
      ) : null}
      {attention.length > 0 ? (
        <Widget title="Attention" href={`${base}/activity`}>
          <ul className="space-y-1">
            {attention.map((item) => (
              <li key={item.kind}>{item.message}</li>
            ))}
          </ul>
        </Widget>
      ) : null}
      <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
        <Widget title="Usage" href={`${base}/usage`}>
          <p>{runtime?.session_count ?? "—"} sessions</p>
          <p>{formatDuration(runtime?.conversation_seconds ?? 0)} talking</p>
          <p>
            {runtime?.user_turns ?? 0} user turns · {runtime?.donor_sessions ?? 0} donor /{" "}
            {runtime?.listener_sessions ?? 0} listener
          </p>
          <Sparkline points={runtime?.sparkline ?? []} />
        </Widget>
        <Widget title="Tokens" href={`${base}/usage`}>
          <p>
            Real {formatTokens((runtime?.input_tokens ?? 0) + (runtime?.output_tokens ?? 0))} · eval{" "}
            {formatTokens((runtime?.eval_input_tokens ?? 0) + (runtime?.eval_output_tokens ?? 0))}
          </p>
          <ul className="text-muted-foreground">
            {(runtime?.breakdown ?? []).slice(0, 4).map((b) => (
              <li key={`${b.component}-${b.model}`}>
                {b.component} {b.model || b.provider} ({b.placement}){" "}
                {formatTokens(b.input_tokens + b.output_tokens)}
              </li>
            ))}
          </ul>
        </Widget>
        <Widget title="Data" href={`${base}/data`}>
          <p>
            Raw {runtime?.data.raw_files ?? 0} files · {formatBytes(runtime?.data.raw_bytes ?? 0)}
          </p>
          <p>
            Compiled {runtime?.data.compiled_files ?? 0} files · {formatBytes(runtime?.data.compiled_bytes ?? 0)}
          </p>
          <p>
            Last compile {formatWhen(runtime?.data.last_compiled_at)} · backlog {runtime?.data.backlog ?? 0}
          </p>
        </Widget>
        <Widget title="Configuration" href={`${base}/settings`}>
          {models ? (
            <ul>
              <li>STT {models.stt?.provider} {models.stt?.model}</li>
              <li>LLM {models.realtime?.provider} {models.realtime?.model}</li>
              <li>TTS {models.tts?.provider} {models.tts?.model} {models.tts?.voice}</li>
              <li>Memorizer {models.memorizer?.provider} {models.memorizer?.model}</li>
            </ul>
          ) : (
            <p className="text-muted-foreground">No deployed settings.</p>
          )}
          <p className="text-muted-foreground mt-1">
            Pins friend {settings?.document.prompts.friend ?? "—"} · interviewer{" "}
            {settings?.document.prompts.interviewer ?? "—"}
          </p>
        </Widget>
        <Widget title="Versions" href={`${base}/settings`}>
          <p>Backend {runtime?.backend_version || summary?.build || "—"}</p>
          <p>Onboarding graph {summary?.onboarding?.graph_version ?? "—"}</p>
          <p>
            Apps{" "}
            {(summary?.devices ?? [])
              .map((d) => d.client_version)
              .filter((v) => v !== "")
              .join(", ") || "—"}
          </p>
        </Widget>
        <Widget title="Evals" href={`${base}/evals`}>
          {(summary?.evals?.packs ?? []).length === 0 ? (
            <p className="text-muted-foreground">No finished runs.</p>
          ) : (
            <ul>
              {summary?.evals?.packs.map((pack) => (
                <li key={pack.pack_id}>
                  {pack.pack_id} {pack.n_pass}/{pack.n_cases} {pack.status}
                </li>
              ))}
            </ul>
          )}
        </Widget>
        <Widget title="Onboarding" href={`${base}/onboarding`}>
          <p>{summary?.onboarding?.complete ? "Complete" : summary?.onboarding?.section || "Not started"}</p>
          <p className="text-muted-foreground">
            {summary?.onboarding?.node_id || "—"} · updated {formatWhen(summary?.onboarding_updated_at)}
          </p>
          <p>
            {(summary?.onboarding?.tasks ?? []).filter((t) => t.state === "done").length}/
            {summary?.onboarding?.tasks?.length ?? 0} tasks done
          </p>
        </Widget>
        <Widget title="Access" href={`${base}/access`}>
          <p>
            {(summary?.devices ?? []).filter((d) => d.revoked_at == null).length} signed-in devices ·{" "}
            {detail.invites.filter((inv) => inviteState(inv) === "open").length} links waiting ·{" "}
            {detail.keys.filter((k) => k.revoked_at == null).length} NFC pads
          </p>
        </Widget>
        <Widget title="Activity" href={`${base}/activity`}>
          <ul className="space-y-1">
            {(summary?.activity ?? []).slice(0, 5).map((event, i) => (
              <li key={`${event.kind}-${event.at}-${i}`}>
                <span className="text-muted-foreground">{formatWhen(event.at)}</span> {event.summary}
              </li>
            ))}
            {(summary?.activity ?? []).length === 0 ? <li className="text-muted-foreground">No events yet.</li> : null}
          </ul>
        </Widget>
      </div>
    </div>
  );
}
