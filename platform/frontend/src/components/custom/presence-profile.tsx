"use client";

import { useState } from "react";
import { useRouter } from "next/navigation";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardFooter } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { ConfirmButton } from "@/components/custom/presence/access";
import { api, type Presence } from "@/lib/api";

const STATUSES = [
  { value: "provisioning", label: "Provisioning", hint: "Set up, no donor yet. Not offered in the family apps." },
  { value: "active", label: "Active", hint: "In use: the donor and listeners can open it." },
  { value: "paused", label: "Paused", hint: "Kept as is, temporarily closed to the family." },
  { value: "retired", label: "Retired", hint: "No longer in use." },
] as const;

/** Name, lifecycle status and operator notes of a presence. */
export function PresenceProfile({ presence, onUpdated }: { presence: Presence; onUpdated: () => void }) {
  const router = useRouter();
  const [displayName, setDisplayName] = useState(presence.display_name);
  const [notes, setNotes] = useState(presence.notes);
  const [status, setStatus] = useState(presence.status);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<{ ok: boolean; text: string } | null>(null);

  const dirty = displayName !== presence.display_name || notes !== presence.notes || status !== presence.status;

  async function run(fn: () => Promise<void>, ok: string) {
    setBusy(true);
    setResult(null);
    try {
      await fn();
      setResult({ ok: true, text: ok });
    } catch (err) {
      setResult({ ok: false, text: err instanceof Error ? err.message : String(err) });
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card>
      <CardContent className="grid gap-4 md:grid-cols-2">
        <div className="grid gap-1.5">
          <Label htmlFor="presence-name">Display name</Label>
          <Input id="presence-name" value={displayName} onChange={(e) => setDisplayName(e.target.value)} />
          <p className="text-muted-foreground text-xs">
            Slug <span className="font-mono">{presence.slug}</span> stays fixed.
          </p>
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="presence-status">Status</Label>
          <Select value={status} onValueChange={setStatus}>
            <SelectTrigger id="presence-status" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {STATUSES.map((s) => (
                <SelectItem key={s.value} value={s.value}>
                  {s.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <p className="text-muted-foreground text-xs">{STATUSES.find((s) => s.value === status)?.hint}</p>
        </div>
        <div className="grid gap-1.5 md:col-span-2">
          <Label htmlFor="presence-notes">Operator notes</Label>
          <Textarea
            id="presence-notes"
            value={notes}
            placeholder="Anything other operators should know. Not shown to the family."
            onChange={(e) => setNotes(e.target.value)}
          />
        </div>
      </CardContent>
      <CardFooter className="gap-2">
        <Button
          type="button"
          size="sm"
          disabled={busy || !dirty}
          onClick={() =>
            void run(async () => {
              await api.updatePresence(presence.id, { display_name: displayName, notes, status });
              onUpdated();
            }, "Profile saved.")
          }
        >
          Save profile
        </Button>
        {dirty ? (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={busy}
            onClick={() => {
              setDisplayName(presence.display_name);
              setNotes(presence.notes);
              setStatus(presence.status);
            }}
          >
            Discard
          </Button>
        ) : null}
        {result ? (
          <span className={`text-sm ${result.ok ? "text-success" : "text-destructive"}`} role="status">
            {result.text}
          </span>
        ) : dirty ? (
          <span className="text-muted-foreground text-sm">Unsaved changes</span>
        ) : null}
        {presence.status !== "active" ? (
          <span className="ml-auto">
            <ConfirmButton
              confirm="Delete for good?"
              disabled={busy}
              onConfirm={() =>
                void run(async () => {
                  await api.deletePresence(presence.id);
                  router.push("/");
                }, "Deleted.")
              }
            >
              Delete presence
            </ConfirmButton>
          </span>
        ) : null}
      </CardFooter>
    </Card>
  );
}
