"use client";

import { useState } from "react";
import { useRouter } from "next/navigation";

import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { api, type Presence } from "@/lib/api";

const STATUSES = ["provisioning", "active", "paused", "retired"] as const;

export function PresenceOverview({
  presence,
  onUpdated,
}: {
  presence: Presence;
  onUpdated: (p: Presence) => void;
}) {
  const router = useRouter();
  const [displayName, setDisplayName] = useState(presence.display_name);
  const [notes, setNotes] = useState(presence.notes);
  const [status, setStatus] = useState(presence.status);

  async function save() {
    const updated = await api.updatePresence(presence.id, {
      display_name: displayName,
      notes,
      status,
    });
    onUpdated(updated);
  }

  async function activate() {
    await api.activate(presence.id);
    const detail = await api.presence(presence.id);
    onUpdated(detail.presence);
  }

  async function remove() {
    await api.deletePresence(presence.id);
    router.push("/");
  }

  return (
    <div className="max-w-md space-y-4">
      <div className="space-y-2">
        <Label htmlFor="presence-name">Display name</Label>
        <Input
          id="presence-name"
          value={displayName}
          onChange={(e) => setDisplayName(e.target.value)}
        />
      </div>
      <div className="space-y-2">
        <Label>Slug</Label>
        <p className="font-mono text-sm">{presence.slug}</p>
      </div>
      <div className="space-y-2">
        <Label>Status</Label>
        <Select value={status} onValueChange={setStatus}>
          <SelectTrigger>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {STATUSES.map((s) => (
              <SelectItem key={s} value={s}>
                {s}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className="space-y-2">
        <Label htmlFor="presence-notes">Notes</Label>
        <Textarea
          id="presence-notes"
          value={notes}
          onChange={(e) => setNotes(e.target.value)}
        />
      </div>
      <div className="flex flex-wrap gap-2">
        <Button type="button" onClick={save}>
          Save
        </Button>
        {presence.status !== "active" ? (
          <Button type="button" variant="secondary" onClick={activate}>
            Activate
          </Button>
        ) : null}
        {presence.status !== "active" ? (
          <Button type="button" variant="destructive" onClick={remove}>
            Delete
          </Button>
        ) : null}
      </div>
    </div>
  );
}
