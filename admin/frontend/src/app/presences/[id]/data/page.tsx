"use client";

import Link from "next/link";
import { useEffect, useState } from "react";

import { api, type MemoromeFile } from "@/lib/api";
import { usePresence } from "@/components/custom/presence/frame";
import { formatBytes, formatWhen } from "@/components/custom/presence/format";

export default function Page() {
  const { presenceId } = usePresence();
  const [files, setFiles] = useState<MemoromeFile[] | null>(null);
  const [log, setLog] = useState<{ op: string; path: string; summary: string; occurred_at: string; session_id: string }[]>([]);
  const [selected, setSelected] = useState<string | null>(null);
  const [body, setBody] = useState<string>("");
  const [error, setError] = useState<Error | null>(null);

  useEffect(() => {
    Promise.all([api.memoromeTree(presenceId), api.memoromeLog(presenceId)])
      .then(([tree, history]) => {
        setFiles(tree);
        setLog(history.entries ?? []);
      })
      .catch((err: unknown) => setError(err instanceof Error ? err : new Error(String(err))));
  }, [presenceId]);

  useEffect(() => {
    if (selected === null) {
      return;
    }
    api
      .memoromeFile(presenceId, selected)
      .then(setBody)
      .catch((err: unknown) => setError(err instanceof Error ? err : new Error(String(err))));
  }, [presenceId, selected]);

  if (error) {
    throw error;
  }

  return (
    <div className="grid gap-4 lg:grid-cols-[16rem_1fr]">
      <div className="space-y-2">
        <h2 className="text-base font-medium">Memorome</h2>
        {files === null ? (
          <p className="text-muted-foreground text-sm">Loading…</p>
        ) : (
          <ul className="max-h-[32rem] space-y-1 overflow-auto text-sm">
            {files.map((file) => (
              <li key={file.path}>
                <button
                  type="button"
                  className="hover:underline text-left font-mono text-xs"
                  onClick={() => setSelected(file.path)}
                >
                  {file.path}
                </button>
                <span className="text-muted-foreground"> {formatBytes(file.size_bytes)}</span>
              </li>
            ))}
          </ul>
        )}
      </div>
      <div className="space-y-4">
        {selected ? (
          <pre className="bg-muted max-h-[32rem] overflow-auto rounded-md p-3 text-xs whitespace-pre-wrap">
            {body}
          </pre>
        ) : (
          <p className="text-muted-foreground text-sm">Pick a file to read it. This view does not edit.</p>
        )}
        <h3 className="text-sm font-medium">Compile history</h3>
        <ul className="space-y-1 text-sm">
          {log.length === 0 ? <li className="text-muted-foreground">No compile operations yet.</li> : null}
          {log.map((entry, i) => (
            <li key={`${entry.occurred_at}-${i}`}>
              {formatWhen(entry.occurred_at)} {entry.op} {entry.path} {entry.summary}
              {entry.session_id ? (
                <>
                  {" "}
                  <Link href={`/traces/${entry.session_id}`} className="hover:underline">
                    session
                  </Link>
                </>
              ) : null}
            </li>
          ))}
        </ul>
      </div>
    </div>
  );
}
