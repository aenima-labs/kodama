"use client";

import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { usePresence } from "@/components/custom/presence/frame";
import { formatDuration, formatTokens } from "@/components/custom/presence/format";
import { Sparkline } from "@/components/custom/presence/sparkline";

export default function Page() {
  const { summary, summaryError } = usePresence();
  const runtime = summary?.runtime;
  const rows = runtime?.breakdown ?? [];
  return (
    <div className="space-y-4">
      <h2 className="text-base font-medium">Usage</h2>
      {summaryError ? <p className="text-sm text-amber-700">{summaryError}</p> : null}
      <p className="text-sm">
        {runtime?.session_count ?? 0} real sessions · {formatDuration(runtime?.conversation_seconds ?? 0)} connected
      </p>
      <Sparkline points={runtime?.sparkline ?? []} />
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Component</TableHead>
            <TableHead>Provider</TableHead>
            <TableHead>Model</TableHead>
            <TableHead>Where</TableHead>
            <TableHead>In</TableHead>
            <TableHead>Out</TableHead>
            <TableHead>Cached</TableHead>
            <TableHead>Audio</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.length === 0 ? (
            <TableRow>
              <TableCell colSpan={8} className="text-muted-foreground">
                No recorded model calls yet. New sessions fill this in.
              </TableCell>
            </TableRow>
          ) : (
            rows.map((row) => (
              <TableRow key={`${row.component}-${row.provider}-${row.model}-${row.placement}`}>
                <TableCell>{row.component}</TableCell>
                <TableCell className="font-mono text-xs">{row.provider}</TableCell>
                <TableCell className="font-mono text-xs">{row.model}</TableCell>
                <TableCell>{row.placement}</TableCell>
                <TableCell>{formatTokens(row.input_tokens)}</TableCell>
                <TableCell>{formatTokens(row.output_tokens)}</TableCell>
                <TableCell>{formatTokens(row.cached_tokens)}</TableCell>
                <TableCell>{formatDuration(row.audio_seconds)}</TableCell>
              </TableRow>
            ))
          )}
        </TableBody>
      </Table>
      <p className="text-muted-foreground text-sm">
        Eval traffic is kept off the session totals above. Eval tokens: in {formatTokens(runtime?.eval_input_tokens ?? 0)}, out{" "}
        {formatTokens(runtime?.eval_output_tokens ?? 0)}. Embedding calls that are not tied to a session appear only in
        Prometheus
        {summary?.token_series ? " (a series was returned)." : " (no series for this presence yet)."}
      </p>
    </div>
  );
}
